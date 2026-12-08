package divert

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"io"
	"net"
	"strings"
	"time"
)

type peekedConn struct {
	net.Conn
	reader io.Reader
}

func (p *peekedConn) Read(b []byte) (int, error) {
	return p.reader.Read(b)
}

// SniffHost peeks at the initial client payload on conn (without consuming bytes from callers)
// to extract TLS ClientHello SNI or plain HTTP Host header, used when dialing 198.18.x.x FakeIPs.
func SniffHost(conn net.Conn, timeout time.Duration) (string, net.Conn) {
	if timeout <= 0 {
		timeout = 600 * time.Millisecond
	}
	_ = conn.SetReadDeadline(time.Now().Add(timeout))
	buf := make([]byte, 2048)
	n, _ := conn.Read(buf)
	_ = conn.SetReadDeadline(time.Time{})

	if n <= 0 {
		return "", conn
	}
	peeked := buf[:n]
	replay := &peekedConn{
		Conn:   conn,
		reader: io.MultiReader(bytes.NewReader(peeked), conn),
	}

	if sni := extractTLSSNI(peeked); sni != "" {
		return sni, replay
	}
	if httpHost := extractHTTPHost(peeked); httpHost != "" {
		return httpHost, replay
	}
	return "", replay
}

// extractTLSSNI parses a TLS ClientHello record to locate extension 0x0000 (server_name).
func extractTLSSNI(data []byte) string {
	// TLS Handshake record: contentType=0x16, version=0x03xx, length(2), handshakeType=0x01
	if len(data) < 43 || data[0] != 0x16 || data[1] != 0x03 || data[5] != 0x01 {
		return ""
	}
	pos := 5 + 4 + 2 + 32 // record hdr(5) + handshake hdr(4) + legacy_version(2) + random(32)
	if pos >= len(data) {
		return ""
	}
	// Session ID
	sessLen := int(data[pos])
	pos += 1 + sessLen
	if pos+2 > len(data) {
		return ""
	}
	// Cipher Suites
	csLen := int(binary.BigEndian.Uint16(data[pos : pos+2]))
	pos += 2 + csLen
	if pos+1 > len(data) {
		return ""
	}
	// Compression Methods
	compLen := int(data[pos])
	pos += 1 + compLen
	if pos+2 > len(data) {
		return ""
	}
	// Extensions
	extTotal := int(binary.BigEndian.Uint16(data[pos : pos+2]))
	pos += 2
	end := pos + extTotal
	if end > len(data) {
		end = len(data)
	}
	for pos+4 <= end {
		extType := binary.BigEndian.Uint16(data[pos : pos+2])
		extLen := int(binary.BigEndian.Uint16(data[pos+2 : pos+4]))
		pos += 4
		if pos+extLen > end {
			break
		}
		if extType == 0x0000 && extLen >= 5 {
			// ServerNameList: listLen(2), nameType(1)==0, nameLen(2), host
			listEnd := pos + extLen
			p := pos + 2
			for p+3 <= listEnd {
				nameType := data[p]
				nameLen := int(binary.BigEndian.Uint16(data[p+1 : p+3]))
				p += 3
				if p+nameLen > listEnd {
					break
				}
				if nameType == 0 && nameLen > 0 {
					return strings.TrimSpace(string(data[p : p+nameLen]))
				}
				p += nameLen
			}
		}
		pos += extLen
	}
	return ""
}

func extractHTTPHost(data []byte) string {
	methods := []string{"GET ", "POST ", "PUT ", "DELETE ", "HEAD ", "OPTIONS ", "PATCH ", "CONNECT "}
	upperHead := strings.ToUpper(string(data[:min(len(data), 16)]))
	isHTTP := false
	for _, m := range methods {
		if strings.HasPrefix(upperHead, m) {
			isHTTP = true
			break
		}
	}
	if !isHTTP {
		return ""
	}

	scanner := bufio.NewScanner(bytes.NewReader(data))
	for scanner.Scan() {
		line := scanner.Text()
		if line == "" {
			break
		}
		if len(line) > 5 && strings.EqualFold(line[:5], "Host:") {
			host := strings.TrimSpace(line[5:])
			if h, _, err := net.SplitHostPort(host); err == nil {
				return h
			}
			return host
		}
	}
	return ""
}
