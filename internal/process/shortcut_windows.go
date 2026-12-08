package process

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"

	"golang.org/x/sys/windows"
)

// ShortcutInfo describes the resolved target and arguments of a Windows .lnk shortcut.
type ShortcutInfo struct {
	ShortcutPath     string `json:"shortcutPath"`
	TargetPath       string `json:"targetPath"`
	Arguments        string `json:"arguments"`
	WorkingDirectory string `json:"workingDirectory,omitempty"`
}

// ReadWindowsShortcut reads TargetPath, Arguments, and WorkingDirectory from a .lnk file.
func ReadWindowsShortcut(lnkPath string) (ShortcutInfo, error) {
	clean := strings.TrimSpace(lnkPath)
	if clean == "" {
		return ShortcutInfo{}, errors.New("快捷方式路径为空")
	}
	info, err := os.Stat(clean)
	if err != nil || info.IsDir() {
		return ShortcutInfo{}, fmt.Errorf("快捷方式文件不存在: %s", clean)
	}

	psScript := `$OutputEncoding = [System.Text.Encoding]::UTF8; ` +
		`[Console]::OutputEncoding = [System.Text.Encoding]::UTF8; ` +
		`$ws = New-Object -ComObject WScript.Shell; ` +
		`$sc = $ws.CreateShortcut($env:AIRLOCK_LNK_PATH); ` +
		`[PSCustomObject]@{ targetPath = $sc.TargetPath; arguments = $sc.Arguments; workingDirectory = $sc.WorkingDirectory } | ConvertTo-Json -Compress`

	systemDir, err := windows.GetSystemDirectory()
	if err != nil {
		return ShortcutInfo{}, err
	}
	shellPath := filepath.Join(systemDir, "WindowsPowerShell", "v1.0", "powershell.exe")
	cmd := exec.Command(shellPath, "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-Command", psScript)
	cmd.Env = append(os.Environ(), "AIRLOCK_LNK_PATH="+clean)
	cmd.SysProcAttr = &windows.SysProcAttr{
		HideWindow:    true,
		CreationFlags: windows.CREATE_NO_WINDOW,
	}
	out, err := cmd.CombinedOutput()
	if err != nil {
		return ShortcutInfo{}, fmt.Errorf("读取快捷方式失败: %w (%s)", err, strings.TrimSpace(string(out)))
	}

	var parsed struct {
		TargetPath       string `json:"targetPath"`
		Arguments        string `json:"arguments"`
		WorkingDirectory string `json:"workingDirectory"`
	}
	trimmed := strings.TrimSpace(string(out))
	if err := json.Unmarshal([]byte(trimmed), &parsed); err != nil {
		return ShortcutInfo{}, fmt.Errorf("解析快捷方式输出失败: %w", err)
	}

	return ShortcutInfo{
		ShortcutPath:     clean,
		TargetPath:       strings.TrimSpace(parsed.TargetPath),
		Arguments:        strings.TrimSpace(parsed.Arguments),
		WorkingDirectory: strings.TrimSpace(parsed.WorkingDirectory),
	}, nil
}

// DiscoverAppShortcuts scans Desktop and Start Menu folders (up to depth 2)
// for .lnk shortcuts matching any keyword, prioritizing entries with custom launch arguments.
func DiscoverAppShortcuts(keywords []string) ([]ShortcutInfo, error) {
	var cleanKeywords []string
	for _, kw := range keywords {
		k := strings.ToLower(strings.TrimSpace(kw))
		if k != "" {
			cleanKeywords = append(cleanKeywords, k)
		}
	}

	type rootDir struct {
		path      string
		isDesktop bool
	}
	var roots []rootDir

	if d, err := windows.KnownFolderPath(windows.FOLDERID_Desktop, 0); err == nil && d != "" {
		roots = append(roots, rootDir{path: d, isDesktop: true})
	} else if home, err := os.UserHomeDir(); err == nil {
		roots = append(roots, rootDir{path: filepath.Join(home, "Desktop"), isDesktop: true})
	}
	if pd, err := windows.KnownFolderPath(windows.FOLDERID_PublicDesktop, 0); err == nil && pd != "" {
		roots = append(roots, rootDir{path: pd, isDesktop: true})
	}
	if appData := os.Getenv("APPDATA"); appData != "" {
		roots = append(roots, rootDir{
			path: filepath.Join(appData, "Microsoft", "Windows", "Start Menu", "Programs"),
		})
	}
	if progData := os.Getenv("ProgramData"); progData != "" {
		roots = append(roots, rootDir{
			path: filepath.Join(progData, "Microsoft", "Windows", "Start Menu", "Programs"),
		})
	}

	type scored struct {
		info      ShortcutInfo
		isDesktop bool
	}
	seenPaths := make(map[string]bool)
	var found []scored

	for _, r := range roots {
		if _, err := os.Stat(r.path); err != nil {
			continue
		}
		baseDepth := strings.Count(filepath.Clean(r.path), string(filepath.Separator))
		_ = filepath.WalkDir(r.path, func(p string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return nil
			}
			curDepth := strings.Count(filepath.Clean(p), string(filepath.Separator)) - baseDepth
			if d.IsDir() {
				if curDepth >= 2 {
					return fs.SkipDir
				}
				return nil
			}
			lowerName := strings.ToLower(d.Name())
			if !strings.HasSuffix(lowerName, ".lnk") || strings.Contains(lowerName, "airlock") {
				return nil
			}
			if len(cleanKeywords) > 0 {
				matched := false
				for _, kw := range cleanKeywords {
					if strings.Contains(lowerName, kw) {
						matched = true
						break
					}
				}
				if !matched {
					return nil
				}
			}
			norm := strings.ToLower(filepath.Clean(p))
			if seenPaths[norm] {
				return nil
			}
			seenPaths[norm] = true

			sc, err := ReadWindowsShortcut(p)
			if err != nil || sc.TargetPath == "" {
				return nil
			}
			found = append(found, scored{info: sc, isDesktop: r.isDesktop})
			return nil
		})
	}

	sort.SliceStable(found, func(i, j int) bool {
		hasArgsI := strings.TrimSpace(found[i].info.Arguments) != ""
		hasArgsJ := strings.TrimSpace(found[j].info.Arguments) != ""
		if hasArgsI != hasArgsJ {
			return hasArgsI
		}
		if found[i].isDesktop != found[j].isDesktop {
			return found[i].isDesktop
		}
		return found[i].info.ShortcutPath < found[j].info.ShortcutPath
	})

	out := make([]ShortcutInfo, 0, len(found))
	for _, s := range found {
		out = append(out, s.info)
	}
	return out, nil
}

// DetectPreferredAppShortcut returns the highest-priority shortcut matching keywords.
func DetectPreferredAppShortcut(keywords []string) (ShortcutInfo, error) {
	list, err := DiscoverAppShortcuts(keywords)
	if err != nil {
		return ShortcutInfo{}, err
	}
	if len(list) == 0 {
		return ShortcutInfo{}, errors.New("未在桌面或开始菜单检测到对应快捷方式，请使用「选择 .lnk 文件」手动选取")
	}
	return list[0], nil
}

// DiscoverAntigravityShortcuts scans Desktop and Start Menu folders (up to depth 2)
// for Antigravity*.lnk shortcuts, prioritizing entries that have custom launch arguments.
func DiscoverAntigravityShortcuts() ([]ShortcutInfo, error) {
	return DiscoverAppShortcuts([]string{"antigravity"})
}

// DetectPreferredAntigravityShortcut returns the highest-priority Antigravity shortcut found on the system.
func DetectPreferredAntigravityShortcut() (ShortcutInfo, error) {
	return DetectPreferredAppShortcut([]string{"antigravity"})
}
