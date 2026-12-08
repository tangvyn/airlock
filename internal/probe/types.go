// Package probe performs exit IP, DNS leak, and timezone verification gates plus runtime heartbeat checks.
package probe

import "time"

// IPCheckResult holds the measured public egress IP and GeoIP metadata.
type IPCheckResult struct {
	OK          bool   `json:"ok"`
	MeasuredIP  string `json:"measuredIp"`
	ExpectedIP  string `json:"expectedIp"`
	Matched     bool   `json:"matched"`
	MatchMode   string `json:"matchMode"` // "exact" | "subnet24" | "unlocked" | "mismatch"
	Country     string `json:"country"`
	CountryCode string `json:"countryCode"`
	Region      string `json:"region"`
	City        string `json:"city"`
	ISP         string `json:"isp"`
	Timezone    string `json:"timezone"`
	Source      string `json:"source"`
	Message     string `json:"message"`
}

// DNSExit represents a single observed recursive DNS resolver exit.
type DNSExit struct {
	IP          string `json:"ip"`
	Geo         string `json:"geo"`
	CountryCode string `json:"countryCode,omitempty"`
}

// DNSCheckResult summarizes DNS exit probes and leak detection outcome.
type DNSCheckResult struct {
	OK       bool      `json:"ok"`
	LeakFree bool      `json:"leakFree"`
	Exits    []DNSExit `json:"exits"`
	Source   string    `json:"source"`
	Message  string    `json:"message"`
}

// TimezoneCompare compares the Windows system timezone against the exit IP's IANA timezone.
type TimezoneCompare struct {
	LocalName      string `json:"localName"`
	LocalOffset    string `json:"localOffset"`
	ExitIANA       string `json:"exitIana"`
	ExitLabel      string `json:"exitLabel"`
	ExitOffset     string `json:"exitOffset"`
	SameOffset     bool   `json:"sameOffset"`
	DisplaySummary string `json:"displaySummary"`
}

// BypassCheckResult verifies anti-bypass prerequisites (driver, physical NIC, kill-switch readiness).
type BypassCheckResult struct {
	OK               bool   `json:"ok"`
	AntigravityFound bool   `json:"antigravityFound"`
	DriverReady      bool   `json:"driverReady"`
	PhysicalNIC      string `json:"physicalNic"`
	Message          string `json:"message"`
}

// GateReport aggregates all pre-launch verification results shown in the UI check panel.
type GateReport struct {
	Passed         bool              `json:"passed"`
	Conclusion     string            `json:"conclusion"`
	WarningNote    string            `json:"warningNote,omitempty"`
	CheckedAt      time.Time         `json:"checkedAt"`
	IP             IPCheckResult     `json:"ip"`
	DNS            DNSCheckResult    `json:"dns"`
	Timezone       TimezoneCompare   `json:"timezone"`
	Bypass         BypassCheckResult `json:"bypass"`
	ChainLatencyMs int               `json:"chainLatencyMs"`
}
