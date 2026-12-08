// Package uac manages Windows Task Scheduler elevated shortcuts without UAC prompts and standard desktop shortcuts.
package uac

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"unicode/utf16"

	"golang.org/x/sys/windows"
)

const (
	ElevatedTaskName     = "AirlockElevatedLaunch"
	ElevatedShortcutName = "Airlock (免UAC).lnk"
	StandardShortcutName = "Airlock.lnk"
)

// BuildTaskXML builds a Windows Task Scheduler 1.2 XML definition that runs with
// InteractiveToken + HighestAvailable, unlimited execution time, and battery-safe settings.
func BuildTaskXML(exePath string) string {
	var escapedExe bytes.Buffer
	_ = xml.EscapeText(&escapedExe, []byte(exePath))

	var escapedDir bytes.Buffer
	_ = xml.EscapeText(&escapedDir, []byte(filepath.Dir(exePath)))

	return fmt.Sprintf(`<?xml version="1.0" encoding="UTF-16"?>
<Task version="1.2" xmlns="http://schemas.microsoft.com/windows/2004/02/mit/task">
  <RegistrationInfo>
    <Description>Airlock - Antigravity Isolated Gateway (No-UAC Elevated Launch)</Description>
  </RegistrationInfo>
  <Triggers />
  <Principals>
    <Principal id="Author">
      <LogonType>InteractiveToken</LogonType>
      <RunLevel>HighestAvailable</RunLevel>
    </Principal>
  </Principals>
  <Settings>
    <MultipleInstancesPolicy>IgnoreNew</MultipleInstancesPolicy>
    <DisallowStartIfOnBatteries>false</DisallowStartIfOnBatteries>
    <StopIfGoingOnBatteries>false</StopIfGoingOnBatteries>
    <AllowHardTerminate>false</AllowHardTerminate>
    <StartWhenAvailable>false</StartWhenAvailable>
    <RunOnlyIfNetworkAvailable>false</RunOnlyIfNetworkAvailable>
    <IdleSettings>
      <StopOnIdleEnd>false</StopOnIdleEnd>
      <RestartOnIdle>false</RestartOnIdle>
    </IdleSettings>
    <AllowStartOnDemand>true</AllowStartOnDemand>
    <Enabled>true</Enabled>
    <Hidden>false</Hidden>
    <RunOnlyIfIdle>false</RunOnlyIfIdle>
    <WakeToRun>false</WakeToRun>
    <ExecutionTimeLimit>PT0S</ExecutionTimeLimit>
    <Priority>7</Priority>
  </Settings>
  <Actions Context="Author">
    <Exec>
      <Command>%s</Command>
      <WorkingDirectory>%s</WorkingDirectory>
    </Exec>
  </Actions>
</Task>
`, escapedExe.String(), escapedDir.String())
}

// IsElevatedTaskEnabled checks whether AirlockElevatedLaunch exists in Windows Task Scheduler.
func IsElevatedTaskEnabled() bool {
	systemDir, err := windows.GetSystemDirectory()
	if err != nil {
		return false
	}
	cmd := exec.Command(filepath.Join(systemDir, "schtasks.exe"), "/Query", "/TN", ElevatedTaskName)
	cmd.SysProcAttr = &windows.SysProcAttr{
		HideWindow:    true,
		CreationFlags: windows.CREATE_NO_WINDOW,
	}
	return cmd.Run() == nil
}

// EnableElevatedShortcut registers the no-UAC scheduled task using os.Executable()
// and creates the desktop shortcut pointing to schtasks /run /tn AirlockElevatedLaunch.
func EnableElevatedShortcut() (string, error) {
	exePath, err := os.Executable()
	if err != nil {
		return "", fmt.Errorf("定位当前可执行文件路径失败: %w", err)
	}
	exePath, _ = filepath.Abs(exePath)
	desktopDir, err := desktopDirectory()
	if err != nil {
		return "", err
	}
	systemDir, err := windows.GetSystemDirectory()
	if err != nil {
		return "", err
	}
	schtasksPath := filepath.Join(systemDir, "schtasks.exe")
	taskAlreadyExists := IsElevatedTaskEnabled()

	xmlContent := BuildTaskXML(exePath)
	tmpFile, err := os.CreateTemp("", "airlock-task-*.xml")
	if err != nil {
		return "", fmt.Errorf("创建临时计划任务 XML 失败: %w", err)
	}
	tmpPath := tmpFile.Name()
	_ = tmpFile.Close()
	defer os.Remove(tmpPath)

	if err := writeUTF16LEWithBOM(tmpPath, xmlContent); err != nil {
		return "", fmt.Errorf("写入计划任务 XML 失败: %w", err)
	}

	cmd := exec.Command(schtasksPath, "/Create", "/TN", ElevatedTaskName, "/XML", tmpPath, "/F")
	cmd.SysProcAttr = &windows.SysProcAttr{
		HideWindow:    true,
		CreationFlags: windows.CREATE_NO_WINDOW,
	}
	if out, err := cmd.CombinedOutput(); err != nil {
		return "", fmt.Errorf("注册免 UAC 计划任务失败（需管理员权限）: %w (%s)", err, strings.TrimSpace(string(out)))
	}

	lnkPath := filepath.Join(desktopDir, ElevatedShortcutName)
	args := fmt.Sprintf(`/run /tn "%s"`, ElevatedTaskName)
	if err := createShortcut(lnkPath, schtasksPath, args, exePath, filepath.Dir(exePath), 7); err != nil {
		if !taskAlreadyExists {
			err = errors.Join(err, DisableElevatedShortcut())
		}
		return "", fmt.Errorf("创建免 UAC 桌面快捷方式失败: %w", err)
	}
	return lnkPath, nil
}

// DisableElevatedShortcut removes the scheduled task and its desktop shortcut.
func DisableElevatedShortcut() error {
	systemDir, err := windows.GetSystemDirectory()
	if err != nil {
		return err
	}
	cmd := exec.Command(filepath.Join(systemDir, "schtasks.exe"), "/Delete", "/TN", ElevatedTaskName, "/F")
	cmd.SysProcAttr = &windows.SysProcAttr{
		HideWindow:    true,
		CreationFlags: windows.CREATE_NO_WINDOW,
	}
	if out, err := cmd.CombinedOutput(); err != nil && IsElevatedTaskEnabled() {
		return fmt.Errorf("删除免 UAC 计划任务失败: %w (%s)", err, strings.TrimSpace(string(out)))
	}

	desktopDir, err := desktopDirectory()
	if err != nil {
		return err
	}
	if err := os.Remove(filepath.Join(desktopDir, ElevatedShortcutName)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// CreateStandardDesktopShortcut creates a regular desktop shortcut pointing directly to Airlock.exe.
func CreateStandardDesktopShortcut() (string, error) {
	exePath, err := os.Executable()
	if err != nil {
		return "", fmt.Errorf("定位当前可执行文件路径失败: %w", err)
	}
	exePath, _ = filepath.Abs(exePath)

	desktopDir, err := desktopDirectory()
	if err != nil {
		return "", err
	}
	lnkPath := filepath.Join(desktopDir, StandardShortcutName)
	if err := createShortcut(lnkPath, exePath, "", exePath, filepath.Dir(exePath), 1); err != nil {
		return "", fmt.Errorf("创建桌面快捷方式失败: %w", err)
	}
	return lnkPath, nil
}

func desktopDirectory() (string, error) {
	// Prefer Windows KnownFolder Desktop path via Shell
	if dir, err := windows.KnownFolderPath(windows.FOLDERID_Desktop, 0); err == nil && dir != "" {
		return dir, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", errors.New("无法定位桌面目录")
	}
	return filepath.Join(home, "Desktop"), nil
}

func createShortcut(lnkPath, targetPath, args, iconPath, workDir string, windowStyle int) error {
	systemDir, err := windows.GetSystemDirectory()
	if err != nil {
		return err
	}
	psEsc := func(s string) string {
		return strings.ReplaceAll(s, "'", "''")
	}
	script := fmt.Sprintf(
		"$ErrorActionPreference = 'Stop'; $ws = New-Object -ComObject WScript.Shell; "+
			"$s = $ws.CreateShortcut('%s'); "+
			"$s.TargetPath = '%s'; "+
			"$s.Arguments = '%s'; "+
			"$s.WorkingDirectory = '%s'; "+
			"$s.IconLocation = '%s,0'; "+
			"$s.WindowStyle = %d; "+
			"$s.Save()",
		psEsc(lnkPath),
		psEsc(targetPath),
		psEsc(args),
		psEsc(workDir),
		psEsc(iconPath),
		windowStyle,
	)

	shellPath := filepath.Join(systemDir, "WindowsPowerShell", "v1.0", "powershell.exe")
	cmd := exec.Command(shellPath, "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-Command", script)
	cmd.SysProcAttr = &windows.SysProcAttr{
		HideWindow:    true,
		CreationFlags: windows.CREATE_NO_WINDOW,
	}
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("%w: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

func writeUTF16LEWithBOM(path, text string) error {
	runes := utf16.Encode([]rune(text))
	buf := make([]byte, 2+len(runes)*2)
	buf[0] = 0xFF
	buf[1] = 0xFE
	for i, r := range runes {
		buf[2+i*2] = byte(r)
		buf[2+i*2+1] = byte(r >> 8)
	}
	return os.WriteFile(path, buf, 0o600)
}
