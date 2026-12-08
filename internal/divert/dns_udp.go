package divert

import (
	"context"
	"encoding/binary"
	"net"
	"net/netip"
	"sync"
	"sync/atomic"
	"time"
)

type udpNatKey struct {
	srcIP   [4]byte
	srcPort uint16
	role    string
	proxy   string
}

type udpNatSession struct {
	key       udpNatKey
	ifIdx     uint32
	subIfIdx  uint32
	socks     *SOCKS5UDPConn
	closeOnce sync.Once
}

func (s *udpNatSession) close() {
	s.closeOnce.Do(func() {
		if s.socks != nil {
			s.socks.Close()
		}
	})
}

// UDPRelay handles transparent UDP/53 DNS redirection to mihomo and optional SOCKS5 UDP Associate NAT.
type UDPRelay struct {
	socksAddr     string
	dnsAddr       atomic.Value
	injectInbound InboundInjector
	isRoleFrozen  func(string) bool

	mu       sync.Mutex
	sessions map[udpNatKey]*udpNatSession
	dnsConns map[net.Conn]string
	closed   bool
}

// NewUDPRelay creates a UDPRelay instance.
func NewUDPRelay(socksAddr, dnsAddr string, injector InboundInjector) *UDPRelay {
	relay := &UDPRelay{
		socksAddr:     socksAddr,
		injectInbound: injector,
		sessions:      make(map[udpNatKey]*udpNatSession),
		dnsConns:      make(map[net.Conn]string),
	}
	relay.dnsAddr.Store(dnsAddr)
	return relay
}

func (u *UDPRelay) roleBlocked(role string) bool {
	return u.closed || (u.isRoleFrozen != nil && u.isRoleFrozen(role))
}

// HandleDNS forwards a single UDP/53 DNS query to mihomo's local DNS listener and injects the reply INBOUND.
func (u *UDPRelay) HandleDNS(srcIP, dstIP [4]byte, srcPort, dstPort uint16, payload []byte, ifIdx, subIfIdx uint32) {
	u.HandleDNSWithRole("", srcIP, dstIP, srcPort, dstPort, payload, ifIdx, subIfIdx)
}

// HandleDNSWithRole forwards a single UDP/53 DNS query scoped to a normalized environment role.
func (u *UDPRelay) HandleDNSWithRole(role string, srcIP, dstIP [4]byte, srcPort, dstPort uint16, payload []byte, ifIdx, subIfIdx uint32) {
	if len(payload) == 0 {
		return
	}
	normRole := NormalizeRoleKey(role)
	payloadCopy := append([]byte(nil), payload...)
	go func() {
		conn, err := net.DialTimeout("udp4", u.dnsAddr.Load().(string), 3*time.Second)
		if err != nil {
			return
		}
		u.mu.Lock()
		if u.roleBlocked(normRole) {
			u.mu.Unlock()
			_ = conn.Close()
			return
		}
		u.dnsConns[conn] = normRole
		u.mu.Unlock()

		defer func() {
			u.mu.Lock()
			delete(u.dnsConns, conn)
			u.mu.Unlock()
			_ = conn.Close()
		}()

		_ = conn.SetDeadline(time.Now().Add(4 * time.Second))
		if _, err := conn.Write(payloadCopy); err != nil {
			return
		}
		respBuf := make([]byte, 4096)
		n, err := conn.Read(respBuf)
		if err != nil || n == 0 || u.injectInbound == nil {
			return
		}

		replyPkt := BuildIPv4UDPPacket(dstIP, srcIP, dstPort, srcPort, respBuf[:n])
		u.injectInbound(replyPkt, ifIdx, subIfIdx)
	}()
}

// HandleUDP forwards an outbound UDP datagram through SOCKS5 UDP ASSOCIATE when AllowUDP is enabled.
func (u *UDPRelay) HandleUDP(srcIP, dstIP [4]byte, srcPort, dstPort uint16, payload []byte, ifIdx, subIfIdx uint32) {
	u.HandleUDPWithRouteAndRole("", "", srcIP, dstIP, srcPort, dstPort, payload, ifIdx, subIfIdx)
}

// HandleUDPWithRoute forwards an outbound UDP datagram through the specified SOCKS5 UDP ASSOCIATE relay.
func (u *UDPRelay) HandleUDPWithRoute(socksAddr string, srcIP, dstIP [4]byte, srcPort, dstPort uint16, payload []byte, ifIdx, subIfIdx uint32) {
	u.HandleUDPWithRouteAndRole("", socksAddr, srcIP, dstIP, srcPort, dstPort, payload, ifIdx, subIfIdx)
}

// HandleUDPWithRouteAndRole forwards an outbound UDP datagram through the specified SOCKS5 UDP ASSOCIATE relay tagged with role.
func (u *UDPRelay) HandleUDPWithRouteAndRole(role, socksAddr string, srcIP, dstIP [4]byte, srcPort, dstPort uint16, payload []byte, ifIdx, subIfIdx uint32) {
	normRole := NormalizeRoleKey(role)
	dialAddr := socksAddr
	if dialAddr == "" {
		dialAddr = u.socksAddr
	}
	key := udpNatKey{srcIP: srcIP, srcPort: srcPort, role: normRole, proxy: dialAddr}
	u.mu.Lock()
	if u.roleBlocked(normRole) {
		u.mu.Unlock()
		return
	}
	sess, ok := u.sessions[key]
	if ok {
		sess.ifIdx = ifIdx
		sess.subIfIdx = subIfIdx
	}
	u.mu.Unlock()

	if !ok {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		socksConn, err := OpenSOCKS5UDP(ctx, dialAddr)
		cancel()
		if err != nil {
			return
		}
		sess = &udpNatSession{
			key:      key,
			ifIdx:    ifIdx,
			subIfIdx: subIfIdx,
			socks:    socksConn,
		}
		u.mu.Lock()
		if u.roleBlocked(normRole) {
			u.mu.Unlock()
			sess.close()
			return
		}
		if existing, exists := u.sessions[key]; exists {
			u.mu.Unlock()
			sess.close()
			sess = existing
		} else {
			u.sessions[key] = sess
			u.mu.Unlock()
			go u.readSessionLoop(sess)
		}
	}

	_ = sess.socks.SendTo(netip.AddrFrom4(dstIP), dstPort, payload)
}

func (u *UDPRelay) readSessionLoop(sess *udpNatSession) {
	defer func() {
		u.mu.Lock()
		if cur, ok := u.sessions[sess.key]; ok && cur == sess {
			delete(u.sessions, sess.key)
		}
		u.mu.Unlock()
		sess.close()
	}()

	buf := make([]byte, 4096)
	for {
		_ = sess.socks.udpConn.SetReadDeadline(time.Now().Add(60 * time.Second))
		remoteIP, remotePort, payload, err := sess.socks.RecvFrom(buf)
		if err != nil {
			return
		}
		if !remoteIP.Is4() || u.injectInbound == nil {
			continue
		}
		u.mu.Lock()
		ifIdx, subIfIdx := sess.ifIdx, sess.subIfIdx
		active := u.sessions[sess.key] == sess && !u.roleBlocked(sess.key.role)
		u.mu.Unlock()
		if !active {
			return
		}
		pkt := BuildIPv4UDPPacket(remoteIP.As4(), sess.key.srcIP, remotePort, sess.key.srcPort, payload)
		u.injectInbound(pkt, ifIdx, subIfIdx)
	}
}

// CloseRoleSessions terminates active UDP NAT sessions and pending DNS queries owned by role.
func (u *UDPRelay) CloseRoleSessions(role string) {
	base := NormalizeRoleKey(role)
	if base == "" {
		return
	}
	u.mu.Lock()
	sessions := make([]*udpNatSession, 0)
	for k, s := range u.sessions {
		if k.role == base {
			sessions = append(sessions, s)
			delete(u.sessions, k)
		}
	}
	dns := make([]net.Conn, 0)
	for c, r := range u.dnsConns {
		if r == base {
			dns = append(dns, c)
			delete(u.dnsConns, c)
		}
	}
	u.mu.Unlock()

	for _, s := range sessions {
		s.close()
	}
	for _, c := range dns {
		_ = c.Close()
	}
}

// CloseAll terminates all active UDP NAT sessions and pending DNS queries immediately.
func (u *UDPRelay) CloseAll() {
	u.mu.Lock()
	sessions := make([]*udpNatSession, 0, len(u.sessions))
	for _, s := range u.sessions {
		sessions = append(sessions, s)
	}
	u.sessions = make(map[udpNatKey]*udpNatSession)

	dns := make([]net.Conn, 0, len(u.dnsConns))
	for c := range u.dnsConns {
		dns = append(dns, c)
	}
	u.dnsConns = make(map[net.Conn]string)
	u.mu.Unlock()

	for _, s := range sessions {
		s.close()
	}
	for _, c := range dns {
		_ = c.Close()
	}
}

// Close shuts down the UDPRelay permanently.
func (u *UDPRelay) Close() {
	u.mu.Lock()
	u.closed = true
	u.mu.Unlock()
	u.CloseAll()
}

// BuildIPv4UDPPacket constructs a raw IPv4+UDP packet ready for WinDivertHelperCalcChecksums + INBOUND injection.
func BuildIPv4UDPPacket(srcIP, dstIP [4]byte, srcPort, dstPort uint16, payload []byte) []byte {
	udpLen := 8 + len(payload)
	totalLen := 20 + udpLen
	pkt := make([]byte, totalLen)

	// IPv4 header (20 bytes)
	pkt[0] = 0x45 // Version=4, IHL=5
	binary.BigEndian.PutUint16(pkt[2:4], uint16(totalLen))
	pkt[8] = 64 // TTL
	pkt[9] = ProtoUDP
	copy(pkt[12:16], srcIP[:])
	copy(pkt[16:20], dstIP[:])

	// UDP header (8 bytes)
	binary.BigEndian.PutUint16(pkt[20:22], srcPort)
	binary.BigEndian.PutUint16(pkt[22:24], dstPort)
	binary.BigEndian.PutUint16(pkt[24:26], uint16(udpLen))
	copy(pkt[28:], payload)

	return pkt
}
