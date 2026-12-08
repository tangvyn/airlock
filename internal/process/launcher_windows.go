package process

import (
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"unicode/utf16"
	"unsafe"

	"airlock/internal/config"
	"airlock/internal/logger"
	"golang.org/x/sys/windows"
)

const (
	logonWithProfile     = 0x00000001
	maximumAllowedAccess = 0x02000000
)

var (
	modAdvapi32                 = windows.NewLazySystemDLL("advapi32.dll")
	modUser32                   = windows.NewLazySystemDLL("user32.dll")
	procCreateProcessWithTokenW = modAdvapi32.NewProc("CreateProcessWithTokenW")
	procGetShellWindow          = modUser32.NewProc("GetShellWindow")
	procGetWindowThreadProcID   = modUser32.NewProc("GetWindowThreadProcessId")
)

// LaunchOptions configures launching an isolated Electron app, CLI terminal, or native executable.
type LaunchOptions struct {
	Kind                config.AppKind
	AppName             string
	ExitSummary         string
	ExePath             string
	MixedPort           int
	UseIsolatedDataDir  bool
	IsolatedDataDirPath string
	SkipChromiumFlags   bool
	ExtraArgs           []string
	WorkDir             string
	StartupCommand      string
	Role                string
	Log                 *logger.Logger
}

// DetectAntigravityPath probes standard Windows installation paths for Antigravity.exe.
func DetectAntigravityPath() string {
	localAppData := os.Getenv("LOCALAPPDATA")
	programFiles := os.Getenv("ProgramFiles")
	programFilesX86 := os.Getenv("ProgramFiles(x86)")

	candidates := []string{
		filepath.Join(localAppData, "Programs", "Antigravity", "Antigravity.exe"),
		filepath.Join(programFiles, "Antigravity", "Antigravity.exe"),
		filepath.Join(programFilesX86, "Antigravity", "Antigravity.exe"),
	}
	for _, p := range candidates {
		if strings.TrimSpace(p) == "" {
			continue
		}
		if info, err := os.Stat(p); err == nil && !info.IsDir() {
			return p
		}
	}
	return ""
}

// DetectUntrackedApp scans live processes for instances matching targetExePath
// (and its resolved MSIX package primary executable, if applicable) that are NOT
// currently inside tracker's isolation set (single-instance conflict check).
func DetectUntrackedApp(tracker *Tracker, targetExePath string) ([]ProcessBrief, error) {
	matches, err := findUntrackedApp(tracker, targetExePath)
	if err != nil {
		return nil, err
	}
	conflicts := make([]ProcessBrief, 0, len(matches))
	for _, e := range matches {
		conflicts = append(conflicts, ProcessBrief{
			PID:       e.PID,
			ParentPID: e.ParentPID,
			ExeName:   e.ExeName,
			ExePath:   e.ExePath,
		})
	}
	return conflicts, nil
}

func findUntrackedApp(tracker *Tracker, targetExePath string) ([]SnapshotEntry, error) {
	cleanTarget := strings.TrimSpace(targetExePath)
	if cleanTarget == "" {
		return nil, nil
	}
	entries, err := TakeSnapshot()
	if err != nil {
		return nil, err
	}
	targetName := strings.ToLower(filepath.Base(cleanTarget))
	msixInfo, isMSIX := ResolveMSIXPackageInfo(cleanTarget)
	primaryName := ""
	pkgRootNorm := ""
	if isMSIX && msixInfo.PrimaryExePath != "" {
		primaryName = strings.ToLower(filepath.Base(msixInfo.PrimaryExePath))
		pkgRootNorm = normalizeDirPrefix(msixInfo.PackageRoot)
	}

	var conflicts []SnapshotEntry
	for _, e := range entries {
		matched := strings.EqualFold(e.ExeName, targetName)
		if matched && filepath.IsAbs(cleanTarget) && e.ExePath != "" {
			matched = strings.EqualFold(filepath.Clean(e.ExePath), filepath.Clean(cleanTarget))
		}
		if !matched && primaryName != "" && strings.EqualFold(e.ExeName, primaryName) {
			if pkgRootNorm == "" || e.ExePath == "" || hasInstallDirPrefix(e.ExePath, pkgRootNorm) {
				matched = true
			}
		}
		if !matched {
			continue
		}
		if tracker != nil && (tracker.IsTracked(e.PID) || tracker.IsExcluded(e.PID)) {
			continue
		}
		conflicts = append(conflicts, e)
	}
	return conflicts, nil
}

// DetectUntrackedAntigravity is a backward-compatible wrapper for DetectUntrackedApp.
func DetectUntrackedAntigravity(tracker *Tracker, targetExePath string) ([]ProcessBrief, error) {
	if strings.TrimSpace(targetExePath) == "" {
		targetExePath = "Antigravity.exe"
	}
	return DetectUntrackedApp(tracker, targetExePath)
}

// TerminateProcesses closes only the process instances identified by the supplied snapshot.
func TerminateProcesses(tracked []TrackedProcess) error {
	var result error
	for _, proc := range tracked {
		result = errors.Join(result, terminateProcess(proc.PID, proc.CreateTime))
	}
	return result
}

// TerminateAppConflicts revalidates the selected PIDs against the application's current conflicts.
func TerminateAppConflicts(tracker *Tracker, exePath string, confirmedPIDs []uint32) error {
	matches, err := findUntrackedApp(tracker, exePath)
	if err != nil {
		return err
	}
	confirmed := make(map[uint32]bool, len(confirmedPIDs))
	for _, pid := range confirmedPIDs {
		confirmed[pid] = true
	}
	var result error
	for _, match := range matches {
		if confirmed[match.PID] {
			result = errors.Join(result, terminateProcess(match.PID, match.CreateTime))
		}
	}
	return result
}

func terminateProcess(pid uint32, created uint64) error {
	if pid == 0 || created == 0 {
		return fmt.Errorf("无法确认进程身份 (PID=%d)", pid)
	}
	rights := uint32(windows.PROCESS_TERMINATE | windows.SYNCHRONIZE | windows.PROCESS_QUERY_LIMITED_INFORMATION)
	h, err := windows.OpenProcess(rights, false, pid)
	if errors.Is(err, windows.ERROR_INVALID_PARAMETER) {
		return nil // The process has already exited.
	}
	if err != nil {
		return fmt.Errorf("无法打开进程 %d: %w", pid, err)
	}
	defer windows.CloseHandle(h)

	var creation, exit, kernel, user windows.Filetime
	if err := windows.GetProcessTimes(h, &creation, &exit, &kernel, &user); err != nil {
		return fmt.Errorf("无法验证进程 %d: %w", pid, err)
	}
	if created != uint64(creation.HighDateTime)<<32|uint64(creation.LowDateTime) || exit != (windows.Filetime{}) {
		return nil
	}
	if err := windows.TerminateProcess(h, 1); err != nil {
		return fmt.Errorf("无法关闭进程 %d: %w", pid, err)
	}
	waitResult, err := windows.WaitForSingleObject(h, 3000)
	if err != nil {
		return fmt.Errorf("等待进程 %d 退出失败: %w", pid, err)
	}
	if waitResult != windows.WAIT_OBJECT_0 {
		return fmt.Errorf("等待进程 %d 退出超时", pid)
	}
	return nil
}

func effectiveAppKind(opts LaunchOptions) config.AppKind {
	if config.IsValidAppKind(opts.Kind) {
		return opts.Kind
	}
	if opts.SkipChromiumFlags {
		return config.AppKindGenericExe
	}
	return config.AppKindElectron
}

func escapePowerShellSingleQuoted(s string) string {
	s = strings.ReplaceAll(s, "\r", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	return strings.ReplaceAll(s, "'", "''")
}

// BuildTerminalInitScript builds a newline-separated PowerShell bootstrap script for cli_terminal.
// The user's StartupCommand is placed verbatim on its own line without extra outer quoting.
func BuildTerminalInitScript(appName, exitSummary, startupCommand string, mixedPort int) string {
	titleLabel := strings.TrimSpace(appName)
	if titleLabel == "" {
		titleLabel = "隔离终端"
	}
	lines := []string{
		fmt.Sprintf("$Host.UI.RawUI.WindowTitle = '[Airlock 隔离] %s'", escapePowerShellSingleQuoted(titleLabel)),
	}
	summary := strings.TrimSpace(exitSummary)
	if summary != "" {
		lines = append(lines, fmt.Sprintf("Write-Host '[Airlock] 隔离终端已就绪 · %s (本地代理 127.0.0.1:%d)' -ForegroundColor Green", escapePowerShellSingleQuoted(summary), mixedPort))
	} else {
		lines = append(lines, fmt.Sprintf("Write-Host '[Airlock] 隔离终端已就绪 · 本地代理 127.0.0.1:%d' -ForegroundColor Green", mixedPort))
	}
	lines = append(lines, "Write-Host '[Airlock] 当前终端及所有子进程已受 WinDivert 静态 ISP 保护，禁止直连泄漏' -ForegroundColor DarkGray")

	if cmd := strings.TrimSpace(startupCommand); cmd != "" {
		lines = append(lines, cmd)
	}
	return strings.Join(lines, "\n")
}

// EncodePowerShellCommand encodes a PowerShell script as UTF-16LE Base64 for -EncodedCommand.
func EncodePowerShellCommand(script string) string {
	runes := utf16.Encode([]rune(script))
	raw := make([]byte, len(runes)*2)
	for i, r := range runes {
		binary.LittleEndian.PutUint16(raw[i*2:], r)
	}
	return base64.StdEncoding.EncodeToString(raw)
}

// BuildLaunchArgs constructs launch arguments according to AppKind.
// Only electron launches receive Chromium proxy/resolver/QUIC flags;
// cli_terminal and generic_exe NEVER receive Chromium flags.
func BuildLaunchArgs(opts LaunchOptions) []string {
	switch effectiveAppKind(opts) {
	case config.AppKindElectron:
		args := []string{
			fmt.Sprintf("--proxy-server=socks5://127.0.0.1:%d", opts.MixedPort),
			"--host-resolver-rules=MAP * ~NOTFOUND , EXCLUDE localhost , EXCLUDE 127.0.0.1",
			"--disable-quic",
		}
		if opts.UseIsolatedDataDir && strings.TrimSpace(opts.IsolatedDataDirPath) != "" {
			args = append(args, "--user-data-dir="+strings.TrimSpace(opts.IsolatedDataDirPath))
		}
		for _, extra := range FilterConflictingExtraArgs(opts.ExtraArgs, opts.UseIsolatedDataDir) {
			args = append(args, extra)
		}
		return args
	case config.AppKindCLITerminal:
		var args []string
		for _, extra := range opts.ExtraArgs {
			if strings.TrimSpace(extra) != "" {
				args = append(args, extra)
			}
		}
		script := BuildTerminalInitScript(opts.AppName, opts.ExitSummary, opts.StartupCommand, opts.MixedPort)
		args = append(args, "-NoExit", "-EncodedCommand", EncodePowerShellCommand(script))
		return args
	default:
		// config.AppKindGenericExe
		var args []string
		for _, extra := range opts.ExtraArgs {
			if strings.TrimSpace(extra) != "" {
				args = append(args, extra)
			}
		}
		return args
	}
}

// BuildIsolatedEnv returns a child environment block with HTTP/HTTPS/ALL(socks5h)/NO_PROXY set.
func BuildIsolatedEnv(baseEnv []string, mixedPort int) []string {
	overrides := map[string]string{
		"HTTP_PROXY":  fmt.Sprintf("http://127.0.0.1:%d", mixedPort),
		"HTTPS_PROXY": fmt.Sprintf("http://127.0.0.1:%d", mixedPort),
		"ALL_PROXY":   fmt.Sprintf("socks5h://127.0.0.1:%d", mixedPort),
		"NO_PROXY":    "localhost,127.0.0.1,::1",
	}
	out := make([]string, 0, len(baseEnv)+len(overrides))
	for _, kv := range baseEnv {
		idx := strings.IndexByte(kv, '=')
		if idx <= 0 {
			continue
		}
		keyUpper := strings.ToUpper(kv[:idx])
		if _, isOverride := overrides[keyUpper]; isOverride {
			continue
		}
		out = append(out, kv)
	}
	for k, v := range overrides {
		out = append(out, k+"="+v)
	}
	// Windows CreateProcessW / CreateProcessWithTokenW requires lpEnvironment sorted
	// case-insensitively in ascending order by variable name.
	sort.Slice(out, func(i, j int) bool {
		return envKeyUpper(out[i]) < envKeyUpper(out[j])
	})
	return out
}

func envKeyUpper(kv string) string {
	if idx := strings.IndexByte(kv, '='); idx >= 0 {
		return strings.ToUpper(kv[:idx])
	}
	return strings.ToUpper(kv)
}

// LaunchIsolated spawns an isolated executable in CREATE_SUSPENDED state, registers its PID
// in tracker before its first packet can leave, and then resumes the main thread.
func LaunchIsolated(opts LaunchOptions, tracker *Tracker) (uint32, error) {
	exePath := strings.TrimSpace(opts.ExePath)
	if exePath == "" {
		return 0, errors.New("可执行文件路径为空")
	}
	if !ExecutableExists(exePath) {
		return 0, fmt.Errorf("可执行文件不可访问: %s", exePath)
	}
	if opts.MixedPort <= 0 {
		return 0, errors.New("本地代理端口未就绪")
	}

	kind := effectiveAppKind(opts)
	msixInfo, isMSIX := ResolveMSIXPackageInfo(exePath)
	if kind == config.AppKindElectron && opts.UseIsolatedDataDir && strings.TrimSpace(opts.IsolatedDataDirPath) != "" {
		if err := os.MkdirAll(opts.IsolatedDataDirPath, 0o700); err != nil {
			return 0, fmt.Errorf("创建独立数据目录失败: %w", err)
		}
	}

	args := BuildLaunchArgs(opts)
	cmdLineParts := make([]string, 0, 1+len(args))
	cmdLineParts = append(cmdLineParts, syscall.EscapeArg(exePath))
	for _, a := range args {
		cmdLineParts = append(cmdLineParts, syscall.EscapeArg(a))
	}
	cmdLine := strings.Join(cmdLineParts, " ")

	workDir := resolveLaunchWorkDir(kind, exePath, isMSIX, opts.WorkDir, opts.Log)

	exePtr, err := windows.UTF16PtrFromString(exePath)
	if err != nil {
		return 0, err
	}
	cmdPtr, err := windows.UTF16PtrFromString(cmdLine)
	if err != nil {
		return 0, err
	}
	workDirPtr, err := windows.UTF16PtrFromString(workDir)
	if err != nil {
		return 0, err
	}

	envSlice := BuildIsolatedEnv(os.Environ(), opts.MixedPort)
	envBlock := buildUTF16EnvBlock(envSlice)

	var si windows.StartupInfo
	si.Cb = uint32(unsafe.Sizeof(si))
	var pi windows.ProcessInformation

	flags := uint32(windows.CREATE_SUSPENDED | windows.CREATE_UNICODE_ENVIRONMENT)
	if kind == config.AppKindCLITerminal {
		flags |= windows.CREATE_NEW_CONSOLE
	}
	if err := createProcessAsDesktopUser(exePtr, cmdPtr, &envBlock[0], workDirPtr, flags, &si, &pi); err != nil {
		return 0, fmt.Errorf("无法以桌面用户权限启动受控进程: %w", err)
	}
	defer windows.CloseHandle(pi.Thread)
	defer windows.CloseHandle(pi.Process)

	role := opts.Role
	if role == "" {
		role = "app"
	}

	var createTime uint64
	var ct, et, kt, ut windows.Filetime
	if err := windows.GetProcessTimes(pi.Process, &ct, &et, &kt, &ut); err == nil {
		createTime = (uint64(ct.HighDateTime) << 32) | uint64(ct.LowDateTime)
	}

	if tracker != nil {
		if (kind == config.AppKindElectron || kind == config.AppKindGenericExe) && role != "oauth-browser" {
			installDir := filepath.Dir(exePath)
			if isMSIX && msixInfo.PackageRoot != "" {
				installDir = msixInfo.PackageRoot
			}
			tracker.AddInstallDir(role, installDir)
		}
		tracker.AddRootPID(pi.ProcessId, role, exePath, createTime)
	}

	if _, err := windows.ResumeThread(pi.Thread); err != nil {
		_ = windows.TerminateProcess(pi.Process, 1)
		return 0, fmt.Errorf("恢复隔离进程主线程失败: %w", err)
	}

	if tracker != nil {
		tracker.TriggerRefresh()
	}
	return pi.ProcessId, nil
}

func resolveLaunchWorkDir(kind config.AppKind, exePath string, isMSIX bool, configured string, log *logger.Logger) string {
	fallback := filepath.Dir(exePath)
	if kind == config.AppKindCLITerminal || isMSIX {
		if home, err := os.UserHomeDir(); err == nil && strings.TrimSpace(home) != "" {
			if info, statErr := os.Stat(home); statErr == nil && info.IsDir() {
				fallback = home
			}
		}
	}

	trimmed := strings.TrimSpace(configured)
	if trimmed == "" {
		return fallback
	}
	clean := filepath.Clean(trimmed)
	info, err := os.Stat(clean)
	if err != nil || !info.IsDir() {
		if log != nil {
			log.Warn("process", "配置的工作目录不可用 (%s)，已自动回落到 %s", trimmed, fallback)
		}
		return fallback
	}
	return clean
}

func buildUTF16EnvBlock(env []string) []uint16 {
	var block []uint16
	for _, entry := range env {
		block = append(block, utf16.Encode([]rune(entry))...)
		block = append(block, 0)
	}
	block = append(block, 0)
	return block
}

func createProcessAsDesktopUser(
	exePtr *uint16,
	cmdPtr *uint16,
	envPtr *uint16,
	workDirPtr *uint16,
	flags uint32,
	si *windows.StartupInfo,
	pi *windows.ProcessInformation,
) error {
	enableImpersonatePrivilege()

	shellPID := findDesktopShellPID()
	if shellPID == 0 {
		return errors.New("未找到交互式桌面 explorer.exe 进程")
	}

	hProc, err := windows.OpenProcess(windows.PROCESS_QUERY_INFORMATION, false, shellPID)
	if err != nil {
		hProc, err = windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, shellPID)
		if err != nil {
			return fmt.Errorf("打开 explorer.exe 失败: %w", err)
		}
	}
	defer windows.CloseHandle(hProc)

	var shellToken windows.Token
	if err := windows.OpenProcessToken(hProc, windows.TOKEN_DUPLICATE, &shellToken); err != nil {
		return fmt.Errorf("OpenProcessToken 失败: %w", err)
	}
	defer shellToken.Close()

	var primaryToken windows.Token
	if err := windows.DuplicateTokenEx(
		shellToken,
		maximumAllowedAccess,
		nil,
		windows.SecurityImpersonation,
		windows.TokenPrimary,
		&primaryToken,
	); err != nil {
		return fmt.Errorf("DuplicateTokenEx 失败: %w", err)
	}
	defer primaryToken.Close()
	var elevation, returned uint32
	if err := windows.GetTokenInformation(primaryToken, windows.TokenElevation, (*byte)(unsafe.Pointer(&elevation)), uint32(unsafe.Sizeof(elevation)), &returned); err != nil {
		return fmt.Errorf("无法确认桌面令牌权限: %w", err)
	}
	if elevation != 0 {
		return errors.New("交互式桌面令牌具有管理员权限，无法降权启动")
	}

	r1, _, callErr := procCreateProcessWithTokenW.Call(
		uintptr(primaryToken),
		uintptr(logonWithProfile),
		uintptr(unsafe.Pointer(exePtr)),
		uintptr(unsafe.Pointer(cmdPtr)),
		uintptr(flags),
		uintptr(unsafe.Pointer(envPtr)),
		uintptr(unsafe.Pointer(workDirPtr)),
		uintptr(unsafe.Pointer(si)),
		uintptr(unsafe.Pointer(pi)),
	)
	if r1 == 0 {
		return fmt.Errorf("CreateProcessWithTokenW 失败: %w", callErr)
	}
	return nil
}

func enableImpersonatePrivilege() {
	var curToken windows.Token
	if err := windows.OpenProcessToken(windows.CurrentProcess(), windows.TOKEN_ADJUST_PRIVILEGES|windows.TOKEN_QUERY, &curToken); err != nil {
		return
	}
	defer curToken.Close()

	privName, err := windows.UTF16PtrFromString("SeImpersonatePrivilege")
	if err != nil {
		return
	}
	var luid windows.LUID
	if err := windows.LookupPrivilegeValue(nil, privName, &luid); err != nil {
		return
	}
	tp := windows.Tokenprivileges{
		PrivilegeCount: 1,
		Privileges: [1]windows.LUIDAndAttributes{
			{
				Luid:       luid,
				Attributes: windows.SE_PRIVILEGE_ENABLED,
			},
		},
	}
	_ = windows.AdjustTokenPrivileges(curToken, false, &tp, 0, nil, nil)
}

func findDesktopShellPID() uint32 {
	hwnd, _, _ := procGetShellWindow.Call()
	if hwnd != 0 {
		var pid uint32
		procGetWindowThreadProcID.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
		if pid != 0 {
			return pid
		}
	}
	entries, err := TakeSnapshot()
	if err != nil {
		return 0
	}
	var currentSession uint32
	if err := windows.ProcessIdToSessionId(uint32(os.Getpid()), &currentSession); err != nil {
		return 0
	}
	windowsDir, err := windows.GetWindowsDirectory()
	if err != nil {
		return 0
	}
	explorerPath := filepath.Join(windowsDir, "explorer.exe")
	for _, e := range entries {
		var session uint32
		if e.PID != 0 && strings.EqualFold(e.ExePath, explorerPath) &&
			windows.ProcessIdToSessionId(e.PID, &session) == nil && session == currentSession {
			return e.PID
		}
	}
	return 0
}
