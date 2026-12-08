package mihomo

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"airlock/internal/config"
	"airlock/internal/network"
	"gopkg.in/yaml.v3"
)

const (
	subUserAgent    = "clash.meta"
	maxSubBodyBytes = 16 << 20 // 16 MiB safety limit
	subFetchTimeout = 25 * time.Second
)

// ProxyNode represents a single mihomo proxy entry.
type ProxyNode map[string]any

// FetchSubscription downloads a subscription payload via physical NIC direct or system proxy.
func FetchSubscription(ctx context.Context, subURL string, mode config.FetchMode, physicalIfIndex uint32) ([]byte, error) {
	trimmed := strings.TrimSpace(subURL)
	if trimmed == "" {
		return nil, errors.New("订阅链接为空")
	}
	parsed, err := url.Parse(trimmed)
	if err != nil || parsed.Hostname() == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return nil, errors.New("订阅链接格式无效，仅支持 http/https")
	}

	transport := &http.Transport{
		ForceAttemptHTTP2:     true,
		TLSHandshakeTimeout:   12 * time.Second,
		ResponseHeaderTimeout: 15 * time.Second,
	}
	defer transport.CloseIdleConnections()

	switch mode {
	case config.FetchSystemProxy:
		proxyURL, err := network.SystemProxyURL()
		if err != nil {
			return nil, errors.New("当前系统代理地址无效，请检查 Windows 代理设置")
		}
		if proxyURL != nil {
			transport.Proxy = http.ProxyURL(proxyURL)
		} else {
			transport.Proxy = http.ProxyFromEnvironment
		}
		transport.DialContext = (&net.Dialer{Timeout: 15 * time.Second}).DialContext
	default:
		// FetchPhysicalDirect: bypass any third-party TUN/system proxy
		if physicalIfIndex == 0 {
			return nil, errors.New("物理网卡直连拉取需要可用的 IPv4 物理网卡")
		}
		dialer := network.DialerForInterface(physicalIfIndex, 15*time.Second)
		transport.DialContext = func(ctx context.Context, _, address string) (net.Conn, error) {
			return dialer.DialContext(ctx, "tcp4", address)
		}
	}

	client := &http.Client{
		Transport: transport,
		Timeout:   subFetchTimeout,
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, trimmed, nil)
	if err != nil {
		return nil, errors.New("无法创建订阅请求，请检查订阅链接格式")
	}
	req.Header.Set("User-Agent", subUserAgent)
	req.Header.Set("Accept", "*/*")

	resp, err := client.Do(req)
	if err != nil {
		// http.Client includes the full request URL in its error. Subscription URLs may be credentials.
		reason := "连接失败"
		var netErr net.Error
		if errors.Is(err, context.Canceled) {
			reason = "请求已取消"
		} else if errors.As(err, &netErr) && netErr.Timeout() {
			reason = "连接超时"
		}
		if mode != config.FetchSystemProxy {
			return nil, fmt.Errorf("通过物理网卡直连拉取订阅失败（%s）。若您的订阅域名需要代理才能访问，请在设置中切换为「走当前系统代理拉取」", reason)
		}
		return nil, fmt.Errorf("通过系统代理拉取订阅失败（%s）", reason)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("订阅服务器返回异常状态码 HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxSubBodyBytes+1))
	if err != nil {
		return nil, fmt.Errorf("读取订阅响应失败: %w", err)
	}
	if len(body) > maxSubBodyBytes {
		return nil, fmt.Errorf("订阅响应超过 %d MiB", maxSubBodyBytes>>20)
	}
	return body, nil
}

// ParseSubscriptionContent parses Clash YAML, Base64-encoded URI lists, or plaintext URI lists.
func ParseSubscriptionContent(raw []byte) ([]ProxyNode, error) {
	cleaned := bytes.TrimPrefix(raw, []byte{0xEF, 0xBB, 0xBF}) // Strip UTF-8 BOM
	text := strings.TrimSpace(string(cleaned))
	if text == "" {
		return nil, errors.New("订阅内容为空")
	}

	// 1. Try Clash / Mihomo YAML format
	var yamlDoc struct {
		Proxies []ProxyNode `yaml:"proxies"`
	}
	if err := yaml.Unmarshal(cleaned, &yamlDoc); err == nil && len(yamlDoc.Proxies) > 0 {
		nodes := sanitizeAndDedupeNodes(yamlDoc.Proxies)
		if len(nodes) > 0 {
			return nodes, nil
		}
	}

	// 2. Try Base64 decoding if not plaintext URI lines
	if !looksLikeURIList(text) {
		if decoded, ok := decodeBase64Flexible(text); ok {
			// Base64 payload itself might be Clash YAML or URI lines
			var decodedDoc struct {
				Proxies []ProxyNode `yaml:"proxies"`
			}
			if err := yaml.Unmarshal(decoded, &decodedDoc); err == nil && len(decodedDoc.Proxies) > 0 {
				nodes := sanitizeAndDedupeNodes(decodedDoc.Proxies)
				if len(nodes) > 0 {
					return nodes, nil
				}
			}
			text = strings.TrimSpace(string(decoded))
		}
	}

	// 3. Parse line-by-line share URIs
	var parsedNodes []ProxyNode
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if node, err := ParseProxyURI(line); err == nil {
			parsedNodes = append(parsedNodes, node)
		}
	}
	nodes := sanitizeAndDedupeNodes(parsedNodes)
	if len(nodes) == 0 {
		return nil, errors.New("未能从订阅内容中解析出任何有效代理节点")
	}
	return nodes, nil
}

func looksLikeURIList(s string) bool {
	prefixes := []string{"ss://", "vmess://", "vless://", "trojan://", "hysteria2://", "hy2://", "socks5://", "socks://", "http://", "https://"}
	lower := strings.ToLower(s)
	for _, p := range prefixes {
		if strings.HasPrefix(lower, p) {
			return true
		}
	}
	return false
}

func decodeBase64Flexible(s string) ([]byte, bool) {
	compact := strings.Map(func(r rune) rune {
		if r == ' ' || r == '\t' || r == '\r' || r == '\n' {
			return -1
		}
		return r
	}, s)
	encodings := []*base64.Encoding{
		base64.StdEncoding,
		base64.RawStdEncoding,
		base64.URLEncoding,
		base64.RawURLEncoding,
	}
	for _, enc := range encodings {
		if b, err := enc.DecodeString(compact); err == nil && len(b) > 0 {
			return b, true
		}
	}
	return nil, false
}

func sanitizeAndDedupeNodes(raw []ProxyNode) []ProxyNode {
	usedNames := make(map[string]int)
	out := make([]ProxyNode, 0, len(raw))

	for _, n := range raw {
		if n == nil {
			continue
		}
		name := strings.TrimSpace(fmt.Sprint(n["name"]))
		typ := strings.TrimSpace(fmt.Sprint(n["type"]))
		srv := strings.TrimSpace(fmt.Sprint(n["server"]))
		port := toInt(n["port"])
		if name == "" || name == "<nil>" || typ == "" || typ == "<nil>" || srv == "" || srv == "<nil>" || port <= 0 || port > 65535 {
			continue
		}

		clone := make(ProxyNode, len(n))
		for k, v := range n {
			// Strip conflicting routing/NIC bindings from upstream nodes
			if k == "interface-name" || k == "routing-mark" {
				continue
			}
			clone[k] = v
		}

		baseName := name
		if count, exists := usedNames[baseName]; exists {
			count++
			usedNames[baseName] = count
			name = fmt.Sprintf("%s (%d)", baseName, count)
		} else {
			usedNames[baseName] = 1
		}
		clone["name"] = name
		clone["port"] = port
		out = append(out, clone)
	}
	return out
}

func toInt(v any) int {
	switch t := v.(type) {
	case int:
		return t
	case int64:
		return int(t)
	case float64:
		return int(t)
	case string:
		i, _ := strconv.Atoi(strings.TrimSpace(t))
		return i
	default:
		return 0
	}
}

// ParseProxyURI parses a single share URI (ss/vmess/vless/trojan/hy2/socks5/http) into a mihomo ProxyNode.
func ParseProxyURI(rawURI string) (ProxyNode, error) {
	rawURI = strings.TrimSpace(rawURI)
	if rawURI == "" {
		return nil, errors.New("empty uri")
	}
	lower := strings.ToLower(rawURI)
	switch {
	case strings.HasPrefix(lower, "vmess://"):
		return parseVMessURI(rawURI[len("vmess://"):])
	case strings.HasPrefix(lower, "ss://"):
		return parseSSURI(rawURI)
	case strings.HasPrefix(lower, "vless://"):
		return parseVLESSURI(rawURI)
	case strings.HasPrefix(lower, "trojan://"):
		return parseTrojanURI(rawURI)
	case strings.HasPrefix(lower, "hysteria2://"), strings.HasPrefix(lower, "hy2://"):
		return parseHysteria2URI(rawURI)
	case strings.HasPrefix(lower, "socks5://"), strings.HasPrefix(lower, "socks://"):
		return parseSOCKSOrHTTPURI(rawURI, "socks5")
	case strings.HasPrefix(lower, "http://"), strings.HasPrefix(lower, "https://"):
		return parseSOCKSOrHTTPURI(rawURI, "http")
	default:
		return nil, fmt.Errorf("unsupported proxy uri scheme")
	}
}

func parseVMessURI(payload string) (ProxyNode, error) {
	// Strip optional #fragment
	if idx := strings.IndexByte(payload, '#'); idx >= 0 {
		payload = payload[:idx]
	}
	decoded, ok := decodeBase64Flexible(payload)
	if !ok {
		return nil, errors.New("invalid base64 vmess payload")
	}
	var v struct {
		Add  string `json:"add"`
		Port any    `json:"port"`
		ID   string `json:"id"`
		Aid  any    `json:"aid"`
		Net  string `json:"net"`
		Host string `json:"host"`
		Path string `json:"path"`
		TLS  string `json:"tls"`
		SNI  string `json:"sni"`
		PS   string `json:"ps"`
		SCY  string `json:"scy"`
	}
	if err := json.Unmarshal(decoded, &v); err != nil {
		return nil, err
	}
	port := toInt(v.Port)
	if v.Add == "" || port <= 0 || v.ID == "" {
		return nil, errors.New("incomplete vmess node")
	}
	name := strings.TrimSpace(v.PS)
	if name == "" {
		name = fmt.Sprintf("vmess-%s:%d", v.Add, port)
	}
	cipher := strings.TrimSpace(v.SCY)
	if cipher == "" {
		cipher = "auto"
	}
	node := ProxyNode{
		"name":    name,
		"type":    "vmess",
		"server":  v.Add,
		"port":    port,
		"uuid":    v.ID,
		"alterId": toInt(v.Aid),
		"cipher":  cipher,
		"udp":     true,
	}
	if strings.EqualFold(v.TLS, "tls") {
		node["tls"] = true
		if v.SNI != "" {
			node["servername"] = v.SNI
		}
	}
	if v.Net == "ws" {
		node["network"] = "ws"
		wsOpts := map[string]any{}
		if v.Path != "" {
			wsOpts["path"] = v.Path
		}
		if v.Host != "" {
			wsOpts["headers"] = map[string]any{"Host": v.Host}
		}
		if len(wsOpts) > 0 {
			node["ws-opts"] = wsOpts
		}
	}
	return node, nil
}

func parseSSURI(raw string) (ProxyNode, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return nil, errors.New("invalid ss uri")
	}
	name := strings.TrimSpace(u.Fragment)
	if decodedName, err := url.QueryUnescape(name); err == nil && decodedName != "" {
		name = decodedName
	}

	var cipher, password, server string
	var port int

	if u.Host != "" && u.User != nil {
		server = u.Hostname()
		port, _ = strconv.Atoi(u.Port())
		userInfo := u.User.Username()
		if p, hasPass := u.User.Password(); hasPass {
			cipher = userInfo
			password = p
		} else if dec, ok := decodeBase64Flexible(userInfo); ok {
			parts := strings.SplitN(string(dec), ":", 2)
			if len(parts) == 2 {
				cipher, password = parts[0], parts[1]
			}
		}
	} else {
		// Legacy ss://base64(method:pass@host:port)#name
		body := strings.TrimPrefix(raw, "ss://")
		if idx := strings.IndexByte(body, '#'); idx >= 0 {
			body = body[:idx]
		}
		if dec, ok := decodeBase64Flexible(body); ok {
			u2, err := url.Parse("ss://" + string(dec))
			if err == nil && u2.User != nil {
				cipher = u2.User.Username()
				password, _ = u2.User.Password()
				server = u2.Hostname()
				port, _ = strconv.Atoi(u2.Port())
			}
		}
	}

	if server == "" || port <= 0 || cipher == "" || password == "" {
		return nil, errors.New("incomplete ss uri")
	}
	if name == "" {
		name = fmt.Sprintf("ss-%s:%d", server, port)
	}
	return ProxyNode{
		"name":     name,
		"type":     "ss",
		"server":   server,
		"port":     port,
		"cipher":   cipher,
		"password": password,
		"udp":      true,
	}, nil
}

func parseVLESSURI(raw string) (ProxyNode, error) {
	u, err := url.Parse(raw)
	if err != nil || u.User == nil {
		return nil, errors.New("invalid vless uri")
	}
	port, _ := strconv.Atoi(u.Port())
	if u.Hostname() == "" || port <= 0 {
		return nil, errors.New("invalid vless host/port")
	}
	q := u.Query()
	name := strings.TrimSpace(u.Fragment)
	if name == "" {
		name = fmt.Sprintf("vless-%s:%d", u.Hostname(), port)
	}
	node := ProxyNode{
		"name":   name,
		"type":   "vless",
		"server": u.Hostname(),
		"port":   port,
		"uuid":   u.User.Username(),
		"udp":    true,
	}
	if flow := q.Get("flow"); flow != "" {
		node["flow"] = flow
	}
	sec := strings.ToLower(q.Get("security"))
	if sec == "tls" || sec == "reality" {
		node["tls"] = true
		if sni := q.Get("sni"); sni != "" {
			node["servername"] = sni
		}
		if fp := q.Get("fp"); fp != "" {
			node["client-fingerprint"] = fp
		}
		if sec == "reality" {
			ro := map[string]any{}
			if pbk := q.Get("pbk"); pbk != "" {
				ro["public-key"] = pbk
			}
			if sid := q.Get("sid"); sid != "" {
				ro["short-id"] = sid
			}
			if len(ro) > 0 {
				node["reality-opts"] = ro
			}
		}
	}
	if q.Get("allowInsecure") == "1" || q.Get("insecure") == "1" {
		node["skip-cert-verify"] = true
	}
	netType := strings.ToLower(q.Get("type"))
	if netType == "ws" {
		node["network"] = "ws"
		wsOpts := map[string]any{}
		if p := q.Get("path"); p != "" {
			wsOpts["path"] = p
		}
		if h := q.Get("host"); h != "" {
			wsOpts["headers"] = map[string]any{"Host": h}
		}
		if len(wsOpts) > 0 {
			node["ws-opts"] = wsOpts
		}
	} else if netType == "grpc" {
		node["network"] = "grpc"
		if sn := q.Get("serviceName"); sn != "" {
			node["grpc-opts"] = map[string]any{"grpc-service-name": sn}
		}
	}
	return node, nil
}

func parseTrojanURI(raw string) (ProxyNode, error) {
	u, err := url.Parse(raw)
	if err != nil || u.User == nil {
		return nil, errors.New("invalid trojan uri")
	}
	port, _ := strconv.Atoi(u.Port())
	if u.Hostname() == "" || port <= 0 {
		return nil, errors.New("invalid trojan host/port")
	}
	q := u.Query()
	name := strings.TrimSpace(u.Fragment)
	if name == "" {
		name = fmt.Sprintf("trojan-%s:%d", u.Hostname(), port)
	}
	node := ProxyNode{
		"name":     name,
		"type":     "trojan",
		"server":   u.Hostname(),
		"port":     port,
		"password": u.User.Username(),
		"udp":      true,
	}
	if sni := q.Get("sni"); sni != "" {
		node["sni"] = sni
	}
	if q.Get("allowInsecure") == "1" || q.Get("insecure") == "1" {
		node["skip-cert-verify"] = true
	}
	if strings.EqualFold(q.Get("type"), "ws") {
		node["network"] = "ws"
		wsOpts := map[string]any{}
		if p := q.Get("path"); p != "" {
			wsOpts["path"] = p
		}
		if h := q.Get("host"); h != "" {
			wsOpts["headers"] = map[string]any{"Host": h}
		}
		if len(wsOpts) > 0 {
			node["ws-opts"] = wsOpts
		}
	}
	return node, nil
}

func parseHysteria2URI(raw string) (ProxyNode, error) {
	u, err := url.Parse(raw)
	if err != nil || u.User == nil {
		return nil, errors.New("invalid hysteria2 uri")
	}
	port, _ := strconv.Atoi(u.Port())
	if u.Hostname() == "" || port <= 0 {
		return nil, errors.New("invalid hysteria2 host/port")
	}
	q := u.Query()
	name := strings.TrimSpace(u.Fragment)
	if name == "" {
		name = fmt.Sprintf("hy2-%s:%d", u.Hostname(), port)
	}
	node := ProxyNode{
		"name":     name,
		"type":     "hysteria2",
		"server":   u.Hostname(),
		"port":     port,
		"password": u.User.Username(),
	}
	if sni := q.Get("sni"); sni != "" {
		node["sni"] = sni
	}
	if q.Get("insecure") == "1" {
		node["skip-cert-verify"] = true
	}
	return node, nil
}

func parseSOCKSOrHTTPURI(raw, typ string) (ProxyNode, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return nil, err
	}
	port, _ := strconv.Atoi(u.Port())
	if port <= 0 {
		if u.Scheme == "https" {
			port = 443
		} else if u.Scheme == "http" {
			port = 80
		} else {
			port = 1080
		}
	}
	if u.Hostname() == "" {
		return nil, errors.New("empty host")
	}
	name := strings.TrimSpace(u.Fragment)
	if name == "" {
		name = fmt.Sprintf("%s-%s:%d", typ, u.Hostname(), port)
	}
	node := ProxyNode{
		"name":   name,
		"type":   typ,
		"server": u.Hostname(),
		"port":   port,
	}
	if u.Scheme == "https" {
		node["tls"] = true
	}
	if u.User != nil {
		if user := u.User.Username(); user != "" {
			node["username"] = user
		}
		if pass, ok := u.User.Password(); ok && pass != "" {
			node["password"] = pass
		}
	}
	return node, nil
}

// FilterNodesByRegex filters nodes by name regex; if pattern is empty or matches nothing, returns all nodes with fallback=true.
func FilterNodesByRegex(nodes []ProxyNode, pattern string) ([]ProxyNode, bool) {
	trimmed := strings.TrimSpace(pattern)
	if trimmed == "" || len(nodes) == 0 {
		return nodes, false
	}
	re, err := regexp.Compile("(?i)" + trimmed)
	if err != nil {
		return nodes, true
	}
	var filtered []ProxyNode
	for _, n := range nodes {
		name := fmt.Sprint(n["name"])
		if re.MatchString(name) {
			filtered = append(filtered, n)
		}
	}
	if len(filtered) == 0 {
		return nodes, true
	}
	return filtered, false
}

// ToNodeMetas converts ProxyNodes into non-sensitive NodeMeta slices for UI display.
func ToNodeMetas(nodes []ProxyNode) []config.NodeMeta {
	metas := make([]config.NodeMeta, 0, len(nodes))
	for _, n := range nodes {
		metas = append(metas, config.NodeMeta{
			Name:   fmt.Sprint(n["name"]),
			Type:   fmt.Sprint(n["type"]),
			Server: fmt.Sprint(n["server"]),
		})
	}
	return metas
}
