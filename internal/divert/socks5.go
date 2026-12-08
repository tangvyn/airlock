package divert

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"strconv"
	"time"
)

// DialSOCKS5TCP establishes a TCP tunnel through a local SOCKS5 proxy using either
// domain name (ATYP=0x03) or IP address (ATYP=0x01/0x04).
func DialSOCKS5TCP(ctx context.Context, proxyAddr, targetHost string, targetPort uint16) (net.Conn, error) {
	var d net.Dialer
	conn, err := d.DialContext(ctx, "tcp4", proxyAddr)
	if err != nil {
		return nil, err
	}

	if deadline, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(deadline)
		defer func() { _ = conn.SetDeadline(time.Time{}) }()
	}

	// Greeting: VER=5, NMETHODS=1, METHOD=0 (no auth)
	if _, err := conn.Write([]byte{0x05, 0x01, 0x00}); err != nil {
		_ = conn.Close()
		return nil, err
	}
	var greet [2]byte
	if _, err := io.ReadFull(conn, greet[:]); err != nil {
		_ = conn.Close()
		return nil, err
	}
	if greet[0] != 0x05 || greet[1] != 0x00 {
		_ = conn.Close()
		return nil, fmt.Errorf("socks5 auth rejected: %x", greet)
	}

	req := buildSOCKS5AddrPacket(0x01 /* CONNECT */, targetHost, targetPort)
	if _, err := conn.Write(req); err != nil {
		_ = conn.Close()
		return nil, err
	}

	var repHdr [4]byte
	if _, err := io.ReadFull(conn, repHdr[:]); err != nil {
		_ = conn.Close()
		return nil, err
	}
	if repHdr[1] != 0x00 {
		_ = conn.Close()
		return nil, fmt.Errorf("socks5 connect failed with code 0x%02x", repHdr[1])
	}
	if err := drainSOCKS5BindAddr(conn, repHdr[3]); err != nil {
		_ = conn.Close()
		return nil, err
	}
	return conn, nil
}

// SOCKS5UDPConn represents an active SOCKS5 UDP ASSOCIATE session.
type SOCKS5UDPConn struct {
	ctrlConn net.Conn
	udpConn  *net.UDPConn
}

// OpenSOCKS5UDP negotiates a SOCKS5 UDP ASSOCIATE relay on 127.0.0.1.
func OpenSOCKS5UDP(ctx context.Context, proxyAddr string) (*SOCKS5UDPConn, error) {
	var d net.Dialer
	ctrl, err := d.DialContext(ctx, "tcp4", proxyAddr)
	if err != nil {
		return nil, err
	}
	if _, err := ctrl.Write([]byte{0x05, 0x01, 0x00}); err != nil {
		_ = ctrl.Close()
		return nil, err
	}
	var greet [2]byte
	if _, err := io.ReadFull(ctrl, greet[:]); err != nil || greet[0] != 0x05 || greet[1] != 0x00 {
		_ = ctrl.Close()
		return nil, errors.New("socks5 udp auth failed")
	}

	// UDP ASSOCIATE 0.0.0.0:0
	req := []byte{0x05, 0x03, 0x00, 0x01, 0, 0, 0, 0, 0, 0}
	if _, err := ctrl.Write(req); err != nil {
		_ = ctrl.Close()
		return nil, err
	}
	var rep [4]byte
	if _, err := io.ReadFull(ctrl, rep[:]); err != nil {
		_ = ctrl.Close()
		return nil, err
	}
	if rep[1] != 0x00 {
		_ = ctrl.Close()
		return nil, fmt.Errorf("socks5 udp associate failed: 0x%02x", rep[1])
	}

	relayIP, relayPort, err := readSOCKS5Addr(ctrl, rep[3])
	if err != nil {
		_ = ctrl.Close()
		return nil, err
	}
	if relayIP.IsUnspecified() {
		host, _, _ := net.SplitHostPort(proxyAddr)
		if p, err := netip.ParseAddr(host); err == nil {
			relayIP = p
		} else {
			relayIP = netip.MustParseAddr("127.0.0.1")
		}
	}

	raddr := &net.UDPAddr{IP: relayIP.AsSlice(), Port: int(relayPort)}
	udpConn, err := net.DialUDP("udp4", nil, raddr)
	if err != nil {
		_ = ctrl.Close()
		return nil, err
	}
	return &SOCKS5UDPConn{ctrlConn: ctrl, udpConn: udpConn}, nil
}

// SendTo encapsulates payload with SOCKS5 UDP header and sends it to the relay.
func (c *SOCKS5UDPConn) SendTo(dstIP netip.Addr, dstPort uint16, payload []byte) error {
	ip4 := dstIP.As4()
	pkt := make([]byte, 10+len(payload))
	pkt[3] = 0x01 // IPv4
	copy(pkt[4:8], ip4[:])
	binary.BigEndian.PutUint16(pkt[8:10], dstPort)
	copy(pkt[10:], payload)
	_, err := c.udpConn.Write(pkt)
	return err
}

// RecvFrom reads a SOCKS5 UDP datagram and returns the original source IP, port, and payload.
func (c *SOCKS5UDPConn) RecvFrom(buf []byte) (netip.Addr, uint16, []byte, error) {
	n, err := c.udpConn.Read(buf)
	if err != nil {
		return netip.Addr{}, 0, nil, err
	}
	if n < 10 || buf[2] != 0x00 {
		return netip.Addr{}, 0, nil, errors.New("invalid or fragmented socks5 udp packet")
	}
	atyp := buf[3]
	switch atyp {
	case 0x01:
		if n < 10 {
			return netip.Addr{}, 0, nil, errors.New("short socks5 ipv4 packet")
		}
		addr := netip.AddrFrom4([4]byte{buf[4], buf[5], buf[6], buf[7]})
		port := binary.BigEndian.Uint16(buf[8:10])
		return addr, port, buf[10:n], nil
	case 0x03:
		dlen := int(buf[4])
		if n < 5+dlen+2 {
			return netip.Addr{}, 0, nil, errors.New("short socks5 domain packet")
		}
		port := binary.BigEndian.Uint16(buf[5+dlen : 7+dlen])
		return netip.Addr{}, port, buf[7+dlen : n], nil
	default:
		return netip.Addr{}, 0, nil, fmt.Errorf("unsupported socks5 udp atyp 0x%02x", atyp)
	}
}

// Close closes both the UDP socket and the controlling TCP session.
func (c *SOCKS5UDPConn) Close() {
	if c.udpConn != nil {
		_ = c.udpConn.Close()
	}
	if c.ctrlConn != nil {
		_ = c.ctrlConn.Close()
	}
}

func buildSOCKS5AddrPacket(cmd byte, host string, port uint16) []byte {
	var buf []byte
	if addr, err := netip.ParseAddr(host); err == nil {
		if addr.Is4() {
			ip4 := addr.As4()
			buf = make([]byte, 4+4+2)
			buf[0], buf[1], buf[2], buf[3] = 0x05, cmd, 0x00, 0x01
			copy(buf[4:8], ip4[:])
			binary.BigEndian.PutUint16(buf[8:10], port)
			return buf
		}
		ip6 := addr.As16()
		buf = make([]byte, 4+16+2)
		buf[0], buf[1], buf[2], buf[3] = 0x05, cmd, 0x00, 0x04
		copy(buf[4:20], ip6[:])
		binary.BigEndian.PutUint16(buf[20:22], port)
		return buf
	}

	if len(host) > 255 {
		host = host[:255]
	}
	buf = make([]byte, 4+1+len(host)+2)
	buf[0], buf[1], buf[2], buf[3] = 0x05, cmd, 0x00, 0x03
	buf[4] = byte(len(host))
	copy(buf[5:5+len(host)], host)
	binary.BigEndian.PutUint16(buf[5+len(host):], port)
	return buf
}

func drainSOCKS5BindAddr(r io.Reader, atyp byte) error {
	_, _, err := readSOCKS5Addr(r, atyp)
	return err
}

func readSOCKS5Addr(r io.Reader, atyp byte) (netip.Addr, uint16, error) {
	switch atyp {
	case 0x01:
		var b [6]byte
		if _, err := io.ReadFull(r, b[:]); err != nil {
			return netip.Addr{}, 0, err
		}
		return netip.AddrFrom4([4]byte{b[0], b[1], b[2], b[3]}), binary.BigEndian.Uint16(b[4:6]), nil
	case 0x04:
		var b [18]byte
		if _, err := io.ReadFull(r, b[:]); err != nil {
			return netip.Addr{}, 0, err
		}
		var ip6 [16]byte
		copy(ip6[:], b[:16])
		return netip.AddrFrom16(ip6), binary.BigEndian.Uint16(b[16:18]), nil
	case 0x03:
		var l [1]byte
		if _, err := io.ReadFull(r, l[:]); err != nil {
			return netip.Addr{}, 0, err
		}
		b := make([]byte, int(l[0])+2)
		if _, err := io.ReadFull(r, b); err != nil {
			return netip.Addr{}, 0, err
		}
		return netip.Addr{}, binary.BigEndian.Uint16(b[len(b)-2:]), nil
	default:
		return netip.Addr{}, 0, errors.New("unsupported socks5 atyp " + strconv.Itoa(int(atyp)))
	}
}
