// Package mihomo manages subscription parsing, chained YAML generation, subprocess lifecycle, and controller APIs.
package mihomo

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net"
)

// isLoopbackPortFree checks both TCP and UDP availability on 127.0.0.1.
func isLoopbackPortFree(port int) bool {
	tcpAddr := fmt.Sprintf("127.0.0.1:%d", port)
	ln, err := net.Listen("tcp4", tcpAddr)
	if err != nil {
		return false
	}
	_ = ln.Close()

	pc, err := net.ListenPacket("udp4", tcpAddr)
	if err != nil {
		return false
	}
	_ = pc.Close()
	return true
}

// AllocateLoopbackPorts finds 3 distinct free loopback ports starting from startPort.
func AllocateLoopbackPorts(startPort int) (mixedPort, dnsPort, apiPort int, err error) {
	mixed, dnsP, apiP, _, err := AllocateLoopbackPortSet(startPort, 0)
	return mixed, dnsP, apiP, err
}

// AllocateLoopbackPortSet finds 3 base loopback ports (mixed, dns, api) plus extraCount additional
// distinct free loopback ports starting from startPort for concurrent per-app exits.
func AllocateLoopbackPortSet(startPort, extraCount int) (mixedPort, dnsPort, apiPort int, extraPorts []int, err error) {
	if startPort < 1024 || startPort > 60000 {
		startPort = 17890
	}
	if extraCount < 0 {
		extraCount = 0
	}
	need := 3 + extraCount
	var found []int
	for p := startPort; p < 65000 && len(found) < need; p++ {
		if isLoopbackPortFree(p) {
			found = append(found, p)
		}
	}
	if len(found) < need {
		return 0, 0, 0, nil, fmt.Errorf("unable to allocate %d free loopback ports from %d", need, startPort)
	}
	return found[0], found[1], found[2], found[3:], nil
}

// GenerateAPISecret produces a 32-byte cryptographically random hex secret for the mihomo controller.
func GenerateAPISecret() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("generate api secret: %w", err)
	}
	return hex.EncodeToString(buf), nil
}
