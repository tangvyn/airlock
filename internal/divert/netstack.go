package divert

import (
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"sync"
	"sync/atomic"
	"time"

	"airlock/internal/logger"
	"gvisor.dev/gvisor/pkg/buffer"
	"gvisor.dev/gvisor/pkg/tcpip"
	"gvisor.dev/gvisor/pkg/tcpip/adapters/gonet"
	"gvisor.dev/gvisor/pkg/tcpip/header"
	"gvisor.dev/gvisor/pkg/tcpip/link/channel"
	"gvisor.dev/gvisor/pkg/tcpip/network/ipv4"
	"gvisor.dev/gvisor/pkg/tcpip/stack"
	"gvisor.dev/gvisor/pkg/tcpip/transport/tcp"
	"gvisor.dev/gvisor/pkg/waiter"
)

// NetstackMTU is capped at 1400 to stay safely below third-party Wintun (1420) / VPN MTUs.
const NetstackMTU = 1400

type flowTuple struct {
	srcIP   [4]byte
	srcPort uint16
	dstIP   [4]byte
	dstPort uint16
}

type flowIfMeta struct {
	ifIdx     uint32
	subIfIdx  uint32
	socksAddr string
	role      string
	lastSeen  int64
}

// InboundInjector injects a crafted or netstack-emitted IPv4 packet back into Windows
// preserving original outbound IfIdx / SubIfIdx.
type InboundInjector func(packet []byte, ifIdx, subIfIdx uint32)

// NetstackForwarder runs a pure-Go gVisor user-space TCP/IP stack for transparent SOCKS5 forwarding.
type NetstackForwarder struct {
	stack         *stack.Stack
	ep            *channel.Endpoint
	socksAddr     string
	dnsAddr       atomic.Value
	injectInbound InboundInjector
	log           *logger.Logger

	frozen       atomic.Bool
	isRoleFrozen func(string) bool

	flowMu sync.RWMutex
	flows  map[flowTuple]flowIfMeta

	connMu           sync.Mutex
	activeConns      map[net.Conn]string
	dialErrCount     atomic.Uint64
	lastDialWarnUnix atomic.Int64

	cancel context.CancelFunc
	wg     sync.WaitGroup
}

// NewNetstackForwarder initializes the gVisor netstack with MTU=1400 and TCP forwarder.
func NewNetstackForwarder(socksAddr, dnsAddr string, injector InboundInjector, log *logger.Logger) (*NetstackForwarder, error) {
	s := stack.New(stack.Options{
		NetworkProtocols:   []stack.NetworkProtocolFactory{ipv4.NewProtocol},
		TransportProtocols: []stack.TransportProtocolFactory{tcp.NewProtocol},
	})

	ep := channel.New(1024, NetstackMTU, "")
	const nicID = tcpip.NICID(1)
	if err := s.CreateNIC(nicID, ep); err != nil {
		return nil, fmt.Errorf("netstack CreateNIC failed: %v", err)
	}
	if err := s.SetPromiscuousMode(nicID, true); err != nil {
		return nil, fmt.Errorf("netstack SetPromiscuousMode failed: %v", err)
	}
	if err := s.SetSpoofing(nicID, true); err != nil {
		return nil, fmt.Errorf("netstack SetSpoofing failed: %v", err)
	}

	s.SetRouteTable([]tcpip.Route{
		{
			Destination: header.IPv4EmptySubnet,
			NIC:         nicID,
		},
	})

	nf := &NetstackForwarder{
		stack:         s,
		ep:            ep,
		socksAddr:     socksAddr,
		injectInbound: injector,
		log:           log,
		flows:         make(map[flowTuple]flowIfMeta, 512),
		activeConns:   make(map[net.Conn]string),
	}
	nf.dnsAddr.Store(dnsAddr)

	fwd := tcp.NewForwarder(s, 0, 2048, nf.handleTCPForward)
	s.SetTransportProtocolHandler(tcp.ProtocolNumber, fwd.HandlePacket)

	ctx, cancel := context.WithCancel(context.Background())
	nf.cancel = cancel
	nf.wg.Add(2)
	go nf.replyLoop(ctx)
	go nf.gcFlowLoop(ctx)

	return nf, nil
}

// SetFrozen toggles kill-switch state; when frozen, all active TCP tunnels are closed immediately.
func (nf *NetstackForwarder) SetFrozen(frozen bool) {
	nf.frozen.Store(frozen)
	if frozen {
		nf.CloseAllConnections()
	}
}

// SetRoleFrozenChecker registers an optional callback checked per-role before accepting or dialing TCP tunnels.
func (nf *NetstackForwarder) SetRoleFrozenChecker(fn func(string) bool) {
	nf.flowMu.Lock()
	nf.isRoleFrozen = fn
	nf.flowMu.Unlock()
}

func (nf *NetstackForwarder) checkRoleFrozen(role string) bool {
	if nf.frozen.Load() {
		return true
	}
	nf.flowMu.RLock()
	fn := nf.isRoleFrozen
	nf.flowMu.RUnlock()
	if fn != nil && role != "" {
		return fn(role)
	}
	return false
}

// InjectOutbound feeds a captured outbound IPv4 TCP packet into gVisor netstack and records IfIdx/SubIfIdx.
func (nf *NetstackForwarder) InjectOutbound(rawIPv4 []byte, ifIdx, subIfIdx uint32) {
	nf.InjectOutboundWithRoute(rawIPv4, ifIdx, subIfIdx, "")
}

// InjectOutboundWithRoute feeds a captured outbound IPv4 TCP packet into gVisor netstack
// and binds its flow to the target SOCKS5 proxy address along with IfIdx/SubIfIdx.
func (nf *NetstackForwarder) InjectOutboundWithRoute(rawIPv4 []byte, ifIdx, subIfIdx uint32, socksAddr string) {
	nf.InjectOutboundWithRouteAndRole(rawIPv4, ifIdx, subIfIdx, socksAddr, "")
}

// InjectOutboundWithRouteAndRole feeds a captured outbound IPv4 TCP packet into gVisor netstack
// and binds its flow to the target SOCKS5 proxy address, canonical role, and IfIdx/SubIfIdx.
func (nf *NetstackForwarder) InjectOutboundWithRouteAndRole(rawIPv4 []byte, ifIdx, subIfIdx uint32, socksAddr, role string) {
	if len(rawIPv4) < 40 {
		return
	}
	ihl := int(rawIPv4[0]&0x0F) * 4
	if ihl < 20 || len(rawIPv4) < ihl+20 {
		return
	}
	var key flowTuple
	copy(key.srcIP[:], rawIPv4[12:16])
	copy(key.dstIP[:], rawIPv4[16:20])
	key.srcPort = binary.BigEndian.Uint16(rawIPv4[ihl : ihl+2])
	key.dstPort = binary.BigEndian.Uint16(rawIPv4[ihl+2 : ihl+4])

	nf.flowMu.Lock()
	nf.flows[key] = flowIfMeta{
		ifIdx:     ifIdx,
		subIfIdx:  subIfIdx,
		socksAddr: socksAddr,
		role:      NormalizeRoleKey(role),
		lastSeen:  time.Now().Unix(),
	}
	nf.flowMu.Unlock()

	pkt := stack.NewPacketBuffer(stack.PacketBufferOptions{
		Payload: buffer.MakeWithData(rawIPv4),
	})
	nf.ep.InjectInbound(ipv4.ProtocolNumber, pkt)
	pkt.DecRef()
}

func (nf *NetstackForwarder) lookupFlowRoute(srcAddr tcpip.Address, srcPort uint16, dstAddr tcpip.Address, dstPort uint16) (string, string) {
	srcSlice := srcAddr.AsSlice()
	dstSlice := dstAddr.AsSlice()
	if len(srcSlice) == 4 && len(dstSlice) == 4 {
		var key flowTuple
		copy(key.srcIP[:], srcSlice)
		copy(key.dstIP[:], dstSlice)
		key.srcPort = srcPort
		key.dstPort = dstPort
		nf.flowMu.RLock()
		meta, ok := nf.flows[key]
		nf.flowMu.RUnlock()
		if ok {
			addr := meta.socksAddr
			if addr == "" {
				addr = nf.socksAddr
			}
			return addr, meta.role
		}
	}
	return nf.socksAddr, ""
}

func (nf *NetstackForwarder) lookupReplyIfMeta(replyPacket []byte) (uint32, uint32) {
	if len(replyPacket) < 40 {
		return 0, 0
	}
	ihl := int(replyPacket[0]&0x0F) * 4
	if ihl < 20 || len(replyPacket) < ihl+4 {
		return 0, 0
	}
	// Reply packet swaps src/dst compared to original outbound packet.
	var key flowTuple
	copy(key.srcIP[:], replyPacket[16:20])
	copy(key.dstIP[:], replyPacket[12:16])
	key.srcPort = binary.BigEndian.Uint16(replyPacket[ihl+2 : ihl+4])
	key.dstPort = binary.BigEndian.Uint16(replyPacket[ihl : ihl+2])

	nf.flowMu.RLock()
	meta, ok := nf.flows[key]
	nf.flowMu.RUnlock()
	if ok {
		return meta.ifIdx, meta.subIfIdx
	}
	return 0, 0
}

func (nf *NetstackForwarder) replyLoop(ctx context.Context) {
	defer nf.wg.Done()
	for {
		pkt := nf.ep.ReadContext(ctx)
		if pkt == nil {
			return
		}
		v := pkt.ToView()
		raw := append([]byte(nil), v.AsSlice()...)
		v.Release()
		pkt.DecRef()

		if len(raw) >= 20 && nf.injectInbound != nil {
			ifIdx, subIfIdx := nf.lookupReplyIfMeta(raw)
			nf.injectInbound(raw, ifIdx, subIfIdx)
		}
	}
}

func (nf *NetstackForwarder) gcFlowLoop(ctx context.Context) {
	defer nf.wg.Done()
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			cutoff := time.Now().Add(-3 * time.Minute).Unix()
			nf.flowMu.Lock()
			for k, m := range nf.flows {
				if m.lastSeen < cutoff {
					delete(nf.flows, k)
				}
			}
			nf.flowMu.Unlock()
		}
	}
}

func (nf *NetstackForwarder) handleTCPForward(r *tcp.ForwarderRequest) {
	id := r.ID()
	routeSocks, role := nf.lookupFlowRoute(id.Remote.Addr(), id.Remote.Port(), id.Local.Addr(), id.Local.Port())
	if nf.checkRoleFrozen(role) {
		r.Complete(true)
		return
	}

	var wq waiter.Queue
	ep, tcpErr := r.CreateEndpoint(&wq)
	if tcpErr != nil {
		r.Complete(true)
		return
	}
	r.Complete(false)

	var clientConn net.Conn = gonet.NewTCPConn(&wq, ep)
	if !nf.trackConn(clientConn, role) {
		_ = clientConn.Close()
		return
	}
	defer clientConn.Close()
	trackedClient := clientConn
	defer func() {
		nf.untrackConn(trackedClient)
	}()

	dstAddr := id.Local.Addr()
	dstPort := id.Local.Port()

	if dstPort == 53 {
		// Direct TCP/53 DNS to controlled mihomo local DNS listener
		dialCtx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
		var d net.Dialer
		dnsAddr := nf.dnsAddr.Load().(string)
		remote, err := d.DialContext(dialCtx, "tcp4", dnsAddr)
		cancel()
		if err != nil {
			nf.logDialWarn("TCP/53 转发失败 (%s -> %s): %v", dstAddr.String(), dnsAddr, err)
			return
		}
		nf.bridgeConns(clientConn, remote, role)
		return
	}

	targetHost := dstAddr.String()
	isFake := IsFakeIP(dstAddr)
	// FakeIP fallback: if destination hits 198.18.0.0/15 from dnscache/other TUN,
	// sniff TLS SNI or HTTP Host and dial mihomo using the real domain name.
	if isFake {
		sniffed, replay := SniffHost(clientConn, 600*time.Millisecond)
		clientConn = replay
		if sniffed != "" {
			targetHost = sniffed
		} else {
			nf.logDialWarn("命中 FakeIP %s:%d 但未嗅探到 SNI/Host，将按原 IP 尝试拨号", dstAddr.String(), dstPort)
		}
	}

	if nf.checkRoleFrozen(role) {
		return
	}

	dialCtx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	remote, err := DialSOCKS5TCP(dialCtx, routeSocks, targetHost, dstPort)
	cancel()
	if err != nil {
		nf.logDialWarn("SOCKS5 转发失败 %s:%d (fakeIP=%v): %v", targetHost, dstPort, isFake, err)
		return
	}
	nf.bridgeConns(clientConn, remote, role)
}

func (nf *NetstackForwarder) logDialWarn(format string, args ...any) {
	if nf.log == nil {
		return
	}
	total := nf.dialErrCount.Add(1)
	now := time.Now().Unix()
	prev := nf.lastDialWarnUnix.Load()
	if total == 1 || now-prev >= 5 {
		if nf.lastDialWarnUnix.CompareAndSwap(prev, now) {
			nf.log.Warn("netstack", "%s (累计=%d)", fmt.Sprintf(format, args...), total)
		}
	}
}

func (nf *NetstackForwarder) bridgeConns(client, remote net.Conn, role string) {
	if !nf.trackConn(remote, role) {
		_ = remote.Close()
		return
	}
	defer func() {
		nf.untrackConn(remote)
		_ = remote.Close()
	}()

	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		_, _ = io.Copy(remote, client)
		_ = remote.SetReadDeadline(time.Now().Add(200 * time.Millisecond))
	}()
	go func() {
		defer wg.Done()
		_, _ = io.Copy(client, remote)
		_ = client.SetReadDeadline(time.Now().Add(200 * time.Millisecond))
	}()
	wg.Wait()
}

func (nf *NetstackForwarder) trackConn(c net.Conn, role string) bool {
	norm := NormalizeRoleKey(role)
	nf.connMu.Lock()
	defer nf.connMu.Unlock()
	if nf.checkRoleFrozen(norm) {
		return false
	}
	nf.activeConns[c] = norm
	return true
}

func (nf *NetstackForwarder) untrackConn(c net.Conn) {
	nf.connMu.Lock()
	delete(nf.activeConns, c)
	nf.connMu.Unlock()
}

// CloseRoleConnections immediately terminates active TCP forwarding tunnels owned by role.
func (nf *NetstackForwarder) CloseRoleConnections(role string) {
	base := NormalizeRoleKey(role)
	if base == "" {
		return
	}
	nf.connMu.Lock()
	conns := make([]net.Conn, 0)
	for c, r := range nf.activeConns {
		if r == base {
			conns = append(conns, c)
			delete(nf.activeConns, c)
		}
	}
	nf.connMu.Unlock()

	for _, c := range conns {
		_ = c.Close()
	}
}

// CloseAllConnections immediately terminates every active TCP forwarding tunnel.
func (nf *NetstackForwarder) CloseAllConnections() {
	nf.connMu.Lock()
	conns := make([]net.Conn, 0, len(nf.activeConns))
	for c := range nf.activeConns {
		conns = append(conns, c)
	}
	nf.activeConns = make(map[net.Conn]string)
	nf.connMu.Unlock()

	for _, c := range conns {
		_ = c.Close()
	}
}

// Close shuts down the netstack forwarder and all active connections.
func (nf *NetstackForwarder) Close() {
	if nf.cancel != nil {
		nf.cancel()
	}
	nf.CloseAllConnections()
	nf.ep.Close()
	nf.stack.Close()
	nf.wg.Wait()
}
