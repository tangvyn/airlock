package probe

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"strconv"
	"time"

	"airlock/internal/divert"
)

// NewProxyHTTPClient creates an HTTP client that tunnels all TCP & DNS connections strictly
// through the local mihomo SOCKS5 mixed-port using remote domain resolution (ATYP=0x03).
func NewProxyHTTPClient(mixedPort int, timeout time.Duration) *http.Client {
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	proxyAddr := fmt.Sprintf("127.0.0.1:%d", mixedPort)
	transport := &http.Transport{
		Proxy: nil,
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			host, portStr, err := net.SplitHostPort(addr)
			if err != nil {
				return nil, err
			}
			portNum, err := strconv.Atoi(portStr)
			if err != nil || portNum <= 0 || portNum > 65535 {
				return nil, fmt.Errorf("invalid port in address %q", addr)
			}
			return divert.DialSOCKS5TCP(ctx, proxyAddr, host, uint16(portNum))
		},
		TLSHandshakeTimeout:   10 * time.Second,
		ResponseHeaderTimeout: 10 * time.Second,
		DisableKeepAlives:     true,
	}
	return &http.Client{
		Transport: transport,
		Timeout:   timeout,
	}
}
