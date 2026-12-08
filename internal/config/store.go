package config

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"airlock/internal/crypto"
)

const configFileName = "config.json"

// Store manages atomic, thread-safe persistence of Config with DPAPI-protected secrets.
type Store struct {
	mu   sync.RWMutex
	path string
	cfg  Config
}

// NewStore creates a Store backed by the default %APPDATA%\Airlock\config.json file.
func NewStore() (*Store, error) {
	dir, err := ConfigDir()
	if err != nil {
		return nil, err
	}
	return NewStoreAt(filepath.Join(dir, configFileName))
}

// NewStoreAt creates a Store backed by a specific file path.
func NewStoreAt(path string) (*Store, error) {
	s := &Store{
		path: path,
		cfg:  DefaultConfig(),
	}
	if err := s.Load(); err != nil {
		return nil, err
	}
	return s, nil
}

// Path returns the backing config file path.
func (s *Store) Path() string {
	return s.path
}

// Load reads config from disk, or initializes defaults if the file does not exist yet.
func (s *Store) Load() error {
	s.mu.Lock()
	defer s.mu.Unlock()

	data, err := os.ReadFile(s.path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			s.cfg = DefaultConfig()
			return nil
		}
		return fmt.Errorf("read config: %w", err)
	}

	var loaded Config
	if err := json.Unmarshal(data, &loaded); err != nil {
		return fmt.Errorf("parse config: %w", err)
	}
	normalizeConfig(&loaded)
	s.cfg = loaded
	return nil
}

func normalizeConfig(c *Config) {
	def := DefaultConfig()
	if c.Version == 0 {
		c.Version = CurrentConfigVersion
	}
	if c.Subscription.UpstreamMode == "" {
		c.Subscription.UpstreamMode = def.Subscription.UpstreamMode
	}
	if c.Subscription.FetchMode == "" {
		c.Subscription.FetchMode = def.Subscription.FetchMode
	}
	if c.Subscription.DispatchMode == "" {
		c.Subscription.DispatchMode = def.Subscription.DispatchMode
	}
	if c.Subscription.AutoUpdateHours <= 0 {
		c.Subscription.AutoUpdateHours = def.Subscription.AutoUpdateHours
	}
	if c.Subscription.RegionFilterRegex == "" {
		c.Subscription.RegionFilterRegex = def.Subscription.RegionFilterRegex
	}
	if c.Settings.PhysicalInterfaceMode == "" {
		c.Settings.PhysicalInterfaceMode = def.Settings.PhysicalInterfaceMode
	}
	if c.Settings.HeartbeatIntervalSec <= 0 {
		c.Settings.HeartbeatIntervalSec = def.Settings.HeartbeatIntervalSec
	}
	if c.Profiles == nil {
		c.Profiles = []ISPProfile{}
	}
	if c.ActiveProfileID == SubscriptionOnlyProfileID {
		// Keep explicit subscription-only selection.
	} else if c.ActiveProfileID == "" && len(c.Profiles) > 0 {
		for _, p := range c.Profiles {
			if p.IsDefault {
				c.ActiveProfileID = p.ID
				break
			}
		}
		if c.ActiveProfileID == "" {
			c.ActiveProfileID = c.Profiles[0].ID
		}
	} else if c.ActiveProfileID == "" && c.Subscription.UpstreamMode == UpstreamSubscriptionOnly {
		c.ActiveProfileID = SubscriptionOnlyProfileID
	}

	// Zero-loss migration from legacy single-Antigravity AppSettings fields to TargetApps.
	if len(c.TargetApps) == 0 {
		ag := DefaultAntigravityApp()
		ag.ExePath = strings.TrimSpace(c.Settings.AntigravityPath)
		ag.ExtraArgs = strings.TrimSpace(c.Settings.AntigravityExtraArgs)
		ag.UseIsolatedDataDir = c.Settings.UseIsolatedDataDir
		ag.IsolatedDataDirPath = strings.TrimSpace(c.Settings.IsolatedDataDirPath)
		c.TargetApps = []TargetApp{ag}
		c.ActiveAppID = ag.ID
	}

	profileSet := make(map[string]bool, len(c.Profiles))
	for _, p := range c.Profiles {
		profileSet[p.ID] = true
	}

	for i := range c.TargetApps {
		app := &c.TargetApps[i]
		if strings.TrimSpace(app.ID) == "" {
			if id, err := newAppID(); err == nil {
				app.ID = id
			} else {
				app.ID = fmt.Sprintf("app_%d", i+1)
			}
		}
		if !IsValidAppKind(app.Kind) {
			app.Kind = AppKindGenericExe
		}
		if app.Kind == AppKindCLITerminal {
			app.CheckSingleInstance = false
		}
		if strings.TrimSpace(app.Name) == "" {
			app.Name = "未命名应用"
		}
		pid := strings.TrimSpace(app.ProfileID)
		for j := range app.DomainRoutes {
			dr := &app.DomainRoutes[j]
			if strings.TrimSpace(dr.ID) == "" {
				if id, err := newDomainRuleID(); err == nil {
					dr.ID = id
				} else {
					dr.ID = fmt.Sprintf("dr_%d_%d", i+1, j+1)
				}
			}
			tpid := strings.TrimSpace(dr.TargetProfileID)
			if tpid != "" && tpid != SubscriptionOnlyProfileID && !profileSet[tpid] {
				dr.TargetProfileID = ""
				dr.Enabled = false
			} else {
				dr.TargetProfileID = tpid
			}
			if norm, err := NormalizeDomainList(dr.Domains); err == nil {
				dr.Domains = norm
			} else {
				dr.Enabled = false
			}
		}
		if pid == DirectBypassProfileID {
			if HasActiveDomainRoutes(app.DomainRoutes) {
				app.ProfileID = DirectBypassProfileID
			} else {
				app.ProfileID = ""
			}
		} else if pid != "" && pid != SubscriptionOnlyProfileID && !profileSet[pid] {
			app.ProfileID = ""
		} else {
			app.ProfileID = pid
		}
	}

	if !hasTargetAppID(c.TargetApps, c.ActiveAppID) {
		c.ActiveAppID = firstPreferredAppID(c.TargetApps)
	}
}

func hasTargetAppID(apps []TargetApp, id string) bool {
	for _, a := range apps {
		if a.ID == id {
			return true
		}
	}
	return false
}

func firstPreferredAppID(apps []TargetApp) string {
	for _, a := range apps {
		if a.Enabled {
			return a.ID
		}
	}
	if len(apps) > 0 {
		return apps[0].ID
	}
	return ""
}

func (s *Store) saveLocked(next Config) error {
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return fmt.Errorf("create config dir: %w", err)
	}
	payload, err := json.MarshalIndent(next, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal config: %w", err)
	}
	tmp, err := os.CreateTemp(filepath.Dir(s.path), ".config-*.tmp")
	if err != nil {
		return fmt.Errorf("create temp config: %w", err)
	}
	defer os.Remove(tmp.Name())
	_, writeErr := tmp.Write(payload)
	if writeErr == nil {
		writeErr = tmp.Sync()
	}
	closeErr := tmp.Close()
	if err := errors.Join(writeErr, closeErr); err != nil {
		return fmt.Errorf("write temp config: %w", err)
	}
	if err := os.Rename(tmp.Name(), s.path); err != nil {
		return fmt.Errorf("commit config: %w", err)
	}
	s.cfg = next
	return nil
}

// Get returns a deep-enough copy of the current configuration.
func (s *Store) Get() Config {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return cloneConfig(s.cfg)
}

func cloneConfig(cfg Config) Config {
	cfg.Profiles = append([]ISPProfile(nil), cfg.Profiles...)
	cfg.TargetApps = CloneTargetApps(cfg.TargetApps)
	cfg.Subscription.CachedNodes = append([]NodeMeta(nil), cfg.Subscription.CachedNodes...)
	if updatedAt := cfg.Subscription.LastUpdatedAt; updatedAt != nil {
		t := *updatedAt
		cfg.Subscription.LastUpdatedAt = &t
	}
	cfg.Settings.AllowedChildProcesses = append([]string(nil), cfg.Settings.AllowedChildProcesses...)
	cfg.Settings.AllowedDomains = append([]string(nil), cfg.Settings.AllowedDomains...)
	return cfg
}

// ActiveApp returns the currently selected primary target application.
func (s *Store) ActiveApp() (TargetApp, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, a := range s.cfg.TargetApps {
		if a.ID == s.cfg.ActiveAppID {
			return CloneTargetApp(a), true
		}
	}
	for _, a := range s.cfg.TargetApps {
		if a.Enabled {
			return CloneTargetApp(a), true
		}
	}
	if len(s.cfg.TargetApps) > 0 {
		return CloneTargetApp(s.cfg.TargetApps[0]), true
	}
	return TargetApp{}, false
}

// GetApp looks up a configured TargetApp by ID.
func (s *Store) GetApp(id string) (TargetApp, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, a := range s.cfg.TargetApps {
		if a.ID == id {
			return CloneTargetApp(a), true
		}
	}
	return TargetApp{}, false
}

// UpsertTargetApp creates or updates a managed target application atomically.
func (s *Store) UpsertTargetApp(in TargetApp) (TargetApp, error) {
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return TargetApp{}, errors.New("应用名称不能为空")
	}
	if !IsValidAppKind(in.Kind) {
		return TargetApp{}, fmt.Errorf("不支持的应用启动类型: %s", in.Kind)
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	next := cloneConfig(s.cfg)

	idx := -1
	for i, a := range next.TargetApps {
		if in.ID != "" && a.ID == in.ID {
			idx = i
			break
		}
	}

	appID := strings.TrimSpace(in.ID)
	if appID == "" {
		id, err := newAppID()
		if err != nil {
			return TargetApp{}, err
		}
		appID = id
	}

	presetKey := strings.TrimSpace(in.PresetKey)
	if presetKey == "" {
		presetKey = "custom"
	}

	checkSingle := in.CheckSingleInstance
	if in.Kind == AppKindCLITerminal {
		checkSingle = false
	}

	useIsoDir := in.UseIsolatedDataDir
	isoDirPath := strings.TrimSpace(in.IsolatedDataDirPath)
	if in.Kind != AppKindElectron {
		useIsoDir = false
		isoDirPath = ""
	}

	profileExists := make(map[string]bool, len(next.Profiles))
	for _, p := range next.Profiles {
		profileExists[p.ID] = true
	}

	var normalizedRoutes []DomainRouteRule
	if len(in.DomainRoutes) > 0 {
		normalizedRoutes = make([]DomainRouteRule, 0, len(in.DomainRoutes))
		for _, r := range in.DomainRoutes {
			rName := strings.TrimSpace(r.Name)
			if rName == "" {
				rName = "自定义分流"
			}
			rID := strings.TrimSpace(r.ID)
			if rID == "" {
				id, err := newDomainRuleID()
				if err != nil {
					return TargetApp{}, err
				}
				rID = id
			}
			normDoms, err := NormalizeDomainList(r.Domains)
			if err != nil {
				return TargetApp{}, fmt.Errorf("分流规则「%s」: %w", rName, err)
			}
			if r.Enabled && len(normDoms) == 0 {
				return TargetApp{}, fmt.Errorf("已启用的分流规则「%s」至少需要填写 1 个域名", rName)
			}
			targetPID := strings.TrimSpace(r.TargetProfileID)
			if targetPID != "" && targetPID != SubscriptionOnlyProfileID && !profileExists[targetPID] {
				if r.Enabled {
					return TargetApp{}, fmt.Errorf("分流规则「%s」引用的目标出口档案不存在", rName)
				}
				targetPID = ""
			}
			if r.Enabled && targetPID == "" {
				return TargetApp{}, fmt.Errorf("已启用的分流规则「%s」必须选择目标出口档案", rName)
			}
			normalizedRoutes = append(normalizedRoutes, DomainRouteRule{
				ID:              rID,
				Name:            rName,
				PresetKey:       strings.TrimSpace(r.PresetKey),
				Domains:         normDoms,
				TargetProfileID: targetPID,
				Enabled:         r.Enabled,
			})
		}
	}

	boundProfile := strings.TrimSpace(in.ProfileID)
	if boundProfile == DirectBypassProfileID {
		if !HasActiveDomainRoutes(normalizedRoutes) {
			return TargetApp{}, errors.New("请先至少启用 1 条域名分流规则再选择默认直连")
		}
	} else if boundProfile != "" && boundProfile != SubscriptionOnlyProfileID {
		if !profileExists[boundProfile] {
			boundProfile = ""
		}
	}

	updated := TargetApp{
		ID:                  appID,
		Name:                name,
		PresetKey:           presetKey,
		Kind:                in.Kind,
		ProfileID:           boundProfile,
		DomainRoutes:        normalizedRoutes,
		ExePath:             strings.TrimSpace(in.ExePath),
		ExtraArgs:           strings.TrimSpace(in.ExtraArgs),
		WorkDir:             strings.TrimSpace(in.WorkDir),
		StartupCommand:      strings.TrimSpace(in.StartupCommand),
		UseIsolatedDataDir:  useIsoDir,
		IsolatedDataDirPath: isoDirPath,
		CheckSingleInstance: checkSingle,
		Enabled:             in.Enabled,
	}

	if idx >= 0 {
		next.TargetApps[idx] = updated
	} else {
		next.TargetApps = append(next.TargetApps, updated)
	}

	if next.ActiveAppID == "" || !hasTargetAppID(next.TargetApps, next.ActiveAppID) {
		next.ActiveAppID = updated.ID
	}

	// Keep legacy AppSettings Antigravity fields synchronized for backward compatibility.
	if updated.ID == "app_antigravity" || updated.PresetKey == "antigravity" {
		next.Settings.AntigravityPath = updated.ExePath
		next.Settings.AntigravityExtraArgs = updated.ExtraArgs
		next.Settings.UseIsolatedDataDir = updated.UseIsolatedDataDir
		next.Settings.IsolatedDataDirPath = updated.IsolatedDataDirPath
	}

	if err := s.saveLocked(next); err != nil {
		return TargetApp{}, err
	}
	return CloneTargetApp(updated), nil
}

// DeleteTargetApp removes a target application by ID while always retaining at least one entry.
func (s *Store) DeleteTargetApp(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	next := cloneConfig(s.cfg)

	if len(next.TargetApps) <= 1 {
		return errors.New("至少需要保留一个受控应用")
	}

	idx := -1
	for i, a := range next.TargetApps {
		if a.ID == id {
			idx = i
			break
		}
	}
	if idx < 0 {
		return fmt.Errorf("未找到受控应用: %s", id)
	}

	next.TargetApps = append(next.TargetApps[:idx], next.TargetApps[idx+1:]...)
	if next.ActiveAppID == id || !hasTargetAppID(next.TargetApps, next.ActiveAppID) {
		next.ActiveAppID = firstPreferredAppID(next.TargetApps)
	}
	return s.saveLocked(next)
}

// SetActiveApp sets the default primary target application and ensures it is enabled.
func (s *Store) SetActiveApp(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	next := cloneConfig(s.cfg)

	for i, a := range next.TargetApps {
		if a.ID == id {
			next.TargetApps[i].Enabled = true
			next.ActiveAppID = id
			return s.saveLocked(next)
		}
	}
	return fmt.Errorf("未找到受控应用: %s", id)
}

// View returns the UI-safe view of the current configuration.
func (s *Store) View() ConfigView {
	return s.Get().ToView()
}

func (s *Store) ProfileByID(id string) (ISPProfile, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, profile := range s.cfg.Profiles {
		if profile.ID == id {
			return profile, true
		}
	}
	return ISPProfile{}, false
}

// ActiveProfile returns the currently active ISP profile, if any.
func (s *Store) ActiveProfile() (ISPProfile, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, p := range s.cfg.Profiles {
		if p.ID == s.cfg.ActiveProfileID {
			return p, true
		}
	}
	if len(s.cfg.Profiles) > 0 {
		return s.cfg.Profiles[0], true
	}
	return ISPProfile{}, false
}

// UpsertProfile creates or updates a static ISP profile, encrypting sensitive fields with DPAPI.
func (s *Store) UpsertProfile(in ProfileInput) (ISPProfile, error) {
	if strings.TrimSpace(in.Name) == "" {
		return ISPProfile{}, errors.New("profile name is required")
	}
	if strings.TrimSpace(in.Server) == "" {
		return ISPProfile{}, errors.New("server address is required")
	}
	if in.Port <= 0 || in.Port > 65535 {
		return ISPProfile{}, fmt.Errorf("invalid port: %d", in.Port)
	}
	if in.Protocol == "" {
		in.Protocol = ProtoSOCKS5
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	next := cloneConfig(s.cfg)

	now := time.Now()
	idx := -1
	for i, p := range next.Profiles {
		if in.ID != "" && p.ID == in.ID {
			idx = i
			break
		}
	}

	var existing ISPProfile
	if idx >= 0 {
		existing = next.Profiles[idx]
	} else {
		id, err := newProfileID()
		if err != nil {
			return ISPProfile{}, err
		}
		existing = ISPProfile{
			ID:        id,
			CreatedAt: now,
		}
	}

	passEnc := existing.PasswordEnc
	if in.ClearPassword {
		passEnc = ""
	} else if in.Password != "" {
		enc, err := crypto.ProtectString(in.Password)
		if err != nil {
			return ISPProfile{}, fmt.Errorf("protect password: %w", err)
		}
		passEnc = enc
	}

	uuidEnc := existing.UUIDEnc
	if in.ClearUUID {
		uuidEnc = ""
	} else if in.UUID != "" {
		enc, err := crypto.ProtectString(in.UUID)
		if err != nil {
			return ISPProfile{}, fmt.Errorf("protect uuid: %w", err)
		}
		uuidEnc = enc
	}

	isDefault := in.IsDefault
	if len(next.Profiles) == 0 && idx < 0 {
		isDefault = true
	}
	if isDefault {
		for i := range next.Profiles {
			next.Profiles[i].IsDefault = false
		}
	}

	updated := ISPProfile{
		ID:             existing.ID,
		Name:           strings.TrimSpace(in.Name),
		RegionTag:      strings.TrimSpace(in.RegionTag),
		ExpectedIP:     strings.TrimSpace(in.ExpectedIP),
		StrictIPMatch:  in.StrictIPMatch,
		Protocol:       in.Protocol,
		Server:         strings.TrimSpace(in.Server),
		Port:           in.Port,
		Username:       strings.TrimSpace(in.Username),
		PasswordEnc:    passEnc,
		Cipher:         strings.TrimSpace(in.Cipher),
		UUIDEnc:        uuidEnc,
		Flow:           strings.TrimSpace(in.Flow),
		Network:        strings.TrimSpace(in.Network),
		WSPath:         strings.TrimSpace(in.WSPath),
		WSHost:         strings.TrimSpace(in.WSHost),
		TLS:            in.TLS,
		SNI:            strings.TrimSpace(in.SNI),
		SkipCertVerify: in.SkipCertVerify,
		UDP:            in.UDP,
		IsDefault:      isDefault,
		CreatedAt:      existing.CreatedAt,
		UpdatedAt:      now,
	}

	if idx >= 0 {
		next.Profiles[idx] = updated
	} else {
		next.Profiles = append(next.Profiles, updated)
	}
	if next.ActiveProfileID == "" || updated.IsDefault {
		next.ActiveProfileID = updated.ID
	}

	if err := s.saveLocked(next); err != nil {
		return ISPProfile{}, err
	}
	return updated, nil
}

// DeleteProfile removes a profile by ID and reassigns ActiveProfileID if needed.
func (s *Store) DeleteProfile(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	next := cloneConfig(s.cfg)

	idx := -1
	for i, p := range next.Profiles {
		if p.ID == id {
			idx = i
			break
		}
	}
	if idx < 0 {
		return fmt.Errorf("profile not found: %s", id)
	}

	wasDefault := next.Profiles[idx].IsDefault
	next.Profiles = append(next.Profiles[:idx], next.Profiles[idx+1:]...)

	for i := range next.TargetApps {
		app := &next.TargetApps[i]
		if app.ProfileID == id {
			app.ProfileID = ""
		}
		for j := range app.DomainRoutes {
			rule := &app.DomainRoutes[j]
			if rule.TargetProfileID == id {
				rule.TargetProfileID = ""
				rule.Enabled = false
			}
		}
		if app.ProfileID == DirectBypassProfileID && !HasActiveDomainRoutes(app.DomainRoutes) {
			app.ProfileID = ""
		}
	}

	if len(next.Profiles) == 0 {
		if next.ActiveProfileID != SubscriptionOnlyProfileID {
			next.ActiveProfileID = ""
		}
	} else {
		if wasDefault {
			next.Profiles[0].IsDefault = true
		}
		if next.ActiveProfileID == id {
			next.ActiveProfileID = next.Profiles[0].ID
			for _, p := range next.Profiles {
				if p.IsDefault {
					next.ActiveProfileID = p.ID
					break
				}
			}
		}
	}
	return s.saveLocked(next)
}

// SetActiveProfile sets the active egress profile ID (including SubscriptionOnlyProfileID).
func (s *Store) SetActiveProfile(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	next := cloneConfig(s.cfg)
	if id == SubscriptionOnlyProfileID {
		next.ActiveProfileID = SubscriptionOnlyProfileID
		return s.saveLocked(next)
	}
	for _, p := range next.Profiles {
		if p.ID == id {
			next.ActiveProfileID = id
			if next.Subscription.UpstreamMode == UpstreamSubscriptionOnly {
				next.Subscription.UpstreamMode = UpstreamSubscription
			}
			return s.saveLocked(next)
		}
	}
	return fmt.Errorf("profile not found: %s", id)
}

// LockExpectedIP locks a measured exit IP onto the target profile and enables StrictIPMatch.
func (s *Store) LockExpectedIP(profileID, measuredIP, regionTag string) (ISPProfile, error) {
	ip := strings.TrimSpace(measuredIP)
	if ip == "" {
		return ISPProfile{}, errors.New("measured IP is empty")
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	next := cloneConfig(s.cfg)

	for i, p := range next.Profiles {
		if p.ID == profileID {
			p.ExpectedIP = ip
			p.StrictIPMatch = true
			if strings.TrimSpace(p.RegionTag) == "" && strings.TrimSpace(regionTag) != "" {
				p.RegionTag = strings.TrimSpace(regionTag)
			}
			p.UpdatedAt = time.Now()
			next.Profiles[i] = p
			if err := s.saveLocked(next); err != nil {
				return ISPProfile{}, err
			}
			return p, nil
		}
	}
	return ISPProfile{}, fmt.Errorf("profile not found: %s", profileID)
}

// DecryptProfileSecrets decrypts Password and UUID for a profile into memory.
func (s *Store) DecryptProfileSecrets(profileID string) (DecryptedProfileSecrets, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	for _, p := range s.cfg.Profiles {
		if p.ID != profileID {
			continue
		}
		pass, err := crypto.UnprotectString(p.PasswordEnc)
		if err != nil {
			return DecryptedProfileSecrets{}, fmt.Errorf("decrypt profile password: %w", err)
		}
		uid, err := crypto.UnprotectString(p.UUIDEnc)
		if err != nil {
			return DecryptedProfileSecrets{}, fmt.Errorf("decrypt profile uuid: %w", err)
		}
		return DecryptedProfileSecrets{Password: pass, UUID: uid}, nil
	}
	return DecryptedProfileSecrets{}, fmt.Errorf("profile not found: %s", profileID)
}

// UpdateSubscription updates upstream subscription settings and encrypts URL/manual URI if changed.
func (s *Store) UpdateSubscription(in SubscriptionInput) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	next := cloneConfig(s.cfg)

	sub := next.Subscription
	if in.UpstreamMode != "" {
		sub.UpstreamMode = in.UpstreamMode
	}
	if in.FetchMode != "" {
		sub.FetchMode = in.FetchMode
	}
	if in.AutoUpdateHours > 0 {
		sub.AutoUpdateHours = in.AutoUpdateHours
	}
	if in.DispatchMode != "" {
		sub.DispatchMode = in.DispatchMode
	}
	if strings.TrimSpace(in.RegionFilterRegex) != "" {
		sub.RegionFilterRegex = strings.TrimSpace(in.RegionFilterRegex)
	}
	sub.ManualNodeName = strings.TrimSpace(in.ManualNodeName)

	if in.ClearURL {
		sub.URLEnc = ""
	} else if strings.TrimSpace(in.URL) != "" {
		enc, err := crypto.ProtectString(strings.TrimSpace(in.URL))
		if err != nil {
			return fmt.Errorf("protect subscription url: %w", err)
		}
		sub.URLEnc = enc
	}

	if in.ClearManualNodeURI {
		sub.ManualNodeRawURIEnc = ""
	} else if strings.TrimSpace(in.ManualNodeRawURI) != "" {
		enc, err := crypto.ProtectString(strings.TrimSpace(in.ManualNodeRawURI))
		if err != nil {
			return fmt.Errorf("protect manual node uri: %w", err)
		}
		sub.ManualNodeRawURIEnc = enc
	}

	if sub.URLEnc != next.Subscription.URLEnc {
		sub.CachedProxiesEnc = ""
		sub.CachedNodes = nil
		sub.LastUpdatedAt = nil
		sub.ManualNodeName = ""
	}
	next.Subscription = sub
	if sub.UpstreamMode == UpstreamSubscriptionOnly {
		next.ActiveProfileID = SubscriptionOnlyProfileID
	} else if next.ActiveProfileID == SubscriptionOnlyProfileID && len(next.Profiles) > 0 {
		next.ActiveProfileID = next.Profiles[0].ID
		for _, p := range next.Profiles {
			if p.IsDefault {
				next.ActiveProfileID = p.ID
				break
			}
		}
	}
	return s.saveLocked(next)
}

// DecryptSubscriptionURL returns the plaintext subscription URL.
func (s *Store) DecryptSubscriptionURL() (string, error) {
	s.mu.RLock()
	enc := s.cfg.Subscription.URLEnc
	s.mu.RUnlock()
	return crypto.UnprotectString(enc)
}

// DecryptManualNodeURI returns the plaintext manual frontline URI.
func (s *Store) DecryptManualNodeURI() (string, error) {
	s.mu.RLock()
	enc := s.cfg.Subscription.ManualNodeRawURIEnc
	s.mu.RUnlock()
	return crypto.UnprotectString(enc)
}

// SaveCachedProxies stores encrypted raw proxy YAML/JSON nodes and non-sensitive NodeMeta summaries.
func (s *Store) SaveCachedProxies(subscriptionKey string, rawJSON []byte, metas []NodeMeta) error {
	enc, err := crypto.ProtectString(string(rawJSON))
	if err != nil {
		return fmt.Errorf("protect cached proxies: %w", err)
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cfg.Subscription.URLEnc != subscriptionKey {
		return errors.New("订阅链接在刷新期间已更改，请刷新当前订阅")
	}
	next := cloneConfig(s.cfg)
	now := time.Now()
	next.Subscription.CachedProxiesEnc = enc
	next.Subscription.CachedNodes = append([]NodeMeta(nil), metas...)
	next.Subscription.LastUpdatedAt = &now
	return s.saveLocked(next)
}

// LoadCachedProxies decrypts the cached frontline proxies JSON payload.
func (s *Store) LoadCachedProxies() ([]byte, error) {
	s.mu.RLock()
	enc := s.cfg.Subscription.CachedProxiesEnc
	s.mu.RUnlock()
	if enc == "" {
		return nil, nil
	}
	plain, err := crypto.UnprotectString(enc)
	if err != nil {
		return nil, err
	}
	return []byte(plain), nil
}

// UpdateSettings updates AppSettings atomically.
func (s *Store) UpdateSettings(settings AppSettings) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	next := cloneConfig(s.cfg)
	if settings.PhysicalInterfaceMode == "" {
		settings.PhysicalInterfaceMode = InterfaceAuto
	}
	if settings.HeartbeatIntervalSec <= 0 {
		settings.HeartbeatIntervalSec = 30
	}
	settings.AllowedChildProcesses = append([]string(nil), settings.AllowedChildProcesses...)
	settings.AllowedDomains = append([]string(nil), settings.AllowedDomains...)
	next.Settings = settings
	return s.saveLocked(next)
}

func newProfileID() (string, error) {
	buf := make([]byte, 8)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return "isp_" + hex.EncodeToString(buf), nil
}

func newAppID() (string, error) {
	buf := make([]byte, 6)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return "app_" + hex.EncodeToString(buf), nil
}

func newDomainRuleID() (string, error) {
	buf := make([]byte, 6)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return "dr_" + hex.EncodeToString(buf), nil
}
