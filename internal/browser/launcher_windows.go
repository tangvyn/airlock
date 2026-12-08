// Package browser locates and launches an isolated OAuth login browser tracked by the isolation engine.
package browser

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"airlock/internal/logger"
	"airlock/internal/process"
	"golang.org/x/sys/windows/registry"
)

const DefaultOAuthURL = "https://accounts.google.com"

// BrowserOption represents an installed browser detected on the system.
type BrowserOption struct {
	Name string `json:"name"`
	Path string `json:"path"`
}

// IsolationRole identifies isolated browser processes in the tracker and routing table.
const IsolationRole = "oauth-browser"

var knownBrowsers = []struct {
	exe  string
	name string
}{
	{exe: "msedge.exe", name: "Microsoft Edge"},
	{exe: "chrome.exe", name: "Google Chrome"},
	{exe: "brave.exe", name: "Brave"},
	{exe: "vivaldi.exe", name: "Vivaldi"},
	{exe: "opera.exe", name: "Opera"},
	{exe: "chromium.exe", name: "Chromium"},
	{exe: "firefox.exe", name: "Mozilla Firefox"},
}

// BrowserDisplayName maps an executable path to a human-readable browser name.
func BrowserDisplayName(exePath string) string {
	base := strings.ToLower(filepath.Base(strings.TrimSpace(exePath)))
	for _, b := range knownBrowsers {
		if base == b.exe {
			return b.name
		}
	}
	if base == "" || base == "." {
		return "自定义浏览器"
	}
	return strings.TrimSuffix(filepath.Base(exePath), filepath.Ext(exePath))
}

// ListInstalledBrowsers discovers installed browsers on Windows without duplicates.
func ListInstalledBrowsers() []BrowserOption {
	seen := make(map[string]bool)
	var out []BrowserOption

	addIfValid := func(rawPath, displayName string) {
		p := strings.Trim(strings.TrimSpace(rawPath), `"`)
		if p == "" {
			return
		}
		norm := strings.ToLower(filepath.Clean(p))
		if seen[norm] {
			return
		}
		if info, err := os.Stat(p); err == nil && !info.IsDir() {
			seen[norm] = true
			if displayName == "" {
				displayName = BrowserDisplayName(p)
			}
			out = append(out, BrowserOption{Name: displayName, Path: p})
		}
	}

	// 1. Query App Paths registry
	for _, item := range knownBrowsers {
		sub := `SOFTWARE\Microsoft\Windows\CurrentVersion\App Paths\` + item.exe
		for _, root := range []registry.Key{registry.LOCAL_MACHINE, registry.CURRENT_USER} {
			if k, err := registry.OpenKey(root, sub, registry.QUERY_VALUE); err == nil {
				val, _, errVal := k.GetStringValue("")
				k.Close()
				if errVal == nil {
					addIfValid(val, item.name)
				}
			}
		}
	}

	// 2. Fallback to standard installation paths
	pf86 := os.Getenv("ProgramFiles(x86)")
	pf := os.Getenv("ProgramFiles")
	local := os.Getenv("LOCALAPPDATA")

	fallbacks := []struct {
		path string
		name string
	}{
		{filepath.Join(pf86, "Microsoft", "Edge", "Application", "msedge.exe"), "Microsoft Edge"},
		{filepath.Join(pf, "Microsoft", "Edge", "Application", "msedge.exe"), "Microsoft Edge"},
		{filepath.Join(pf, "Google", "Chrome", "Application", "chrome.exe"), "Google Chrome"},
		{filepath.Join(pf86, "Google", "Chrome", "Application", "chrome.exe"), "Google Chrome"},
		{filepath.Join(local, "Google", "Chrome", "Application", "chrome.exe"), "Google Chrome"},
		{filepath.Join(pf, "BraveSoftware", "Brave-Browser", "Application", "brave.exe"), "Brave"},
		{filepath.Join(local, "BraveSoftware", "Brave-Browser", "Application", "brave.exe"), "Brave"},
		{filepath.Join(local, "Vivaldi", "Application", "vivaldi.exe"), "Vivaldi"},
		{filepath.Join(pf, "Vivaldi", "Application", "vivaldi.exe"), "Vivaldi"},
		{filepath.Join(pf, "Mozilla Firefox", "firefox.exe"), "Mozilla Firefox"},
		{filepath.Join(pf86, "Mozilla Firefox", "firefox.exe"), "Mozilla Firefox"},
	}
	for _, fb := range fallbacks {
		addIfValid(fb.path, fb.name)
	}
	return out
}

// DetectBrowserPath locates the default available browser (preferring Edge/Chrome).
func DetectBrowserPath() (exePath string, displayName string) {
	list := ListInstalledBrowsers()
	if len(list) == 0 {
		return "", ""
	}
	return list[0].Path, list[0].Name
}

// DetectEffectiveBrowser resolves customPath if configured, or auto-detects the default browser.
func DetectEffectiveBrowser(customPath string) (exePath string, displayName string) {
	trimmed := strings.TrimSpace(customPath)
	if trimmed != "" {
		return trimmed, BrowserDisplayName(trimmed)
	}
	return DetectBrowserPath()
}

// ProfileDirForBrowser isolates temporary profile storage per browser executable
// so switching between Edge, Chrome, Brave, or Firefox never corrupts profile files.
func ProfileDirForBrowser(runtimeDir, exePath string) string {
	base := strings.ToLower(strings.TrimSuffix(filepath.Base(strings.TrimSpace(exePath)), filepath.Ext(exePath)))
	var slug strings.Builder
	for _, r := range base {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			slug.WriteRune(r)
		}
	}
	name := slug.String()
	if name == "" {
		name = "custom"
	}
	return filepath.Join(runtimeDir, "oauth-browser-profile-"+name)
}

func isFirefoxExecutable(exePath string) bool {
	return strings.EqualFold(filepath.Base(strings.TrimSpace(exePath)), "firefox.exe")
}

// LaunchIsolatedBrowser launches the selected (or auto-detected) browser with an isolated
// per-browser user-data-dir, proxy isolation, and CREATE_SUSPENDED PID injection into tracker.
func LaunchIsolatedBrowser(mixedPort int, runtimeDir, startURL, customBrowserPath string, tracker *process.Tracker, log *logger.Logger) (uint32, string, error) {
	custom := strings.TrimSpace(customBrowserPath)
	var exePath, name string
	if custom != "" {
		info, err := os.Stat(custom)
		if err != nil || info.IsDir() {
			return 0, BrowserDisplayName(custom), fmt.Errorf("指定的自定义浏览器路径无效或不存在: %s", custom)
		}
		exePath = custom
		name = BrowserDisplayName(custom)
	} else {
		exePath, name = DetectBrowserPath()
		if exePath == "" {
			return 0, "", errors.New("未在本机检测到 Edge / Chrome 等浏览器，请在「设置 → 应用与系统」手动选择浏览器路径")
		}
	}

	targetURL := strings.TrimSpace(startURL)
	if targetURL == "" {
		targetURL = DefaultOAuthURL
	}
	profileDir := ProfileDirForBrowser(runtimeDir, exePath)

	var pid uint32
	var err error
	if isFirefoxExecutable(exePath) {
		if mkErr := os.MkdirAll(profileDir, 0o700); mkErr != nil {
			return 0, name, fmt.Errorf("创建浏览器临时配置目录失败: %w", mkErr)
		}
		pid, err = process.LaunchIsolated(process.LaunchOptions{
			ExePath:           exePath,
			MixedPort:         mixedPort,
			SkipChromiumFlags: true,
			ExtraArgs: []string{
				"-no-remote",
				"-profile",
				profileDir,
				"-new-window",
				targetURL,
			},
			Role: IsolationRole,
			Log:  log,
		}, tracker)
	} else {
		pid, err = process.LaunchIsolated(process.LaunchOptions{
			ExePath:             exePath,
			MixedPort:           mixedPort,
			UseIsolatedDataDir:  true,
			IsolatedDataDirPath: profileDir,
			ExtraArgs: []string{
				"--no-first-run",
				"--no-default-browser-check",
				"--new-window",
				targetURL,
			},
			Role: IsolationRole,
			Log:  log,
		}, tracker)
	}

	if err != nil {
		return 0, name, err
	}
	return pid, name, nil
}
