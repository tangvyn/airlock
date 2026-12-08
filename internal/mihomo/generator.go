package mihomo

import (
	"errors"
	"fmt"
	"strings"

	"airlock/internal/config"
	"gopkg.in/yaml.v3"
)

const (
	StaticISPProxyName  = "StaticISP"
	FrontlineGroupName  = "Frontline"
	FrontlineAutoName   = "Frontline-Auto"
	FrontlineManualName = "FrontlineManual"
	defaultDelayTestURL = "https://www.gstatic.com/generate_204"
)

// ExitTarget defines an additional concurrent egress listener bound to a dedicated profile
// (or subscription-only frontline exit) inside the same mihomo instance.
type ExitTarget struct {
	ProfileID      string
	Profile        config.ISPProfile
	ProfileSecrets config.DecryptedProfileSecrets
	MixedPort      int
}

// ExtraProfileNode defines a secondary Static ISP proxy node (without creating a listener by itself),
// allowing per-app domain sub-rules to route specific domains to alternate ISP profiles.
type ExtraProfileNode struct {
	ProfileID      string
	Profile        config.ISPProfile
	ProfileSecrets config.DecryptedProfileSecrets
}

// AppSubRuleListener defines a dedicated named mihomo mixed listener (without fixed "proxy:")
// routed via SUB-RULE,(IN-NAME,<ListenerName>),<SubRuleName> for per-app domain routing.
type AppSubRuleListener struct {
	AppID            string
	ListenerName     string
	SubRuleName      string
	MixedPort        int
	DefaultProxyName string
	Rules            []config.DomainRouteRule
	TargetProxyMap   map[string]string // TargetProfileID -> mihomo proxy name
}

// GenerateOptions contains all inputs required to build a runtime mihomo YAML configuration.
type GenerateOptions struct {
	Profile               config.ISPProfile
	ProfileSecrets        config.DecryptedProfileSecrets
	UseSubscriptionOnly   bool
	ExtraExits            []ExitTarget
	ExtraProfiles         []ExtraProfileNode
	AppSubRules           []AppSubRuleListener
	Subscription          config.SubscriptionConfig
	FrontlineNodes        []ProxyNode
	ManualFrontlineNode   *ProxyNode
	PhysicalInterfaceName string
	MixedPort             int
	DNSPort               int
	APIPort               int
	APISecret             string
}

// SanitizeMihomoIdent keeps only [a-zA-Z0-9_-] so listener and sub-rule identifiers remain safe for SUB-RULE syntax.
func SanitizeMihomoIdent(raw string) string {
	var b strings.Builder
	for _, r := range strings.TrimSpace(raw) {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' || r == '-' {
			b.WriteRune(r)
		}
	}
	if b.Len() == 0 {
		return "env"
	}
	return b.String()
}

// ExtraStaticISPProxyName returns the deterministic mihomo proxy name for a secondary Static ISP profile.
func ExtraStaticISPProxyName(profileID string) string {
	var b strings.Builder
	for _, r := range strings.TrimSpace(profileID) {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' || r == '-' {
			b.WriteRune(r)
		}
	}
	if b.Len() == 0 {
		return "StaticISP_Extra"
	}
	return "StaticISP_" + b.String()
}

// BuildStaticISPNode builds the mihomo proxy map for the target Static ISP profile.
func BuildStaticISPNode(profile config.ISPProfile, secrets config.DecryptedProfileSecrets, dialerProxy string) (ProxyNode, error) {
	return buildStaticISPNodeNamed(StaticISPProxyName, profile, secrets, dialerProxy)
}

func buildStaticISPNodeNamed(nodeName string, profile config.ISPProfile, secrets config.DecryptedProfileSecrets, dialerProxy string) (ProxyNode, error) {
	if strings.TrimSpace(profile.Server) == "" || profile.Port <= 0 {
		return nil, errors.New("静态 ISP 服务器地址或端口未配置")
	}

	proto := profile.Protocol
	mihomoType := string(proto)
	tlsEnabled := profile.TLS
	if proto == config.ProtoHTTPS {
		mihomoType = "http"
		tlsEnabled = true
	}

	node := ProxyNode{
		"name":   nodeName,
		"type":   mihomoType,
		"server": profile.Server,
		"port":   profile.Port,
	}

	if dialerProxy != "" {
		node["dialer-proxy"] = dialerProxy
	}

	switch proto {
	case config.ProtoSOCKS5, config.ProtoHTTP, config.ProtoHTTPS:
		if profile.Username != "" {
			node["username"] = profile.Username
		}
		if secrets.Password != "" {
			node["password"] = secrets.Password
		}
		if proto == config.ProtoSOCKS5 {
			node["udp"] = profile.UDP
		}
		if tlsEnabled {
			node["tls"] = true
			if profile.SNI != "" {
				node["sni"] = profile.SNI
			}
			if profile.SkipCertVerify {
				node["skip-cert-verify"] = true
			}
		}
	case config.ProtoSS:
		cipher := profile.Cipher
		if cipher == "" {
			cipher = "aes-256-gcm"
		}
		node["cipher"] = cipher
		node["password"] = secrets.Password
		node["udp"] = profile.UDP
	case config.ProtoTrojan:
		node["password"] = secrets.Password
		node["udp"] = profile.UDP
		if profile.SNI != "" {
			node["sni"] = profile.SNI
		}
		if profile.SkipCertVerify {
			node["skip-cert-verify"] = true
		}
		applyTransportOpts(node, profile)
	case config.ProtoVMess:
		node["uuid"] = secrets.UUID
		node["alterId"] = 0
		cipher := profile.Cipher
		if cipher == "" {
			cipher = "auto"
		}
		node["cipher"] = cipher
		node["udp"] = profile.UDP
		if tlsEnabled {
			node["tls"] = true
			if profile.SNI != "" {
				node["servername"] = profile.SNI
			}
			if profile.SkipCertVerify {
				node["skip-cert-verify"] = true
			}
		}
		applyTransportOpts(node, profile)
	case config.ProtoVLESS:
		node["uuid"] = secrets.UUID
		node["udp"] = profile.UDP
		if profile.Flow != "" {
			node["flow"] = profile.Flow
		}
		if tlsEnabled {
			node["tls"] = true
			if profile.SNI != "" {
				node["servername"] = profile.SNI
			}
			if profile.SkipCertVerify {
				node["skip-cert-verify"] = true
			}
		}
		applyTransportOpts(node, profile)
	default:
		return nil, fmt.Errorf("不支持的静态 ISP 协议: %s", proto)
	}

	return node, nil
}

func applyTransportOpts(node ProxyNode, profile config.ISPProfile) {
	if strings.EqualFold(profile.Network, "ws") {
		node["network"] = "ws"
		wsOpts := map[string]any{}
		if profile.WSPath != "" {
			wsOpts["path"] = profile.WSPath
		}
		if profile.WSHost != "" {
			wsOpts["headers"] = map[string]any{"Host": profile.WSHost}
		}
		if len(wsOpts) > 0 {
			node["ws-opts"] = wsOpts
		}
	}
}

// GenerateRuntimeConfig generates the complete runtime YAML configuration for mihomo.
func GenerateRuntimeConfig(opts GenerateOptions) ([]byte, error) {
	if opts.MixedPort <= 0 || opts.DNSPort <= 0 || opts.APIPort <= 0 {
		return nil, errors.New("invalid mihomo loopback ports")
	}

	proxies := make([]ProxyNode, 0, len(opts.FrontlineNodes)+len(opts.ExtraExits)+4)
	var proxyGroups []map[string]any

	needsFrontline := opts.UseSubscriptionOnly ||
		opts.Subscription.UpstreamMode == config.UpstreamSubscription ||
		opts.Subscription.UpstreamMode == config.UpstreamSubscriptionOnly ||
		opts.Subscription.UpstreamMode == config.UpstreamManualNode
	if !needsFrontline {
		for _, ex := range opts.ExtraExits {
			if ex.ProfileID == config.SubscriptionOnlyProfileID {
				needsFrontline = true
				break
			}
		}
	}
	if !needsFrontline {
		for _, asr := range opts.AppSubRules {
			if asr.DefaultProxyName == FrontlineGroupName {
				needsFrontline = true
				break
			}
			for _, r := range asr.Rules {
				if r.Enabled && (r.TargetProfileID == config.SubscriptionOnlyProfileID || asr.TargetProxyMap[r.TargetProfileID] == FrontlineGroupName) {
					needsFrontline = true
					break
				}
			}
			if needsFrontline {
				break
			}
		}
	}

	frontlineBuilt := false
	if needsFrontline {
		useManual := opts.Subscription.UpstreamMode == config.UpstreamManualNode && opts.ManualFrontlineNode != nil
		if useManual {
			manualNode := cloneSanitizedNode(*opts.ManualFrontlineNode)
			manualNode["name"] = FrontlineManualName
			proxies = append(proxies, manualNode)
			proxyGroups = append(proxyGroups, map[string]any{
				"name":    FrontlineGroupName,
				"type":    "select",
				"proxies": []string{FrontlineManualName},
			})
			frontlineBuilt = true
		} else if filtered, _ := FilterNodesByRegex(opts.FrontlineNodes, opts.Subscription.RegionFilterRegex); len(filtered) > 0 {
			names := make([]string, 0, len(filtered))
			for _, n := range filtered {
				clean := cloneSanitizedNode(n)
				proxies = append(proxies, clean)
				names = append(names, fmt.Sprint(clean["name"]))
			}
			if opts.Subscription.DispatchMode == config.DispatchManual {
				ordered := moveToFront(names, opts.Subscription.ManualNodeName)
				proxyGroups = append(proxyGroups, map[string]any{
					"name":    FrontlineGroupName,
					"type":    "select",
					"proxies": ordered,
				})
			} else {
				proxyGroups = append(proxyGroups,
					map[string]any{
						"name":      FrontlineAutoName,
						"type":      "url-test",
						"url":       defaultDelayTestURL,
						"interval":  180,
						"tolerance": 50,
						"proxies":   names,
					},
					map[string]any{
						"name":     FrontlineGroupName,
						"type":     "fallback",
						"url":      defaultDelayTestURL,
						"interval": 120,
						"proxies":  append([]string{FrontlineAutoName}, names...),
					},
				)
			}
			frontlineBuilt = true
		} else if opts.ManualFrontlineNode != nil {
			manualNode := cloneSanitizedNode(*opts.ManualFrontlineNode)
			manualNode["name"] = FrontlineManualName
			proxies = append(proxies, manualNode)
			proxyGroups = append(proxyGroups, map[string]any{
				"name":    FrontlineGroupName,
				"type":    "select",
				"proxies": []string{FrontlineManualName},
			})
			frontlineBuilt = true
		} else {
			return nil, errors.New("前置代理订阅为空或无可用节点，请先在「前置订阅」刷新订阅或配置单节点")
		}
	}

	ispDialerProxy := ""
	if opts.Subscription.UpstreamMode != config.UpstreamDirectISP && frontlineBuilt {
		ispDialerProxy = FrontlineGroupName
	}

	primaryTargetName := FrontlineGroupName
	if !opts.UseSubscriptionOnly {
		staticISP, err := BuildStaticISPNode(opts.Profile, opts.ProfileSecrets, ispDialerProxy)
		if err != nil {
			return nil, err
		}
		proxies = append(proxies, staticISP)
		primaryTargetName = StaticISPProxyName
	}

	var listeners []map[string]any
	addedProxyNames := make(map[string]bool)

	for _, ep := range opts.ExtraProfiles {
		if ep.ProfileID == "" || ep.ProfileID == config.SubscriptionOnlyProfileID || ep.ProfileID == opts.Profile.ID {
			continue
		}
		pName := ExtraStaticISPProxyName(ep.ProfileID)
		if !addedProxyNames[pName] {
			node, err := buildStaticISPNodeNamed(pName, ep.Profile, ep.ProfileSecrets, ispDialerProxy)
			if err != nil {
				return nil, fmt.Errorf("构建域名分流目标档案「%s」失败: %w", ep.Profile.Name, err)
			}
			proxies = append(proxies, node)
			addedProxyNames[pName] = true
		}
	}

	for _, ex := range opts.ExtraExits {
		if ex.MixedPort <= 0 || ex.MixedPort == opts.MixedPort {
			continue
		}
		if ex.ProfileID == config.SubscriptionOnlyProfileID {
			if !frontlineBuilt {
				return nil, errors.New("存在绑定「仅前置订阅代理」的应用，但前置订阅节点不可用")
			}
			listeners = append(listeners, map[string]any{
				"name":   fmt.Sprintf("airlock_sub_%d", ex.MixedPort),
				"type":   "mixed",
				"port":   ex.MixedPort,
				"listen": "127.0.0.1",
				"proxy":  FrontlineGroupName,
			})
			continue
		}
		pName := ExtraStaticISPProxyName(ex.ProfileID)
		if !addedProxyNames[pName] {
			node, err := buildStaticISPNodeNamed(pName, ex.Profile, ex.ProfileSecrets, ispDialerProxy)
			if err != nil {
				return nil, fmt.Errorf("应用绑定档案「%s」构建失败: %w", ex.Profile.Name, err)
			}
			proxies = append(proxies, node)
			addedProxyNames[pName] = true
		}
		listeners = append(listeners, map[string]any{
			"name":   fmt.Sprintf("airlock_exit_%d", ex.MixedPort),
			"type":   "mixed",
			"port":   ex.MixedPort,
			"listen": "127.0.0.1",
			"proxy":  pName,
		})
	}

	topRules := make([]string, 0, len(opts.AppSubRules)+1)
	subRulesMap := make(map[string][]string, len(opts.AppSubRules))
	nameserverPolicy := make(map[string]any)
	usedListenerNames := make(map[string]bool)

	for _, asr := range opts.AppSubRules {
		if asr.MixedPort <= 0 || asr.MixedPort == opts.MixedPort {
			continue
		}
		baseIdent := SanitizeMihomoIdent(asr.AppID)
		listenerName := SanitizeMihomoIdent(asr.ListenerName)
		if asr.ListenerName == "" {
			listenerName = "listener_" + baseIdent
		}
		if usedListenerNames[listenerName] {
			listenerName = fmt.Sprintf("%s_%d", listenerName, asr.MixedPort)
		}
		usedListenerNames[listenerName] = true

		subRuleName := SanitizeMihomoIdent(asr.SubRuleName)
		if asr.SubRuleName == "" {
			subRuleName = "sub_" + baseIdent
		}
		if _, exists := subRulesMap[subRuleName]; exists {
			subRuleName = fmt.Sprintf("%s_%d", subRuleName, asr.MixedPort)
		}

		// Omit "proxy:" intentionally so mihomo evaluates rules -> SUB-RULE,(IN-NAME,...)
		listeners = append(listeners, map[string]any{
			"name":   listenerName,
			"type":   "mixed",
			"port":   asr.MixedPort,
			"listen": "127.0.0.1",
		})

		defaultProxy := strings.TrimSpace(asr.DefaultProxyName)
		if defaultProxy == "" {
			defaultProxy = primaryTargetName
		}

		subList := make([]string, 0, len(asr.Rules)*4+1)
		for _, r := range asr.Rules {
			if !r.Enabled {
				continue
			}
			targetProxy := strings.TrimSpace(asr.TargetProxyMap[r.TargetProfileID])
			if targetProxy == "" {
				continue
			}
			for _, dom := range r.Domains {
				_, ruleKind, val, nErr := config.NormalizeDomainPattern(dom)
				if nErr != nil || val == "" {
					continue
				}
				subList = append(subList, fmt.Sprintf("%s,%s,%s", ruleKind, val, targetProxy))

				// Populate DNS nameserver-policy for suffix/exact domains pointing away from primary DNS proxy.
				// Never put DOMAIN-KEYWORD into nameserver-policy (unsupported by mihomo DNS policy matcher).
				if targetProxy != primaryTargetName && ruleKind != "DOMAIN-KEYWORD" {
					dnsKey := val
					if ruleKind == "DOMAIN-SUFFIX" {
						dnsKey = "+." + val
					}
					if _, exists := nameserverPolicy[dnsKey]; !exists {
						nameserverPolicy[dnsKey] = []string{
							"https://1.1.1.1/dns-query#" + targetProxy,
							"https://8.8.8.8/dns-query#" + targetProxy,
						}
					}
				}
			}
		}
		if defaultProxy == "DIRECT" && len(subList) == 0 {
			return nil, fmt.Errorf("默认直连环境「%s」至少需要一条有效的代理分流规则", asr.AppID)
		}
		subList = append(subList, "MATCH,"+defaultProxy)
		subRulesMap[subRuleName] = subList
		topRules = append(topRules, fmt.Sprintf("SUB-RULE,(IN-NAME,%s),%s", listenerName, subRuleName))
	}
	topRules = append(topRules, "MATCH,"+primaryTargetName)

	dnsSection := map[string]any{
		"enable":        true,
		"listen":        fmt.Sprintf("127.0.0.1:%d", opts.DNSPort),
		"ipv6":          false,
		"enhanced-mode": "normal",
		// Explicit public DNS bound through physical NIC; never use "system" to avoid third-party TUN FakeIP poisoning.
		"default-nameserver": []string{
			"223.5.5.5",
			"119.29.29.29",
		},
		"proxy-server-nameserver": []string{
			"223.5.5.5",
			"119.29.29.29",
			"https://223.5.5.5/dns-query",
		},
		"nameserver": []string{
			"https://1.1.1.1/dns-query#" + primaryTargetName,
			"https://8.8.8.8/dns-query#" + primaryTargetName,
			"tcp://1.1.1.1:53#" + primaryTargetName,
		},
	}
	if len(nameserverPolicy) > 0 {
		dnsSection["nameserver-policy"] = nameserverPolicy
	}

	doc := map[string]any{
		"mixed-port":          opts.MixedPort,
		"bind-address":        "127.0.0.1",
		"allow-lan":           false,
		"mode":                "rule",
		"log-level":           "warning",
		"ipv6":                false,
		"external-controller": fmt.Sprintf("127.0.0.1:%d", opts.APIPort),
		"secret":              opts.APISecret,
		"dns":                 dnsSection,
		"proxies":             proxies,
		"rules":               topRules,
	}

	if len(subRulesMap) > 0 {
		doc["sub-rules"] = subRulesMap
	}
	if len(listeners) > 0 {
		doc["listeners"] = listeners
	}
	if len(proxyGroups) > 0 {
		doc["proxy-groups"] = proxyGroups
	}
	if strings.TrimSpace(opts.PhysicalInterfaceName) != "" {
		doc["interface-name"] = strings.TrimSpace(opts.PhysicalInterfaceName)
	}

	return yaml.Marshal(doc)
}

func cloneSanitizedNode(n ProxyNode) ProxyNode {
	out := make(ProxyNode, len(n))
	for k, v := range n {
		if k == "interface-name" || k == "routing-mark" {
			continue
		}
		out[k] = v
	}
	return out
}

func moveToFront(names []string, target string) []string {
	target = strings.TrimSpace(target)
	if target == "" {
		return append([]string(nil), names...)
	}
	out := make([]string, 0, len(names))
	found := false
	for _, n := range names {
		if n == target {
			out = append([]string{n}, out...)
			found = true
		} else {
			out = append(out, n)
		}
	}
	if !found {
		return append([]string(nil), names...)
	}
	return out
}
