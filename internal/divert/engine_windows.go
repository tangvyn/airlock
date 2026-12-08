package divert

import (
	"encoding/binary"
	"fmt"
	"net/netip"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"airlock/internal/logger"
	"airlock/internal/process"
)

const (
	// Strictly narrowed network filter: outbound non-loopback TCP/UDP IPv4+IPv6 only.
	networkFilter = "outbound and !loopback and (ip or ipv6) and (tcp or udp)"
	socketFilter  = "true"
)

// RouteTarget binds a specific application role to a dedicated loopback SOCKS5 port and UDP policy.
type RouteTarget struct {
	MixedPort int
	AllowUDP  bool
}

// EngineConfig configures the WinDivert interception engine.
type EngineConfig struct {
	WinDivertDLLPath string
	MixedPort        int
	DNSPort          int
	AllowUDP         bool
	RoleRoutes       map[string]RouteTarget
}

// RolePacketStats reports per-environment WinDivert packet telemetry.
type RolePacketStats struct {
	Intercepted uint64 `json:"intercepted"`
	Blocked     uint64 `json:"blocked"`
}

type rolePacketCounters struct {
	intercepted atomic.Uint64
	blocked     atomic.Uint64
}

// Engine coordinates WinDivert SOCKET/NETWORK loops, PID resolution, gVisor netstack,
// UDP/DNS relay, and instant FROZEN kill-switch enforcement (global and per-role).
type Engine struct {
	cfg     EngineConfig
	tracker *process.Tracker
	log     *logger.Logger

	dll        *DLL
	endpoints  *EndpointTable
	netHandle  *Handle
	sockHandle *Handle
	netstack   *NetstackForwarder
	udpRelay   *UDPRelay

	frozen               atomic.Bool
	blockedPackets       atomic.Uint64
	interceptedPackets   atomic.Uint64
	lastInterceptLogUnix atomic.Int64
	injectErrCount       atomic.Uint64
	lastInjectWarnUnix   atomic.Int64
	running              atomic.Bool

	routeMu     sync.RWMutex
	roleRoutes  map[string]RouteTarget
	frozenRoles map[string]bool

	roleStatsMu sync.RWMutex
	roleStats   map[string]*rolePacketCounters

	mu sync.Mutex
	wg sync.WaitGroup
}

// NewEngine creates a WinDivert Engine instance.
func NewEngine(cfg EngineConfig, tracker *process.Tracker, log *logger.Logger) *Engine {
	routes := make(map[string]RouteTarget, len(cfg.RoleRoutes))
	for k, v := range cfg.RoleRoutes {
		routes[k] = v
	}
	return &Engine{
		cfg:         cfg,
		tracker:     tracker,
		log:         log,
		endpoints:   NewEndpointTable(),
		roleRoutes:  routes,
		frozenRoles: make(map[string]bool),
		roleStats:   make(map[string]*rolePacketCounters),
	}
}

// Start opens WinDivert SOCKET & NETWORK handles and starts packet forwarding loops.
func (e *Engine) Start() error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.running.Load() {
		return nil
	}

	dll, err := LoadDLL(e.cfg.WinDivertDLLPath)
	if err != nil {
		return err
	}
	e.dll = dll
	e.endpoints.Clear()
	e.endpoints.SeedFromOS()

	socksAddr := fmt.Sprintf("127.0.0.1:%d", e.cfg.MixedPort)
	dnsAddr := fmt.Sprintf("127.0.0.1:%d", e.cfg.DNSPort)

	nf, err := NewNetstackForwarder(socksAddr, dnsAddr, e.injectInbound, e.log)
	if err != nil {
		return err
	}
	nf.SetRoleFrozenChecker(e.IsRoleFrozen)
	e.netstack = nf
	e.udpRelay = NewUDPRelay(socksAddr, dnsAddr, e.injectInbound)
	e.udpRelay.isRoleFrozen = e.IsRoleFrozen

	sockH, err := dll.Open(socketFilter, LayerSocket, 1000, FlagSniff|FlagRecvOnly)
	if err != nil {
		nf.Close()
		e.udpRelay.Close()
		return fmt.Errorf("打开 WinDivert SOCKET 监听句柄失败: %w", err)
	}
	e.sockHandle = sockH

	netH, err := dll.Open(networkFilter, LayerNetwork, 0, 0)
	if err != nil {
		_ = sockH.Shutdown(ShutdownBoth)
		_ = sockH.Close()
		nf.Close()
		e.udpRelay.Close()
		return fmt.Errorf("打开 WinDivert NETWORK 拦截句柄失败: %w", err)
	}
	_ = netH.SetParam(ParamQueueLength, 8192)
	_ = netH.SetParam(ParamQueueTime, 4000)
	_ = netH.SetParam(ParamQueueSize, 16*1024*1024)
	e.netHandle = netH

	e.frozen.Store(false)
	e.blockedPackets.Store(0)
	e.interceptedPackets.Store(0)
	e.lastInterceptLogUnix.Store(0)
	e.roleStatsMu.Lock()
	e.roleStats = make(map[string]*rolePacketCounters)
	e.roleStatsMu.Unlock()
	e.running.Store(true)

	e.wg.Add(2)
	go e.socketLoop(sockH)
	go e.networkLoop(netH, nf, e.udpRelay)

	if e.log != nil {
		e.log.Info("divert", "WinDivert 进程级拦截引擎已启动 (MTU=%d, AllowUDP=%v)", NetstackMTU, e.cfg.AllowUDP)
	}
	return nil
}

// SetFrozen activates or clears FROZEN kill-switch mode.
// When frozen=true, all active netstack/UDP/mihomo connections are severed instantly while
// WinDivert continues dropping all outbound non-LAN traffic of tracked PIDs.
func (e *Engine) SetFrozen(frozen bool) {
	was := e.frozen.Swap(frozen)
	e.mu.Lock()
	nf, ur := e.netstack, e.udpRelay
	e.mu.Unlock()
	if nf != nil {
		nf.SetFrozen(frozen)
	}
	if frozen && !was {
		if ur != nil {
			ur.CloseAll()
		}
		if e.log != nil {
			e.log.Warn("divert", "已进入 FROZEN 断网冻结保护：存量连接已切断，正在阻断受控进程一切外网流量")
		}
	}
}

// SetRoleFrozen activates or clears per-environment kill-switch protection for role
// (covering both role and role+"-sidecar") without interrupting
// any other isolated environment or mihomo instance.
func (e *Engine) SetRoleFrozen(role string, frozen bool) {
	base := NormalizeRoleKey(role)
	if base == "" {
		return
	}
	e.routeMu.Lock()
	was := e.frozenRoles[base]
	if frozen {
		e.frozenRoles[base] = true
	} else {
		delete(e.frozenRoles, base)
	}
	e.routeMu.Unlock()

	if frozen {
		e.mu.Lock()
		nf := e.netstack
		ur := e.udpRelay
		e.mu.Unlock()
		if nf != nil {
			nf.CloseRoleConnections(base)
		}
		if ur != nil {
			ur.CloseRoleSessions(base)
		}
		if !was && e.log != nil {
			e.log.Warn("divert", "单环境隔离冻结生效 (%s)：已切断存量连接并阻断外网裸包，其他环境不受影响", base)
		}
		return
	}
	if was && e.log != nil {
		e.log.Info("divert", "单环境冻结已解除 (%s)：裸包转发通道已恢复", base)
	}
}

// ClearRoleFrozen clears any stale per-role freeze state without logging.
func (e *Engine) ClearRoleFrozen(role string) {
	base := NormalizeRoleKey(role)
	if base == "" {
		return
	}
	e.routeMu.Lock()
	delete(e.frozenRoles, base)
	e.routeMu.Unlock()
}

// IsRoleFrozen reports whether role is frozen globally or individually.
func (e *Engine) IsRoleFrozen(role string) bool {
	if e.frozen.Load() {
		return true
	}
	base := NormalizeRoleKey(role)
	if base == "" {
		return false
	}
	e.routeMu.RLock()
	frozen := e.frozenRoles[base]
	e.routeMu.RUnlock()
	return frozen
}

// EvaluatePacketForRole runs the packet decision function taking role-level freeze state into account.
func (e *Engine) EvaluatePacketForRole(role string, meta PacketMeta) Action {
	meta.IsFrozen = e.IsRoleFrozen(role)
	return DecidePacket(meta)
}

// RoleStats returns a snapshot of intercepted and blocked packet counts grouped by canonical role.
func (e *Engine) RoleStats() map[string]RolePacketStats {
	e.roleStatsMu.RLock()
	defer e.roleStatsMu.RUnlock()
	out := make(map[string]RolePacketStats, len(e.roleStats))
	for role, cnt := range e.roleStats {
		out[role] = RolePacketStats{
			Intercepted: cnt.intercepted.Load(),
			Blocked:     cnt.blocked.Load(),
		}
	}
	return out
}

func (e *Engine) roleCounter(role string) *rolePacketCounters {
	base := NormalizeRoleKey(role)
	if base == "" {
		base = "app"
	}
	e.roleStatsMu.RLock()
	cnt := e.roleStats[base]
	e.roleStatsMu.RUnlock()
	if cnt != nil {
		return cnt
	}
	e.roleStatsMu.Lock()
	if cnt = e.roleStats[base]; cnt == nil {
		cnt = &rolePacketCounters{}
		e.roleStats[base] = cnt
	}
	e.roleStatsMu.Unlock()
	return cnt
}

// UpdateAllowUDP updates whether UDP packets are forwarded or dropped (blocking QUIC).
func (e *Engine) UpdateAllowUDP(allow bool) {
	e.mu.Lock()
	e.cfg.AllowUDP = allow
	e.mu.Unlock()
}

// UpdateRoutes refreshes the local proxy and DNS endpoints after a core restart.
func (e *Engine) UpdateRoutes(defaultMixedPort, dnsPort int, defaultAllowUDP bool, roleRoutes map[string]RouteTarget) {
	e.mu.Lock()
	if defaultMixedPort > 0 {
		e.cfg.MixedPort = defaultMixedPort
	}
	if dnsPort > 0 && dnsPort != e.cfg.DNSPort {
		e.cfg.DNSPort = dnsPort
		dnsAddr := fmt.Sprintf("127.0.0.1:%d", dnsPort)
		if e.netstack != nil {
			e.netstack.dnsAddr.Store(dnsAddr)
		}
		if e.udpRelay != nil {
			e.udpRelay.dnsAddr.Store(dnsAddr)
		}
	}
	e.cfg.AllowUDP = defaultAllowUDP
	e.mu.Unlock()

	copied := make(map[string]RouteTarget, len(roleRoutes))
	for k, v := range roleRoutes {
		copied[k] = v
	}
	e.routeMu.Lock()
	e.roleRoutes = copied
	e.routeMu.Unlock()
}

func (e *Engine) routeForRole(role string) (socksAddr string, allowUDP bool) {
	e.mu.Lock()
	defPort := e.cfg.MixedPort
	defUDP := e.cfg.AllowUDP
	e.mu.Unlock()

	e.routeMu.RLock()
	rt, ok := e.roleRoutes[role]
	if !ok && strings.HasSuffix(role, "-sidecar") {
		rt, ok = e.roleRoutes[strings.TrimSuffix(role, "-sidecar")]
	}
	e.routeMu.RUnlock()

	if ok && rt.MixedPort > 0 {
		return fmt.Sprintf("127.0.0.1:%d", rt.MixedPort), rt.AllowUDP
	}
	return fmt.Sprintf("127.0.0.1:%d", defPort), defUDP
}

// BlockedPackets returns the total count of packets dropped (e.g. during FROZEN or QUIC/IPv6 block).
func (e *Engine) BlockedPackets() uint64 {
	return e.blockedPackets.Load()
}

// InterceptedPackets returns the total count of outbound packets transparently forwarded
// (TCP via netstack, DNS via mihomo, or UDP via SOCKS5) for tracked processes.
func (e *Engine) InterceptedPackets() uint64 {
	return e.interceptedPackets.Load()
}

// IsRunning reports whether the engine is actively intercepting.
func (e *Engine) IsRunning() bool {
	return e.running.Load()
}

// Stop shuts down WinDivert handles, netstack, and UDP relay cleanly.
func (e *Engine) Stop() {
	e.mu.Lock()
	if !e.running.Swap(false) {
		e.mu.Unlock()
		return
	}
	netH := e.netHandle
	sockH := e.sockHandle
	nf := e.netstack
	ur := e.udpRelay
	e.netHandle = nil
	e.sockHandle = nil
	e.netstack = nil
	e.udpRelay = nil
	e.mu.Unlock()

	if netH != nil {
		_ = netH.Shutdown(ShutdownBoth)
	}
	if sockH != nil {
		_ = sockH.Shutdown(ShutdownBoth)
	}
	e.wg.Wait()
	if netH != nil {
		_ = netH.Close()
	}
	if sockH != nil {
		_ = sockH.Close()
	}

	if nf != nil {
		nf.Close()
	}
	if ur != nil {
		ur.Close()
	}
	if e.log != nil {
		e.log.Info("divert", "WinDivert 拦截引擎已安全卸载 (累计透明转发=%d, 累计拦截丢弃=%d)",
			e.interceptedPackets.Load(), e.blockedPackets.Load())
	}
}

func (e *Engine) injectInbound(packet []byte, ifIdx, subIfIdx uint32) {
	e.mu.Lock()
	defer e.mu.Unlock()
	netH := e.netHandle
	dll := e.dll
	if netH == nil || dll == nil || !e.running.Load() || len(packet) < 20 {
		return
	}

	var addr Address
	addr.SetOutbound(false)
	addr.SetImpostor(false)
	addr.ClearChecksumFlags()
	addr.SetNetworkData(DataNetwork{
		IfIdx:    ifIdx,
		SubIfIdx: subIfIdx,
	})
	if !dll.CalcChecksums(packet, &addr, 0) && e.log != nil {
		e.logWarnThrottled(&e.injectErrCount, &e.lastInjectWarnUnix,
			"WinDivertHelperCalcChecksums 返回 false: ifIdx=%d, subIfIdx=%d, len=%d", ifIdx, subIfIdx, len(packet))
	}
	if _, err := netH.Send(packet, &addr); err != nil && e.log != nil {
		e.logWarnThrottled(&e.injectErrCount, &e.lastInjectWarnUnix,
			"WinDivert INBOUND 回注失败: err=%v, ifIdx=%d, subIfIdx=%d, len=%d", err, ifIdx, subIfIdx, len(packet))
	}
}

func (e *Engine) logWarnThrottled(counter *atomic.Uint64, lastUnix *atomic.Int64, format string, args ...any) {
	total := counter.Add(1)
	now := time.Now().Unix()
	prev := lastUnix.Load()
	if total == 1 || now-prev >= 5 {
		if lastUnix.CompareAndSwap(prev, now) {
			msg := fmt.Sprintf(format, args...)
			e.log.Warn("divert", "%s (累计=%d)", msg, total)
		}
	}
}

func (e *Engine) socketLoop(h *Handle) {
	defer e.wg.Done()
	var addr Address
	dummy := make([]byte, 64)

	for {
		_, err := h.Recv(dummy, &addr)
		if err != nil {
			return
		}
		sd := addr.SocketData()
		if sd.Protocol != ProtoTCP && sd.Protocol != ProtoUDP {
			continue
		}
		switch addr.Event() {
		case EventSocketBind, EventSocketConnect:
			if sd.ProcessId != 0 {
				if sd.LocalPort != 0 {
					e.endpoints.Set(sd.Protocol, sd.LocalPort, sd.ProcessId)
				}
				// Pre-warm 0ms parent-chain resolution before the first SYN/DNS packet reaches networkLoop.
				_, _ = e.tracker.ResolveOrTrackPID(sd.ProcessId)
			}
		case EventSocketListen, EventSocketAccept:
			if sd.ProcessId != 0 && sd.LocalPort != 0 {
				e.endpoints.Set(sd.Protocol, sd.LocalPort, sd.ProcessId)
			}
		case EventSocketClose:
			if sd.LocalPort != 0 {
				e.endpoints.Delete(sd.Protocol, sd.LocalPort)
			}
		}
	}
}

func (e *Engine) networkLoop(h *Handle, netstack *NetstackForwarder, udpRelay *UDPRelay) {
	defer e.wg.Done()
	buf := make([]byte, 65535)
	var addr Address

	for {
		n, err := h.Recv(buf, &addr)
		if err != nil {
			return
		}
		if n < 20 {
			continue
		}
		pkt := buf[:n]

		isV6 := addr.IPv6()
		proto, srcPort, dstIP, dstPort, l4Offset, ok := parsePacketTuple(pkt, isV6)
		if !ok {
			_, _ = h.Send(pkt, &addr)
			continue
		}

		pid, found := e.endpoints.ResolvePIDForFamily(proto, isV6, srcPort)
		if !found {
			_, _ = h.Send(pkt, &addr)
			continue
		}
		role, tracked := e.tracker.ResolveOrTrackPID(pid)
		if !tracked {
			_, _ = h.Send(pkt, &addr)
			continue
		}

		socksAddr, allowUDP := e.routeForRole(role)

		act := e.EvaluatePacketForRole(role, PacketMeta{
			IsExcludedPID: false,
			IsTrackedPID:  true,
			IsIPv6:        isV6,
			Proto:         proto,
			DstIP:         dstIP,
			DstPort:       dstPort,
			AllowUDP:      allowUDP,
		})

		switch act {
		case ActionPassThrough:
			_, _ = h.Send(pkt, &addr)
		case ActionDrop:
			e.blockedPackets.Add(1)
			e.roleCounter(role).blocked.Add(1)
		case ActionForwardTCP:
			nd := addr.NetworkData()
			if netstack != nil {
				e.recordIntercepted(pid, role, proto, dstPort, socksAddr)
				netstack.InjectOutboundWithRouteAndRole(pkt, nd.IfIdx, nd.SubIfIdx, socksAddr, role)
			}
		case ActionRedirectDNS:
			nd := addr.NetworkData()
			if proto == ProtoTCP {
				if netstack != nil {
					e.recordIntercepted(pid, role, proto, dstPort, socksAddr)
					netstack.InjectOutboundWithRouteAndRole(pkt, nd.IfIdx, nd.SubIfIdx, socksAddr, role)
				}
			} else if proto == ProtoUDP && udpRelay != nil && len(pkt) >= l4Offset+8 && dstIP.Is4() {
				e.recordIntercepted(pid, role, proto, dstPort, socksAddr)
				var src4 [4]byte
				copy(src4[:], pkt[12:16])
				udpRelay.HandleDNSWithRole(role, src4, dstIP.As4(), srcPort, dstPort, pkt[l4Offset+8:], nd.IfIdx, nd.SubIfIdx)
			}
		case ActionForwardUDP:
			nd := addr.NetworkData()
			if udpRelay != nil && len(pkt) >= l4Offset+8 && dstIP.Is4() {
				e.recordIntercepted(pid, role, proto, dstPort, socksAddr)
				var src4 [4]byte
				copy(src4[:], pkt[12:16])
				udpRelay.HandleUDPWithRouteAndRole(role, socksAddr, src4, dstIP.As4(), srcPort, dstPort, pkt[l4Offset+8:], nd.IfIdx, nd.SubIfIdx)
			}
		}
	}
}

func (e *Engine) recordIntercepted(pid uint32, role string, proto uint8, dstPort uint16, socksAddr string) {
	total := e.interceptedPackets.Add(1)
	e.roleCounter(role).intercepted.Add(1)
	if e.log == nil {
		return
	}
	now := time.Now().Unix()
	prev := e.lastInterceptLogUnix.Load()
	if total == 1 || now-prev >= 30 {
		if e.lastInterceptLogUnix.CompareAndSwap(prev, now) {
			e.log.Info("divert", "WinDivert 已透明接管受控出站包 (累计转发=%d, PID=%d, role=%s, proto=%d, dstPort=%d -> %s)",
				total, pid, role, proto, dstPort, socksAddr)
		}
	}
}

func parsePacketTuple(pkt []byte, isV6 bool) (proto uint8, srcPort uint16, dstIP netip.Addr, dstPort uint16, l4Offset int, ok bool) {
	if !isV6 {
		if len(pkt) < 20 || (pkt[0]>>4) != 4 {
			return 0, 0, netip.Addr{}, 0, 0, false
		}
		ihl := int(pkt[0]&0x0F) * 4
		if ihl < 20 || len(pkt) < ihl+8 {
			return 0, 0, netip.Addr{}, 0, 0, false
		}
		proto = pkt[9]
		if proto != ProtoTCP && proto != ProtoUDP {
			return 0, 0, netip.Addr{}, 0, 0, false
		}
		var d4 [4]byte
		copy(d4[:], pkt[16:20])
		dstIP = netip.AddrFrom4(d4)
		srcPort = binary.BigEndian.Uint16(pkt[ihl : ihl+2])
		dstPort = binary.BigEndian.Uint16(pkt[ihl+2 : ihl+4])
		return proto, srcPort, dstIP, dstPort, ihl, true
	}

	// IPv6 fixed 40-byte header fast path
	if len(pkt) < 48 || (pkt[0]>>4) != 6 {
		return 0, 0, netip.Addr{}, 0, 0, false
	}
	proto = pkt[6]
	if proto != ProtoTCP && proto != ProtoUDP {
		return 0, 0, netip.Addr{}, 0, 0, false
	}
	var d16 [16]byte
	copy(d16[:], pkt[24:40])
	dstIP = netip.AddrFrom16(d16)
	srcPort = binary.BigEndian.Uint16(pkt[40:42])
	dstPort = binary.BigEndian.Uint16(pkt[42:44])
	return proto, srcPort, dstIP, dstPort, 40, true
}
