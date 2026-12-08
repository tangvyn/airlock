package probe

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// CheckDNSExits probes recursive DNS exits through the isolated tunnel using randomized subdomains
// to prevent DNS caching, with multi-source fallback.
func CheckDNSExits(ctx context.Context, mixedPort int, exitCountryCode string) DNSCheckResult {
	client := NewProxyHTTPClient(mixedPort, 8*time.Second)

	exits := make([]DNSExit, 0, 2)
	seen := make(map[string]bool)
	for i := 0; i < 2; i++ {
		subCtx, cancel := context.WithTimeout(ctx, 6*time.Second)
		exit, err := queryEDNSIPAPI(subCtx, client)
		cancel()
		if err == nil && exit.IP != "" && !seen[exit.IP] {
			seen[exit.IP] = true
			exits = append(exits, exit)
		}
	}

	if len(exits) > 0 {
		leakFree, msg := EvaluateDNSLeak(exits, exitCountryCode)
		return DNSCheckResult{
			OK:       leakFree,
			LeakFree: leakFree,
			Exits:    exits,
			Source:   "edns.ip-api.com",
			Message:  msg,
		}
	}

	// Fallback 1: Google DoH TXT resolver check (o-o.myaddr.l.google.com)
	subCtx, cancel := context.WithTimeout(ctx, 6*time.Second)
	fbExit, err := queryGoogleMyAddr(subCtx, client)
	cancel()
	if err == nil && fbExit.IP != "" {
		exits = append(exits, fbExit)
		leakFree, msg := EvaluateDNSLeak(exits, exitCountryCode)
		return DNSCheckResult{
			OK:       leakFree,
			LeakFree: leakFree,
			Exits:    exits,
			Source:   "dns.google",
			Message:  msg,
		}
	}

	return DNSCheckResult{
		OK:       false,
		LeakFree: false,
		Exits:    nil,
		Message:  "DNS 出口探测超时或不可达，无法确认无 DNS 泄漏",
	}
}

// EvaluateDNSLeak checks whether any observed recursive DNS exit belongs to Mainland China
// when the static ISP exit itself is outside Mainland China.
func EvaluateDNSLeak(exits []DNSExit, exitCountryCode string) (leakFree bool, msg string) {
	if len(exits) == 0 {
		return false, "未检测到有效 DNS 出口"
	}
	exitCC := strings.ToUpper(strings.TrimSpace(exitCountryCode))
	if exitCC != "" && exitCC != "CN" {
		for _, e := range exits {
			geoLower := strings.ToLower(e.Geo)
			cc := strings.ToUpper(strings.TrimSpace(e.CountryCode))
			if cc == "CN" ||
				strings.Contains(geoLower, "china") && !strings.Contains(geoLower, "taiwan") && !strings.Contains(geoLower, "hong kong") && !strings.Contains(geoLower, "macau") ||
				strings.Contains(geoLower, "chinanet") ||
				strings.Contains(geoLower, "cmnet") ||
				strings.Contains(geoLower, "unicom") ||
				strings.Contains(geoLower, "中国") && !strings.Contains(geoLower, "台湾") && !strings.Contains(geoLower, "香港") {
				return false, "检测到疑似本机运营商 DNS 出口，存在 DNS 泄漏风险"
			}
		}
	}
	return true, fmt.Sprintf("DNS 出口校验通过（共探测到 %d 个递归出口，无本机泄漏）", len(exits))
}

func randomHexLabel(byteLen int) string {
	b := make([]byte, byteLen)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func queryEDNSIPAPI(ctx context.Context, client *http.Client) (DNSExit, error) {
	url := fmt.Sprintf("http://%s.edns.ip-api.com/json", randomHexLabel(6))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return DNSExit{}, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return DNSExit{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return DNSExit{}, fmt.Errorf("edns status %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 512<<10))
	if err != nil {
		return DNSExit{}, err
	}
	var raw struct {
		DNS struct {
			IP  string `json:"ip"`
			Geo string `json:"geo"`
		} `json:"dns"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		return DNSExit{}, err
	}
	if raw.DNS.IP == "" {
		return DNSExit{}, fmt.Errorf("empty dns.ip")
	}
	return DNSExit{
		IP:  raw.DNS.IP,
		Geo: simplifyGeoLabel(raw.DNS.Geo),
	}, nil
}

func queryGoogleMyAddr(ctx context.Context, client *http.Client) (DNSExit, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://dns.google/resolve?name=o-o.myaddr.l.google.com&type=TXT", nil)
	if err != nil {
		return DNSExit{}, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return DNSExit{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return DNSExit{}, fmt.Errorf("dns.google status %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 512<<10))
	if err != nil {
		return DNSExit{}, err
	}
	var raw struct {
		Status int `json:"Status"`
		Answer []struct {
			Data string `json:"data"`
		} `json:"Answer"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		return DNSExit{}, err
	}
	for _, ans := range raw.Answer {
		clean := strings.Trim(ans.Data, "\" ")
		if clean != "" && !strings.HasPrefix(clean, "edns") {
			return DNSExit{
				IP:  clean,
				Geo: "Google DoH",
			}, nil
		}
	}
	return DNSExit{}, fmt.Errorf("no resolver IP in TXT answer")
}

func simplifyGeoLabel(geo string) string {
	g := strings.TrimSpace(geo)
	if g == "" {
		return "未知地区"
	}
	lower := strings.ToLower(g)
	switch {
	case strings.Contains(lower, "taiwan"):
		return "台湾"
	case strings.Contains(lower, "hong kong"):
		return "香港"
	case strings.Contains(lower, "japan"):
		return "日本"
	case strings.Contains(lower, "singapore"):
		return "新加坡"
	case strings.Contains(lower, "united states"):
		return "美国"
	case strings.Contains(lower, "united kingdom"):
		return "英国"
	default:
		if idx := strings.Index(g, " - "); idx > 0 {
			return strings.TrimSpace(g[:idx])
		}
		return g
	}
}
