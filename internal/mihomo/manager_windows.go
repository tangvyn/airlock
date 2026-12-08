package mihomo

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unsafe"

	"airlock/internal/logger"
	"golang.org/x/sys/windows"
)

const runtimeConfigFileName = "runtime-config.yaml"

// RuntimePorts holds the allocated loopback ports and API secret of a running mihomo instance.
type RuntimePorts struct {
	MixedPort int
	DNSPort   int
	APIPort   int
	APISecret string
}

// Manager supervises the controlled mihomo.exe child process.
type Manager struct {
	mu         sync.Mutex
	exePath    string
	runtimeDir string
	log        *logger.Logger

	cmd        *exec.Cmd
	jobHandle  windows.Handle
	configPath string
	ports      RuntimePorts
	controller *ControllerClient
	pid        uint32
	exitedCh   chan struct{}
}

// NewManager creates a mihomo process supervisor.
func NewManager(exePath, runtimeDir string, log *logger.Logger) *Manager {
	return &Manager{
		exePath:    exePath,
		runtimeDir: runtimeDir,
		log:        log,
	}
}

// Start writes the runtime YAML, spawns mihomo.exe with cleared proxy env vars bound to a Job Object,
// and waits until the local REST controller is ready.
func (m *Manager) Start(ctx context.Context, yamlBytes []byte, ports RuntimePorts) error {
	m.Stop()

	if strings.TrimSpace(m.exePath) == "" {
		return errors.New("未找到 mihomo.exe 可执行文件")
	}
	if _, err := os.Stat(m.exePath); err != nil {
		return fmt.Errorf("mihomo.exe 不可访问: %w", err)
	}
	if err := os.MkdirAll(m.runtimeDir, 0o700); err != nil {
		return fmt.Errorf("创建 mihomo 运行目录失败: %w", err)
	}

	cfgPath := filepath.Join(m.runtimeDir, runtimeConfigFileName)
	if err := os.WriteFile(cfgPath, yamlBytes, 0o600); err != nil {
		return fmt.Errorf("写入运行时配置失败: %w", err)
	}

	job, err := createKillOnCloseJob()
	if err != nil {
		_ = os.Remove(cfgPath)
		return fmt.Errorf("创建 Windows Job Object 失败: %w", err)
	}

	cmd := exec.Command(m.exePath, "-d", m.runtimeDir, "-f", cfgPath)
	cmd.Env = sanitizedChildEnv()
	cmd.SysProcAttr = &windows.SysProcAttr{
		HideWindow:    true,
		CreationFlags: windows.CREATE_NO_WINDOW,
	}

	stdout, _ := cmd.StdoutPipe()
	stderr, _ := cmd.StderrPipe()

	if err := cmd.Start(); err != nil {
		_ = windows.CloseHandle(job)
		_ = os.Remove(cfgPath)
		return fmt.Errorf("启动 mihomo.exe 失败: %w", err)
	}

	pid := uint32(cmd.Process.Pid)
	if err := assignProcessToJob(job, pid); err != nil {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		_ = windows.CloseHandle(job)
		_ = os.Remove(cfgPath)
		return fmt.Errorf("绑定 mihomo 到 Job Object 失败: %w", err)
	}

	exitedCh := make(chan struct{})
	go m.pipeLogs(stdout)
	go m.pipeLogs(stderr)
	go func() {
		_ = cmd.Wait()
		close(exitedCh)
	}()

	ctrl := NewControllerClient(ports.APIPort, ports.APISecret)

	m.mu.Lock()
	m.cmd = cmd
	m.jobHandle = job
	m.configPath = cfgPath
	m.ports = ports
	m.controller = ctrl
	m.pid = pid
	m.exitedCh = exitedCh
	m.mu.Unlock()

	if err := m.waitUntilReady(ctx, ctrl, exitedCh); err != nil {
		m.Stop()
		return err
	}
	if m.log != nil {
		m.log.Info("mihomo", "内核已就绪 (PID=%d, mixed=%d, dns=%d, api=%d)", pid, ports.MixedPort, ports.DNSPort, ports.APIPort)
	}
	return nil
}

func (m *Manager) waitUntilReady(ctx context.Context, ctrl *ControllerClient, exitedCh <-chan struct{}) error {
	deadlineCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	ticker := time.NewTicker(150 * time.Millisecond)
	defer ticker.Stop()

	for {
		verCtx, verCancel := context.WithTimeout(deadlineCtx, 800*time.Millisecond)
		_, err := ctrl.Version(verCtx)
		verCancel()
		if err == nil {
			return nil
		}

		select {
		case <-exitedCh:
			return errors.New("mihomo 进程启动后意外退出，请检查静态 ISP 节点或订阅配置")
		case <-deadlineCtx.Done():
			return fmt.Errorf("等待 mihomo 控制器就绪超时: %w", deadlineCtx.Err())
		case <-ticker.C:
		}
	}
}

func (m *Manager) pipeLogs(r io.ReadCloser) {
	if r == nil {
		return
	}
	defer r.Close()
	scanner := bufio.NewScanner(r)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line != "" && m.log != nil {
			m.log.Debug("mihomo-core", "%s", line)
		}
	}
}

// Stop terminates the mihomo process, closes its Job Object, and deletes runtime-config.yaml.
func (m *Manager) Stop() {
	m.mu.Lock()
	cmd := m.cmd
	job := m.jobHandle
	cfgPath := m.configPath
	exitedCh := m.exitedCh
	m.cmd = nil
	m.jobHandle = 0
	m.configPath = ""
	m.ports = RuntimePorts{}
	m.controller = nil
	m.pid = 0
	m.exitedCh = nil
	m.mu.Unlock()

	if cmd != nil && cmd.Process != nil {
		_ = cmd.Process.Kill()
	}
	if job != 0 {
		_ = windows.CloseHandle(job)
	}
	if exitedCh != nil {
		select {
		case <-exitedCh:
		case <-time.After(2 * time.Second):
		}
	}
	if cfgPath != "" {
		_ = os.Remove(cfgPath)
	}
}

// PID returns the currently running mihomo process ID, or 0 if stopped.
func (m *Manager) PID() uint32 {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.pid
}

// Ports returns the currently allocated ports and secret.
func (m *Manager) Ports() RuntimePorts {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.ports
}

// Controller returns the REST controller client for the running mihomo instance.
func (m *Manager) Controller() *ControllerClient {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.controller
}

// IsRunning reports whether the managed mihomo subprocess is still alive.
func (m *Manager) IsRunning() bool {
	m.mu.Lock()
	exitedCh := m.exitedCh
	m.mu.Unlock()
	if exitedCh == nil {
		return false
	}
	select {
	case <-exitedCh:
		return false
	default:
		return true
	}
}

// ValidateConfigWithBinary runs `mihomo.exe -t` against generated YAML bytes in a temporary directory.
func ValidateConfigWithBinary(ctx context.Context, exePath, workDir string, yamlBytes []byte) error {
	cfgPath := filepath.Join(workDir, "validate-config.yaml")
	if err := os.WriteFile(cfgPath, yamlBytes, 0o600); err != nil {
		return err
	}
	defer os.Remove(cfgPath)

	cmd := exec.CommandContext(ctx, exePath, "-t", "-d", workDir, "-f", cfgPath)
	cmd.Env = sanitizedChildEnv()
	cmd.SysProcAttr = &windows.SysProcAttr{
		HideWindow:    true,
		CreationFlags: windows.CREATE_NO_WINDOW,
	}
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("mihomo -t validation failed: %w\n%s", err, string(out))
	}
	return nil
}

func sanitizedChildEnv() []string {
	blocked := map[string]bool{
		"HTTP_PROXY":  true,
		"HTTPS_PROXY": true,
		"ALL_PROXY":   true,
		"NO_PROXY":    true,
	}
	src := os.Environ()
	out := make([]string, 0, len(src))
	for _, kv := range src {
		idx := strings.IndexByte(kv, '=')
		if idx <= 0 {
			continue
		}
		key := strings.ToUpper(kv[:idx])
		if blocked[key] {
			continue
		}
		out = append(out, kv)
	}
	return out
}

func createKillOnCloseJob() (windows.Handle, error) {
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return 0, err
	}
	var info windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
	info.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	if _, err := windows.SetInformationJobObject(
		job,
		windows.JobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&info)),
		uint32(unsafe.Sizeof(info)),
	); err != nil {
		_ = windows.CloseHandle(job)
		return 0, err
	}
	return job, nil
}

func assignProcessToJob(job windows.Handle, pid uint32) error {
	proc, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE, false, pid)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(proc)
	return windows.AssignProcessToJobObject(job, proc)
}
