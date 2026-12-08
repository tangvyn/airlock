package logger

import (
	"fmt"
	"net"
	"regexp"
	"strings"
	"sync"
	"time"
)

// Level defines log severity.
type Level string

const (
	LevelDebug Level = "DEBUG"
	LevelInfo  Level = "INFO"
	LevelWarn  Level = "WARN"
	LevelError Level = "ERROR"
)

// Entry represents a single sanitized log entry.
type Entry struct {
	Timestamp time.Time `json:"timestamp"`
	Level     Level     `json:"level"`
	Module    string    `json:"module"`
	Message   string    `json:"message"`
}

var (
	reURLCreds   = regexp.MustCompile(`([a-zA-Z][a-zA-Z0-9+.-]*://)([^\s/@]+)@`)
	reQueryToken = regexp.MustCompile(`(?i)([?&](?:token|key|secret|password|pass|pwd|auth|sub|uuid)=)([^&\s]+)`)
	reKVSecret   = regexp.MustCompile(`(?i)\b(password|passwd|secret|token|uuid|apikey|api_key)\s*[:=]\s*("[^"]*"|'[^']*'|[^\s,;]+)`)
	reIPv4       = regexp.MustCompile(`\b(?:\d{1,3}\.){3}\d{1,3}\b`)
	reIPv6       = regexp.MustCompile(`(?i)[a-f0-9:]*:[a-f0-9:]*:[a-f0-9:]*`)
	reProxyURI   = regexp.MustCompile(`(?i)(\b(?:ss|ssr|vmess|vless|trojan|hy2|hysteria2)://)[^\s"'<>]+`)
	reURLPath    = regexp.MustCompile(`(?i)(https?://[^\s/?#]+)(/[^\s]*)`)
)

// MaskIP masks the middle two octets of a non-loopback IPv4 address.
func MaskIP(ipStr string) string {
	ip := net.ParseIP(strings.TrimSpace(ipStr))
	if ip == nil {
		return ipStr
	}
	if v4 := ip.To4(); v4 != nil {
		if v4.IsLoopback() || v4.IsUnspecified() {
			return v4.String()
		}
		return fmt.Sprintf("%d.•••.•••.%d", v4[0], v4[3])
	}
	if ip.IsLoopback() {
		return "::1"
	}
	s := ip.String()
	if len(s) <= 8 {
		return "••••:••••"
	}
	return s[:4] + ":••••:" + s[len(s)-4:]
}

// MaskSensitive scrubs credentials, subscription paths/tokens, and non-loopback IPv4 addresses.
func MaskSensitive(input string) string {
	out := reURLCreds.ReplaceAllString(input, "${1}***:***@")
	out = reProxyURI.ReplaceAllString(out, "${1}***")
	out = reQueryToken.ReplaceAllString(out, "${1}***")
	out = reKVSecret.ReplaceAllString(out, "${1}=***")
	out = reURLPath.ReplaceAllStringFunc(out, func(match string) string {
		sub := reURLPath.FindStringSubmatch(match)
		if len(sub) != 3 {
			return match
		}
		path := sub[2]
		// Preserve simple diagnostic probe paths while masking long subscription tokens/paths.
		if len(path) > 24 || strings.Contains(strings.ToLower(path), "sub") || strings.Contains(strings.ToLower(path), "token") {
			return sub[1] + "/***"
		}
		return match
	})
	out = reIPv6.ReplaceAllStringFunc(out, MaskIP)
	out = reIPv4.ReplaceAllStringFunc(out, func(ip string) string {
		parsed := net.ParseIP(ip)
		if parsed == nil || parsed.To4() == nil {
			return ip
		}
		return MaskIP(ip)
	})
	return out
}

// Logger is a thread-safe ring-buffer logger with automatic sensitive data masking.
type Logger struct {
	mu       sync.RWMutex
	capacity int
	next     int
	entries  []Entry
	onEntry  func(Entry)
}

// New creates a ring-buffer logger with the given maximum entry capacity.
func New(capacity int) *Logger {
	if capacity <= 0 {
		capacity = 500
	}
	return &Logger{
		capacity: capacity,
		entries:  make([]Entry, 0, capacity),
	}
}

// SetListener registers a callback invoked on each new sanitized log entry.
func (l *Logger) SetListener(fn func(Entry)) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.onEntry = fn
}

// Log records a sanitized log entry.
func (l *Logger) Log(level Level, module, format string, args ...any) {
	msg := format
	if len(args) > 0 {
		msg = fmt.Sprintf(format, args...)
	}
	entry := Entry{
		Timestamp: time.Now(),
		Level:     level,
		Module:    module,
		Message:   MaskSensitive(msg),
	}

	l.mu.Lock()
	if len(l.entries) >= l.capacity {
		l.entries[l.next] = entry
		l.next = (l.next + 1) % l.capacity
	} else {
		l.entries = append(l.entries, entry)
	}
	listener := l.onEntry
	l.mu.Unlock()

	if listener != nil {
		listener(entry)
	}
}

func (l *Logger) Info(module, format string, args ...any) { l.Log(LevelInfo, module, format, args...) }
func (l *Logger) Warn(module, format string, args ...any) { l.Log(LevelWarn, module, format, args...) }
func (l *Logger) Error(module, format string, args ...any) {
	l.Log(LevelError, module, format, args...)
}
func (l *Logger) Debug(module, format string, args ...any) {
	l.Log(LevelDebug, module, format, args...)
}

// Entries returns a copy of all buffered log entries.
func (l *Logger) Entries() []Entry {
	l.mu.RLock()
	defer l.mu.RUnlock()
	res := make([]Entry, len(l.entries))
	n := copy(res, l.entries[l.next:])
	copy(res[n:], l.entries[:l.next])
	return res
}

// ExportText renders all buffered entries as sanitized plain text.
func (l *Logger) ExportText() string {
	entries := l.Entries()
	var sb strings.Builder
	for _, e := range entries {
		sb.WriteString(fmt.Sprintf("%s [%s] [%s] %s\n",
			e.Timestamp.Format("2006-01-02 15:04:05"),
			e.Level,
			e.Module,
			e.Message,
		))
	}
	return sb.String()
}
