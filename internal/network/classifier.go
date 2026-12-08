// Package network detects true physical network adapters on Windows and monitors route changes.
package network

import (
	"net"
	"sort"
	"strings"
)

const (
	IfTypeEthernet = 6  // IF_TYPE_ETHERNET_CSMACD
	IfTypeWiFi     = 71 // IF_TYPE_IEEE80211

	NcfVirtual  = 0x0001
	NcfPhysical = 0x0004
)

// AdapterCandidate contains raw Windows adapter & hardware metadata prior to classification.
type AdapterCandidate struct {
	FriendlyName       string
	Description        string
	AdapterGUID        string
	IfIndex            uint32
	IfType             uint32
	OperUp             bool
	IPv4               string
	Gateway            string
	HasDefaultRoute    bool
	RouteMetric        uint32
	InterfaceMetric    uint32
	PnPInstanceID      string
	Characteristics    uint32
	HasCharacteristics bool
}

// PhysicalAdapter represents a validated physical network adapter suitable for direct egress.
type PhysicalAdapter struct {
	FriendlyName    string `json:"friendlyName"`
	Description     string `json:"description"`
	AdapterGUID     string `json:"adapterGuid"`
	IfIndex         uint32 `json:"ifIndex"`
	IfType          uint32 `json:"ifType"`
	Kind            string `json:"kind"` // "Ethernet" | "Wi-Fi"
	IPv4            string `json:"ipv4"`
	Gateway         string `json:"gateway"`
	EffectiveMetric uint32 `json:"effectiveMetric"`
	PnPInstanceID   string `json:"pnpInstanceId,omitempty"`
	IsPreferred     bool   `json:"isPreferred"`
}

var virtualKeywordFallback = []string{
	"wintun",
	"tap-windows",
	"tap-",
	"clash",
	"mihomo",
	"meta",
	"flclash",
	"verge",
	"v2ray",
	"hiddify",
	"sing-box",
	"wireguard",
	"openvpn",
	"tailscale",
	"zerotier",
	"hyper-v",
	"vethernet",
	"vmware",
	"virtualbox",
	"vbox",
	"loopback",
	"teredo",
	"isatap",
	"cokecloud",
	"nekoray",
	"virtual",
	"pseudo",
}

// IsValidUnicastIPv4 checks whether ipStr is a usable non-loopback, non-APIPA IPv4 address.
func IsValidUnicastIPv4(ipStr string) bool {
	ip := net.ParseIP(strings.TrimSpace(ipStr)).To4()
	if ip == nil {
		return false
	}
	if ip.IsLoopback() || ip.IsUnspecified() || ip.IsMulticast() || ip.IsLinkLocalUnicast() {
		return false
	}
	return true
}

func isVirtualPnP(pnp string) bool {
	u := strings.ToUpper(strings.TrimSpace(pnp))
	if u == "" {
		return false
	}
	prefixes := []string{`ROOT\`, `SWD\`, `HTREE\`, `UMB\`}
	for _, p := range prefixes {
		if strings.HasPrefix(u, p) {
			return true
		}
	}
	return false
}

func isHardwareBusPnP(pnp string) bool {
	u := strings.ToUpper(strings.TrimSpace(pnp))
	prefixes := []string{`PCI\`, `USB\`, `ACPI\`}
	for _, p := range prefixes {
		if strings.HasPrefix(u, p) {
			return true
		}
	}
	return false
}

func matchesKeywordBlacklist(name, desc string) bool {
	combined := strings.ToLower(name + " " + desc)
	for _, kw := range virtualKeywordFallback {
		if strings.Contains(combined, kw) {
			return true
		}
	}
	return false
}

// SelectPhysicalAdapters filters raw adapter candidates by hardware attributes first,
// then keyword fallback, and returns them sorted by preference.
func SelectPhysicalAdapters(candidates []AdapterCandidate) []PhysicalAdapter {
	type ranked struct {
		adapter PhysicalAdapter
		hwBus   bool
	}
	var list []ranked

	for _, c := range candidates {
		if !c.OperUp {
			continue
		}
		if c.IfType != IfTypeEthernet && c.IfType != IfTypeWiFi {
			continue
		}
		if !IsValidUnicastIPv4(c.IPv4) {
			continue
		}
		if !IsValidUnicastIPv4(c.Gateway) && !c.HasDefaultRoute {
			continue
		}
		// Hardware attribute filtering (primary)
		if isVirtualPnP(c.PnPInstanceID) {
			continue
		}
		if c.HasCharacteristics && (c.Characteristics&NcfVirtual) != 0 && (c.Characteristics&NcfPhysical) == 0 {
			continue
		}
		// Keyword blacklist (secondary fallback)
		if matchesKeywordBlacklist(c.FriendlyName, c.Description) {
			continue
		}

		kind := "Ethernet"
		if c.IfType == IfTypeWiFi {
			kind = "Wi-Fi"
		}
		effMetric := c.RouteMetric + c.InterfaceMetric
		list = append(list, ranked{
			adapter: PhysicalAdapter{
				FriendlyName:    c.FriendlyName,
				Description:     c.Description,
				AdapterGUID:     c.AdapterGUID,
				IfIndex:         c.IfIndex,
				IfType:          c.IfType,
				Kind:            kind,
				IPv4:            c.IPv4,
				Gateway:         c.Gateway,
				EffectiveMetric: effMetric,
				PnPInstanceID:   c.PnPInstanceID,
			},
			hwBus: isHardwareBusPnP(c.PnPInstanceID),
		})
	}

	sort.SliceStable(list, func(i, j int) bool {
		if list[i].hwBus != list[j].hwBus {
			return list[i].hwBus
		}
		if list[i].adapter.EffectiveMetric != list[j].adapter.EffectiveMetric {
			return list[i].adapter.EffectiveMetric < list[j].adapter.EffectiveMetric
		}
		if list[i].adapter.IfType != list[j].adapter.IfType {
			return list[i].adapter.IfType == IfTypeEthernet
		}
		return list[i].adapter.IfIndex < list[j].adapter.IfIndex
	})

	out := make([]PhysicalAdapter, len(list))
	for i := range list {
		out[i] = list[i].adapter
		if i == 0 {
			out[i].IsPreferred = true
		}
	}
	return out
}
