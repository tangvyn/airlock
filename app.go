package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"airlock/internal/browser"
	"airlock/internal/config"
	"airlock/internal/crypto"
	"airlock/internal/divert"
	"airlock/internal/logger"
	"airlock/internal/mihomo"
	"airlock/internal/network"
	"airlock/internal/probe"
	"airlock/internal/process"
	"airlock/internal/state"
	"airlock/internal/tray"
	"airlock/internal/uac"
	wailsRuntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

const AppVersion = "0.1.1"

// DependencyItem describes readiness of an external runtime binary or driver.
type DependencyItem struct {
	Name   string `json:"name"`
	Exists bool   `json:"exists"`
	Path   string `json:"path"`
}

// BootstrapStatus summarizes runtime asset readiness for bootstrap/diagnostics.
type BootstrapStatus struct {
	AppVersion   string           `json:"appVersion"`
	State        state.Snapshot   `json:"state"`
	ConfigDir    string           `json:"configDir"`
	RuntimeDir   string           `json:"runtimeDir"`
	Dependencies []DependencyItem `json:"dependencies"`
	RecentLogs   []logger.Entry   `json:"recentLogs"`
}

// AppRuntimeInfo reports live runtime isolation status for a single configured TargetApp.
type AppRuntimeInfo struct {
	AppID                 string            `json:"appId"`
	TrackedCount          int               `json:"trackedCount"`
	Frozen                bool              `json:"frozen"`
	BoundProfileID        string            `json:"boundProfileId"`
	BoundProfileName      string            `json:"boundProfileName"`
	EffectivePort         int               `json:"effectivePort"`
	ActiveDomainRuleCount int               `json:"activeDomainRuleCount"`
	GateReport            *probe.GateReport `json:"gateReport,omitempty"`
	InterceptedPackets    uint64            `json:"interceptedPackets"`
	BlockedPackets        uint64            `json:"blockedPackets"`
	NeedsReconnect        bool              `json:"needsReconnect"`
}

// RuntimeTelemetryPayload carries real-time per-environment states and packet telemetry.
type RuntimeTelemetryPayload struct {
	AppRuntimes        map[string]AppRuntimeInfo `json:"appRuntimes"`
	InterceptedPackets uint64                    `json:"interceptedPackets"`
	BlockedPackets     uint64                    `json:"blockedPackets"`
	TrackedPIDCount    int                       `json:"trackedPidCount"`
}

// RunningEnvSummary describes an environment with active processes during quit confirmation.
type RunningEnvSummary struct {
	AppID        string `json:"appId"`
	Name         string `json:"name"`
	TrackedCount int    `json:"trackedCount"`
}

// QuitConfirmPayload carries running environment summaries when requesting safe quit.
type QuitConfirmPayload struct {
	TotalTracked int                 `json:"totalTracked"`
	Environments []RunningEnvSummary `json:"environments"`
}

// DashboardState is the full UI state snapshot exposed to the frontend.
type DashboardState struct {
	AppVersion              string                    `json:"appVersion"`
	State                   state.Snapshot            `json:"state"`
	Config                  config.ConfigView         `json:"config"`
	Gate                    *probe.GateReport         `json:"gate,omitempty"`
	PhysicalAdapter         *network.PhysicalAdapter  `json:"physicalAdapter,omitempty"`
	ActiveFrontlineNode     string                    `json:"activeFrontlineNode,omitempty"`
	ElevatedShortcutEnabled bool                      `json:"elevatedShortcutEnabled"`
	BrowserDetectedName     string                    `json:"browserDetectedName,omitempty"`
	LastHeartbeatAt         *time.Time                `json:"lastHeartbeatAt,omitempty"`
	RecentLogs              []logger.Entry            `json:"recentLogs"`
	AppRuntimes             map[string]AppRuntimeInfo `json:"appRuntimes"`
	InterceptedPackets      uint64                    `json:"interceptedPackets"`
	BlockedPackets          uint64                    `json:"blockedPackets"`
}

// LaunchResult reports the outcome of launching a managed app (including single-instance conflicts).
type LaunchResult struct {
	Launched  bool                   `json:"launched"`
	AppID     string                 `json:"appId,omitempty"`
	AppName   string                 `json:"appName,omitempty"`
	PID       uint32                 `json:"pid,omitempty"`
	Conflicts []process.ProcessBrief `json:"conflicts,omitempty"`
	Message   string                 `json:"message"`
}

// SubscriptionRefreshResult summarizes a subscription update operation.
type SubscriptionRefreshResult struct {
	NodeCount int               `json:"nodeCount"`
	Config    config.ConfigView `json:"config"`
	Message   string            `json:"message"`
}

type runtimeExitRoute struct {
	ProfileID   string
	ProfileName string
	ProxyTarget string
	MixedPort   int
	AllowUDP    bool
}

// App is the main Wails application struct bound to the frontend.
type App struct {
	ctx       context.Context
	trayIcons tray.Icons

	machine   *state.Machine
	log       *logger.Logger
	store     *config.Store
	tracker   *process.Tracker
	mihomoMgr *mihomo.Manager
	heartbeat *probe.HeartbeatMonitor
	tray      *tray.Tray

	channelMu              sync.Mutex
	mu                     sync.Mutex
	divertEngine           *divert.Engine
	roleGates              *divert.RoleGateManager
	routeWatcher           *network.RouteWatcher
	lastGate               *probe.GateReport
	exitGateCache          map[string]*probe.GateReport
	activeNIC              *network.PhysicalAdapter
	activeFrontlineNode    string
	lastHeartbeatAt        *time.Time
	primaryExitProfileID   string
	exitRoutes             map[string]runtimeExitRoute
	appListenerPorts       map[string]int
	appliedDomainRoutesSig map[string]string
	roleRoutes             map[string]divert.RouteTarget
	frozenApps             map[string]bool
	browserAppID           string
	trackerCancel          context.CancelFunc
	telemetryCancel        context.CancelFunc
	allowExit              atomic.Bool
	cleanupOnce            sync.Once
	runtimeDir             string
	uiLang                 string
}

// NewApp constructs the App coordinator.
func NewApp(icons tray.Icons) *App {
	return &App{
		trayIcons:              icons,
		machine:                state.NewMachine(),
		log:                    logger.New(500),
		tracker:                process.NewTracker(),
		heartbeat:              probe.NewHeartbeatMonitor(),
		roleGates:              divert.NewRoleGateManager(),
		exitGateCache:          make(map[string]*probe.GateReport),
		exitRoutes:             make(map[string]runtimeExitRoute),
		appListenerPorts:       make(map[string]int),
		appliedDomainRoutesSig: make(map[string]string),
		roleRoutes:             make(map[string]divert.RouteTarget),
		frozenApps:             make(map[string]bool),
		uiLang:                 "zh-CN",
	}
}

func (a *App) startup(ctx context.Context) {
	a.ctx = ctx

	cfgDir, rtDir, err := config.EnsureDirs()
	if err != nil {
		a.log.Error("app", "初始化配置目录失败: %v", err)
	} else {
		a.runtimeDir = rtDir
		a.log.Info("app", "Airlock v%s 启动，配置目录: %s，运行目录: %s", AppVersion, cfgDir, rtDir)
	}

	store, err := config.NewStore()
	if err != nil {
		a.log.Error("config", "加载配置失败: %v", err)
	} else {
		a.store = store
		a.syncMachineProfileFromStore()
		a.syncTrackerSettings()
	}

	a.mihomoMgr = mihomo.NewManager(resolveRuntimeAsset("mihomo.exe"), a.runtimeDir, a.log)

	a.log.SetListener(func(entry logger.Entry) {
		if a.ctx != nil {
			wailsRuntime.EventsEmit(a.ctx, "airlock:log", entry)
		}
	})

	a.machine.Subscribe(func(snap state.Snapshot) {
		if a.ctx != nil {
			wailsRuntime.EventsEmit(a.ctx, "airlock:state", snap)
		}
		if a.tray != nil {
			a.tray.SetState(snap.Status, a.trayTooltipForState(snap))
		}
	})

	trkCtx, trkCancel := context.WithCancel(context.Background())
	a.trackerCancel = trkCancel
	countChanges := make(chan struct{}, 1)
	a.tracker.SetOnCountChange(func(int) {
		select {
		case countChanges <- struct{}{}:
		default:
		}
	})
	go func() {
		for {
			select {
			case <-trkCtx.Done():
				return
			case <-countChanges:
				a.channelMu.Lock()
				if trkCtx.Err() == nil {
					a.handleTrackedCountChange(a.tracker.TrackedCount())
				}
				a.channelMu.Unlock()
			}
		}
	}()
	go a.tracker.Start(trkCtx)

	t, err := tray.Start(a.trayIcons, tray.Handlers{
		OnShowWindow:        a.ShowWindow,
		OnLaunchAntigravity: func() { _, _ = a.LaunchApp("", false) },
		OnLaunchBrowser:     func() { _, _ = a.LaunchIsolatedBrowser("") },
		OnConnect:           func() { _, _ = a.ConnectAndCheck() },
		OnDisconnect:        func() { _, _ = a.DisconnectChannel() },
		OnRequestQuit:       a.RequestSafeQuit,
	})
	if err != nil {
		a.log.Warn("tray", "系统托盘初始化失败: %v", err)
	} else {
		a.tray = t
		a.mu.Lock()
		lang := a.uiLang
		a.mu.Unlock()
		if lang != "" {
			a.tray.SetLanguage(lang)
		}
		if a.store != nil {
			if activeApp, ok := a.store.ActiveApp(); ok {
				a.tray.SetActiveAppLabel(activeApp.Name)
			}
		}
		snap := a.machine.Current()
		a.tray.SetState(snap.Status, a.trayTooltipForState(snap))
	}

	if a.store != nil && a.store.Get().Settings.AutoConnectOnLaunch {
		go func() {
			time.Sleep(400 * time.Millisecond)
			_, _ = a.ConnectAndCheck()
		}()
	}
}

func (a *App) beforeClose(ctx context.Context) bool {
	if a.allowExit.Load() {
		return false
	}
	// Clicking window close button hides to system tray instead of tearing down isolation.
	wailsRuntime.WindowHide(ctx)
	return true
}

func (a *App) shutdown(_ context.Context) {
	a.channelMu.Lock()
	defer a.channelMu.Unlock()
	a.cleanupAll()
}

func (a *App) cleanupAll() {
	a.cleanupOnce.Do(func() {
		a.heartbeat.Stop()
		a.stopRouteWatcher()
		a.stopTelemetryLoop()
		if a.roleGates != nil {
			a.roleGates.CloseAll()
		}
		a.stopDivertEngine()
		if a.trackerCancel != nil {
			a.trackerCancel()
		}
		if a.mihomoMgr != nil {
			a.stopMihomo()
		}
		if a.tray != nil {
			a.tray.Stop()
		}
		a.log.Info("app", "Airlock 已安全关闭所有隔离组件")
	})
}

// ShowWindow restores and focuses the main desktop window.
func (a *App) ShowWindow() {
	if a.ctx == nil {
		return
	}
	wailsRuntime.WindowShow(a.ctx)
	wailsRuntime.WindowUnminimise(a.ctx)
	wailsRuntime.WindowSetAlwaysOnTop(a.ctx, true)
	wailsRuntime.WindowSetAlwaysOnTop(a.ctx, false)
}

// GetBootstrapStatus returns asset readiness and runtime metadata.
func (a *App) GetBootstrapStatus() BootstrapStatus {
	cfgDir, _ := config.ConfigDir()
	rtDir, _ := config.RuntimeDir()

	depNames := []string{"mihomo.exe", "WinDivert.dll", "WinDivert64.sys"}
	deps := make([]DependencyItem, 0, len(depNames))
	for _, name := range depNames {
		foundPath := resolveRuntimeAsset(name)
		deps = append(deps, DependencyItem{
			Name:   name,
			Exists: foundPath != "",
			Path:   foundPath,
		})
	}

	return BootstrapStatus{
		AppVersion:   AppVersion,
		State:        a.machine.Current(),
		ConfigDir:    cfgDir,
		RuntimeDir:   rtDir,
		Dependencies: deps,
		RecentLogs:   a.log.Entries(),
	}
}

// GetDashboardState returns the full dashboard snapshot for the frontend UI.
func (a *App) GetDashboardState() DashboardState {
	var cfgView config.ConfigView
	if a.store != nil {
		cfgView = a.store.View()
	} else {
		cfgView = config.DefaultConfig().ToView()
	}

	a.mu.Lock()
	gate := a.lastGate
	nic := a.activeNIC
	frontline := a.activeFrontlineNode
	hbAt := a.lastHeartbeatAt
	a.mu.Unlock()

	customBrowser := ""
	if a.store != nil {
		customBrowser = a.store.Get().Settings.CustomBrowserPath
	}
	_, browserName := browser.DetectEffectiveBrowser(customBrowser)
	runtimes, totalInt, totalBlk := a.buildRuntimeTelemetry()
	return DashboardState{
		AppVersion:              AppVersion,
		State:                   a.machine.Current(),
		Config:                  cfgView,
		Gate:                    gate,
		PhysicalAdapter:         nic,
		ActiveFrontlineNode:     frontline,
		ElevatedShortcutEnabled: uac.IsElevatedTaskEnabled(),
		BrowserDetectedName:     browserName,
		LastHeartbeatAt:         hbAt,
		RecentLogs:              a.log.Entries(),
		AppRuntimes:             runtimes,
		InterceptedPackets:      totalInt,
		BlockedPackets:          totalBlk,
	}
}

func (a *App) transitionState(next state.Status, message string, errCode ...string) {
	if _, err := a.machine.Transition(next, message, errCode...); err != nil {
		a.log.Error("state", "状态机流转失败 (%s -> %s): %v", a.machine.Current().Status, next, err)
	}
}

func domainRoutesSignature(app config.TargetApp) string {
	var parts []string
	if !app.Enabled {
		parts = append(parts, "disabled")
	}
	if strings.TrimSpace(app.ProfileID) == config.DirectBypassProfileID {
		parts = append(parts, "mode=direct_bypass")
	} else if countActiveDomainRules(app) > 0 {
		parts = append(parts, "default="+strings.TrimSpace(app.ProfileID))
	}
	for _, r := range app.DomainRoutes {
		if !r.Enabled || len(r.Domains) == 0 || strings.TrimSpace(r.TargetProfileID) == "" {
			continue
		}
		parts = append(parts, strings.TrimSpace(r.TargetProfileID)+"="+strings.Join(r.Domains, "|"))
	}
	return strings.Join(parts, ";")
}

func countActiveDomainRules(app config.TargetApp) int {
	n := 0
	for _, r := range app.DomainRoutes {
		if r.Enabled && len(r.Domains) > 0 && strings.TrimSpace(r.TargetProfileID) != "" {
			n++
		}
	}
	return n
}

func (a *App) buildRuntimeTelemetry() (map[string]AppRuntimeInfo, uint64, uint64) {
	var cfg config.Config
	if a.store != nil {
		cfg = a.store.Get()
	} else {
		cfg = config.DefaultConfig()
	}
	profileNames := make(map[string]string, len(cfg.Profiles))
	for _, p := range cfg.Profiles {
		profileNames[p.ID] = p.Name
	}
	defProf, _, hasDef := resolvePrimaryExit(cfg, a.store)

	roleCounts := a.tracker.RoleCounts()

	a.mu.Lock()
	primaryID := a.primaryExitProfileID
	lastGate := a.lastGate
	eng := a.divertEngine
	routesCopy := make(map[string]runtimeExitRoute, len(a.exitRoutes))
	for k, v := range a.exitRoutes {
		routesCopy[k] = v
	}
	appPortsCopy := make(map[string]int, len(a.appListenerPorts))
	for k, v := range a.appListenerPorts {
		appPortsCopy[k] = v
	}
	sigCopy := make(map[string]string, len(a.appliedDomainRoutesSig))
	for k, v := range a.appliedDomainRoutesSig {
		sigCopy[k] = v
	}
	frozenCopy := make(map[string]bool, len(a.frozenApps))
	for k, v := range a.frozenApps {
		frozenCopy[k] = v
	}
	gateCacheCopy := make(map[string]*probe.GateReport, len(a.exitGateCache))
	for k, v := range a.exitGateCache {
		gateCacheCopy[k] = v
	}
	a.mu.Unlock()

	var totalInt, totalBlk uint64
	var roleStats map[string]divert.RolePacketStats
	if eng != nil {
		totalInt = eng.InterceptedPackets()
		totalBlk = eng.BlockedPackets()
		roleStats = eng.RoleStats()
	}

	snap := a.machine.Current()
	isConnected := snap.Status == state.StatusReady || snap.Status == state.StatusRunning

	runtimes := make(map[string]AppRuntimeInfo, len(cfg.TargetApps))
	for _, app := range cfg.TargetApps {
		role := "app:" + app.ID
		boundID := strings.TrimSpace(app.ProfileID)
		boundName := ""
		if boundID == "" {
			if primaryID != "" {
				boundID = primaryID
			} else if hasDef {
				boundID = defProf.ID
			}
			if rt, ok := routesCopy[boundID]; ok {
				boundName = "默认 · " + rt.ProfileName
			} else if hasDef {
				boundName = "默认 · " + defProf.Name
			} else {
				boundName = "未配置默认出口"
			}
		} else if boundID == config.DirectBypassProfileID {
			boundName = "默认直连（按域名分流）"
		} else if boundID == config.SubscriptionOnlyProfileID {
			boundName = "仅前置订阅代理"
		} else if n, ok := profileNames[boundID]; ok {
			boundName = n
		} else {
			boundName = "未找到档案"
		}

		var effectivePort int
		needsReconnect := false
		if subPort := appPortsCopy[app.ID]; subPort > 0 {
			effectivePort = subPort
		} else if rt, ok := routesCopy[boundID]; ok {
			effectivePort = rt.MixedPort
		} else if isConnected && strings.TrimSpace(app.ProfileID) != "" {
			needsReconnect = true
		}

		if isConnected && boundID == config.DirectBypassProfileID && appPortsCopy[app.ID] == 0 {
			needsReconnect = true
		}
		if isConnected && domainRoutesSignature(app) != sigCopy[app.ID] {
			needsReconnect = true
		}

		var gateRep *probe.GateReport
		if boundID == config.DirectBypassProfileID {
			gateRep = gateCacheCopy["app:"+app.ID]
		} else if cached := gateCacheCopy[boundID]; cached != nil {
			gateRep = cached
		} else if boundID != "" && boundID == primaryID && lastGate != nil {
			gateRep = lastGate
		}

		var appInt, appBlk uint64
		if st, ok := roleStats[role]; ok {
			appInt = st.Intercepted
			appBlk = st.Blocked
		}

		runtimes[app.ID] = AppRuntimeInfo{
			AppID:                 app.ID,
			TrackedCount:          roleCounts[role],
			Frozen:                frozenCopy[app.ID],
			BoundProfileID:        boundID,
			BoundProfileName:      boundName,
			EffectivePort:         effectivePort,
			ActiveDomainRuleCount: countActiveDomainRules(app),
			GateReport:            gateRep,
			InterceptedPackets:    appInt,
			BlockedPackets:        appBlk,
			NeedsReconnect:        needsReconnect,
		}
	}
	return runtimes, totalInt, totalBlk
}

func (a *App) emitRuntimeUpdate() {
	if a.ctx == nil {
		return
	}
	runtimes, totalInt, totalBlk := a.buildRuntimeTelemetry()
	wailsRuntime.EventsEmit(a.ctx, "airlock:runtimes", RuntimeTelemetryPayload{
		AppRuntimes:        runtimes,
		InterceptedPackets: totalInt,
		BlockedPackets:     totalBlk,
		TrackedPIDCount:    a.tracker.TrackedCount(),
	})
}

// ConnectAndCheck starts mihomo chained tunnel, verifies WinDivert readiness, and runs the 3-part gate.
func (a *App) ConnectAndCheck() (DashboardState, error) {
	if !a.channelMu.TryLock() {
		return a.GetDashboardState(), errors.New("隔离通道正在执行其他操作，请稍候")
	}
	defer a.channelMu.Unlock()
	return a.connectAndCheck("")
}

func (a *App) connectAndCheck(probeProfileID string) (DashboardState, error) {
	if a.store == nil {
		return a.GetDashboardState(), errors.New("配置存储未初始化")
	}
	if a.allowExit.Load() {
		return a.GetDashboardState(), errors.New("Airlock 正在退出")
	}

	cfg := a.store.Get()
	profile, useSubOnly, ok := resolvePrimaryExit(cfg, a.store)
	if !ok {
		return a.GetDashboardState(), errors.New("请先新增静态 ISP 档案，或在「设置 → 前置订阅」选择仅前置订阅代理连接")
	}
	if probeProfileID != "" && profile.ID != probeProfileID {
		return a.GetDashboardState(), errors.New("待锁定的档案已变更，请重新选择")
	}
	a.machine.SetProfile(profile.ID, profile.Name)
	a.syncTrackerSettings()

	if _, err := a.machine.Transition(state.StatusConnecting, "正在探测物理网卡并启动隔离通道引擎..."); err != nil {
		return a.GetDashboardState(), err
	}
	a.heartbeat.Stop()
	a.stopRouteWatcher()

	// 1. Detect physical default adapter (bypassing third-party TUNs)
	manualNIC := ""
	if cfg.Settings.PhysicalInterfaceMode == config.InterfaceManual {
		manualNIC = cfg.Settings.ManualInterfaceName
	}
	nic, err := network.DetectBestPhysicalAdapter(manualNIC)
	if err != nil {
		a.failConnect(err.Error(), "NIC_DETECT_FAILED")
		return a.GetDashboardState(), err
	}
	a.mu.Lock()
	a.activeNIC = &nic
	a.mu.Unlock()
	a.log.Info("network", "绑定物理网卡: %s (%s, ifIndex=%d)", nic.FriendlyName, nic.Kind, nic.IfIndex)

	// 2. Verify WinDivert driver & DLL can load cleanly (zero-overhead smoke check)
	dllPath := resolveRuntimeAsset("WinDivert.dll")
	sysPath := resolveRuntimeAsset("WinDivert64.sys")
	if dllPath == "" || sysPath == "" {
		err := errors.New("缺少 WinDivert.dll 或 WinDivert64.sys，请先确保它们位于程序同目录")
		a.failConnect(err.Error(), "WINDIVERT_MISSING")
		return a.GetDashboardState(), err
	}
	if err := divert.SmokeTestDriver(dllPath); err != nil {
		a.failConnect(err.Error(), "WINDIVERT_LOAD_FAILED")
		return a.GetDashboardState(), err
	}

	// 3. Collect concurrent per-app extra exit profiles AND domain sub-routing profiles/listeners
	profileByID := make(map[string]config.ISPProfile, len(cfg.Profiles))
	for _, p := range cfg.Profiles {
		profileByID[p.ID] = p
	}
	seenExitIDs := map[string]bool{profile.ID: true}
	var extraExitIDs []string
	extraDomainProfileSeen := map[string]bool{profile.ID: true}
	var extraDomainProfileIDs []string
	var subRuleApps []config.TargetApp
	needSubOnlyExtra := false

	for _, app := range cfg.TargetApps {
		if !app.Enabled {
			continue
		}
		if app.ProfileID != "" && app.ProfileID != config.DirectBypassProfileID && !seenExitIDs[app.ProfileID] {
			if app.ProfileID == config.SubscriptionOnlyProfileID {
				needSubOnlyExtra = true
				seenExitIDs[app.ProfileID] = true
				extraExitIDs = append(extraExitIDs, app.ProfileID)
			} else if _, exists := profileByID[app.ProfileID]; exists {
				seenExitIDs[app.ProfileID] = true
				extraExitIDs = append(extraExitIDs, app.ProfileID)
				extraDomainProfileSeen[app.ProfileID] = true
			}
		}

		hasActiveDomainRules := false
		for _, r := range app.DomainRoutes {
			if !r.Enabled || len(r.Domains) == 0 || strings.TrimSpace(r.TargetProfileID) == "" {
				continue
			}
			hasActiveDomainRules = true
			tpid := strings.TrimSpace(r.TargetProfileID)
			if tpid == config.SubscriptionOnlyProfileID {
				needSubOnlyExtra = true
			} else if !extraDomainProfileSeen[tpid] {
				if _, exists := profileByID[tpid]; exists {
					extraDomainProfileSeen[tpid] = true
					extraDomainProfileIDs = append(extraDomainProfileIDs, tpid)
				}
			}
		}
		if hasActiveDomainRules {
			subRuleApps = append(subRuleApps, app)
		}
	}

	needsFrontline := useSubOnly || needSubOnlyExtra ||
		cfg.Subscription.UpstreamMode == config.UpstreamSubscription ||
		cfg.Subscription.UpstreamMode == config.UpstreamSubscriptionOnly ||
		cfg.Subscription.UpstreamMode == config.UpstreamManualNode

	// 4. Prepare frontline nodes & static ISP secrets
	frontlineNodes, manualNode, err := a.prepareUpstreamNodes(cfg, nic.IfIndex, needsFrontline)
	if err != nil {
		a.failConnect(err.Error(), "UPSTREAM_PREPARE_FAILED")
		return a.GetDashboardState(), err
	}
	var secrets config.DecryptedProfileSecrets
	if !useSubOnly {
		secrets, err = a.store.DecryptProfileSecrets(profile.ID)
		if err != nil {
			a.failConnect("解密静态 ISP 凭据失败: "+err.Error(), "SECRET_DECRYPT_FAILED")
			return a.GetDashboardState(), err
		}
	}

	// 5. Allocate loopback ports (3 base + secondary profile listeners + per-app sub-rule listeners) and generate mihomo YAML
	totalExtraPorts := len(extraExitIDs) + len(subRuleApps)
	mixedPort, dnsPort, apiPort, extraPorts, err := mihomo.AllocateLoopbackPortSet(17890, totalExtraPorts)
	if err != nil {
		a.failConnect(err.Error(), "PORT_ALLOC_FAILED")
		return a.GetDashboardState(), err
	}
	apiSecret, err := mihomo.GenerateAPISecret()
	if err != nil {
		a.failConnect(err.Error(), "SECRET_GEN_FAILED")
		return a.GetDashboardState(), err
	}

	primaryTarget := mihomo.StaticISPProxyName
	if useSubOnly {
		primaryTarget = mihomo.FrontlineGroupName
	}
	targetProxyMap := map[string]string{
		profile.ID:                       primaryTarget,
		config.SubscriptionOnlyProfileID: mihomo.FrontlineGroupName,
	}
	nextExitRoutes := map[string]runtimeExitRoute{
		profile.ID: {
			ProfileID:   profile.ID,
			ProfileName: profile.Name,
			ProxyTarget: primaryTarget,
			MixedPort:   mixedPort,
			AllowUDP:    profile.UDP,
		},
	}

	extraExits := make([]mihomo.ExitTarget, 0, len(extraExitIDs))
	for i, exID := range extraExitIDs {
		exPort := extraPorts[i]
		if exID == config.SubscriptionOnlyProfileID {
			extraExits = append(extraExits, mihomo.ExitTarget{
				ProfileID: config.SubscriptionOnlyProfileID,
				MixedPort: exPort,
			})
			nextExitRoutes[exID] = runtimeExitRoute{
				ProfileID:   config.SubscriptionOnlyProfileID,
				ProfileName: "仅前置订阅代理",
				ProxyTarget: mihomo.FrontlineGroupName,
				MixedPort:   exPort,
				AllowUDP:    true,
			}
			continue
		}
		exProf := profileByID[exID]
		exSec, secErr := a.store.DecryptProfileSecrets(exID)
		if secErr != nil {
			a.failConnect(fmt.Sprintf("解密应用绑定档案「%s」凭据失败: %v", exProf.Name, secErr), "SECRET_DECRYPT_FAILED")
			return a.GetDashboardState(), secErr
		}
		extraExits = append(extraExits, mihomo.ExitTarget{
			ProfileID:      exID,
			Profile:        exProf,
			ProfileSecrets: exSec,
			MixedPort:      exPort,
		})
		exProxyName := mihomo.ExtraStaticISPProxyName(exID)
		targetProxyMap[exID] = exProxyName
		nextExitRoutes[exID] = runtimeExitRoute{
			ProfileID:   exID,
			ProfileName: exProf.Name,
			ProxyTarget: exProxyName,
			MixedPort:   exPort,
			AllowUDP:    exProf.UDP,
		}
	}

	extraProfileNodes := make([]mihomo.ExtraProfileNode, 0, len(extraDomainProfileIDs))
	for _, dpID := range extraDomainProfileIDs {
		if _, already := targetProxyMap[dpID]; already {
			continue
		}
		dpProf := profileByID[dpID]
		dpSec, secErr := a.store.DecryptProfileSecrets(dpID)
		if secErr != nil {
			a.failConnect(fmt.Sprintf("解密域名分流目标档案「%s」凭据失败: %v", dpProf.Name, secErr), "SECRET_DECRYPT_FAILED")
			return a.GetDashboardState(), secErr
		}
		extraProfileNodes = append(extraProfileNodes, mihomo.ExtraProfileNode{
			ProfileID:      dpID,
			Profile:        dpProf,
			ProfileSecrets: dpSec,
		})
		targetProxyMap[dpID] = mihomo.ExtraStaticISPProxyName(dpID)
	}

	nextAppListenerPorts := make(map[string]int, len(subRuleApps))
	appSubRules := make([]mihomo.AppSubRuleListener, 0, len(subRuleApps))
	for idx, sApp := range subRuleApps {
		subPort := extraPorts[len(extraExitIDs)+idx]
		nextAppListenerPorts[sApp.ID] = subPort

		defProxy := primaryTarget
		if sApp.ProfileID == config.DirectBypassProfileID {
			defProxy = "DIRECT"
		} else if sApp.ProfileID != "" {
			if mapped := targetProxyMap[sApp.ProfileID]; mapped != "" {
				defProxy = mapped
			}
		}
		appSubRules = append(appSubRules, mihomo.AppSubRuleListener{
			AppID:            sApp.ID,
			MixedPort:        subPort,
			DefaultProxyName: defProxy,
			Rules:            sApp.DomainRoutes,
			TargetProxyMap:   targetProxyMap,
		})
	}

	nextRoleRoutes := make(map[string]divert.RouteTarget)
	nextAppliedSigs := make(map[string]string, len(cfg.TargetApps))
	for _, app := range cfg.TargetApps {
		nextAppliedSigs[app.ID] = domainRoutesSignature(app)
		targetID := profile.ID
		allowUDP := profile.UDP
		effectivePort := mixedPort
		if app.ProfileID == config.DirectBypassProfileID {
			allowUDP = true
			if subPort, hasSub := nextAppListenerPorts[app.ID]; hasSub {
				effectivePort = subPort
			}
		} else {
			if app.ProfileID != "" {
				if _, ok := nextExitRoutes[app.ProfileID]; ok {
					targetID = app.ProfileID
				}
			}
			rt := nextExitRoutes[targetID]
			allowUDP = rt.AllowUDP
			effectivePort = rt.MixedPort
			if subPort, hasSub := nextAppListenerPorts[app.ID]; hasSub {
				effectivePort = subPort
			}
		}
		nextRoleRoutes["app:"+app.ID] = divert.RouteTarget{
			MixedPort: effectivePort,
			AllowUDP:  allowUDP,
		}
	}
	browserTracked := a.tracker.RoleCounts()[browser.IsolationRole] > 0
	browserRouteAvailable := false
	if browserTracked {
		if a.browserAppID == "" {
			nextRoleRoutes[browser.IsolationRole] = divert.RouteTarget{MixedPort: mixedPort, AllowUDP: profile.UDP}
			browserRouteAvailable = true
		} else {
			for _, app := range cfg.TargetApps {
				if app.ID == a.browserAppID && app.Enabled {
					nextRoleRoutes[browser.IsolationRole], browserRouteAvailable = nextRoleRoutes["app:"+app.ID]
					break
				}
			}
		}
	}

	yamlBytes, err := mihomo.GenerateRuntimeConfig(mihomo.GenerateOptions{
		Profile:               profile,
		ProfileSecrets:        secrets,
		UseSubscriptionOnly:   useSubOnly,
		ExtraExits:            extraExits,
		ExtraProfiles:         extraProfileNodes,
		AppSubRules:           appSubRules,
		Subscription:          cfg.Subscription,
		FrontlineNodes:        frontlineNodes,
		ManualFrontlineNode:   manualNode,
		PhysicalInterfaceName: nic.FriendlyName,
		MixedPort:             mixedPort,
		DNSPort:               dnsPort,
		APIPort:               apiPort,
		APISecret:             apiSecret,
	})
	if err != nil {
		a.failConnect(err.Error(), "CONFIG_GEN_FAILED")
		return a.GetDashboardState(), err
	}

	// 6. Start mihomo and exclude its PID from WinDivert interception
	startCtx, startCancel := context.WithTimeout(context.Background(), 15*time.Second)
	previousPID := a.mihomoMgr.PID()
	err = a.mihomoMgr.Start(startCtx, yamlBytes, mihomo.RuntimePorts{
		MixedPort: mixedPort,
		DNSPort:   dnsPort,
		APIPort:   apiPort,
		APISecret: apiSecret,
	})
	startCancel()
	a.tracker.RemoveExcludedPID(previousPID)
	if err != nil {
		a.failConnect(err.Error(), "MIHOMO_START_FAILED")
		return a.GetDashboardState(), err
	}
	a.tracker.AddExcludedPID(a.mihomoMgr.PID())

	a.mu.Lock()
	a.primaryExitProfileID = profile.ID
	a.exitRoutes = nextExitRoutes
	a.appListenerPorts = nextAppListenerPorts
	a.appliedDomainRoutesSig = nextAppliedSigs
	a.roleRoutes = nextRoleRoutes
	a.exitGateCache = make(map[string]*probe.GateReport)
	a.mu.Unlock()

	if a.roleGates != nil {
		for role, route := range nextRoleRoutes {
			a.roleGates.UpdateUpstream(role, fmt.Sprintf("127.0.0.1:%d", route.MixedPort))
		}
	}

	if len(extraExits) > 0 || len(appSubRules) > 0 {
		a.log.Info("mihomo", "已启用并发多出口分流：主通道 %s (:%d)，独立出口 %d 条，环境内域名子分流 %d 个", profile.Name, mixedPort, len(extraExits), len(appSubRules))
	}

	// Query active frontline node name (best effort)
	frontlineActive := ""
	if ctrl := a.mihomoMgr.Controller(); ctrl != nil && needsFrontline {
		qCtx, qCancel := context.WithTimeout(context.Background(), 3*time.Second)
		if grp, gErr := ctrl.GetGroup(qCtx, mihomo.FrontlineGroupName); gErr == nil {
			frontlineActive = grp.Now
		}
		qCancel()
	}
	a.mu.Lock()
	a.activeFrontlineNode = frontlineActive
	a.mu.Unlock()

	// 7. Run strict 3-part pre-launch gate
	a.transitionState(state.StatusChecking, "正在校验出口 IP、DNS 防泄漏与防绕行环境...")
	gateCtx, gateCancel := context.WithTimeout(context.Background(), 22*time.Second)
	activeApp, _ := a.store.ActiveApp()
	gateProfile := profile
	if probeProfileID != "" {
		gateProfile.ExpectedIP = ""
		gateProfile.StrictIPMatch = false
	}
	report := a.runGateChecksForApp(gateCtx, cfg, activeApp, gateProfile, useSubOnly, nic, mixedPort, primaryTarget)
	gateCancel()

	if report.Passed && probeProfileID != "" {
		locked, err := a.store.LockExpectedIP(probeProfileID, report.IP.MeasuredIP, report.IP.Country)
		if err != nil {
			a.failConnect("无法保存实测出口 IP: "+err.Error(), "IP_LOCK_FAILED")
			return a.GetDashboardState(), err
		}
		profile = locked
		report = gateWithLockedIP(report, locked.ExpectedIP)
	}
	a.mu.Lock()
	a.lastGate = &report
	a.exitGateCache[profile.ID] = &report
	now := report.CheckedAt
	a.lastHeartbeatAt = &now
	a.mu.Unlock()
	if a.ctx != nil {
		wailsRuntime.EventsEmit(a.ctx, "airlock:gate", report)
	}

	if !report.Passed {
		// If processes are still running (e.g. reconnecting from FROZEN), keep FROZEN protection!
		a.failConnect(report.Conclusion, "GATE_FAILED")
		a.emitRuntimeUpdate()
		return a.GetDashboardState(), errors.New(report.Conclusion)
	}

	// 8. Restore protection before starting runtime monitoring.
	if a.tracker.TrackedCount() > 0 {
		// Resuming from FROZEN protection (strict anti-fallback order: gates -> divert)
		a.mu.Lock()
		frozenSnapshot := make(map[string]bool, len(a.frozenApps))
		for k, v := range a.frozenApps {
			frozenSnapshot[k] = v
		}
		a.mu.Unlock()

		if a.roleGates != nil {
			for _, app := range cfg.TargetApps {
				if frozenSnapshot[app.ID] {
					a.roleGates.SetRoleFrozen("app:"+app.ID, true)
				} else {
					a.roleGates.SetRoleFrozen("app:"+app.ID, false)
				}
			}
			if browserTracked {
				a.roleGates.SetRoleFrozen(browser.IsolationRole, !browserRouteAvailable || frozenSnapshot[a.browserAppID])
			}
		}

		if err := a.ensureDivertEngineRunning(profile.UDP); err != nil {
			a.failConnect(err.Error(), "DIVERT_START_FAILED")
			return a.GetDashboardState(), err
		}
		a.mu.Lock()
		eng := a.divertEngine
		a.mu.Unlock()
		if eng != nil {
			for appID, isFrozen := range frozenSnapshot {
				if isFrozen {
					eng.SetRoleFrozen("app:"+appID, true)
				}
			}
			eng.SetRoleFrozen(browser.IsolationRole, browserTracked && (!browserRouteAvailable || frozenSnapshot[a.browserAppID]))
			eng.SetFrozen(false)
		}
		a.transitionState(state.StatusRunning, fmt.Sprintf("%s已恢复并持续保护中", profile.Name))
	} else {
		a.transitionState(state.StatusReady, fmt.Sprintf("%s已连接，体检全部通过", profile.Name))
	}

	a.startRuntimeMonitors(profile, cfg.Settings.HeartbeatIntervalSec, mixedPort, cfg.Settings.PhysicalInterfaceMode == config.InterfaceAuto)
	a.emitRuntimeUpdate()
	return a.GetDashboardState(), nil
}

func resolvePrimaryExit(cfg config.Config, store *config.Store) (profile config.ISPProfile, useSubOnly bool, ok bool) {
	if cfg.ActiveProfileID == config.SubscriptionOnlyProfileID || cfg.Subscription.UpstreamMode == config.UpstreamSubscriptionOnly {
		return config.ISPProfile{
			ID:   config.SubscriptionOnlyProfileID,
			Name: "仅前置订阅代理",
			UDP:  true,
		}, true, true
	}
	if store != nil {
		if p, found := store.ActiveProfile(); found {
			return p, false, true
		}
	}
	if len(cfg.Profiles) == 0 && (cfg.Subscription.URLEnc != "" || cfg.Subscription.ManualNodeRawURIEnc != "") {
		return config.ISPProfile{
			ID:   config.SubscriptionOnlyProfileID,
			Name: "仅前置订阅代理",
			UDP:  true,
		}, true, true
	}
	return config.ISPProfile{}, false, false
}

func (a *App) syncMachineProfileFromStore() {
	if a.store == nil {
		return
	}
	cfg := a.store.Get()
	if p, _, ok := resolvePrimaryExit(cfg, a.store); ok {
		a.machine.SetProfile(p.ID, p.Name)
	} else {
		a.machine.SetProfile("", "")
	}
}

func (a *App) prepareUpstreamNodes(cfg config.Config, physicalIfIndex uint32, forceFrontline bool) ([]mihomo.ProxyNode, *mihomo.ProxyNode, error) {
	mode := cfg.Subscription.UpstreamMode
	if mode == config.UpstreamDirectISP && !forceFrontline {
		return nil, nil, nil
	}
	if mode == config.UpstreamManualNode || (forceFrontline && cfg.Subscription.URLEnc == "" && cfg.Subscription.ManualNodeRawURIEnc != "") {
		rawURI, err := crypto.UnprotectString(cfg.Subscription.ManualNodeRawURIEnc)
		if err != nil {
			return nil, nil, err
		}
		if strings.TrimSpace(rawURI) == "" {
			return nil, nil, errors.New("已选择手动单节点前置模式，但尚未配置有效节点链接")
		}
		node, err := mihomo.ParseProxyURI(rawURI)
		if err != nil {
			return nil, nil, fmt.Errorf("解析手动前置节点失败: %w", err)
		}
		return nil, &node, nil
	}

	// Subscription or SubscriptionOnly: prefer cached decrypted nodes unless expired or empty
	var cached []mihomo.ProxyNode
	if rawJSON, err := crypto.UnprotectString(cfg.Subscription.CachedProxiesEnc); err == nil && rawJSON != "" {
		if err := json.Unmarshal([]byte(rawJSON), &cached); err != nil {
			cached = nil
		}
	}
	needFetch := cfg.Subscription.LastUpdatedAt == nil
	if !needFetch && cfg.Subscription.AutoUpdateHours > 0 {
		if time.Since(*cfg.Subscription.LastUpdatedAt) > time.Duration(cfg.Subscription.AutoUpdateHours)*time.Hour {
			needFetch = true
		}
	}

	if !needFetch && len(cached) > 0 {
		return cached, nil, nil
	}

	subURL, err := crypto.UnprotectString(cfg.Subscription.URLEnc)
	if err != nil {
		return nil, nil, err
	}
	if strings.TrimSpace(subURL) == "" {
		if mode == config.UpstreamSubscriptionOnly || forceFrontline {
			return nil, nil, errors.New("已启用「仅前置订阅代理」，请先在「设置 → 前置订阅」配置订阅链接或手动单节点")
		}
		return nil, nil, errors.New("请先配置前置代理订阅链接，或切换为「仅前置订阅代理 / 手动单节点 / 直连静态 ISP」")
	}

	fetchCtx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	rawBody, fetchErr := mihomo.FetchSubscription(fetchCtx, subURL, cfg.Subscription.FetchMode, physicalIfIndex)
	cancel()
	if fetchErr != nil {
		// Fallback to cached nodes if network fetch temporarily failed
		if len(cached) > 0 {
			a.log.Warn("sub", "自动刷新订阅失败，回退使用本地缓存节点: %v", fetchErr)
			return cached, nil, nil
		}
		return nil, nil, fetchErr
	}

	nodes, err := mihomo.ParseSubscriptionContent(rawBody)
	if err != nil {
		return nil, nil, err
	}
	rawJSON, err := json.Marshal(nodes)
	if err != nil {
		return nil, nil, err
	}
	if err := a.store.SaveCachedProxies(cfg.Subscription.URLEnc, rawJSON, mihomo.ToNodeMetas(nodes)); err != nil {
		a.log.Warn("sub", "无法保存订阅缓存: %v", err)
	}
	return nodes, nil, nil
}

func (a *App) runGateChecksForApp(
	ctx context.Context,
	cfg config.Config,
	targetApp config.TargetApp,
	profile config.ISPProfile,
	useSubOnly bool,
	nic network.PhysicalAdapter,
	mixedPort int,
	latencyProxyName string,
) probe.GateReport {
	expectedIP := profile.ExpectedIP
	strictMatch := profile.StrictIPMatch
	if useSubOnly {
		expectedIP = ""
		strictMatch = false
	}
	ipRes := probe.CheckExitIP(ctx, mixedPort, expectedIP, strictMatch)
	if useSubOnly && ipRes.OK {
		ipRes.Message = "已通过仅前置订阅代理连通公网出口"
	}

	var dnsRes probe.DNSCheckResult
	if ipRes.MeasuredIP != "" {
		dnsRes = probe.CheckDNSExits(ctx, mixedPort, ipRes.CountryCode)
	} else {
		dnsRes = probe.DNSCheckResult{OK: false, Message: "出口 IP 未通，跳过 DNS 校验"}
	}

	tzCmp := probe.CompareTimezones(ipRes.Timezone)

	if strings.TrimSpace(targetApp.ID) == "" {
		var hasActive bool
		targetApp, hasActive = a.store.ActiveApp()
		if !hasActive {
			targetApp = config.DefaultAntigravityApp()
		}
	}
	targetExe := ""
	if targetApp.Kind == config.AppKindCLITerminal {
		targetExe = process.ResolveShellExePath(targetApp.ExePath)
	} else {
		targetExe = strings.TrimSpace(targetApp.ExePath)
		if targetExe == "" {
			targetExe = process.DetectAppExePath(targetApp.PresetKey)
		}
	}
	appFound := targetExe != "" && process.ExecutableExists(targetExe)

	bypassRes := probe.BypassCheckResult{
		OK:               true,
		AntigravityFound: appFound,
		DriverReady:      true,
		PhysicalNIC:      nic.FriendlyName,
		Message:          "WinDivert 驱动与物理网卡绑定就绪",
	}
	if appFound {
		if targetApp.PresetKey == "antigravity" {
			bypassRes.Message = "已识别官方 Antigravity，驱动和过滤配置已就绪"
		} else {
			bypassRes.Message = fmt.Sprintf("已识别 %s，驱动和过滤配置已就绪", targetApp.Name)
		}
	} else {
		bypassRes.Message = fmt.Sprintf("驱动与过滤已就绪（未自动找到 %s，请在设置中指定路径）", targetApp.Name)
	}

	var chainLatency int
	if ctrl := a.mihomoMgr.Controller(); ctrl != nil && !strings.EqualFold(strings.TrimSpace(latencyProxyName), "DIRECT") {
		latTarget := strings.TrimSpace(latencyProxyName)
		if latTarget == "" {
			if useSubOnly {
				latTarget = mihomo.FrontlineGroupName
			} else {
				latTarget = mihomo.StaticISPProxyName
			}
		}
		latCtx, latCancel := context.WithTimeout(ctx, 5*time.Second)
		if ms, err := ctrl.TestProxyDelay(latCtx, latTarget, 4500); err == nil {
			chainLatency = ms
		}
		latCancel()
	}

	passed := ipRes.OK && dnsRes.OK && bypassRes.OK
	conclusion := "检查通过，可安全进入隔离通道"
	if useSubOnly {
		conclusion = "检查通过，已启用仅前置订阅代理隔离通道"
	}
	warning := ""
	if !ipRes.OK {
		conclusion = ipRes.Message
	} else if !dnsRes.OK {
		conclusion = dnsRes.Message
	} else if !useSubOnly && ipRes.MatchMode == "unlocked" {
		warning = "尚未锁定预期出口 IP，建议点击实测旁按钮一键锁定"
	} else if !tzCmp.SameOffset {
		warning = "本机与出口 IP 时区不同，登录网页可能需要验证"
	}

	return probe.GateReport{
		Passed:         passed,
		Conclusion:     conclusion,
		WarningNote:    warning,
		CheckedAt:      time.Now(),
		IP:             ipRes,
		DNS:            dnsRes,
		Timezone:       tzCmp,
		Bypass:         bypassRes,
		ChainLatencyMs: chainLatency,
	}
}

func (a *App) startRuntimeMonitors(profile config.ISPProfile, intervalSec, mixedPort int, autoNIC bool) {
	a.heartbeat.Start(
		mixedPort,
		func() (string, bool) {
			if current, ok := a.store.ProfileByID(profile.ID); ok {
				return current.ExpectedIP, current.StrictIPMatch
			}
			return profile.ExpectedIP, profile.StrictIPMatch
		},
		intervalSec,
		func(res probe.IPCheckResult, checkedAt time.Time) {
			a.mu.Lock()
			a.lastHeartbeatAt = &checkedAt
			if a.lastGate != nil {
				updated := *a.lastGate
				updated.IP = res
				updated.CheckedAt = checkedAt
				a.lastGate = &updated
				a.exitGateCache[a.primaryExitProfileID] = &updated
			}
			a.mu.Unlock()
			if a.ctx != nil {
				wailsRuntime.EventsEmit(a.ctx, "airlock:heartbeat", checkedAt)
			}
		},
		func(ctx context.Context, reason string) {
			a.channelMu.Lock()
			defer a.channelMu.Unlock()
			if ctx.Err() != nil || a.allowExit.Load() {
				return
			}
			a.log.Warn("probe", "运行期心跳监测异常: %s", reason)
			if a.tracker.TrackedCount() > 0 {
				a.enterFrozenProtection("通道监测异常: " + reason)
			} else {
				a.stopRouteWatcher()
				a.stopMihomo()
				a.transitionState(state.StatusError, reason, "HEARTBEAT_LOST")
			}
		},
	)

	a.stopRouteWatcher()
	if autoNIC {
		a.mu.Lock()
		curNIC := ""
		if a.activeNIC != nil {
			curNIC = a.activeNIC.FriendlyName
		}
		a.mu.Unlock()

		if rw, err := network.StartRouteWatcher(curNIC, func(newNIC network.PhysicalAdapter) {
			a.log.Info("network", "检测到物理网卡切换: %s (%s)", newNIC.FriendlyName, newNIC.Kind)
			if a.ctx != nil {
				wailsRuntime.EventsEmit(a.ctx, "airlock:network-changed", newNIC)
			}
		}); err == nil {
			a.mu.Lock()
			a.routeWatcher = rw
			a.mu.Unlock()
		}
	}
}

// LaunchApp launches the specified managed app (or the active primary app if appID is empty)
// using its AppKind isolation strategy with CREATE_SUSPENDED PID injection.
func (a *App) LaunchApp(appID string, forceIsolatedDir bool) (LaunchResult, error) {
	a.channelMu.Lock()
	defer a.channelMu.Unlock()
	return a.launchApp(appID, forceIsolatedDir, nil)
}

func (a *App) launchApp(appID string, forceIsolatedDir bool, confirmedConflicts []uint32) (LaunchResult, error) {
	if a.allowExit.Load() || a.store == nil {
		return LaunchResult{}, errors.New("Airlock 当前无法启动受控应用")
	}
	cur := a.machine.Current().Status
	if cur != state.StatusReady && cur != state.StatusRunning {
		return LaunchResult{Message: "请先连接并通过专线检查后再打开受控应用"}, errors.New("gateway not ready")
	}

	var targetApp config.TargetApp
	var found bool
	if strings.TrimSpace(appID) != "" {
		targetApp, found = a.store.GetApp(appID)
	} else {
		targetApp, found = a.store.ActiveApp()
	}
	if !found {
		return LaunchResult{Message: "未找到目标受控应用，请在设置中添加或选择"}, errors.New("target app not found")
	}
	if !targetApp.Enabled {
		return LaunchResult{}, fmt.Errorf("环境「%s」已停用", targetApp.Name)
	}

	a.mu.Lock()
	isEnvFrozen := a.frozenApps[targetApp.ID]
	routesPending := domainRoutesSignature(targetApp) != a.appliedDomainRoutesSig[targetApp.ID]
	a.mu.Unlock()
	if routesPending {
		return LaunchResult{}, errors.New("此环境的出口分流配置尚未生效，请先重载通道")
	}
	if isEnvFrozen {
		return LaunchResult{
			AppID:   targetApp.ID,
			AppName: targetApp.Name,
			Message: fmt.Sprintf("环境「%s」当前处于单环境冻结保护状态，请先点击「恢复此环境通道」", targetApp.Name),
		}, errors.New("environment channel is frozen")
	}

	var exePath string
	if targetApp.Kind == config.AppKindCLITerminal {
		if strings.EqualFold(filepath.Base(strings.TrimSpace(targetApp.ExePath)), "wt.exe") {
			return LaunchResult{AppID: targetApp.ID, AppName: targetApp.Name, Message: "严禁使用 wt.exe（Windows Terminal 单实例会脱离进程树追踪），请选择 pwsh.exe 或 powershell.exe"}, errors.New("wt.exe is not allowed")
		}
		exePath = process.ResolveShellExePath(targetApp.ExePath)
		if exePath == "" {
			return LaunchResult{AppID: targetApp.ID, AppName: targetApp.Name, Message: "未检测到可用的 PowerShell (pwsh.exe / powershell.exe)，请在设置中指定路径"}, errors.New("shell not found")
		}
		if !process.ExecutableExists(exePath) {
			return LaunchResult{AppID: targetApp.ID, AppName: targetApp.Name, Message: fmt.Sprintf("终端程序不存在或不可访问: %s", exePath)}, fmt.Errorf("shell not accessible: %s", exePath)
		}
	} else {
		exePath = strings.TrimSpace(targetApp.ExePath)
		if exePath == "" {
			exePath = process.DetectAppExePath(targetApp.PresetKey)
		}
		if exePath == "" {
			return LaunchResult{
				AppID:   targetApp.ID,
				AppName: targetApp.Name,
				Message: fmt.Sprintf("未检测到 %s 的可执行文件，请在「设置 → 应用与系统」中手动选择 .exe 或导入快捷方式", targetApp.Name),
			}, fmt.Errorf("executable path not found for %s", targetApp.Name)
		}
		if !process.ExecutableExists(exePath) {
			return LaunchResult{
				AppID:   targetApp.ID,
				AppName: targetApp.Name,
				Message: fmt.Sprintf("%s 的可执行文件路径无效或不存在: %s", targetApp.Name, exePath),
			}, fmt.Errorf("executable not accessible: %s", exePath)
		}
	}

	useIso := targetApp.Kind == config.AppKindElectron && (forceIsolatedDir || targetApp.UseIsolatedDataDir)
	if targetApp.Kind != config.AppKindCLITerminal && targetApp.CheckSingleInstance && !useIso {
		if len(confirmedConflicts) > 0 {
			if err := process.TerminateAppConflicts(a.tracker, exePath, confirmedConflicts); err != nil {
				return LaunchResult{}, fmt.Errorf("关闭旧实例失败: %w", err)
			}
		}
		conflicts, err := process.DetectUntrackedApp(a.tracker, exePath)
		if err != nil {
			return LaunchResult{}, fmt.Errorf("无法确认是否存在非隔离实例: %w", err)
		}
		if len(conflicts) > 0 {
			return LaunchResult{
				Launched:  false,
				AppID:     targetApp.ID,
				AppName:   targetApp.Name,
				Conflicts: conflicts,
				Message:   fmt.Sprintf("检测到本机已有 %d 个非隔离运行的 %s 进程，直接启动可能被单实例机制接管导致隔离失效", len(conflicts), targetApp.Name),
			}, nil
		}
	}

	desiredProfileID := targetApp.ProfileID
	var appRoute runtimeExitRoute
	var hasAppRoute bool
	a.mu.Lock()
	primaryRoute, hasPrimary := a.exitRoutes[a.primaryExitProfileID]
	if desiredProfileID == config.DirectBypassProfileID {
		if subPort := a.appListenerPorts[targetApp.ID]; subPort > 0 {
			appRoute = runtimeExitRoute{
				ProfileID:   config.DirectBypassProfileID,
				ProfileName: "默认直连（按域名分流）",
				ProxyTarget: "DIRECT",
				MixedPort:   subPort,
				AllowUDP:    true,
			}
			hasAppRoute = true
		}
	} else {
		if desiredProfileID == "" {
			desiredProfileID = a.primaryExitProfileID
		}
		appRoute, hasAppRoute = a.exitRoutes[desiredProfileID]
	}
	a.mu.Unlock()

	if targetApp.ProfileID == config.DirectBypassProfileID && !hasAppRoute {
		return LaunchResult{
			AppID:   targetApp.ID,
			AppName: targetApp.Name,
			Message: fmt.Sprintf("环境「%s」已设为默认直连（按域名分流），请先点击「重载通道以应用新配置」使其生效", targetApp.Name),
		}, errors.New("direct bypass listener not active in current mihomo session")
	}
	if targetApp.ProfileID != "" && targetApp.ProfileID != config.DirectBypassProfileID && !hasAppRoute {
		return LaunchResult{
			AppID:   targetApp.ID,
			AppName: targetApp.Name,
			Message: fmt.Sprintf("应用「%s」绑定的专属出口档案尚未随本次通道启动，请先断开并重新连接通道使其生效", targetApp.Name),
		}, errors.New("bound profile not active in current mihomo session")
	}
	if !hasAppRoute {
		if hasPrimary {
			appRoute = primaryRoute
		} else {
			appRoute = runtimeExitRoute{
				ProfileID:   config.SubscriptionOnlyProfileID,
				ProfileName: "默认通道",
				MixedPort:   a.mihomoMgr.Ports().MixedPort,
				AllowUDP:    true,
			}
		}
	}
	if err := a.checkMountedExit(appRoute); err != nil {
		return LaunchResult{}, err
	}

	defaultUDP := appRoute.AllowUDP
	if hasPrimary {
		defaultUDP = primaryRoute.AllowUDP
	}
	if err := a.ensureDivertEngineRunning(defaultUDP); err != nil {
		return LaunchResult{AppID: targetApp.ID, AppName: targetApp.Name, Message: err.Error()}, err
	}

	appRole := "app:" + targetApp.ID
	effectiveUpstreamPort := appRoute.MixedPort
	a.mu.Lock()
	if subPort := a.appListenerPorts[targetApp.ID]; subPort > 0 {
		effectiveUpstreamPort = subPort
	}
	a.mu.Unlock()

	effectiveProxyPort := effectiveUpstreamPort
	if a.roleGates != nil {
		gatePort, gErr := a.roleGates.EnsureGate(appRole, fmt.Sprintf("127.0.0.1:%d", effectiveUpstreamPort))
		if gErr != nil {
			return LaunchResult{AppID: targetApp.ID, AppName: targetApp.Name, Message: gErr.Error()}, gErr
		}
		a.roleGates.SetRoleFrozen(appRole, false)
		effectiveProxyPort = gatePort
	}
	a.mu.Lock()
	eng := a.divertEngine
	a.mu.Unlock()
	if eng != nil {
		eng.ClearRoleFrozen(appRole)
	}

	isolatedDir := ""
	if useIso {
		isolatedDir = strings.TrimSpace(targetApp.IsolatedDataDirPath)
		if isolatedDir == "" {
			if targetApp.ID == "app_antigravity" || targetApp.PresetKey == "antigravity" {
				isolatedDir = filepath.Join(a.runtimeDir, "antigravity-isolated-profile")
			} else {
				isolatedDir = filepath.Join(a.runtimeDir, "isolated-profile-"+sanitizeAppSlug(targetApp.ID))
			}
		}
	}

	extraArgs := process.SplitCommandLineArgs(targetApp.ExtraArgs)
	effectiveExtra := extraArgs
	if targetApp.Kind == config.AppKindElectron {
		effectiveExtra = process.FilterConflictingExtraArgs(extraArgs, useIso)
	}

	measuredHint := ""
	a.mu.Lock()
	if g := a.exitGateCache[appRoute.ProfileID]; g != nil {
		measuredHint = g.IP.MeasuredIP
	} else if appRoute.ProfileID == a.primaryExitProfileID {
		measuredHint = a.currentMeasuredIP()
	}
	a.mu.Unlock()

	exitSummary := buildMaskedExitSummary(appRoute.ProfileName, measuredHint)
	pid, err := process.LaunchIsolated(process.LaunchOptions{
		Kind:                targetApp.Kind,
		AppName:             targetApp.Name,
		ExitSummary:         exitSummary,
		ExePath:             exePath,
		MixedPort:           effectiveProxyPort,
		UseIsolatedDataDir:  useIso,
		IsolatedDataDirPath: isolatedDir,
		ExtraArgs:           effectiveExtra,
		WorkDir:             targetApp.WorkDir,
		StartupCommand:      targetApp.StartupCommand,
		Role:                appRole,
		Log:                 a.log,
	}, a.tracker)
	if err != nil {
		return LaunchResult{AppID: targetApp.ID, AppName: targetApp.Name, Message: err.Error()}, err
	}

	a.transitionState(state.StatusRunning, fmt.Sprintf("%s · %s 已进入并持续受控保护中", appRoute.ProfileName, targetApp.Name))
	a.log.Info("process", "已隔离启动 %s [%s] -> 出口「%s」(闸门 :%d -> mihomo :%d, PID=%d)", targetApp.Name, targetApp.Kind, appRoute.ProfileName, effectiveProxyPort, appRoute.MixedPort, pid)
	a.emitRuntimeUpdate()
	return LaunchResult{
		Launched: true,
		AppID:    targetApp.ID,
		AppName:  targetApp.Name,
		PID:      pid,
		Message:  fmt.Sprintf("已安全启动 %s（出口：%s）", targetApp.Name, appRoute.ProfileName),
	}, nil
}

// KillUntrackedAndLaunchApp closes conflicting non-isolated instances for appID and launches cleanly.
func (a *App) KillUntrackedAndLaunchApp(appID string, pids []uint32) (LaunchResult, error) {
	a.channelMu.Lock()
	defer a.channelMu.Unlock()
	return a.launchApp(appID, false, pids)
}

// LaunchAntigravity is a backward-compatible wrapper for launching the active primary app.
func (a *App) LaunchAntigravity(forceIsolatedDir bool) (LaunchResult, error) {
	return a.LaunchApp("", forceIsolatedDir)
}

// KillUntrackedAndLaunch is a backward-compatible wrapper for KillUntrackedAndLaunchApp.
func (a *App) KillUntrackedAndLaunch(pids []uint32) (LaunchResult, error) {
	return a.KillUntrackedAndLaunchApp("", pids)
}

func (a *App) currentMeasuredIP() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.lastGate != nil {
		return a.lastGate.IP.MeasuredIP
	}
	return ""
}

func buildMaskedExitSummary(profileName, measuredIP string) string {
	var parts []string
	if strings.TrimSpace(profileName) != "" {
		parts = append(parts, strings.TrimSpace(profileName))
	}
	if ip := strings.TrimSpace(measuredIP); ip != "" {
		parts = append(parts, crypto.MaskIP(ip))
	}
	return strings.Join(parts, " ")
}

func sanitizeAppSlug(id string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(strings.TrimSpace(id)) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			b.WriteRune(r)
		}
	}
	if b.Len() == 0 {
		return "custom"
	}
	return b.String()
}

// LaunchIsolatedBrowser opens Edge/Chrome in isolated mode tracked by WinDivert for OAuth login
// using the primary exit channel.
func (a *App) LaunchIsolatedBrowser(startURL string) (uint32, error) {
	return a.LaunchIsolatedBrowserForApp("", startURL)
}

// LaunchIsolatedBrowserForApp uses the environment's mounted exit, or the primary exit for an empty appID.
func (a *App) LaunchIsolatedBrowserForApp(appID, startURL string) (uint32, error) {
	a.channelMu.Lock()
	defer a.channelMu.Unlock()
	if a.allowExit.Load() || a.store == nil {
		return 0, errors.New("Airlock 当前无法启动隔离浏览器")
	}
	cur := a.machine.Current().Status
	if cur != state.StatusReady && cur != state.StatusRunning {
		return 0, errors.New("请先连接并通过专线检查后再打开隔离登录浏览器")
	}

	appID = strings.TrimSpace(appID)
	browserRunning := a.tracker.RoleCounts()[browser.IsolationRole] > 0
	if browserRunning && appID != a.browserAppID {
		return 0, errors.New("请先关闭已有隔离浏览器，再切换绑定环境")
	}

	cfg := a.store.Get()
	var appCfg config.TargetApp
	if appID != "" {
		var ok bool
		appCfg, ok = a.store.GetApp(appID)
		if !ok || !appCfg.Enabled {
			return 0, errors.New("所选隔离环境不存在或已停用")
		}
	}

	a.mu.Lock()
	primaryRoute := a.exitRoutes[a.primaryExitProfileID]
	chosenRoute := primaryRoute
	if appID != "" {
		if a.frozenApps[appID] || domainRoutesSignature(appCfg) != a.appliedDomainRoutesSig[appID] {
			a.mu.Unlock()
			return 0, errors.New("请先恢复所选环境或重载其分流配置")
		}
		desiredID := strings.TrimSpace(appCfg.ProfileID)
		if desiredID != "" {
			chosenRoute = a.exitRoutes[desiredID]
		}
		if desiredID == config.DirectBypassProfileID {
			chosenRoute = runtimeExitRoute{ProfileName: "默认直连（按域名分流）", AllowUDP: true}
		}
		if subPort := a.appListenerPorts[appID]; subPort > 0 && (chosenRoute.MixedPort > 0 || desiredID == config.DirectBypassProfileID) {
			chosenRoute.MixedPort = subPort
		}
	}
	if chosenRoute.MixedPort <= 0 {
		a.mu.Unlock()
		return 0, errors.New("所选环境的出口尚未挂载，请先重载通道")
	}
	baseRoute := a.exitRoutes[chosenRoute.ProfileID]
	a.mu.Unlock()
	if err := a.checkMountedExit(baseRoute); err != nil {
		return 0, err
	}

	a.mu.Lock()
	a.roleRoutes[browser.IsolationRole] = divert.RouteTarget{
		MixedPort: chosenRoute.MixedPort,
		AllowUDP:  chosenRoute.AllowUDP,
	}
	a.mu.Unlock()

	gatePort, err := a.roleGates.EnsureGate(browser.IsolationRole, fmt.Sprintf("127.0.0.1:%d", chosenRoute.MixedPort))
	if err != nil {
		return 0, err
	}
	if err := a.ensureDivertEngineRunning(primaryRoute.AllowUDP); err != nil {
		if !browserRunning {
			a.roleGates.CloseRole(browser.IsolationRole)
		}
		return 0, err
	}

	pid, browserName, err := browser.LaunchIsolatedBrowser(gatePort, a.runtimeDir, startURL, cfg.Settings.CustomBrowserPath, a.tracker, a.log)
	if err != nil {
		if !browserRunning {
			a.roleGates.CloseRole(browser.IsolationRole)
		}
		return 0, err
	}
	a.browserAppID = appID
	a.transitionState(state.StatusRunning, fmt.Sprintf("隔离登录浏览器 (%s) 已在「%s」通道中运行", browserName, chosenRoute.ProfileName))
	if appCfg.Name != "" {
		a.log.Info("browser", "已启动隔离登录浏览器 %s (跟随环境「%s」-> 出口「%s」:%d, PID=%d)", browserName, appCfg.Name, chosenRoute.ProfileName, chosenRoute.MixedPort, pid)
	} else {
		a.log.Info("browser", "已启动隔离登录浏览器 %s (出口「%s」:%d, PID=%d)", browserName, chosenRoute.ProfileName, chosenRoute.MixedPort, pid)
	}
	a.emitRuntimeUpdate()
	return pid, nil
}

// DisconnectChannel is kept for backward compatibility and delegates to DisconnectAllChannels.
func (a *App) DisconnectChannel() (DashboardState, error) {
	return a.DisconnectAllChannels()
}

// DisconnectAllChannels disconnects the entire gateway; if any tracked processes are running,
// enters global FROZEN kill-switch protection without killing windows.
func (a *App) DisconnectAllChannels() (DashboardState, error) {
	a.channelMu.Lock()
	defer a.channelMu.Unlock()
	if a.allowExit.Load() {
		return a.GetDashboardState(), errors.New("Airlock 正在退出")
	}
	a.heartbeat.Stop()
	a.stopRouteWatcher()

	if a.tracker.TrackedCount() > 0 {
		a.enterFrozenProtection("全部通道已断开，所有受控环境已进入全局冻结保护")
	} else {
		if a.roleGates != nil {
			a.roleGates.CloseAll()
		}
		a.stopDivertEngine()
		a.stopMihomo()
		a.mu.Lock()
		a.frozenApps = make(map[string]bool)
		a.exitGateCache = make(map[string]*probe.GateReport)
		a.exitRoutes = make(map[string]runtimeExitRoute)
		a.appListenerPorts = make(map[string]int)
		a.appliedDomainRoutesSig = make(map[string]string)
		a.mu.Unlock()
		a.transitionState(state.StatusIdle, "全部通道已安全断开")
	}
	a.emitRuntimeUpdate()
	return a.GetDashboardState(), nil
}

// ReloadChannels safely reloads the mihomo core to mount newly assigned exit profiles,
// keeping any already-running tracked processes globally frozen during the brief swap.
func (a *App) ReloadChannels() (DashboardState, error) {
	if !a.channelMu.TryLock() {
		return a.GetDashboardState(), errors.New("隔离通道正在执行其他操作，请稍候")
	}
	defer a.channelMu.Unlock()
	if a.allowExit.Load() {
		return a.GetDashboardState(), errors.New("Airlock 正在退出")
	}
	a.heartbeat.Stop()
	a.stopRouteWatcher()

	if a.tracker.TrackedCount() > 0 {
		a.enterFrozenProtection("正在冻结保护存量进程并重载以挂载新出口...")
	} else {
		if a.roleGates != nil {
			a.roleGates.CloseAll()
		}
		a.stopDivertEngine()
		a.stopMihomo()
		a.transitionState(state.StatusIdle, "正在重载隔离通道...")
	}
	return a.connectAndCheck("")
}

// FreezeAppChannel independently freezes a single environment without interrupting mihomo or any other environment.
// Strict anti-fallback order: lock WinDivert raw packets FIRST, then sever the app's loopback gate SECOND.
func (a *App) FreezeAppChannel(appID string) (DashboardState, error) {
	a.channelMu.Lock()
	defer a.channelMu.Unlock()
	if a.store == nil {
		return a.GetDashboardState(), errors.New("配置存储未初始化")
	}
	targetApp, found := a.store.GetApp(appID)
	if !found {
		return a.GetDashboardState(), errors.New("未找到目标隔离环境")
	}
	cur := a.machine.Current().Status
	if cur != state.StatusReady && cur != state.StatusRunning {
		return a.GetDashboardState(), errors.New("全局通道未连接，请先连接全部通道")
	}
	role := "app:" + targetApp.ID
	if a.tracker.RoleCounts()[role] <= 0 {
		return a.GetDashboardState(), errors.New("当前环境没有运行中的受控进程，无需冻结")
	}
	freezeBrowser := a.browserAppID == targetApp.ID

	a.mu.Lock()
	a.frozenApps[targetApp.ID] = true
	eng := a.divertEngine
	a.mu.Unlock()

	// 1. Lock raw WinDivert packets & sever netstack/UDP sessions FIRST to eliminate direct fallback window
	if eng != nil {
		eng.SetRoleFrozen(role, true)
		if freezeBrowser {
			eng.SetRoleFrozen(browser.IsolationRole, true)
		}
	}
	// 2. Sever active loopback proxy tunnels & reject new loopback connections SECOND
	if a.roleGates != nil {
		a.roleGates.SetRoleFrozen(role, true)
		if freezeBrowser {
			a.roleGates.SetRoleFrozen(browser.IsolationRole, true)
		}
	}

	a.log.Warn("app", "已独立冻结环境「%s」的网络通道，其余隔离环境不受影响", targetApp.Name)
	a.emitRuntimeUpdate()
	return a.GetDashboardState(), nil
}

// ResumeAppChannel resumes an independently frozen environment in 0s without restarting mihomo.
// Strict reverse order: open loopback proxy gate FIRST, then unfreeze WinDivert raw packet forwarding SECOND.
func (a *App) ResumeAppChannel(appID string) (DashboardState, error) {
	a.channelMu.Lock()
	defer a.channelMu.Unlock()
	if a.store == nil {
		return a.GetDashboardState(), errors.New("配置存储未初始化")
	}
	cur := a.machine.Current().Status
	if cur != state.StatusReady && cur != state.StatusRunning {
		return a.GetDashboardState(), errors.New("全局通道尚未连接或处于全断冻结中，请先连接全部通道")
	}
	targetApp, found := a.store.GetApp(appID)
	if !found {
		return a.GetDashboardState(), errors.New("未找到目标隔离环境")
	}
	role := "app:" + targetApp.ID

	a.mu.Lock()
	resumeBrowser := a.browserAppID == targetApp.ID && a.roleRoutes[browser.IsolationRole].MixedPort > 0
	delete(a.frozenApps, targetApp.ID)
	eng := a.divertEngine
	a.mu.Unlock()

	// 1. Re-open loopback proxy gate FIRST
	if a.roleGates != nil {
		a.roleGates.SetRoleFrozen(role, false)
		if resumeBrowser {
			a.roleGates.SetRoleFrozen(browser.IsolationRole, false)
		}
	}
	// 2. Unfreeze WinDivert raw packets SECOND
	if eng != nil {
		eng.SetRoleFrozen(role, false)
		if resumeBrowser {
			eng.SetRoleFrozen(browser.IsolationRole, false)
		}
	}

	a.log.Info("app", "已恢复环境「%s」的网络隔离通道", targetApp.Name)
	a.emitRuntimeUpdate()
	return a.GetDashboardState(), nil
}

// CloseAppProcesses terminates only the tracked processes belonging to appID (including sidecars)
// and cleans up its single-environment freeze state and loopback gate without touching other environments.
func (a *App) CloseAppProcesses(appID string) (DashboardState, error) {
	a.channelMu.Lock()
	defer a.channelMu.Unlock()
	if a.store == nil {
		return a.GetDashboardState(), errors.New("配置存储未初始化")
	}
	targetApp, found := a.store.GetApp(appID)
	if !found {
		return a.GetDashboardState(), errors.New("未找到目标隔离环境")
	}
	role := "app:" + targetApp.ID
	closeBrowser := a.browserAppID == targetApp.ID
	var processes []process.TrackedProcess
	for _, tracked := range a.tracker.TrackedPIDs() {
		trackedRole := divert.NormalizeRoleKey(tracked.Role)
		if trackedRole == role || (closeBrowser && trackedRole == browser.IsolationRole) {
			processes = append(processes, tracked)
		}
	}
	if len(processes) > 0 {
		terminateErr := process.TerminateProcesses(processes)
		refreshErr := a.tracker.RefreshOnce()
		counts := a.tracker.RoleCounts()
		if refreshErr != nil || counts[role] > 0 || (closeBrowser && counts[browser.IsolationRole] > 0) {
			if terminateErr != nil {
				a.log.Warn("process", "关闭「%s」部分进程失败: %v", targetApp.Name, terminateErr)
			}
			return a.GetDashboardState(), fmt.Errorf("未能确认「%s」的受控进程已全部关闭，隔离保护仍在运行", targetApp.Name)
		}
	}

	a.mu.Lock()
	delete(a.frozenApps, targetApp.ID)
	eng := a.divertEngine
	a.mu.Unlock()

	if eng != nil {
		eng.ClearRoleFrozen(role)
	}
	if a.roleGates != nil {
		a.roleGates.CloseRole(role)
	}

	a.log.Info("process", "已关闭环境「%s」的 %d 个受控进程并释放独立闸门", targetApp.Name, len(processes))
	a.emitRuntimeUpdate()
	return a.GetDashboardState(), nil
}

// ProbeAppExit executes an on-demand 3-part health probe against the exit profile bound to appID.
func (a *App) ProbeAppExit(appID string) (DashboardState, error) {
	if a.store == nil {
		return a.GetDashboardState(), errors.New("配置存储未初始化")
	}
	probeSession := a.mihomoMgr.Ports().APISecret
	cur := a.machine.Current().Status
	if cur != state.StatusReady && cur != state.StatusRunning {
		return a.GetDashboardState(), errors.New("请先连接全局通道后再实测该环境出口")
	}
	targetApp, found := a.store.GetApp(appID)
	if !found {
		return a.GetDashboardState(), errors.New("未找到目标隔离环境")
	}

	cfg := a.store.Get()
	a.mu.Lock()
	nic := a.activeNIC
	primaryID := a.primaryExitProfileID
	desiredID := strings.TrimSpace(targetApp.ProfileID)
	isDirectBypass := desiredID == config.DirectBypassProfileID
	var appRoute runtimeExitRoute
	var hasRoute bool
	if isDirectBypass {
		if subPort := a.appListenerPorts[appID]; subPort > 0 && config.HasActiveDomainRoutes(targetApp.DomainRoutes) {
			appRoute = runtimeExitRoute{
				ProfileID:   config.DirectBypassProfileID,
				ProfileName: "默认直连（按域名分流）",
				ProxyTarget: "DIRECT",
				MixedPort:   subPort,
				AllowUDP:    true,
			}
			hasRoute = true
		}
	} else {
		if desiredID == "" {
			desiredID = primaryID
		}
		appRoute, hasRoute = a.exitRoutes[desiredID]
	}
	a.mu.Unlock()

	if !hasRoute {
		return a.GetDashboardState(), fmt.Errorf("环境「%s」绑定的新配置尚未在本次通道中挂载，请先点击「重载通道以应用新配置」", targetApp.Name)
	}
	var effNIC network.PhysicalAdapter
	if nic != nil {
		effNIC = *nic
	}

	useSubOnly := isDirectBypass || desiredID == config.SubscriptionOnlyProfileID
	exitProfile := config.ISPProfile{
		ID:   desiredID,
		Name: appRoute.ProfileName,
		UDP:  true,
	}
	if !useSubOnly {
		for _, prof := range cfg.Profiles {
			if prof.ID == desiredID {
				exitProfile = prof
				break
			}
		}
	}

	probeCtx, cancel := context.WithTimeout(context.Background(), 22*time.Second)
	report := a.runGateChecksForApp(probeCtx, cfg, targetApp, exitProfile, useSubOnly, effNIC, appRoute.MixedPort, appRoute.ProxyTarget)
	cancel()

	a.channelMu.Lock()
	defer a.channelMu.Unlock()
	if probeSession == "" || probeSession != a.mihomoMgr.Ports().APISecret {
		return a.GetDashboardState(), errors.New("隔离通道在实测期间已变更，请重新实测")
	}
	if isDirectBypass {
		if report.IP.OK {
			report.IP.Message = "默认直连已连通（未命中规则域名经物理网卡直连）"
		}
		if report.IP.OK && report.Bypass.OK {
			report.Passed = true
			report.Conclusion = "按域名分流模式就绪：命中规则域名走指定代理，其余经物理网卡直连"
			report.WarningNote = ""
		}
		a.mu.Lock()
		a.exitGateCache["app:"+appID] = &report
		a.mu.Unlock()
		a.log.Info("probe", "已完成环境「%s」（默认直连按域名分流）实测：%s", targetApp.Name, report.Conclusion)
		a.emitRuntimeUpdate()
		return a.GetDashboardState(), nil
	}

	a.mu.Lock()
	a.exitGateCache[appRoute.ProfileID] = &report
	if appRoute.ProfileID == a.primaryExitProfileID {
		a.lastGate = &report
		now := report.CheckedAt
		a.lastHeartbeatAt = &now
	}
	a.mu.Unlock()

	if appRoute.ProfileID == primaryID && a.ctx != nil {
		wailsRuntime.EventsEmit(a.ctx, "airlock:gate", report)
	}
	a.log.Info("probe", "已完成环境「%s」(%s) 出口实测：%s", targetApp.Name, appRoute.ProfileName, report.Conclusion)
	a.emitRuntimeUpdate()
	return a.GetDashboardState(), nil
}

func (a *App) checkMountedExit(route runtimeExitRoute) error {
	profile, found := a.store.ProfileByID(route.ProfileID)
	if !found || strings.TrimSpace(profile.ExpectedIP) == "" {
		return nil
	}
	a.mu.Lock()
	cached := a.exitGateCache[profile.ID]
	a.mu.Unlock()
	if cached != nil && time.Since(cached.CheckedAt) < 15*time.Second {
		if ok, _, _ := probe.EvaluateIPMatch(cached.IP.MeasuredIP, profile.ExpectedIP, profile.StrictIPMatch); ok {
			return nil
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	result := probe.CheckExitIP(ctx, route.MixedPort, profile.ExpectedIP, profile.StrictIPMatch)
	if !result.OK {
		return fmt.Errorf("出口「%s」未通过启动校验: %s", profile.Name, result.Message)
	}
	return nil
}

func (a *App) enterFrozenProtection(reason string, errCode ...string) {
	a.mu.Lock()
	eng := a.divertEngine
	a.mu.Unlock()
	// Strict anti-fallback order: lock WinDivert FIRST -> sever loopback gates SECOND -> stop mihomo THIRD
	if eng != nil {
		eng.SetFrozen(true)
	}
	if a.roleGates != nil {
		a.roleGates.SetAllFrozen(true)
	}
	a.stopMihomo()
	a.transitionState(state.StatusFrozen, reason, errCode...)
}

// CloseAntigravityAndExitProtection terminates all tracked processes and releases WinDivert.
func (a *App) CloseAntigravityAndExitProtection() (DashboardState, error) {
	a.channelMu.Lock()
	defer a.channelMu.Unlock()
	return a.closeAllTrackedProcesses()
}

func (a *App) closeAllTrackedProcesses() (DashboardState, error) {
	tracked := a.tracker.TrackedPIDs()
	if len(tracked) > 0 {
		terminateErr := process.TerminateProcesses(tracked)
		if err := a.tracker.RefreshOnce(); err != nil || a.tracker.TrackedCount() > 0 {
			if terminateErr != nil {
				a.log.Warn("process", "关闭部分受控进程失败: %v", terminateErr)
			}
			return a.GetDashboardState(), errors.New("未能确认受控进程已全部关闭，隔离保护仍在运行")
		}
	}
	a.heartbeat.Stop()
	a.stopRouteWatcher()
	if a.roleGates != nil {
		a.roleGates.CloseAll()
	}
	a.stopDivertEngine()
	a.stopMihomo()
	a.mu.Lock()
	a.frozenApps = make(map[string]bool)
	a.exitGateCache = make(map[string]*probe.GateReport)
	a.exitRoutes = make(map[string]runtimeExitRoute)
	a.appListenerPorts = make(map[string]int)
	a.appliedDomainRoutesSig = make(map[string]string)
	a.mu.Unlock()
	a.transitionState(state.StatusIdle, "已关闭受控进程并退出防泄漏保护")
	a.emitRuntimeUpdate()
	return a.GetDashboardState(), nil
}

// RequestSafeQuit checks whether tracked processes are running before quitting from tray.
func (a *App) RequestSafeQuit() {
	a.channelMu.Lock()
	defer a.channelMu.Unlock()
	count := a.tracker.TrackedCount()
	if count > 0 {
		payload := a.buildQuitConfirmPayload(count)
		a.ShowWindow()
		if a.ctx != nil {
			wailsRuntime.EventsEmit(a.ctx, "airlock:quit-confirm", payload)
		}
		return
	}
	a.confirmSafeQuit(false)
}

func (a *App) buildQuitConfirmPayload(totalTracked int) QuitConfirmPayload {
	roleCounts := a.tracker.RoleCounts()
	var envs []RunningEnvSummary
	if a.store != nil {
		for _, app := range a.store.Get().TargetApps {
			c := roleCounts["app:"+app.ID]
			if c > 0 {
				envs = append(envs, RunningEnvSummary{
					AppID:        app.ID,
					Name:         app.Name,
					TrackedCount: c,
				})
			}
		}
	}
	if bc := roleCounts[browser.IsolationRole]; bc > 0 {
		envs = append(envs, RunningEnvSummary{
			AppID:        "browser",
			Name:         "隔离登录浏览器",
			TrackedCount: bc,
		})
	}
	return QuitConfirmPayload{
		TotalTracked: totalTracked,
		Environments: envs,
	}
}

// ConfirmSafeQuit exits Airlock safely (either killing tracked processes first or, after explicit user confirmation,
// detaching Airlock cleanly without terminating tracked app windows).
func (a *App) ConfirmSafeQuit(killTracked bool) {
	a.channelMu.Lock()
	defer a.channelMu.Unlock()
	a.confirmSafeQuit(killTracked)
}

func (a *App) confirmSafeQuit(killTracked bool) {
	if a.allowExit.Load() {
		return
	}
	if killTracked {
		if _, err := a.closeAllTrackedProcesses(); err != nil {
			a.log.Warn("app", "%v", err)
			if a.ctx != nil {
				wailsRuntime.EventsEmit(a.ctx, "airlock:quit-error", err.Error())
			}
			return
		}
	} else if remaining := a.tracker.TrackedCount(); remaining > 0 {
		a.log.Warn("app", "用户已通过强二次确认选择「仅退出 Airlock」，保留 %d 个受控进程不关闭，正在安全卸载驱动与核心代理", remaining)
	}
	a.allowExit.Store(true)
	a.cleanupAll()
	if a.ctx != nil {
		go wailsRuntime.Quit(a.ctx)
	}
}

func (a *App) handleTrackedCountChange(count int) {
	roleCounts := a.tracker.RoleCounts()

	a.mu.Lock()
	eng := a.divertEngine
	browserClosed := roleCounts[browser.IsolationRole] == 0
	if browserClosed {
		delete(a.roleRoutes, browser.IsolationRole)
		a.browserAppID = ""
	}
	var autoCleared []string
	for appID, isFrozen := range a.frozenApps {
		if isFrozen && roleCounts["app:"+appID] == 0 && a.browserAppID != appID {
			delete(a.frozenApps, appID)
			autoCleared = append(autoCleared, appID)
		}
	}
	a.mu.Unlock()
	if browserClosed {
		a.roleGates.CloseRole(browser.IsolationRole)
		if eng != nil {
			eng.ClearRoleFrozen(browser.IsolationRole)
		}
	}

	for _, appID := range autoCleared {
		role := "app:" + appID
		if eng != nil {
			eng.ClearRoleFrozen(role)
		}
		if a.roleGates != nil {
			a.roleGates.CloseRole(role)
		}
		a.log.Info("app", "环境 (%s) 受控进程已全部退出，已自动清理单环境冻结状态与回环闸门", appID)
	}

	var blocked uint64
	if eng != nil {
		blocked = eng.BlockedPackets()
	}
	a.machine.UpdateCounters(count, blocked)

	if count == 0 {
		// Zero tracked processes: close WinDivert handles completely for zero overhead
		a.stopDivertEngine()
		cur := a.machine.Current().Status
		switch cur {
		case state.StatusFrozen:
			if a.roleGates != nil {
				a.roleGates.CloseAll()
			}
			a.stopMihomo()
			a.transitionState(state.StatusIdle, "受控进程已全部退出，已自动解除冻结保护")
		case state.StatusRunning:
			a.transitionState(state.StatusReady, "受控窗口已关闭，通道仍就绪")
		}
	}
	a.emitRuntimeUpdate()
}

func (a *App) ensureDivertEngineRunning(allowUDP bool) error {
	a.mu.Lock()
	defer a.mu.Unlock()

	ports := a.mihomoMgr.Ports()
	routesCopy := make(map[string]divert.RouteTarget, len(a.roleRoutes))
	for k, v := range a.roleRoutes {
		routesCopy[k] = v
	}

	if a.divertEngine != nil && a.divertEngine.IsRunning() {
		a.divertEngine.UpdateRoutes(ports.MixedPort, ports.DNSPort, allowUDP, routesCopy)
		for appID, isFrozen := range a.frozenApps {
			if isFrozen {
				a.divertEngine.SetRoleFrozen("app:"+appID, true)
			}
		}
		return nil
	}

	dllPath := resolveRuntimeAsset("WinDivert.dll")
	if dllPath == "" {
		return errors.New("未找到 WinDivert.dll")
	}

	eng := divert.NewEngine(divert.EngineConfig{
		WinDivertDLLPath: dllPath,
		MixedPort:        ports.MixedPort,
		DNSPort:          ports.DNSPort,
		AllowUDP:         allowUDP,
		RoleRoutes:       routesCopy,
	}, a.tracker, a.log)

	if err := eng.Start(); err != nil {
		return err
	}
	for appID, isFrozen := range a.frozenApps {
		if isFrozen {
			eng.SetRoleFrozen("app:"+appID, true)
		}
	}
	a.divertEngine = eng
	a.startTelemetryLoopLocked()
	return nil
}

func (a *App) startTelemetryLoopLocked() {
	if a.telemetryCancel != nil {
		a.telemetryCancel()
		a.telemetryCancel = nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	a.telemetryCancel = cancel
	go func() {
		ticker := time.NewTicker(1500 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				a.emitRuntimeUpdate()
			}
		}
	}()
}

func (a *App) stopTelemetryLoop() {
	a.mu.Lock()
	cancel := a.telemetryCancel
	a.telemetryCancel = nil
	a.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (a *App) stopDivertEngine() {
	a.stopTelemetryLoop()
	a.mu.Lock()
	eng := a.divertEngine
	a.divertEngine = nil
	a.mu.Unlock()
	if eng != nil {
		eng.Stop()
	}
}

func (a *App) stopRouteWatcher() {
	a.mu.Lock()
	rw := a.routeWatcher
	a.routeWatcher = nil
	a.mu.Unlock()
	if rw != nil {
		rw.Stop()
	}
}

func (a *App) failConnect(msg, code string) {
	a.log.Error("connect", "%s", msg)
	if a.tracker.TrackedCount() > 0 {
		a.enterFrozenProtection(msg, code)
	} else {
		a.stopMihomo()
		a.transitionState(state.StatusError, msg, code)
	}
}

func (a *App) stopMihomo() {
	pid := a.mihomoMgr.PID()
	a.mihomoMgr.Stop()
	a.tracker.RemoveExcludedPID(pid)
}

func (a *App) syncTrackerSettings() {
	if a.store == nil {
		return
	}
	cfg := a.store.Get()
	dirs := make(map[string]string)
	for _, app := range cfg.TargetApps {
		if !app.Enabled || app.Kind == config.AppKindCLITerminal {
			continue
		}
		exePath := strings.TrimSpace(app.ExePath)
		if exePath == "" {
			exePath = process.DetectAppExePath(app.PresetKey)
		}
		if exePath != "" {
			installDir := filepath.Dir(exePath)
			if msixInfo, ok := process.ResolveMSIXPackageInfo(exePath); ok && msixInfo.PackageRoot != "" {
				installDir = msixInfo.PackageRoot
			}
			dirs[installDir] = "app:" + app.ID
		}
	}
	a.tracker.SetInstallDirs(dirs)
	a.tracker.SetAllowedChildNames(cfg.Settings.AllowedChildProcesses)
}

// --- Settings & Profile Management Bindings ---

func (a *App) SaveProfile(in config.ProfileInput) (config.ConfigView, error) {
	if a.store == nil {
		return config.ConfigView{}, errors.New("配置存储未初始化")
	}
	_, err := a.store.UpsertProfile(in)
	if err != nil {
		return a.store.View(), err
	}
	a.syncMachineProfileFromStore()
	return a.store.View(), nil
}

func (a *App) DeleteProfile(id string) (config.ConfigView, error) {
	if a.store == nil {
		return config.ConfigView{}, errors.New("配置存储未初始化")
	}
	if err := a.store.DeleteProfile(id); err != nil {
		return a.store.View(), err
	}
	a.syncMachineProfileFromStore()
	return a.store.View(), nil
}

func (a *App) SetActiveProfile(id string) (config.ConfigView, error) {
	if a.store == nil {
		return config.ConfigView{}, errors.New("配置存储未初始化")
	}
	cur := a.machine.Current().Status
	if cur != state.StatusIdle && cur != state.StatusError {
		return a.store.View(), errors.New("请先断开当前通道后再切换出口档案")
	}
	if err := a.store.SetActiveProfile(id); err != nil {
		return a.store.View(), err
	}
	a.syncMachineProfileFromStore()
	return a.store.View(), nil
}

func (a *App) LockMeasuredExitIP(profileID string) (config.ConfigView, error) {
	a.channelMu.Lock()
	defer a.channelMu.Unlock()
	return a.lockMeasuredExitIP(profileID)
}

func (a *App) lockMeasuredExitIP(profileID string) (config.ConfigView, error) {
	if a.store == nil {
		return config.ConfigView{}, errors.New("配置存储未初始化")
	}
	a.mu.Lock()
	gate := a.exitGateCache[profileID]
	isPrimary := profileID == a.primaryExitProfileID
	if gate == nil && isPrimary {
		gate = a.lastGate
	}
	a.mu.Unlock()
	if gate == nil || strings.TrimSpace(gate.IP.MeasuredIP) == "" {
		return a.store.View(), errors.New("此档案暂无可锁定的出口 IP，请先实测该档案")
	}
	locked, err := a.store.LockExpectedIP(profileID, gate.IP.MeasuredIP, gate.IP.Country)
	if err != nil {
		return a.store.View(), err
	}

	a.mu.Lock()
	updated := gateWithLockedIP(*gate, locked.ExpectedIP)
	a.exitGateCache[profileID] = &updated
	if isPrimary {
		a.lastGate = &updated
	}
	a.mu.Unlock()
	a.log.Info("config", "已一键锁定静态出口 IP (%s)", locked.ExpectedIP)
	a.emitRuntimeUpdate()
	return a.store.View(), nil
}

func gateWithLockedIP(gate probe.GateReport, expectedIP string) probe.GateReport {
	gate.IP.ExpectedIP = expectedIP
	gate.IP.OK = true
	gate.IP.Matched = true
	gate.IP.MatchMode = "exact"
	gate.IP.Message = "实测出口 IP 与指定静态 ISP 完全一致"
	if gate.WarningNote == "尚未锁定预期出口 IP，建议点击实测旁按钮一键锁定" {
		gate.WarningNote = ""
	}
	gate.Passed = gate.DNS.OK && gate.Bypass.OK
	switch {
	case gate.Passed:
		gate.Conclusion = "检查通过，可安全进入隔离通道"
	case !gate.DNS.OK:
		gate.Conclusion = gate.DNS.Message
	default:
		gate.Conclusion = gate.Bypass.Message
	}
	return gate
}

// ProbeAndLockProfileIP probes the live egress IP for profileID and locks it as ExpectedIP.
func (a *App) ProbeAndLockProfileIP(profileID string) (DashboardState, error) {
	if !a.channelMu.TryLock() {
		return a.GetDashboardState(), errors.New("隔离通道正在执行其他操作，请稍候")
	}
	defer a.channelMu.Unlock()
	if a.store == nil {
		return a.GetDashboardState(), errors.New("配置存储未初始化")
	}
	if _, ok := a.store.ProfileByID(profileID); !ok {
		return a.GetDashboardState(), errors.New("未找到待锁定的静态 ISP 档案")
	}
	cur := a.machine.Current().Status
	if cur == state.StatusReady || cur == state.StatusRunning {
		a.mu.Lock()
		isActive := a.primaryExitProfileID == profileID
		a.mu.Unlock()
		if !isActive {
			return a.GetDashboardState(), errors.New("请先断开当前通道后再切换档案实测锁定")
		}
		_, err := a.lockMeasuredExitIP(profileID)
		return a.GetDashboardState(), err
	}
	if cur != state.StatusIdle && cur != state.StatusError {
		return a.GetDashboardState(), errors.New("当前状态不允许执行实测锁定")
	}
	if err := a.store.SetActiveProfile(profileID); err != nil {
		return a.GetDashboardState(), err
	}
	return a.connectAndCheck(profileID)
}

func (a *App) SaveSubscription(in config.SubscriptionInput) (config.ConfigView, error) {
	if a.store == nil {
		return config.ConfigView{}, errors.New("配置存储未初始化")
	}
	if err := a.store.UpdateSubscription(in); err != nil {
		return a.store.View(), err
	}
	a.syncMachineProfileFromStore()
	return a.store.View(), nil
}

func (a *App) RefreshSubscription() (SubscriptionRefreshResult, error) {
	if a.store == nil {
		return SubscriptionRefreshResult{}, errors.New("配置存储未初始化")
	}
	cfg := a.store.Get()
	subURL, err := crypto.UnprotectString(cfg.Subscription.URLEnc)
	if err != nil {
		return SubscriptionRefreshResult{Config: a.store.View()}, err
	}
	if strings.TrimSpace(subURL) == "" {
		return SubscriptionRefreshResult{Config: a.store.View()}, errors.New("订阅链接为空")
	}

	var ifIndex uint32
	if cfg.Subscription.FetchMode != config.FetchSystemProxy {
		manualNIC := ""
		if cfg.Settings.PhysicalInterfaceMode == config.InterfaceManual {
			manualNIC = cfg.Settings.ManualInterfaceName
		}
		nic, err := network.DetectBestPhysicalAdapter(manualNIC)
		if err != nil {
			return SubscriptionRefreshResult{Config: a.store.View()}, err
		}
		ifIndex = nic.IfIndex
	}

	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	raw, err := mihomo.FetchSubscription(ctx, subURL, cfg.Subscription.FetchMode, ifIndex)
	cancel()
	if err != nil {
		return SubscriptionRefreshResult{Config: a.store.View(), Message: err.Error()}, err
	}

	nodes, err := mihomo.ParseSubscriptionContent(raw)
	if err != nil {
		return SubscriptionRefreshResult{Config: a.store.View(), Message: err.Error()}, err
	}

	rawJSON, err := json.Marshal(nodes)
	if err != nil {
		return SubscriptionRefreshResult{Config: a.store.View()}, err
	}
	if err := a.store.SaveCachedProxies(cfg.Subscription.URLEnc, rawJSON, mihomo.ToNodeMetas(nodes)); err != nil {
		return SubscriptionRefreshResult{Config: a.store.View(), Message: err.Error()}, err
	}

	a.log.Info("sub", "订阅更新成功，共解析 %d 个前置节点", len(nodes))
	return SubscriptionRefreshResult{
		NodeCount: len(nodes),
		Config:    a.store.View(),
		Message:   fmt.Sprintf("已更新 %d 个前置节点", len(nodes)),
	}, nil
}

func (a *App) TestFrontlineDelays() (map[string]int, error) {
	ctrl := a.mihomoMgr.Controller()
	if ctrl == nil || !a.mihomoMgr.IsRunning() {
		return nil, errors.New("请先连接通道后再执行节点测速")
	}
	cfg := a.store.Get()
	names := make([]string, 0, len(cfg.Subscription.CachedNodes))
	for _, n := range cfg.Subscription.CachedNodes {
		names = append(names, n.Name)
	}
	if len(names) == 0 {
		return map[string]int{}, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	return ctrl.TestNodesDelay(ctx, names, "", 4000), nil
}

func (a *App) SelectFrontlineNode(nodeName string) (config.ConfigView, error) {
	if a.store == nil {
		return config.ConfigView{}, errors.New("配置存储未初始化")
	}
	cfg := a.store.Get()
	if err := a.store.UpdateSubscription(config.SubscriptionInput{
		UpstreamMode:      cfg.Subscription.UpstreamMode,
		FetchMode:         cfg.Subscription.FetchMode,
		AutoUpdateHours:   cfg.Subscription.AutoUpdateHours,
		DispatchMode:      config.DispatchManual,
		RegionFilterRegex: cfg.Subscription.RegionFilterRegex,
		ManualNodeName:    nodeName,
	}); err != nil {
		return a.store.View(), err
	}

	if ctrl := a.mihomoMgr.Controller(); ctrl != nil && a.mihomoMgr.IsRunning() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		_ = ctrl.SelectProxy(ctx, mihomo.FrontlineGroupName, nodeName)
		cancel()
	}
	a.mu.Lock()
	a.activeFrontlineNode = nodeName
	a.mu.Unlock()
	return a.store.View(), nil
}

func (a *App) SaveSettings(in config.AppSettings) (config.ConfigView, error) {
	if a.store == nil {
		return config.ConfigView{}, errors.New("配置存储未初始化")
	}
	if err := a.store.UpdateSettings(in); err != nil {
		return a.store.View(), err
	}
	a.syncTrackerSettings()
	return a.store.View(), nil
}

// --- Managed Target App Bindings ---

func (a *App) GetAppPresets() []config.AppPreset {
	return config.BuiltInAppPresets()
}

func (a *App) GetDomainRoutePresets() []config.DomainRoutePreset {
	return config.BuiltInDomainRoutePresets()
}

func (a *App) ListAvailableShells() []process.ShellOption {
	return process.DetectAvailableShells()
}

func (a *App) SaveTargetApp(in config.TargetApp) (config.ConfigView, error) {
	a.channelMu.Lock()
	defer a.channelMu.Unlock()
	if a.store == nil {
		return config.ConfigView{}, errors.New("配置存储未初始化")
	}
	saved, err := a.store.UpsertTargetApp(in)
	if err != nil {
		return a.store.View(), err
	}
	a.syncTrackerSettings()
	if a.tray != nil {
		if activeApp, ok := a.store.ActiveApp(); ok {
			a.tray.SetActiveAppLabel(activeApp.Name)
		}
	}

	// Live-update role route & loopback upstream only when domain sub-rules did not drift and profile is mounted.
	a.mu.Lock()
	desiredID := strings.TrimSpace(saved.ProfileID)
	if desiredID == "" {
		desiredID = a.primaryExitProfileID
	}
	rt, mounted := a.exitRoutes[desiredID]
	primaryRT := a.exitRoutes[a.primaryExitProfileID]
	domainSigUnchanged := domainRoutesSignature(saved) == a.appliedDomainRoutesSig[saved.ID]
	subPort := a.appListenerPorts[saved.ID]
	if mounted && domainSigUnchanged && subPort == 0 {
		a.roleRoutes["app:"+saved.ID] = divert.RouteTarget{
			MixedPort: rt.MixedPort,
			AllowUDP:  rt.AllowUDP,
		}
		if a.browserAppID == saved.ID {
			a.roleRoutes[browser.IsolationRole] = a.roleRoutes["app:"+saved.ID]
		}
	}
	routesCopy := make(map[string]divert.RouteTarget, len(a.roleRoutes))
	for k, v := range a.roleRoutes {
		routesCopy[k] = v
	}
	eng := a.divertEngine
	a.mu.Unlock()

	if mounted && domainSigUnchanged && subPort == 0 {
		if a.roleGates != nil {
			a.roleGates.UpdateUpstream("app:"+saved.ID, fmt.Sprintf("127.0.0.1:%d", rt.MixedPort))
			if a.browserAppID == saved.ID {
				a.roleGates.UpdateUpstream(browser.IsolationRole, fmt.Sprintf("127.0.0.1:%d", rt.MixedPort))
			}
		}
		if eng != nil {
			eng.UpdateRoutes(primaryRT.MixedPort, 0, primaryRT.AllowUDP, routesCopy)
		}
	}
	a.emitRuntimeUpdate()
	return a.store.View(), nil
}

func (a *App) DeleteTargetApp(id string) (config.ConfigView, error) {
	a.channelMu.Lock()
	defer a.channelMu.Unlock()
	if a.store == nil {
		return config.ConfigView{}, errors.New("配置存储未初始化")
	}
	roleCounts := a.tracker.RoleCounts()
	if roleCounts["app:"+id] > 0 || (a.browserAppID == id && roleCounts[browser.IsolationRole] > 0) {
		return a.store.View(), errors.New("请先关闭此环境的受控进程")
	}
	if err := a.store.DeleteTargetApp(id); err != nil {
		return a.store.View(), err
	}
	a.syncTrackerSettings()
	a.mu.Lock()
	delete(a.frozenApps, id)
	a.mu.Unlock()
	if a.roleGates != nil {
		a.roleGates.CloseRole("app:" + id)
	}
	if a.tray != nil {
		if activeApp, ok := a.store.ActiveApp(); ok {
			a.tray.SetActiveAppLabel(activeApp.Name)
		}
	}
	a.emitRuntimeUpdate()
	return a.store.View(), nil
}

func (a *App) SetActiveApp(id string) (config.ConfigView, error) {
	if a.store == nil {
		return config.ConfigView{}, errors.New("配置存储未初始化")
	}
	if err := a.store.SetActiveApp(id); err != nil {
		return a.store.View(), err
	}
	a.syncTrackerSettings()
	if a.tray != nil {
		if activeApp, ok := a.store.ActiveApp(); ok {
			a.tray.SetActiveAppLabel(activeApp.Name)
		}
	}
	return a.store.View(), nil
}

func (a *App) AutoDetectAppExe(presetKey string) (string, error) {
	return process.DetectAppExePath(presetKey), nil
}

func (a *App) BrowseAppExe() (string, error) {
	if a.ctx == nil {
		return "", errors.New("窗口上下文未就绪")
	}
	title := "选择受控应用可执行文件 (*.exe)"
	filterName := "Windows 可执行文件 (*.exe)"
	if a.isEnglishUI() {
		title = "Select Managed App Executable (*.exe)"
		filterName = "Windows Executables (*.exe)"
	}
	return wailsRuntime.OpenFileDialog(a.ctx, wailsRuntime.OpenDialogOptions{
		Title: title,
		Filters: []wailsRuntime.FileFilter{
			{DisplayName: filterName, Pattern: "*.exe"},
		},
	})
}

func (a *App) BrowseWorkDir() (string, error) {
	if a.ctx == nil {
		return "", errors.New("窗口上下文未就绪")
	}
	title := "选择默认工作目录"
	if a.isEnglishUI() {
		title = "Select Default Working Directory"
	}
	return wailsRuntime.OpenDirectoryDialog(a.ctx, wailsRuntime.OpenDialogOptions{
		Title: title,
	})
}

func (a *App) shortcutKeywordsForApp(appID string) []string {
	if a.store == nil {
		return []string{"antigravity"}
	}
	app, ok := a.store.GetApp(appID)
	if !ok {
		return []string{"antigravity"}
	}
	for _, p := range config.BuiltInAppPresets() {
		if p.PresetKey == app.PresetKey && len(p.ShortcutKeywords) > 0 {
			return p.ShortcutKeywords
		}
	}
	var kw []string
	if name := strings.TrimSpace(app.Name); name != "" {
		kw = append(kw, name)
	}
	if app.ExePath != "" {
		base := strings.TrimSuffix(filepath.Base(app.ExePath), filepath.Ext(app.ExePath))
		if base != "" {
			kw = append(kw, base)
		}
	}
	return kw
}

// ImportShortcutAutoForApp scans Desktop and Start Menu shortcuts matching the target app.
func (a *App) ImportShortcutAutoForApp(appID string) (process.ShortcutInfo, error) {
	keywords := a.shortcutKeywordsForApp(appID)
	sc, err := process.DetectPreferredAppShortcut(keywords)
	if err != nil {
		return process.ShortcutInfo{}, err
	}
	useIso := false
	if a.store != nil {
		if app, ok := a.store.GetApp(appID); ok {
			useIso = app.UseIsolatedDataDir
		}
	}
	sc.Arguments = process.SanitizeExtraArgsString(sc.Arguments, useIso)
	return sc, nil
}

// BrowseAndImportShortcutForApp lets the user pick a .lnk file and extracts TargetPath & sanitized Arguments.
func (a *App) BrowseAndImportShortcutForApp(appID string) (process.ShortcutInfo, error) {
	if a.ctx == nil {
		return process.ShortcutInfo{}, errors.New("窗口上下文未就绪")
	}
	title := "选择应用快捷方式 (.lnk)"
	filterName := "Windows 快捷方式 (*.lnk)"
	if a.isEnglishUI() {
		title = "Select Application Shortcut (.lnk)"
		filterName = "Windows Shortcuts (*.lnk)"
	}
	lnkPath, err := wailsRuntime.OpenFileDialog(a.ctx, wailsRuntime.OpenDialogOptions{
		Title: title,
		Filters: []wailsRuntime.FileFilter{
			{DisplayName: filterName, Pattern: "*.lnk"},
		},
	})
	if err != nil || strings.TrimSpace(lnkPath) == "" {
		return process.ShortcutInfo{}, err
	}
	sc, err := process.ReadWindowsShortcut(lnkPath)
	if err != nil {
		return process.ShortcutInfo{}, err
	}
	useIso := false
	if a.store != nil {
		if app, ok := a.store.GetApp(appID); ok {
			useIso = app.UseIsolatedDataDir
		}
	}
	sc.Arguments = process.SanitizeExtraArgsString(sc.Arguments, useIso)
	return sc, nil
}

func (a *App) ListPhysicalAdapters() ([]network.PhysicalAdapter, error) {
	return network.ListPhysicalAdapters()
}

func (a *App) AutoDetectAntigravityExe() (string, error) {
	p := process.DetectAntigravityPath()
	if p == "" {
		return "", errors.New("未在常见目录检测到 Antigravity.exe，请手动选择")
	}
	return p, nil
}

func (a *App) BrowseAntigravityExe() (string, error) {
	if a.ctx == nil {
		return "", errors.New("窗口上下文未就绪")
	}
	return wailsRuntime.OpenFileDialog(a.ctx, wailsRuntime.OpenDialogOptions{
		Title: "选择 Antigravity.exe",
		Filters: []wailsRuntime.FileFilter{
			{DisplayName: "Antigravity 可执行文件 (*.exe)", Pattern: "*.exe"},
		},
	})
}

// ImportAntigravityShortcutAuto scans Desktop and Start Menu for Antigravity*.lnk
// and returns its TargetPath and sanitized Arguments.
func (a *App) ImportAntigravityShortcutAuto() (process.ShortcutInfo, error) {
	sc, err := process.DetectPreferredAntigravityShortcut()
	if err != nil {
		return process.ShortcutInfo{}, err
	}
	useIso := a.store != nil && a.store.Get().Settings.UseIsolatedDataDir
	sc.Arguments = process.SanitizeExtraArgsString(sc.Arguments, useIso)
	return sc, nil
}

// BrowseAndImportAntigravityShortcut lets the user pick a .lnk shortcut and extracts TargetPath & Arguments.
func (a *App) BrowseAndImportAntigravityShortcut() (process.ShortcutInfo, error) {
	if a.ctx == nil {
		return process.ShortcutInfo{}, errors.New("窗口上下文未就绪")
	}
	lnkPath, err := wailsRuntime.OpenFileDialog(a.ctx, wailsRuntime.OpenDialogOptions{
		Title: "选择原有 Antigravity 快捷方式 (.lnk)",
		Filters: []wailsRuntime.FileFilter{
			{DisplayName: "Windows 快捷方式 (*.lnk)", Pattern: "*.lnk"},
		},
	})
	if err != nil || strings.TrimSpace(lnkPath) == "" {
		return process.ShortcutInfo{}, err
	}
	sc, err := process.ReadWindowsShortcut(lnkPath)
	if err != nil {
		return process.ShortcutInfo{}, err
	}
	useIso := a.store != nil && a.store.Get().Settings.UseIsolatedDataDir
	sc.Arguments = process.SanitizeExtraArgsString(sc.Arguments, useIso)
	return sc, nil
}

// ListInstalledBrowsers returns installed browsers detected on the system.
func (a *App) ListInstalledBrowsers() []browser.BrowserOption {
	return browser.ListInstalledBrowsers()
}

// BrowseBrowserExe opens a file picker for choosing a custom browser executable.
func (a *App) BrowseBrowserExe() (string, error) {
	if a.ctx == nil {
		return "", errors.New("窗口上下文未就绪")
	}
	title := "选择隔离登录浏览器可执行文件"
	filterName := "浏览器可执行文件 (*.exe)"
	if a.isEnglishUI() {
		title = "Select Isolated Browser Executable"
		filterName = "Browser Executables (*.exe)"
	}
	return wailsRuntime.OpenFileDialog(a.ctx, wailsRuntime.OpenDialogOptions{
		Title: title,
		Filters: []wailsRuntime.FileFilter{
			{DisplayName: filterName, Pattern: "*.exe"},
		},
	})
}

func (a *App) SetElevatedShortcut(enable bool) (bool, error) {
	if enable {
		lnk, err := uac.EnableElevatedShortcut()
		if err != nil {
			return uac.IsElevatedTaskEnabled(), err
		}
		a.log.Info("uac", "已开启免 UAC 快捷启动，桌面快捷方式: %s", lnk)
		return true, nil
	}
	if err := uac.DisableElevatedShortcut(); err != nil {
		return uac.IsElevatedTaskEnabled(), err
	}
	a.log.Info("uac", "已关闭免 UAC 计划任务与快捷方式")
	return false, nil
}

func (a *App) CreateDesktopShortcut() (string, error) {
	return uac.CreateStandardDesktopShortcut()
}

func (a *App) GetLogs() []logger.Entry {
	return a.log.Entries()
}

func (a *App) ExportDiagnostics() (string, error) {
	if a.ctx == nil {
		return "", errors.New("窗口上下文未就绪")
	}
	title := "导出脱敏诊断信息"
	filterName := "文本诊断报告 (*.txt)"
	if a.isEnglishUI() {
		title = "Export Sanitized Diagnostics"
		filterName = "Diagnostics Text Report (*.txt)"
	}
	savePath, err := wailsRuntime.SaveFileDialog(a.ctx, wailsRuntime.SaveDialogOptions{
		Title:           title,
		DefaultFilename: fmt.Sprintf("airlock-diagnostics-%s.txt", time.Now().Format("20060102-150405")),
		Filters: []wailsRuntime.FileFilter{
			{DisplayName: filterName, Pattern: "*.txt"},
		},
	})
	if err != nil || savePath == "" {
		return "", err
	}

	dash := a.GetDashboardState()
	dash.Config = config.ConfigView{}
	dash.RecentLogs = nil
	metaBytes, _ := json.MarshalIndent(dash, "", "  ")
	var intercepted, blocked uint64
	a.mu.Lock()
	if a.divertEngine != nil {
		intercepted = a.divertEngine.InterceptedPackets()
		blocked = a.divertEngine.BlockedPackets()
	}
	a.mu.Unlock()
	report := fmt.Sprintf("=== Airlock Diagnostics (Sanitized) ===\nWinDivert Stats: interceptedPackets=%d, blockedPackets=%d\n%s\n\n=== Sanitized Event Logs ===\n%s",
		intercepted,
		blocked,
		logger.MaskSensitive(string(metaBytes)),
		a.log.ExportText(),
	)
	if err := os.WriteFile(savePath, []byte(report), 0o600); err != nil {
		return "", err
	}
	return savePath, nil
}

// resolveRuntimeAsset strictly resolves runtime binaries relative to os.Executable() first,
// never relying on process current working directory (important when launched via Task Scheduler from System32).
func resolveRuntimeAsset(name string) string {
	if exePath, err := os.Executable(); err == nil {
		p := filepath.Join(filepath.Dir(exePath), name)
		if info, err := os.Stat(p); err == nil && !info.IsDir() {
			return p
		}
	}
	// Dev fallback only when running via `go run` / `wails dev`
	if cwd, err := os.Getwd(); err == nil {
		p := filepath.Join(cwd, "assets", "bin", name)
		if info, err := os.Stat(p); err == nil && !info.IsDir() {
			return p
		}
	}
	return ""
}

// SetUILanguage synchronizes the UI language with native tray labels and dialogs.
func (a *App) SetUILanguage(lang string) {
	normalized := "zh-CN"
	if strings.HasPrefix(strings.ToLower(strings.TrimSpace(lang)), "en") {
		normalized = "en"
	}
	a.mu.Lock()
	a.uiLang = normalized
	trayRef := a.tray
	a.mu.Unlock()

	if trayRef != nil {
		trayRef.SetLanguage(normalized)
		snap := a.machine.Current()
		trayRef.SetState(snap.Status, a.trayTooltipForState(snap))
	}
}

func (a *App) isEnglishUI() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.uiLang == "en"
}

func (a *App) trayTooltipForState(snap state.Snapshot) string {
	if a.isEnglishUI() {
		switch snap.Status {
		case state.StatusReady:
			return "Airlock — Channels ready"
		case state.StatusRunning:
			return fmt.Sprintf("Airlock — Protected (%d managed)", snap.TrackedPIDCount)
		case state.StatusFrozen:
			return "Airlock — Frozen (network blocked)"
		case state.StatusChecking, state.StatusConnecting:
			return "Airlock — Connecting & checking"
		case state.StatusError:
			return "Airlock — Channel error"
		default:
			return "Airlock — Disconnected"
		}
	}
	switch snap.Status {
	case state.StatusReady:
		return "Airlock — 专线就绪"
	case state.StatusRunning:
		return fmt.Sprintf("Airlock — 运行保护中 (%d 进程)", snap.TrackedPIDCount)
	case state.StatusFrozen:
		return "Airlock — 断网冻结保护中"
	case state.StatusChecking, state.StatusConnecting:
		return "Airlock — 正在连接检查"
	case state.StatusError:
		return "Airlock — 通道异常"
	default:
		return "Airlock — 未连接"
	}
}
