package config

import (
	"fmt"
	"strings"
	"time"

	"airlock/internal/crypto"
)

const CurrentConfigVersion = 1

// ProtocolType enumerates supported static ISP proxy protocols.
type ProtocolType string

const (
	ProtoSOCKS5 ProtocolType = "socks5"
	ProtoHTTP   ProtocolType = "http"
	ProtoHTTPS  ProtocolType = "https"
	ProtoSS     ProtocolType = "ss"
	ProtoVLESS  ProtocolType = "vless"
	ProtoVMess  ProtocolType = "vmess"
	ProtoTrojan ProtocolType = "trojan"
)

// UpstreamMode defines how traffic reaches the static ISP node.
type UpstreamMode string

const (
	UpstreamSubscription     UpstreamMode = "subscription"      // Pre-proxy subscription -> Static ISP
	UpstreamSubscriptionOnly UpstreamMode = "subscription_only" // Pre-proxy subscription only (no Static ISP)
	UpstreamManualNode       UpstreamMode = "manual_node"       // Single manual URI node -> Static ISP
	UpstreamDirectISP        UpstreamMode = "direct_isp"        // Direct to Static ISP without pre-proxy
)

// SubscriptionOnlyProfileID is the built-in virtual profile ID representing
// direct egress via the pre-proxy subscription / frontline node without Static ISP.
const SubscriptionOnlyProfileID = "__subscription_only__"

// DirectBypassProfileID is a virtual per-app profile ID that routes only domains matching
// the app's enabled DomainRoutes through proxies while letting unmatched domains exit DIRECT via physical NIC.
const DirectBypassProfileID = "__direct_bypass__"

// HasActiveDomainRoutes reports whether at least one domain routing rule is enabled,
// contains at least one domain pattern, and targets a valid exit profile.
func HasActiveDomainRoutes(rules []DomainRouteRule) bool {
	for _, r := range rules {
		if r.Enabled && len(r.Domains) > 0 && strings.TrimSpace(r.TargetProfileID) != "" {
			return true
		}
	}
	return false
}

// FetchMode defines how subscription URLs are fetched.
type FetchMode string

const (
	FetchPhysicalDirect FetchMode = "physical_direct" // Bypass third-party TUN/proxy via physical NIC
	FetchSystemProxy    FetchMode = "system_proxy"    // Use current Windows system proxy
)

// DispatchMode defines how frontline subscription nodes are selected.
type DispatchMode string

const (
	DispatchAuto   DispatchMode = "auto"   // url-test + fallback
	DispatchManual DispatchMode = "manual" // manually locked single node
)

// PhysicalInterfaceMode defines physical NIC binding behavior.
type PhysicalInterfaceMode string

const (
	InterfaceAuto   PhysicalInterfaceMode = "auto"
	InterfaceManual PhysicalInterfaceMode = "manual"
)

// AppKind defines how Airlock launches and isolates a target application.
type AppKind string

const (
	AppKindElectron    AppKind = "electron"
	AppKindCLITerminal AppKind = "cli_terminal"
	AppKindGenericExe  AppKind = "generic_exe"
)

// IsValidAppKind reports whether k is one of the supported launch kinds.
func IsValidAppKind(k AppKind) bool {
	switch k {
	case AppKindElectron, AppKindCLITerminal, AppKindGenericExe:
		return true
	default:
		return false
	}
}

// DomainRouteRule maps specific domains inside a single TargetApp to an alternate exit profile.
type DomainRouteRule struct {
	ID              string   `json:"id"`
	Name            string   `json:"name"`
	PresetKey       string   `json:"presetKey,omitempty"`
	Domains         []string `json:"domains"`
	TargetProfileID string   `json:"targetProfileId"`
	Enabled         bool     `json:"enabled"`
}

// DomainRoutePreset defines a built-in AI service domain routing template.
type DomainRoutePreset struct {
	PresetKey   string   `json:"presetKey"`
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Domains     []string `json:"domains"`
}

// TargetApp represents a managed application or CLI tool launched inside Airlock's isolation boundary.
type TargetApp struct {
	ID                  string            `json:"id"`
	Name                string            `json:"name"`
	PresetKey           string            `json:"presetKey"`
	Kind                AppKind           `json:"kind"`
	ProfileID           string            `json:"profileId,omitempty"` // ""=follow main channel, "__subscription_only__", or ISPProfile.ID
	DomainRoutes        []DomainRouteRule `json:"domainRoutes,omitempty"`
	ExePath             string            `json:"exePath,omitempty"`
	ExtraArgs           string            `json:"extraArgs,omitempty"`
	WorkDir             string            `json:"workDir,omitempty"`
	StartupCommand      string            `json:"startupCommand,omitempty"`
	UseIsolatedDataDir  bool              `json:"useIsolatedDataDir"`
	IsolatedDataDirPath string            `json:"isolatedDataDirPath,omitempty"`
	CheckSingleInstance bool              `json:"checkSingleInstance"`
	Enabled             bool              `json:"enabled"`
}

// BuiltInDomainRoutePresets returns built-in AI service domain presets for per-app cross-region routing.
func BuiltInDomainRoutePresets() []DomainRoutePreset {
	return []DomainRoutePreset{
		{
			PresetKey:   "openai_codex",
			Name:        "OpenAI / Codex",
			Description: "Codex 插件与 ChatGPT / OpenAI API 域名",
			Domains:     []string{"openai.com", "chatgpt.com", "oaistatic.com", "oaiusercontent.com", "auth0.openai.com"},
		},
		{
			PresetKey:   "anthropic_claude",
			Name:        "Anthropic / Claude",
			Description: "Claude 插件与 Anthropic API 域名",
			Domains:     []string{"anthropic.com", "claude.ai", "claude.com", "claudeusercontent.com"},
		},
		{
			PresetKey:   "google_gemini",
			Name:        "Google / Antigravity / Gemini",
			Description: "Google 登录与 Gemini / Antigravity 接口域名",
			Domains:     []string{"googleapis.com", "google.com", "gstatic.com", "googleusercontent.com"},
		},
		{
			PresetKey:   "github_copilot",
			Name:        "GitHub / Copilot",
			Description: "GitHub 仓库与 Copilot 补全服务域名",
			Domains:     []string{"github.com", "githubcopilot.com", "githubusercontent.com"},
		},
		{
			PresetKey:   "vscode_marketplace",
			Name:        "VS Code 插件市场",
			Description: "Visual Studio Code 扩展商店与静态资源域名",
			Domains:     []string{"marketplace.visualstudio.com", "gallerycdn.vsassets.io"},
		},
	}
}

// NormalizeDomainPattern validates and normalizes a domain routing pattern.
// Supported forms:
//   - "example.com" / "*.example.com" / ".example.com" -> ("example.com", "DOMAIN-SUFFIX", "example.com")
//   - "full:auth0.openai.com" -> ("full:auth0.openai.com", "DOMAIN", "auth0.openai.com")
//   - "keyword:codex" -> ("keyword:codex", "DOMAIN-KEYWORD", "codex")
func NormalizeDomainPattern(raw string) (normalized string, ruleKind string, value string, err error) {
	s := strings.ToLower(strings.TrimSpace(raw))
	if s == "" {
		return "", "", "", fmt.Errorf("域名规则不能为空")
	}
	if strings.ContainsAny(s, ", \t\r\n\"'#;`\\") {
		return "", "", "", fmt.Errorf("域名或关键词包含非法字符: %s", raw)
	}

	if strings.HasPrefix(s, "full:") {
		dom, err := cleanHostnamePattern(strings.TrimPrefix(s, "full:"))
		if err != nil {
			return "", "", "", err
		}
		return "full:" + dom, "DOMAIN", dom, nil
	}
	if strings.HasPrefix(s, "keyword:") {
		kw := strings.TrimSpace(strings.TrimPrefix(s, "keyword:"))
		if kw == "" || strings.Contains(kw, ":") {
			return "", "", "", fmt.Errorf("关键词规则无效: %s", raw)
		}
		return "keyword:" + kw, "DOMAIN-KEYWORD", kw, nil
	}

	dom, err := cleanHostnamePattern(s)
	if err != nil {
		return "", "", "", err
	}
	return dom, "DOMAIN-SUFFIX", dom, nil
}

func cleanHostnamePattern(raw string) (string, error) {
	d := strings.TrimSpace(strings.ToLower(raw))
	d = strings.TrimPrefix(d, "*.")
	d = strings.TrimPrefix(d, "+.")
	d = strings.TrimPrefix(d, ".")
	d = strings.TrimSuffix(d, ".")
	if d == "" || !strings.Contains(d, ".") || strings.Contains(d, "..") || strings.Contains(d, ":") {
		return "", fmt.Errorf("域名格式无效: %s", raw)
	}
	for i, r := range d {
		isValid := (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' || r == '.'
		if !isValid {
			return "", fmt.Errorf("域名包含不支持的字符: %s", raw)
		}
		if (i == 0 || i == len(d)-1) && r == '-' {
			return "", fmt.Errorf("域名首尾不能为连字符: %s", raw)
		}
	}
	return d, nil
}

// NormalizeDomainList validates, normalizes, and deduplicates a slice of domain patterns while preserving order.
func NormalizeDomainList(raw []string) ([]string, error) {
	seen := make(map[string]bool, len(raw))
	out := make([]string, 0, len(raw))
	for _, item := range raw {
		if strings.TrimSpace(item) == "" {
			continue
		}
		norm, _, _, err := NormalizeDomainPattern(item)
		if err != nil {
			return nil, err
		}
		if !seen[norm] {
			seen[norm] = true
			out = append(out, norm)
		}
	}
	return out, nil
}

// CloneTargetApp deep-copies a TargetApp including its DomainRoutes and Domains slices.
func CloneTargetApp(a TargetApp) TargetApp {
	out := a
	if len(a.DomainRoutes) > 0 {
		out.DomainRoutes = make([]DomainRouteRule, len(a.DomainRoutes))
		for i, r := range a.DomainRoutes {
			rCopy := r
			if len(r.Domains) > 0 {
				rCopy.Domains = append([]string(nil), r.Domains...)
			}
			out.DomainRoutes[i] = rCopy
		}
	}
	return out
}

// CloneTargetApps deep-copies a slice of TargetApp structs.
func CloneTargetApps(apps []TargetApp) []TargetApp {
	out := make([]TargetApp, len(apps))
	for i, a := range apps {
		out[i] = CloneTargetApp(a)
	}
	return out
}

// AppPreset describes a built-in quick-add template for common AI tools.
type AppPreset struct {
	PresetKey           string   `json:"presetKey"`
	Name                string   `json:"name"`
	Description         string   `json:"description"`
	Kind                AppKind  `json:"kind"`
	DefaultStartupCmd   string   `json:"defaultStartupCmd,omitempty"`
	CheckSingleInstance bool     `json:"checkSingleInstance"`
	ShortcutKeywords    []string `json:"shortcutKeywords,omitempty"`
}

// BuiltInAppPresets returns built-in application presets supported out of the box.
func BuiltInAppPresets() []AppPreset {
	return []AppPreset{
		{
			PresetKey:           "antigravity",
			Name:                "Antigravity",
			Description:         "官方 Antigravity IDE（Electron 桌面端，支持快捷键与参数导入）",
			Kind:                AppKindElectron,
			CheckSingleInstance: true,
			ShortcutKeywords:    []string{"antigravity"},
		},
		{
			PresetKey:           "codex_cli",
			Name:                "Codex CLI",
			Description:         "OpenAI Codex CLI 隔离终端（独立 PowerShell，支持多开）",
			Kind:                AppKindCLITerminal,
			DefaultStartupCmd:   "codex",
			CheckSingleInstance: false,
		},
		{
			PresetKey:           "codex_desktop",
			Name:                "Codex 桌面端",
			Description:         "Codex Desktop 客户端（Electron/Chromium 隔离模式）",
			Kind:                AppKindElectron,
			CheckSingleInstance: true,
			ShortcutKeywords:    []string{"codex"},
		},
		{
			PresetKey:           "claude_code",
			Name:                "Claude Code CLI",
			Description:         "Anthropic Claude Code 隔离终端（独立 PowerShell，支持多开）",
			Kind:                AppKindCLITerminal,
			DefaultStartupCmd:   "claude",
			CheckSingleInstance: false,
		},
		{
			PresetKey:           "claude_desktop",
			Name:                "Claude Desktop",
			Description:         "Claude Desktop 客户端（Electron/Chromium 隔离模式）",
			Kind:                AppKindElectron,
			CheckSingleInstance: true,
			ShortcutKeywords:    []string{"claude"},
		},
		{
			PresetKey:           "cursor",
			Name:                "Cursor",
			Description:         "Cursor AI 编辑器（Electron/Chromium 隔离模式）",
			Kind:                AppKindElectron,
			CheckSingleInstance: true,
			ShortcutKeywords:    []string{"cursor"},
		},
		{
			PresetKey:           "vscode",
			Name:                "VS Code",
			Description:         "Visual Studio Code（Electron 桌面端，支持插件跨区域名分流）",
			Kind:                AppKindElectron,
			CheckSingleInstance: true,
			ShortcutKeywords:    []string{"visual studio code", "vscode"},
		},
		{
			PresetKey:           "generic_terminal",
			Name:                "通用隔离终端",
			Description:         "纯净隔离 PowerShell 终端（可运行任意 CLI / 脚本）",
			Kind:                AppKindCLITerminal,
			DefaultStartupCmd:   "",
			CheckSingleInstance: false,
		},
	}
}

// ISPProfile represents a static residential/ISP egress configuration.
// Sensitive secrets are stored exclusively as DPAPI ciphertexts.
type ISPProfile struct {
	ID             string       `json:"id"`
	Name           string       `json:"name"`
	RegionTag      string       `json:"regionTag"`
	ExpectedIP     string       `json:"expectedIp"`
	StrictIPMatch  bool         `json:"strictIpMatch"`
	Protocol       ProtocolType `json:"protocol"`
	Server         string       `json:"server"`
	Port           int          `json:"port"`
	Username       string       `json:"username,omitempty"`
	PasswordEnc    string       `json:"passwordEnc,omitempty"`
	Cipher         string       `json:"cipher,omitempty"`
	UUIDEnc        string       `json:"uuidEnc,omitempty"`
	Flow           string       `json:"flow,omitempty"`
	Network        string       `json:"network,omitempty"`
	WSPath         string       `json:"wsPath,omitempty"`
	WSHost         string       `json:"wsHost,omitempty"`
	TLS            bool         `json:"tls"`
	SNI            string       `json:"sni,omitempty"`
	SkipCertVerify bool         `json:"skipCertVerify"`
	UDP            bool         `json:"udp"`
	IsDefault      bool         `json:"isDefault"`
	CreatedAt      time.Time    `json:"createdAt"`
	UpdatedAt      time.Time    `json:"updatedAt"`
}

// DecryptedProfileSecrets holds plaintext secrets in memory only while generating runtime config.
type DecryptedProfileSecrets struct {
	Password string
	UUID     string
}

// NodeMeta stores non-sensitive metadata for a cached frontline node.
type NodeMeta struct {
	Name   string `json:"name"`
	Type   string `json:"type"`
	Server string `json:"server,omitempty"`
}

// SubscriptionConfig stores upstream pre-proxy settings and DPAPI-encrypted credentials.
type SubscriptionConfig struct {
	UpstreamMode        UpstreamMode `json:"upstreamMode"`
	URLEnc              string       `json:"urlEnc,omitempty"`
	FetchMode           FetchMode    `json:"fetchMode"`
	AutoUpdateHours     int          `json:"autoUpdateHours"`
	DispatchMode        DispatchMode `json:"dispatchMode"`
	RegionFilterRegex   string       `json:"regionFilterRegex"`
	ManualNodeName      string       `json:"manualNodeName,omitempty"`
	ManualNodeRawURIEnc string       `json:"manualNodeRawUriEnc,omitempty"`
	LastUpdatedAt       *time.Time   `json:"lastUpdatedAt,omitempty"`
	CachedNodes         []NodeMeta   `json:"cachedNodes,omitempty"`
	CachedProxiesEnc    string       `json:"cachedProxiesEnc,omitempty"`
}

// AppSettings holds application, isolation, and system preferences.
type AppSettings struct {
	AntigravityPath       string                `json:"antigravityPath"`
	AntigravityExtraArgs  string                `json:"antigravityExtraArgs,omitempty"`
	CustomBrowserPath     string                `json:"customBrowserPath,omitempty"`
	UseIsolatedDataDir    bool                  `json:"useIsolatedDataDir"`
	IsolatedDataDirPath   string                `json:"isolatedDataDirPath,omitempty"`
	AllowedChildProcesses []string              `json:"allowedChildProcesses,omitempty"`
	AllowedDomains        []string              `json:"allowedDomains,omitempty"`
	PhysicalInterfaceMode PhysicalInterfaceMode `json:"physicalInterfaceMode"`
	ManualInterfaceName   string                `json:"manualInterfaceName,omitempty"`
	AutoConnectOnLaunch   bool                  `json:"autoConnectOnLaunch"`
	HeartbeatIntervalSec  int                   `json:"heartbeatIntervalSec"`
	MaskIPByDefault       bool                  `json:"maskIpByDefault"`
}

// Config is the root persisted configuration document.
type Config struct {
	Version         int                `json:"version"`
	ActiveProfileID string             `json:"activeProfileId"`
	Profiles        []ISPProfile       `json:"profiles"`
	ActiveAppID     string             `json:"activeAppId"`
	TargetApps      []TargetApp        `json:"targetApps"`
	Subscription    SubscriptionConfig `json:"subscription"`
	Settings        AppSettings        `json:"settings"`
}

// ProfileInput is used by UI/services to create or update an ISPProfile safely.
type ProfileInput struct {
	ID             string       `json:"id"`
	Name           string       `json:"name"`
	RegionTag      string       `json:"regionTag"`
	ExpectedIP     string       `json:"expectedIp"`
	StrictIPMatch  bool         `json:"strictIpMatch"`
	Protocol       ProtocolType `json:"protocol"`
	Server         string       `json:"server"`
	Port           int          `json:"port"`
	Username       string       `json:"username"`
	Password       string       `json:"password"`
	ClearPassword  bool         `json:"clearPassword"`
	Cipher         string       `json:"cipher"`
	UUID           string       `json:"uuid"`
	ClearUUID      bool         `json:"clearUuid"`
	Flow           string       `json:"flow"`
	Network        string       `json:"network"`
	WSPath         string       `json:"wsPath"`
	WSHost         string       `json:"wsHost"`
	TLS            bool         `json:"tls"`
	SNI            string       `json:"sni"`
	SkipCertVerify bool         `json:"skipCertVerify"`
	UDP            bool         `json:"udp"`
	IsDefault      bool         `json:"isDefault"`
}

// SubscriptionInput updates subscription preferences and optional secrets.
type SubscriptionInput struct {
	UpstreamMode       UpstreamMode `json:"upstreamMode"`
	URL                string       `json:"url"`
	ClearURL           bool         `json:"clearUrl"`
	FetchMode          FetchMode    `json:"fetchMode"`
	AutoUpdateHours    int          `json:"autoUpdateHours"`
	DispatchMode       DispatchMode `json:"dispatchMode"`
	RegionFilterRegex  string       `json:"regionFilterRegex"`
	ManualNodeName     string       `json:"manualNodeName"`
	ManualNodeRawURI   string       `json:"manualNodeRawUri"`
	ClearManualNodeURI bool         `json:"clearManualNodeUri"`
}

// ProfileView is the UI-safe projection of ISPProfile with zero plaintext/ciphertext secrets.
type ProfileView struct {
	ID             string       `json:"id"`
	Name           string       `json:"name"`
	RegionTag      string       `json:"regionTag"`
	ExpectedIP     string       `json:"expectedIp"`
	StrictIPMatch  bool         `json:"strictIpMatch"`
	Protocol       ProtocolType `json:"protocol"`
	Server         string       `json:"server"`
	Port           int          `json:"port"`
	Username       string       `json:"username"`
	HasPassword    bool         `json:"hasPassword"`
	Cipher         string       `json:"cipher"`
	HasUUID        bool         `json:"hasUuid"`
	Flow           string       `json:"flow"`
	Network        string       `json:"network"`
	WSPath         string       `json:"wsPath"`
	WSHost         string       `json:"wsHost"`
	TLS            bool         `json:"tls"`
	SNI            string       `json:"sni"`
	SkipCertVerify bool         `json:"skipCertVerify"`
	UDP            bool         `json:"udp"`
	IsDefault      bool         `json:"isDefault"`
	CreatedAt      time.Time    `json:"createdAt"`
	UpdatedAt      time.Time    `json:"updatedAt"`
}

// SubscriptionView is the UI-safe projection of SubscriptionConfig.
type SubscriptionView struct {
	UpstreamMode      UpstreamMode `json:"upstreamMode"`
	HasURL            bool         `json:"hasUrl"`
	MaskedURL         string       `json:"maskedUrl"`
	FetchMode         FetchMode    `json:"fetchMode"`
	AutoUpdateHours   int          `json:"autoUpdateHours"`
	DispatchMode      DispatchMode `json:"dispatchMode"`
	RegionFilterRegex string       `json:"regionFilterRegex"`
	ManualNodeName    string       `json:"manualNodeName"`
	HasManualNodeURI  bool         `json:"hasManualNodeUri"`
	LastUpdatedAt     *time.Time   `json:"lastUpdatedAt,omitempty"`
	CachedNodes       []NodeMeta   `json:"cachedNodes"`
}

// ConfigView is the full UI-safe configuration payload.
type ConfigView struct {
	Version         int              `json:"version"`
	ActiveProfileID string           `json:"activeProfileId"`
	Profiles        []ProfileView    `json:"profiles"`
	ActiveAppID     string           `json:"activeAppId"`
	TargetApps      []TargetApp      `json:"targetApps"`
	Subscription    SubscriptionView `json:"subscription"`
	Settings        AppSettings      `json:"settings"`
}

// DefaultAntigravityApp returns the default Antigravity TargetApp entry.
func DefaultAntigravityApp() TargetApp {
	return TargetApp{
		ID:                  "app_antigravity",
		Name:                "Antigravity",
		PresetKey:           "antigravity",
		Kind:                AppKindElectron,
		CheckSingleInstance: true,
		Enabled:             true,
	}
}

// DefaultConfig returns a clean, credential-free initial configuration.
func DefaultConfig() Config {
	return Config{
		Version:     CurrentConfigVersion,
		Profiles:    []ISPProfile{},
		ActiveAppID: "app_antigravity",
		TargetApps: []TargetApp{
			DefaultAntigravityApp(),
		},
		Subscription: SubscriptionConfig{
			UpstreamMode:      UpstreamSubscription,
			FetchMode:         FetchPhysicalDirect,
			AutoUpdateHours:   24,
			DispatchMode:      DispatchAuto,
			RegionFilterRegex: "台湾|香港|日本|新加坡|TW|HK|JP|SG",
			CachedNodes:       []NodeMeta{},
		},
		Settings: AppSettings{
			PhysicalInterfaceMode: InterfaceAuto,
			HeartbeatIntervalSec:  30,
			MaskIPByDefault:       true,
			AllowedChildProcesses: []string{},
			AllowedDomains:        []string{},
		},
	}
}

// ToView converts a Config into a UI-safe ConfigView without exposing DPAPI payloads.
func (c Config) ToView() ConfigView {
	profiles := make([]ProfileView, 0, len(c.Profiles))
	for _, p := range c.Profiles {
		profiles = append(profiles, ProfileView{
			ID:             p.ID,
			Name:           p.Name,
			RegionTag:      p.RegionTag,
			ExpectedIP:     p.ExpectedIP,
			StrictIPMatch:  p.StrictIPMatch,
			Protocol:       p.Protocol,
			Server:         p.Server,
			Port:           p.Port,
			Username:       p.Username,
			HasPassword:    p.PasswordEnc != "",
			Cipher:         p.Cipher,
			HasUUID:        p.UUIDEnc != "",
			Flow:           p.Flow,
			Network:        p.Network,
			WSPath:         p.WSPath,
			WSHost:         p.WSHost,
			TLS:            p.TLS,
			SNI:            p.SNI,
			SkipCertVerify: p.SkipCertVerify,
			UDP:            p.UDP,
			IsDefault:      p.IsDefault,
			CreatedAt:      p.CreatedAt,
			UpdatedAt:      p.UpdatedAt,
		})
	}

	maskedURL := ""
	if c.Subscription.URLEnc != "" {
		if plainURL, err := crypto.UnprotectString(c.Subscription.URLEnc); err == nil {
			maskedURL = crypto.MaskURL(plainURL)
		} else {
			maskedURL = "https://***"
		}
	}

	nodes := make([]NodeMeta, len(c.Subscription.CachedNodes))
	copy(nodes, c.Subscription.CachedNodes)

	apps := CloneTargetApps(c.TargetApps)

	return ConfigView{
		Version:         c.Version,
		ActiveProfileID: c.ActiveProfileID,
		Profiles:        profiles,
		ActiveAppID:     c.ActiveAppID,
		TargetApps:      apps,
		Subscription: SubscriptionView{
			UpstreamMode:      c.Subscription.UpstreamMode,
			HasURL:            c.Subscription.URLEnc != "",
			MaskedURL:         maskedURL,
			FetchMode:         c.Subscription.FetchMode,
			AutoUpdateHours:   c.Subscription.AutoUpdateHours,
			DispatchMode:      c.Subscription.DispatchMode,
			RegionFilterRegex: c.Subscription.RegionFilterRegex,
			ManualNodeName:    c.Subscription.ManualNodeName,
			HasManualNodeURI:  c.Subscription.ManualNodeRawURIEnc != "",
			LastUpdatedAt:     c.Subscription.LastUpdatedAt,
			CachedNodes:       nodes,
		},
		Settings: c.Settings,
	}
}
