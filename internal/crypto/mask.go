package crypto

import (
	"net/url"
	"strings"

	"airlock/internal/logger"
)

// MaskIP masks non-loopback IP addresses for safe display and logging.
func MaskIP(ip string) string {
	return logger.MaskIP(ip)
}

// MaskSecret replaces non-empty secret strings with fixed mask characters.
func MaskSecret(s string) string {
	if strings.TrimSpace(s) == "" {
		return ""
	}
	return "••••••"
}

// MaskURL strips credentials, paths, and query parameters from URLs.
func MaskURL(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	u, err := url.Parse(trimmed)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return "https://***"
	}
	out := u.Scheme + "://" + u.Host
	if u.Path != "" && u.Path != "/" {
		out += "/***"
	}
	if u.RawQuery != "" {
		if !strings.HasSuffix(out, "/***") {
			out += "/***"
		}
	}
	return out
}
