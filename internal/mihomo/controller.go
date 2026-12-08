package mihomo

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sync"
	"time"
)

// ControllerClient communicates with the local mihomo RESTful controller on 127.0.0.1.
type ControllerClient struct {
	baseURL string
	secret  string
	http    *http.Client
}

// GroupInfo represents a mihomo proxy group returned by GET /proxies/{name}.
type GroupInfo struct {
	Name string   `json:"name"`
	Type string   `json:"type"`
	Now  string   `json:"now"`
	All  []string `json:"all"`
}

// NewControllerClient creates a direct loopback HTTP client (never using system proxy).
func NewControllerClient(apiPort int, secret string) *ControllerClient {
	return &ControllerClient{
		baseURL: fmt.Sprintf("http://127.0.0.1:%d", apiPort),
		secret:  secret,
		http: &http.Client{
			Timeout: 8 * time.Second,
			Transport: &http.Transport{
				Proxy: nil,
			},
		},
	}
}

func (c *ControllerClient) doRequest(ctx context.Context, method, path string, body any, out any) error {
	var bodyReader io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		bodyReader = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, bodyReader)
	if err != nil {
		return err
	}
	if c.secret != "" {
		req.Header.Set("Authorization", "Bearer "+c.secret)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	respBytes, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("mihomo api %s %s failed (%d): %s", method, path, resp.StatusCode, string(respBytes))
	}
	if out != nil && len(respBytes) > 0 {
		if err := json.Unmarshal(respBytes, out); err != nil {
			return err
		}
	}
	return nil
}

// Version queries GET /version to verify mihomo readiness.
func (c *ControllerClient) Version(ctx context.Context) (string, error) {
	var res struct {
		Version string `json:"version"`
	}
	if err := c.doRequest(ctx, http.MethodGet, "/version", nil, &res); err != nil {
		return "", err
	}
	return res.Version, nil
}

// GetGroup retrieves details and the currently active node of a proxy group.
func (c *ControllerClient) GetGroup(ctx context.Context, groupName string) (GroupInfo, error) {
	var info GroupInfo
	path := "/proxies/" + url.PathEscape(groupName)
	if err := c.doRequest(ctx, http.MethodGet, path, nil, &info); err != nil {
		return GroupInfo{}, err
	}
	return info, nil
}

// SelectProxy switches the active proxy inside a selector group.
func (c *ControllerClient) SelectProxy(ctx context.Context, groupName, proxyName string) error {
	path := "/proxies/" + url.PathEscape(groupName)
	return c.doRequest(ctx, http.MethodPut, path, map[string]string{"name": proxyName}, nil)
}

// TestDelay measures latency (ms) of a single proxy node via mihomo's /delay endpoint.
func (c *ControllerClient) TestDelay(ctx context.Context, proxyName, testURL string, timeoutMs int) (int, error) {
	if testURL == "" {
		testURL = defaultDelayTestURL
	}
	if timeoutMs <= 0 {
		timeoutMs = 5000
	}
	path := fmt.Sprintf("/proxies/%s/delay?timeout=%d&url=%s",
		url.PathEscape(proxyName), timeoutMs, url.QueryEscape(testURL))
	var res struct {
		Delay int `json:"delay"`
	}
	if err := c.doRequest(ctx, http.MethodGet, path, nil, &res); err != nil {
		return -1, err
	}
	return res.Delay, nil
}

// TestNodesDelay measures latency across multiple node names concurrently.
func (c *ControllerClient) TestNodesDelay(ctx context.Context, names []string, testURL string, timeoutMs int) map[string]int {
	results := make(map[string]int, len(names))
	var mu sync.Mutex
	var wg sync.WaitGroup
	sem := make(chan struct{}, 6)

	for _, name := range names {
		wg.Add(1)
		go func(nodeName string) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			delay, err := c.TestDelay(ctx, nodeName, testURL, timeoutMs)
			if err != nil {
				delay = -1
			}
			mu.Lock()
			results[nodeName] = delay
			mu.Unlock()
		}(name)
	}
	wg.Wait()
	return results
}

// TestStaticISPDelay measures end-to-end chained latency through the StaticISP proxy node.
func (c *ControllerClient) TestStaticISPDelay(ctx context.Context, timeoutMs int) (int, error) {
	return c.TestProxyDelay(ctx, StaticISPProxyName, timeoutMs)
}

// TestProxyDelay measures end-to-end latency through any named proxy or group (e.g. StaticISP or Frontline).
func (c *ControllerClient) TestProxyDelay(ctx context.Context, proxyOrGroup string, timeoutMs int) (int, error) {
	if proxyOrGroup == "" {
		proxyOrGroup = StaticISPProxyName
	}
	return c.TestDelay(ctx, proxyOrGroup, defaultDelayTestURL, timeoutMs)
}

// CloseAllConnections closes all active mihomo connections.
func (c *ControllerClient) CloseAllConnections(ctx context.Context) error {
	return c.doRequest(ctx, http.MethodDelete, "/connections", nil, nil)
}
