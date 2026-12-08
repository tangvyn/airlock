package probe

import (
	"fmt"
	"strings"
	"time"
	_ "time/tzdata"

	"golang.org/x/sys/windows/registry"
)

var windowsTZToCN = map[string]string{
	"China Standard Time":           "中国标准时间",
	"Taipei Standard Time":          "台北标准时间",
	"Tokyo Standard Time":           "东京标准时间",
	"Singapore Standard Time":       "新加坡标准时间",
	"Korea Standard Time":           "首尔标准时间",
	"Pacific Standard Time":         "太平洋时间",
	"Eastern Standard Time":         "美国东部时间",
	"Central Standard Time":         "美国中部时间",
	"GMT Standard Time":             "格林威治标准时间",
	"W. Europe Standard Time":       "中欧标准时间",
	"UTC":                           "协调世界时",
}

var ianaTZToCN = map[string]string{
	"Asia/Taipei":         "台北时区",
	"Asia/Shanghai":       "上海时区",
	"Asia/Hong_Kong":      "香港时区",
	"Asia/Tokyo":          "东京时区",
	"Asia/Singapore":      "新加坡时区",
	"Asia/Seoul":          "首尔时区",
	"America/Los_Angeles": "洛杉矶时区",
	"America/New_York":    "纽约时区",
	"America/Chicago":     "芝加哥时区",
	"Europe/London":       "伦敦时区",
	"Europe/Berlin":       "柏林时区",
	"Europe/Amsterdam":    "阿姆斯特丹时区",
	"Europe/Paris":        "巴黎时区",
}

// CompareTimezones formats the local Windows timezone and exit IP IANA timezone for comparison.
func CompareTimezones(exitIANA string) TimezoneCompare {
	now := time.Now()
	_, localOffsetSec := now.Zone()
	localOffset := formatUTCOffset(localOffsetSec)
	localName := readWindowsTimeZoneCN(now)

	exitIANA = strings.TrimSpace(exitIANA)
	if exitIANA == "" {
		return TimezoneCompare{
			LocalName:      localName,
			LocalOffset:    localOffset,
			SameOffset:     true,
			DisplaySummary: fmt.Sprintf("%s (%s) · 出口时区未知", localName, localOffset),
		}
	}

	loc, err := time.LoadLocation(exitIANA)
	if err != nil {
		return TimezoneCompare{
			LocalName:      localName,
			LocalOffset:    localOffset,
			ExitIANA:       exitIANA,
			ExitLabel:      exitIANA,
			SameOffset:     false,
			DisplaySummary: fmt.Sprintf("%s (%s) · %s", localName, localOffset, exitIANA),
		}
	}

	_, exitOffsetSec := now.In(loc).Zone()
	exitOffset := formatUTCOffset(exitOffsetSec)
	exitLabel := ianaTZToCN[exitIANA]
	if exitLabel == "" {
		exitLabel = exitIANA
	}

	return TimezoneCompare{
		LocalName:      localName,
		LocalOffset:    localOffset,
		ExitIANA:       exitIANA,
		ExitLabel:      exitLabel,
		ExitOffset:     exitOffset,
		SameOffset:     localOffsetSec == exitOffsetSec,
		DisplaySummary: fmt.Sprintf("%s (%s) · %s %s", localName, localOffset, exitLabel, exitOffset),
	}
}

func readWindowsTimeZoneCN(now time.Time) string {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, `SYSTEM\CurrentControlSet\Control\TimeZoneInformation`, registry.QUERY_VALUE)
	if err == nil {
		defer k.Close()
		if keyName, _, err := k.GetStringValue("TimeZoneKeyName"); err == nil && keyName != "" {
			if cn, ok := windowsTZToCN[keyName]; ok {
				return cn
			}
			return keyName
		}
		if stdName, _, err := k.GetStringValue("StandardName"); err == nil && stdName != "" {
			return stdName
		}
	}
	zoneName, _ := now.Zone()
	if zoneName == "CST" {
		return "中国标准时间"
	}
	return zoneName
}

func formatUTCOffset(offsetSec int) string {
	if offsetSec == 0 {
		return "UTC+0"
	}
	sign := "+"
	if offsetSec < 0 {
		sign = "-"
		offsetSec = -offsetSec
	}
	hours := offsetSec / 3600
	mins := (offsetSec % 3600) / 60
	if mins == 0 {
		return fmt.Sprintf("UTC%s%d", sign, hours)
	}
	return fmt.Sprintf("UTC%s%d:%02d", sign, hours, mins)
}
