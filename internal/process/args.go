package process

import (
	"strings"
)

// SplitCommandLineArgs parses a raw command-line arguments string into individual args,
// preserving quoted segments containing spaces and unescaping embedded quotes.
func SplitCommandLineArgs(raw string) []string {
	var args []string
	var cur strings.Builder
	inToken := false
	var quoteChar rune

	runes := []rune(raw)
	for i := 0; i < len(runes); i++ {
		r := runes[i]
		if quoteChar != 0 {
			if r == '\\' && i+1 < len(runes) && (runes[i+1] == quoteChar || runes[i+1] == '\\') {
				cur.WriteRune(runes[i+1])
				i++
				continue
			}
			if r == quoteChar {
				quoteChar = 0
				continue
			}
			cur.WriteRune(r)
			continue
		}

		switch r {
		case '"', '\'':
			quoteChar = r
			inToken = true
		case ' ', '\t', '\r', '\n':
			if inToken {
				args = append(args, cur.String())
				cur.Reset()
				inToken = false
			}
		default:
			cur.WriteRune(r)
			inToken = true
		}
	}
	if inToken {
		args = append(args, cur.String())
	}
	return args
}

// FilterConflictingExtraArgs removes proxy/resolver/QUIC flags managed by Airlock
// (both `--flag=value` and `--flag value` forms), as well as `--user-data-dir` when
// Airlock's own isolated data directory mode is active, and deduplicates exact repeats.
func FilterConflictingExtraArgs(extra []string, useIsolatedDataDir bool) []string {
	out := make([]string, 0, len(extra))
	seen := make(map[string]bool, len(extra))

	for i := 0; i < len(extra); i++ {
		arg := strings.TrimSpace(extra[i])
		if arg == "" {
			continue
		}
		lower := strings.ToLower(arg)

		flagName := lower
		hasEquals := false
		if eqIdx := strings.IndexByte(lower, '='); eqIdx > 0 {
			flagName = lower[:eqIdx]
			hasEquals = true
		}

		if isAirlockManagedFlag(flagName, useIsolatedDataDir) {
			// If written as `--flag value` without `=`, consume the next non-flag token as well.
			if !hasEquals && flagTakesValue(flagName) && i+1 < len(extra) && !strings.HasPrefix(strings.TrimSpace(extra[i+1]), "-") {
				i++
			}
			continue
		}

		if seen[arg] {
			continue
		}
		seen[arg] = true
		out = append(out, arg)
	}
	return out
}

// SanitizeExtraArgsString parses raw arguments, strips Airlock-conflicting proxy/QUIC flags,
// and formats remaining plugin/CDP args back into a clean command-line string.
func SanitizeExtraArgsString(raw string, useIsolatedDataDir bool) string {
	filtered := FilterConflictingExtraArgs(SplitCommandLineArgs(raw), useIsolatedDataDir)
	quoted := make([]string, 0, len(filtered))
	for _, a := range filtered {
		if strings.ContainsAny(a, " \t") && !strings.Contains(a, `"`) {
			if eq := strings.IndexByte(a, '='); eq > 0 {
				quoted = append(quoted, a[:eq+1]+`"`+a[eq+1:]+`"`)
			} else {
				quoted = append(quoted, `"`+a+`"`)
			}
		} else {
			quoted = append(quoted, a)
		}
	}
	return strings.Join(quoted, " ")
}

func isAirlockManagedFlag(flagLower string, useIsolatedDataDir bool) bool {
	switch flagLower {
	case "--proxy-server", "--host-resolver-rules", "--disable-quic", "--enable-quic":
		return true
	case "--user-data-dir":
		return useIsolatedDataDir
	default:
		return false
	}
}

func flagTakesValue(flagLower string) bool {
	switch flagLower {
	case "--proxy-server", "--host-resolver-rules", "--user-data-dir":
		return true
	default:
		return false
	}
}
