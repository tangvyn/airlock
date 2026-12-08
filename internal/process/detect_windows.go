package process

import (
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
)

// ShellOption describes an available standalone PowerShell console executable.
type ShellOption struct {
	Name string `json:"name"`
	Path string `json:"path"`
	Kind string `json:"kind"` // "pwsh" | "powershell"
}

// DetectAvailableShells locates standalone PowerShell executables (pwsh.exe / powershell.exe).
// Windows Terminal (wt.exe) is intentionally never included because single-instance tab reuse
// breaks parent-child PID tracking.
func DetectAvailableShells() []ShellOption {
	seen := make(map[string]bool)
	var out []ShellOption

	addCandidate := func(path, name, kind string) {
		p := strings.TrimSpace(path)
		if p == "" {
			return
		}
		if strings.EqualFold(filepath.Base(p), "wt.exe") {
			return
		}
		clean := filepath.Clean(p)
		norm := strings.ToLower(clean)
		if seen[norm] {
			return
		}
		if info, err := os.Stat(clean); err == nil && !info.IsDir() {
			seen[norm] = true
			out = append(out, ShellOption{Name: name, Path: clean, Kind: kind})
		}
	}

	if p, err := exec.LookPath("pwsh.exe"); err == nil {
		addCandidate(p, "PowerShell 7 (pwsh.exe)", "pwsh")
	}
	pf := os.Getenv("ProgramFiles")
	localApp := os.Getenv("LOCALAPPDATA")
	pwshFallbacks := []string{
		filepath.Join(pf, "PowerShell", "7", "pwsh.exe"),
		filepath.Join(pf, "PowerShell", "7-preview", "pwsh.exe"),
		filepath.Join(localApp, "Microsoft", "PowerShell", "pwsh.exe"),
	}
	for _, p := range pwshFallbacks {
		addCandidate(p, "PowerShell 7 (pwsh.exe)", "pwsh")
	}

	winDir := os.Getenv("SystemRoot")
	if strings.TrimSpace(winDir) == "" {
		winDir = `C:\Windows`
	}
	addCandidate(
		filepath.Join(winDir, "System32", "WindowsPowerShell", "v1.0", "powershell.exe"),
		"Windows PowerShell (powershell.exe)",
		"powershell",
	)
	if p, err := exec.LookPath("powershell.exe"); err == nil {
		addCandidate(p, "Windows PowerShell (powershell.exe)", "powershell")
	}

	return out
}

// DetectPreferredShell returns the preferred standalone PowerShell executable path (pwsh.exe first).
func DetectPreferredShell() string {
	shells := DetectAvailableShells()
	if len(shells) > 0 {
		return shells[0].Path
	}
	return ""
}

// ResolveShellExePath resolves a configured shell name or path into an executable path,
// rejecting wt.exe and falling back to DetectPreferredShell when empty.
func ResolveShellExePath(configured string) string {
	c := strings.TrimSpace(configured)
	if c == "" {
		return DetectPreferredShell()
	}
	if strings.EqualFold(filepath.Base(c), "wt.exe") {
		return DetectPreferredShell()
	}
	if strings.ContainsAny(c, `\/`) {
		if info, err := os.Stat(c); err == nil && !info.IsDir() {
			return filepath.Clean(c)
		}
		return ""
	}
	for _, opt := range DetectAvailableShells() {
		if strings.EqualFold(filepath.Base(opt.Path), c) {
			return opt.Path
		}
	}
	if p, err := exec.LookPath(c); err == nil {
		return p
	}
	return c
}

// DetectAppExePath probes common Windows installation locations for built-in app presets.
// Returns an empty string if the app is not auto-detected (callers may still allow manual selection).
func DetectAppExePath(presetKey string) string {
	localApp := os.Getenv("LOCALAPPDATA")
	pf := os.Getenv("ProgramFiles")
	pf86 := os.Getenv("ProgramFiles(x86)")

	switch strings.ToLower(strings.TrimSpace(presetKey)) {
	case "antigravity":
		return DetectAntigravityPath()
	case "codex_cli", "claude_code", "generic_terminal":
		return DetectPreferredShell()
	case "cursor":
		return firstExistingFile([]string{
			filepath.Join(localApp, "Programs", "cursor", "Cursor.exe"),
			filepath.Join(localApp, "Programs", "Cursor", "Cursor.exe"),
			filepath.Join(pf, "Cursor", "Cursor.exe"),
			filepath.Join(pf86, "Cursor", "Cursor.exe"),
		})
	case "vscode":
		if p := firstExistingFile([]string{
			filepath.Join(localApp, "Programs", "Microsoft VS Code", "Code.exe"),
			filepath.Join(pf, "Microsoft VS Code", "Code.exe"),
			filepath.Join(pf86, "Microsoft VS Code", "Code.exe"),
			filepath.Join(localApp, "Programs", "Microsoft VS Code Insiders", "Code - Insiders.exe"),
		}); p != "" {
			return p
		}
		if sc, err := DetectPreferredAppShortcut([]string{"visual studio code"}); err == nil && strings.HasSuffix(strings.ToLower(sc.TargetPath), ".exe") {
			if ExecutableExists(sc.TargetPath) {
				return sc.TargetPath
			}
		}
		return ""
	case "claude_desktop":
		candidates := []string{
			filepath.Join(localApp, "AnthropicClaude", "claude.exe"),
			filepath.Join(localApp, "Programs", "Claude", "Claude.exe"),
			filepath.Join(pf, "Claude", "Claude.exe"),
		}
		if matches, err := filepath.Glob(filepath.Join(localApp, "AnthropicClaude", "app-*", "claude.exe")); err == nil && len(matches) > 0 {
			sort.Sort(sort.Reverse(sort.StringSlice(matches)))
			candidates = append([]string{matches[0]}, candidates...)
		}
		if p := firstExistingFile(candidates); p != "" {
			return p
		}
		if info, ok := DetectMSIXApp([]string{"Claude", "Anthropic.Claude"}); ok {
			if info.AliasPath != "" {
				return info.AliasPath
			}
			if info.PrimaryExePath != "" {
				return info.PrimaryExePath
			}
		}
		if sc, err := DetectPreferredAppShortcut([]string{"claude"}); err == nil && strings.HasSuffix(strings.ToLower(sc.TargetPath), ".exe") {
			if ExecutableExists(sc.TargetPath) {
				return sc.TargetPath
			}
		}
		return ""
	case "codex_desktop":
		candidates := []string{
			filepath.Join(localApp, "Programs", "Codex", "Codex.exe"),
			filepath.Join(localApp, "Programs", "OpenAI Codex", "Codex.exe"),
			filepath.Join(localApp, "OpenAI", "Codex", "Codex.exe"),
			filepath.Join(pf, "Codex", "Codex.exe"),
			filepath.Join(pf, "OpenAI Codex", "Codex.exe"),
		}
		if p := firstExistingFile(candidates); p != "" {
			return p
		}
		if info, ok := DetectMSIXApp([]string{"OpenAI.Codex"}); ok {
			if info.AliasPath != "" {
				return info.AliasPath
			}
			if info.PrimaryExePath != "" {
				return info.PrimaryExePath
			}
		}
		if sc, err := DetectPreferredAppShortcut([]string{"codex"}); err == nil && strings.HasSuffix(strings.ToLower(sc.TargetPath), ".exe") {
			if ExecutableExists(sc.TargetPath) {
				return sc.TargetPath
			}
		}
		return ""
	default:
		return ""
	}
}

func firstExistingFile(candidates []string) string {
	for _, p := range candidates {
		if ExecutableExists(p) {
			return p
		}
	}
	return ""
}
