package divert

import (
	"net/netip"
)

// Action defines the WinDivert enforcement decision for an outbound packet.
type Action int

const (
	ActionPassThrough Action = iota // Re-inject unmodified
	ActionForwardTCP                // Redirect TCP into gVisor netstack -> mihomo SOCKS5
	ActionRedirectDNS               // Redirect UDP/TCP :53 to mihomo local DNS
	ActionForwardUDP                // Forward UDP via SOCKS5 UDP Associate
	ActionDrop                      // Drop packet silently (kill-switch / IPv6 / QUIC block)
)

// PacketMeta summarizes packet properties needed to decide its isolation fate.
type PacketMeta struct {
	IsExcludedPID bool
	IsTrackedPID  bool
	IsFrozen      bool
	IsIPv6        bool
	Proto         uint8
	DstIP         netip.Addr
	DstPort       uint16
	AllowUDP      bool
}

var (
	fakeIPPrefix = netip.MustParsePrefix("198.18.0.0/15")
	cgnatPrefix  = netip.MustParsePrefix("100.64.0.0/10")
)

// IsFakeIP reports whether addr falls inside the RFC 2544 benchmark / Clash FakeIP range (198.18.0.0/15).
func IsFakeIP(addr netip.Addr) bool {
	return addr.Is4() && fakeIPPrefix.Contains(addr)
}

// IsPrivateOrLoopback reports whether addr is loopback, RFC1918 private, link-local, or IPv6 ULA.
// Notably, 198.18.0.0/15 (third-party FakeIP range) is explicitly NOT treated as LAN/private.
func IsPrivateOrLoopback(addr netip.Addr) bool {
	if !addr.IsValid() {
		return false
	}
	if IsFakeIP(addr) {
		return false
	}
	if addr.IsLoopback() || addr.IsPrivate() || addr.IsLinkLocalUnicast() || addr.IsLinkLocalMulticast() || addr.IsUnspecified() {
		return true
	}
	// Do not consider CGNAT 100.64.0.0/10 as local LAN unless explicitly needed.
	_ = cgnatPrefix
	return false
}

// DecidePacket enforces strict isolation, zero-exception DNS interception, QUIC/IPv6 blocking,
// and FROZEN kill-switch protection.
func DecidePacket(m PacketMeta) Action {
	if m.IsExcludedPID || !m.IsTrackedPID {
		return ActionPassThrough
	}

	// Zero-exception DNS enforcement (even if destination is LAN router e.g. 192.168.1.1:53 or 198.18.0.2:53)
	if m.DstPort == 53 || m.DstPort == 853 {
		if m.IsFrozen || m.IsIPv6 {
			return ActionDrop
		}
		if m.DstPort == 53 {
			return ActionRedirectDNS
		}
		// Port 853 (DoT): TCP forwarded through StaticISP proxy, UDP dropped
		if m.Proto == ProtoTCP {
			return ActionForwardTCP
		}
		return ActionDrop
	}

	// Allow non-DNS local RPC, dev server, and LAN MCP traffic
	if IsPrivateOrLoopback(m.DstIP) {
		return ActionPassThrough
	}

	// Kill-switch active: drop ALL outbound internet traffic from tracked processes
	if m.IsFrozen {
		return ActionDrop
	}

	// Prevent IPv6 leak for external internet traffic
	if m.IsIPv6 {
		return ActionDrop
	}

	switch m.Proto {
	case ProtoTCP:
		return ActionForwardTCP
	case ProtoUDP:
		if m.AllowUDP {
			return ActionForwardUDP
		}
		// Drop QUIC / external UDP so clients fall back cleanly to TCP/HTTP2 over StaticISP
		return ActionDrop
	default:
		return ActionDrop
	}
}
