package probe

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"strings"
	"time"
)

// CheckExitIP probes the current public IP through mihomo with multi-source fallback
// and evaluates it against expectedIP.
func CheckExitIP(ctx context.Context, mixedPort int, expectedIP string, strictMatch bool) IPCheckResult {
	client := NewProxyHTTPClient(mixedPort, 9*time.Second)

	type probeFn func(context.Context, *http.Client) (IPCheckResult, error)
	sources := []probeFn{
		probeIPInfo,
		probeIPSb,
		probeIPAPI,
	}

	var lastErr error
	for _, fn := range sources {
		subCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
		res, err := fn(subCtx, client)
		cancel()
		if err == nil && strings.TrimSpace(res.MeasuredIP) != "" {
			res.ExpectedIP = strings.TrimSpace(expectedIP)
			res.Matched, res.MatchMode, res.Message = EvaluateIPMatch(res.MeasuredIP, res.ExpectedIP, strictMatch)
			res.OK = res.Matched
			return res
		}
		if err != nil {
			lastErr = err
		}
	}

	msg := "无法连通出口 IP 探测服务，请检查前置节点与静态 ISP 连通性"
	if lastErr != nil {
		msg = fmt.Sprintf("出口 IP 探测失败: %v", lastErr)
	}
	return IPCheckResult{
		OK:         false,
		ExpectedIP: strings.TrimSpace(expectedIP),
		MatchMode:  "error",
		Message:    msg,
	}
}

// EvaluateIPMatch checks measuredIP against expectedIP according to strict/subnet24/unlocked rules.
func EvaluateIPMatch(measuredIP, expectedIP string, strictMatch bool) (matched bool, mode string, msg string) {
	measured := strings.TrimSpace(measuredIP)
	expected := strings.TrimSpace(expectedIP)
	measuredAddr, err := netip.ParseAddr(measured)
	if err != nil {
		return false, "error", "未获取到有效实测出口 IP"
	}
	if expected == "" {
		return true, "unlocked", "已测得静态出口 IP（尚未锁定，可在面板或设置中一键锁定）"
	}
	expectedAddr, err := netip.ParseAddr(expected)
	if err != nil {
		return false, "mismatch", "档案设置的预期静态 ISP IP 无效"
	}
	measuredAddr = measuredAddr.Unmap()
	expectedAddr = expectedAddr.Unmap()
	if measuredAddr == expectedAddr {
		return true, "exact", "实测出口 IP 与指定静态 ISP 完全一致"
	}
	if !strictMatch && measuredAddr.Is4() && expectedAddr.Is4() {
		if netip.PrefixFrom(expectedAddr, 24).Contains(measuredAddr) {
			return true, "subnet24", "实测出口 IP 与预期位于同一 /24 网段"
		}
	}
	return false, "mismatch", "实测出口 IP 与档案设置的预期静态 ISP IP 不一致，已阻止进入"
}

func probeIPInfo(ctx context.Context, client *http.Client) (IPCheckResult, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://ipinfo.io/json", nil)
	if err != nil {
		return IPCheckResult{}, err
	}
	req.Header.Set("Accept", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return IPCheckResult{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return IPCheckResult{}, fmt.Errorf("ipinfo status %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return IPCheckResult{}, err
	}
	var raw struct {
		IP       string `json:"ip"`
		City     string `json:"city"`
		Region   string `json:"region"`
		Country  string `json:"country"`
		Org      string `json:"org"`
		Timezone string `json:"timezone"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		return IPCheckResult{}, err
	}
	if raw.IP == "" {
		return IPCheckResult{}, errors.New("ipinfo empty ip")
	}
	return IPCheckResult{
		MeasuredIP:  raw.IP,
		Country:     countryCodeToCN(raw.Country),
		CountryCode: raw.Country,
		Region:      raw.Region,
		City:        raw.City,
		ISP:         raw.Org,
		Timezone:    raw.Timezone,
		Source:      "ipinfo.io",
	}, nil
}

func probeIPSb(ctx context.Context, client *http.Client) (IPCheckResult, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://api.ip.sb/geoip", nil)
	if err != nil {
		return IPCheckResult{}, err
	}
	req.Header.Set("User-Agent", "Airlock/1.0")
	resp, err := client.Do(req)
	if err != nil {
		return IPCheckResult{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return IPCheckResult{}, fmt.Errorf("ip.sb status %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return IPCheckResult{}, err
	}
	var raw struct {
		IP           string `json:"ip"`
		Country      string `json:"country"`
		CountryCode  string `json:"country_code"`
		Region       string `json:"region"`
		City         string `json:"city"`
		Organization string `json:"organization"`
		Timezone     string `json:"timezone"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		return IPCheckResult{}, err
	}
	if raw.IP == "" {
		return IPCheckResult{}, errors.New("ip.sb empty ip")
	}
	c := countryCodeToCN(raw.CountryCode)
	if c == "" {
		c = raw.Country
	}
	return IPCheckResult{
		MeasuredIP:  raw.IP,
		Country:     c,
		CountryCode: raw.CountryCode,
		Region:      raw.Region,
		City:        raw.City,
		ISP:         raw.Organization,
		Timezone:    raw.Timezone,
		Source:      "api.ip.sb",
	}, nil
}

func probeIPAPI(ctx context.Context, client *http.Client) (IPCheckResult, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://ip-api.com/json/?fields=status,message,country,countryCode,regionName,city,isp,org,timezone,query", nil)
	if err != nil {
		return IPCheckResult{}, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return IPCheckResult{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return IPCheckResult{}, fmt.Errorf("ip-api status %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return IPCheckResult{}, err
	}
	var raw struct {
		Status      string `json:"status"`
		Country     string `json:"country"`
		CountryCode string `json:"countryCode"`
		RegionName  string `json:"regionName"`
		City        string `json:"city"`
		Org         string `json:"org"`
		Timezone    string `json:"timezone"`
		Query       string `json:"query"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		return IPCheckResult{}, err
	}
	if raw.Status != "success" || raw.Query == "" {
		return IPCheckResult{}, errors.New("ip-api query failed")
	}
	c := countryCodeToCN(raw.CountryCode)
	if c == "" {
		c = raw.Country
	}
	return IPCheckResult{
		MeasuredIP:  raw.Query,
		Country:     c,
		CountryCode: raw.CountryCode,
		Region:      raw.RegionName,
		City:        raw.City,
		ISP:         raw.Org,
		Timezone:    raw.Timezone,
		Source:      "ip-api.com",
	}, nil
}

func countryCodeToCN(code string) string {
	switch strings.ToUpper(strings.TrimSpace(code)) {
	case "TW":
		return "台湾"
	case "HK":
		return "香港"
	case "MO":
		return "澳门"
	case "JP":
		return "日本"
	case "SG":
		return "新加坡"
	case "US":
		return "美国"
	case "GB":
		return "英国"
	case "DE":
		return "德国"
	case "KR":
		return "韩国"
	case "CA":
		return "加拿大"
	case "AU":
		return "澳大利亚"
	case "NL":
		return "荷兰"
	case "FR":
		return "法国"
	case "CN":
		return "中国"
	default:
		return code
	}
}
