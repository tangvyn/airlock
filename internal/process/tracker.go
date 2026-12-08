// Package process tracks the Antigravity process tree, detects Electron single-instance conflicts, and launches isolated instances.
package process

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// SnapshotEntry describes a live OS process captured during process enumeration.
type SnapshotEntry struct {
	PID        uint32
	ParentPID  uint32
	CreateTime uint64
	ExeName    string
	ExePath    string
}

// ProcessBrief is a UI-friendly summary of a process (e.g., an untracked conflict instance).
type ProcessBrief struct {
	PID       uint32 `json:"pid"`
	ParentPID uint32 `json:"parentPid"`
	ExeName   string `json:"exeName"`
	ExePath   string `json:"exePath"`
}

// TrackedProcess records a process currently inside the isolation boundary.
type TrackedProcess struct {
	PID        uint32 `json:"pid"`
	ParentPID  uint32 `json:"parentPid"`
	CreateTime uint64 `json:"createTime"`
	ExeName    string `json:"exeName"`
	ExePath    string `json:"exePath"`
	Role       string `json:"role"`
	root       bool
}

// genericRuntimeBinaries must NEVER be matched by install-directory path prefix alone,
// to avoid accidentally capturing unrelated terminal/Node/Python tools on the machine.
// They are tracked strictly when spawned inside a tracked parent-child inheritance chain.
var genericRuntimeBinaries = map[string]bool{
	"node.exe":       true,
	"powershell.exe": true,
	"pwsh.exe":       true,
	"cmd.exe":        true,
	"python.exe":     true,
	"pythonw.exe":    true,
	"conhost.exe":    true,
	"git.exe":        true,
	"bash.exe":       true,
	"sh.exe":         true,
	"wsl.exe":        true,
	"curl.exe":       true,
	"ssh.exe":        true,
	"ruby.exe":       true,
	"java.exe":       true,
	"javaw.exe":      true,
	"go.exe":         true,
}

// IsGenericRuntimeBinary reports whether exeName is a generic shell/runtime executable.
func IsGenericRuntimeBinary(exeName string) bool {
	return genericRuntimeBinaries[strings.ToLower(strings.TrimSpace(exeName))]
}

const (
	maxParentTraceDepth = 16
	untrackedCacheTTL   = 4 * time.Second
)

type untrackedEntry struct {
	createTime uint64
	expiresAt  int64 // UnixNano
}

// Tracker maintains the set of isolated PIDs (TrackedPIDs) and self-excluded PIDs (ExcludedPIDs).
type Tracker struct {
	refreshMu      sync.Mutex
	mu             sync.RWMutex
	tracked        map[uint32]TrackedProcess
	excluded       map[uint32]bool
	allowedNames   map[string]bool
	installDirs    map[string]string // normalized dir prefix -> app role
	untrackedCache map[uint32]untrackedEntry
	queryProc      func(uint32) (SnapshotEntry, bool)
	onCountChange  func(int)
	refreshCh      chan struct{}
}

// NewTracker creates a Tracker with the current process automatically excluded.
func NewTracker() *Tracker {
	t := &Tracker{
		tracked:        make(map[uint32]TrackedProcess),
		excluded:       make(map[uint32]bool),
		allowedNames:   make(map[string]bool),
		installDirs:    make(map[string]string),
		untrackedCache: make(map[uint32]untrackedEntry, 128),
		queryProc:      QueryProcessInfo,
		refreshCh:      make(chan struct{}, 1),
	}
	t.excluded[uint32(os.Getpid())] = true
	return t
}

// SetProcessQuerier overrides the single-PID OS query function (primarily for unit tests).
func (t *Tracker) SetProcessQuerier(fn func(uint32) (SnapshotEntry, bool)) {
	t.mu.Lock()
	if fn == nil {
		t.queryProc = QueryProcessInfo
	} else {
		t.queryProc = fn
	}
	t.mu.Unlock()
}

// AddExcludedPID registers a PID (such as mihomo.exe) that must never be intercepted.
func (t *Tracker) AddExcludedPID(pid uint32) {
	if pid == 0 {
		return
	}
	t.mu.Lock()
	t.excluded[pid] = true
	delete(t.tracked, pid)
	delete(t.untrackedCache, pid)
	t.mu.Unlock()
}

// RemoveExcludedPID removes a previously excluded PID.
func (t *Tracker) RemoveExcludedPID(pid uint32) {
	if pid == 0 || pid == uint32(os.Getpid()) {
		return
	}
	t.mu.Lock()
	delete(t.excluded, pid)
	t.mu.Unlock()
}

// SetInstallDirs configures dedicated non-generic application install directories
// mapped to their role labels. System/shell/broad root directories are automatically rejected.
func (t *Tracker) SetInstallDirs(dirs map[string]string) {
	next := make(map[string]string, len(dirs))
	for dir, role := range dirs {
		if !isSafeAppInstallDir(dir) {
			continue
		}
		norm := normalizeDirPrefix(dir)
		if norm == "" {
			continue
		}
		cleanRole := strings.TrimSpace(role)
		if cleanRole == "" {
			cleanRole = "app"
		}
		next[norm] = cleanRole
	}
	t.mu.Lock()
	t.installDirs = next
	t.mu.Unlock()
}

// AddInstallDir registers an application's dedicated install folder prefix if safe.
func (t *Tracker) AddInstallDir(role, dir string) {
	if !isSafeAppInstallDir(dir) {
		return
	}
	norm := normalizeDirPrefix(dir)
	if norm == "" {
		return
	}
	cleanRole := strings.TrimSpace(role)
	if cleanRole == "" {
		cleanRole = "app"
	}
	t.mu.Lock()
	t.installDirs[norm] = cleanRole
	t.mu.Unlock()
}

// SetAntigravityInstallDir configures a single Antigravity install folder prefix
// for backward compatibility.
func (t *Tracker) SetAntigravityInstallDir(dir string) {
	if strings.TrimSpace(dir) == "" {
		t.SetInstallDirs(nil)
		return
	}
	t.SetInstallDirs(map[string]string{dir: "antigravity"})
}

// SetAllowedChildNames sets optional user-whitelisted child executable names (e.g. "my-local-tool.exe")
// that should not be tracked/intercepted.
func (t *Tracker) SetAllowedChildNames(names []string) {
	m := make(map[string]bool, len(names))
	for _, n := range names {
		clean := strings.ToLower(strings.TrimSpace(n))
		if clean != "" {
			m[clean] = true
		}
	}
	t.mu.Lock()
	t.allowedNames = m
	t.mu.Unlock()
}

// SetOnCountChange registers a callback fired whenever the tracked PID count changes.
func (t *Tracker) SetOnCountChange(fn func(int)) {
	t.mu.Lock()
	t.onCountChange = fn
	t.mu.Unlock()
}

// AddRootPID registers a newly spawned root process (Antigravity, CLI shell, or isolated OAuth browser).
func (t *Tracker) AddRootPID(pid uint32, role, exePath string, createTime uint64) {
	if pid == 0 {
		return
	}
	var cb func(int)
	var count int
	t.refreshMu.Lock()
	t.mu.Lock()
	// Clear negative cache whenever a new isolated root enters so rapid children never hit stale negatives.
	clear(t.untrackedCache)
	if !t.excluded[pid] {
		prevLen := len(t.tracked)
		t.tracked[pid] = TrackedProcess{
			PID:        pid,
			CreateTime: createTime,
			ExeName:    strings.ToLower(filepath.Base(exePath)),
			ExePath:    exePath,
			Role:       role,
			root:       true,
		}
		if len(t.tracked) != prevLen {
			cb = t.onCountChange
			count = len(t.tracked)
		}
	}
	t.mu.Unlock()
	t.refreshMu.Unlock()
	if cb != nil {
		cb(count)
	}
}

// IsExcluded reports whether pid belongs to Airlock itself or managed mihomo.
func (t *Tracker) IsExcluded(pid uint32) bool {
	if pid == 0 {
		return false
	}
	t.mu.RLock()
	ok := t.excluded[pid]
	t.mu.RUnlock()
	return ok
}

// IsTracked reports whether pid belongs to the isolated process tree.
func (t *Tracker) IsTracked(pid uint32) bool {
	_, ok := t.RoleForPID(pid)
	return ok
}

// RoleForPID returns the isolation role and tracked status for pid.
func (t *Tracker) RoleForPID(pid uint32) (string, bool) {
	if pid == 0 {
		return "", false
	}
	t.mu.RLock()
	if t.excluded[pid] {
		t.mu.RUnlock()
		return "", false
	}
	p, ok := t.tracked[pid]
	t.mu.RUnlock()
	if !ok {
		return "", false
	}
	return p.Role, true
}

// ResolveOrTrackPID eliminates the 150ms polling blind window for short-lived child processes
// (e.g., curl.exe, git.exe) by synchronously walking the parent PID chain up to 16 levels
// on cache miss, with an O(1) negative cache to keep unrelated system traffic zero-overhead.
func (t *Tracker) ResolveOrTrackPID(pid uint32) (string, bool) {
	if pid == 0 || pid == 4 {
		return "", false
	}
	nowNano := time.Now().UnixNano()

	// Fast path under RLock: excluded -> tracked -> empty boundary -> negative cache.
	t.mu.RLock()
	if t.excluded[pid] {
		t.mu.RUnlock()
		return "", false
	}
	if p, ok := t.tracked[pid]; ok {
		t.mu.RUnlock()
		return p.Role, true
	}
	if len(t.tracked) == 0 {
		t.mu.RUnlock()
		return "", false
	}
	if neg, ok := t.untrackedCache[pid]; ok && nowNano < neg.expiresAt {
		t.mu.RUnlock()
		return "", false
	}
	querier := t.queryProc
	t.mu.RUnlock()

	if querier == nil {
		return "", false
	}

	// Slow path (unknown PID while tracked boundary is non-empty): trace parent chain up to 16 hops.
	chain := make([]SnapshotEntry, 0, 8)
	visited := make(map[uint32]bool, 8)
	curPID := pid
	var matchedRole string
	ancestorMatched := false
	installDirMatched := false
	blockedByBoundary := false

	for depth := 0; depth < maxParentTraceDepth; depth++ {
		if curPID == 0 || curPID == 4 || visited[curPID] {
			break
		}
		visited[curPID] = true

		// Check whether curPID is already in excluded or tracked.
		t.mu.RLock()
		isExcl := t.excluded[curPID]
		tp, isTrk := t.tracked[curPID]
		t.mu.RUnlock()

		if isExcl {
			blockedByBoundary = true
			break
		}
		if isTrk {
			// Guard against recycled PID: an ancestor must not have been created after its child.
			if len(chain) > 0 {
				childCT := chain[len(chain)-1].CreateTime
				if tp.CreateTime != 0 && childCT != 0 && tp.CreateTime > childCT {
					break
				}
			}
			matchedRole = tp.Role
			ancestorMatched = true
			break
		}

		info, ok := querier(curPID)
		if !ok {
			break
		}
		if info.PID == 0 {
			info.PID = curPID
		}
		info.ExeName = strings.ToLower(strings.TrimSpace(info.ExeName))
		if info.ExeName == "" && info.ExePath != "" {
			info.ExeName = strings.ToLower(filepath.Base(info.ExePath))
		}

		// Guard against recycled parent PID (parent cannot be younger than child).
		if len(chain) > 0 {
			childCT := chain[len(chain)-1].CreateTime
			if info.CreateTime != 0 && childCT != 0 && info.CreateTime > childCT {
				break
			}
		}

		t.mu.RLock()
		isAllowed := t.allowedNames[info.ExeName]
		t.mu.RUnlock()
		if isAllowed {
			blockedByBoundary = true
			break
		}

		chain = append(chain, info)
		if info.ParentPID == 0 || info.ParentPID == curPID {
			break
		}
		curPID = info.ParentPID
	}

	// Optional active install-dir fallback for the target PID itself (never for generic runtime binaries).
	if !ancestorMatched && !blockedByBoundary && len(chain) > 0 {
		leaf := chain[0]
		if !IsGenericRuntimeBinary(leaf.ExeName) && leaf.ExePath != "" {
			t.mu.RLock()
			for normDir, role := range t.installDirs {
				if !hasInstallDirPrefix(leaf.ExePath, normDir) {
					continue
				}
				// Require this installDir's app to already be active in tracked.
				dirActive := false
				for _, p := range t.tracked {
					if (role != "" && p.Role == role) || hasInstallDirPrefix(p.ExePath, normDir) {
						dirActive = true
						break
					}
				}
				if dirActive {
					if role != "" {
						matchedRole = role + "-sidecar"
					} else {
						matchedRole = "app-sidecar"
					}
					installDirMatched = true
					break
				}
			}
			t.mu.RUnlock()
		}
	}

	var cb func(int)
	var newCount int

	t.mu.Lock()
	if t.excluded[pid] {
		t.mu.Unlock()
		return "", false
	}

	if ancestorMatched && len(chain) > 0 {
		prevCount := len(t.tracked)
		for _, e := range chain {
			if t.excluded[e.PID] || t.allowedNames[e.ExeName] {
				continue
			}
			if _, exists := t.tracked[e.PID]; !exists {
				t.tracked[e.PID] = TrackedProcess{
					PID:        e.PID,
					ParentPID:  e.ParentPID,
					CreateTime: e.CreateTime,
					ExeName:    e.ExeName,
					ExePath:    e.ExePath,
					Role:       matchedRole,
				}
			}
			delete(t.untrackedCache, e.PID)
		}
		newCount = len(t.tracked)
		if newCount != prevCount {
			cb = t.onCountChange
		}
		t.mu.Unlock()
		if cb != nil {
			cb(newCount)
		}
		return matchedRole, true
	}

	if installDirMatched && len(chain) > 0 {
		leaf := chain[0]
		prevCount := len(t.tracked)
		if !t.excluded[leaf.PID] && !t.allowedNames[leaf.ExeName] {
			t.tracked[leaf.PID] = TrackedProcess{
				PID:        leaf.PID,
				ParentPID:  leaf.ParentPID,
				CreateTime: leaf.CreateTime,
				ExeName:    leaf.ExeName,
				ExePath:    leaf.ExePath,
				Role:       matchedRole,
			}
			delete(t.untrackedCache, leaf.PID)
		}
		newCount = len(t.tracked)
		if newCount != prevCount {
			cb = t.onCountChange
		}
		t.mu.Unlock()
		if cb != nil {
			cb(newCount)
		}
		return matchedRole, true
	}

	// Negative-cache unrelated PID to keep subsequent packets O(1) in memory.
	var leafCT uint64
	if len(chain) > 0 {
		leafCT = chain[0].CreateTime
	}
	t.untrackedCache[pid] = untrackedEntry{
		createTime: leafCT,
		expiresAt:  time.Now().Add(untrackedCacheTTL).UnixNano(),
	}
	t.mu.Unlock()
	return "", false
}

// NormalizeRole trims any "-sidecar" suffix so root trees and sidecars aggregate under one environment role.
func NormalizeRole(role string) string {
	return strings.TrimSuffix(strings.TrimSpace(role), "-sidecar")
}

// RoleCounts returns the number of currently tracked PIDs grouped by normalized role.
func (t *Tracker) RoleCounts() map[string]int {
	t.mu.RLock()
	defer t.mu.RUnlock()
	counts := make(map[string]int)
	for _, p := range t.tracked {
		norm := NormalizeRole(p.Role)
		if norm == "" {
			norm = "app"
		}
		counts[norm]++
	}
	return counts
}

// PIDsForRole returns all tracked PIDs belonging to role (matching both role and role+"-sidecar").
func (t *Tracker) PIDsForRole(role string) []uint32 {
	base := NormalizeRole(role)
	if base == "" {
		return nil
	}
	t.mu.RLock()
	defer t.mu.RUnlock()
	var pids []uint32
	for pid, p := range t.tracked {
		if NormalizeRole(p.Role) == base {
			pids = append(pids, pid)
		}
	}
	return pids
}

// TrackedCount returns the number of currently tracked PIDs.
func (t *Tracker) TrackedCount() int {
	t.mu.RLock()
	n := len(t.tracked)
	t.mu.RUnlock()
	return n
}

// TrackedPIDs returns a copy of all currently tracked processes.
func (t *Tracker) TrackedPIDs() []TrackedProcess {
	t.mu.RLock()
	defer t.mu.RUnlock()
	out := make([]TrackedProcess, 0, len(t.tracked))
	for _, p := range t.tracked {
		out = append(out, p)
	}
	return out
}

// Clear removes all tracked PIDs.
func (t *Tracker) Clear() {
	t.mu.Lock()
	changed := len(t.tracked) > 0
	t.tracked = make(map[uint32]TrackedProcess)
	clear(t.untrackedCache)
	cb := t.onCountChange
	t.mu.Unlock()
	if changed && cb != nil {
		cb(0)
	}
}

// TriggerRefresh requests an immediate asynchronous snapshot refresh.
func (t *Tracker) TriggerRefresh() {
	select {
	case t.refreshCh <- struct{}{}:
	default:
	}
}

// Start runs the periodic 150ms process tree tracker loop until ctx is cancelled.
func (t *Tracker) Start(ctx context.Context) {
	ticker := time.NewTicker(150 * time.Millisecond)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			_ = t.RefreshOnce()
		case <-t.refreshCh:
			_ = t.RefreshOnce()
		}
	}
}

// RefreshOnce captures an OS process snapshot and synchronizes TrackedPIDs.
func (t *Tracker) RefreshOnce() error {
	t.refreshMu.Lock()
	defer t.refreshMu.Unlock()
	entries, err := TakeSnapshot()
	if err != nil {
		return err
	}
	t.SyncSnapshot(entries)
	return nil
}

// SyncSnapshot updates TrackedPIDs against a process snapshot with orphan preservation,
// PID reuse protection via CreateTime, parent-child inheritance, and safe install-dir fallback.
func (t *Tracker) SyncSnapshot(entries []SnapshotEntry) {
	byPID := make(map[uint32]SnapshotEntry, len(entries))
	for _, e := range entries {
		if e.PID != 0 {
			byPID[e.PID] = e
		}
	}

	t.mu.Lock()
	prevCount := len(t.tracked)

	// 1. Prune exited, PID-reused, excluded, or whitelisted processes.
	for pid, cur := range t.tracked {
		if t.excluded[pid] {
			delete(t.tracked, pid)
			continue
		}
		live, exists := byPID[pid]
		if !exists {
			delete(t.tracked, pid)
			continue
		}
		if cur.CreateTime != 0 && live.CreateTime != 0 && cur.CreateTime != live.CreateTime {
			// PID was recycled by the OS for a completely new process.
			delete(t.tracked, pid)
			continue
		}
		if !cur.root && t.allowedNames[strings.ToLower(live.ExeName)] {
			delete(t.tracked, pid)
			continue
		}
		// Backfill missing metadata from live snapshot (e.g. root registered suspended)
		if cur.CreateTime == 0 && live.CreateTime != 0 {
			cur.CreateTime = live.CreateTime
		}
		if cur.ExePath == "" && live.ExePath != "" {
			cur.ExePath = live.ExePath
		}
		if cur.ExeName == "" && live.ExeName != "" {
			cur.ExeName = strings.ToLower(live.ExeName)
		}
		if cur.ParentPID == 0 && live.ParentPID != 0 {
			cur.ParentPID = live.ParentPID
		}
		t.tracked[pid] = cur
	}

	// 2. Transitive parent-child inheritance (only propagates if there is at least one active root/tracked process).
	for {
		added := false
		for _, e := range entries {
			if _, already := t.tracked[e.PID]; already || t.excluded[e.PID] {
				continue
			}
			if t.allowedNames[strings.ToLower(e.ExeName)] {
				continue
			}
			if parent, ok := t.tracked[e.ParentPID]; ok {
				if parent.CreateTime != 0 && e.CreateTime != 0 && parent.CreateTime > e.CreateTime {
					continue
				}
				t.tracked[e.PID] = TrackedProcess{
					PID:        e.PID,
					ParentPID:  e.ParentPID,
					CreateTime: e.CreateTime,
					ExeName:    strings.ToLower(e.ExeName),
					ExePath:    e.ExePath,
					Role:       parent.Role,
				}
				added = true
			}
		}
		if !added {
			break
		}
	}

	// 3. Install-directory prefix fallback ONLY for dedicated non-generic binaries belonging to
	//    applications that currently have at least one active tracked process in the boundary.
	if len(t.installDirs) > 0 && len(t.tracked) > 0 {
		activeDirs := make(map[string]string)
		for normDir, role := range t.installDirs {
			for _, p := range t.tracked {
				if (role != "" && p.Role == role) || hasInstallDirPrefix(p.ExePath, normDir) {
					activeDirs[normDir] = role
					break
				}
			}
		}
		if len(activeDirs) > 0 {
			for _, e := range entries {
				if _, already := t.tracked[e.PID]; already || t.excluded[e.PID] {
					continue
				}
				exeLower := strings.ToLower(strings.TrimSpace(e.ExeName))
				if t.allowedNames[exeLower] || IsGenericRuntimeBinary(exeLower) {
					continue
				}
				for normDir, role := range activeDirs {
					if hasInstallDirPrefix(e.ExePath, normDir) {
						sidecarRole := "app-sidecar"
						if role != "" {
							sidecarRole = role + "-sidecar"
						}
						t.tracked[e.PID] = TrackedProcess{
							PID:        e.PID,
							ParentPID:  e.ParentPID,
							CreateTime: e.CreateTime,
							ExeName:    exeLower,
							ExePath:    e.ExePath,
							Role:       sidecarRole,
						}
						break
					}
				}
			}
		}
	}

	// 4. Prune expired, exited, or PID-reused entries from untrackedCache and evict any newly tracked PIDs.
	nowNano := time.Now().UnixNano()
	for pid, neg := range t.untrackedCache {
		if _, isTrk := t.tracked[pid]; isTrk || nowNano >= neg.expiresAt {
			delete(t.untrackedCache, pid)
			continue
		}
		live, exists := byPID[pid]
		if !exists || (neg.createTime != 0 && live.CreateTime != 0 && live.CreateTime != neg.createTime) {
			delete(t.untrackedCache, pid)
		}
	}

	newCount := len(t.tracked)
	cb := t.onCountChange
	t.mu.Unlock()

	if newCount != prevCount && cb != nil {
		cb(newCount)
	}
}

func normalizeDirPrefix(dir string) string {
	trimmed := strings.TrimSpace(dir)
	if trimmed == "" {
		return ""
	}
	clean := strings.ToLower(filepath.Clean(trimmed))
	if !strings.HasSuffix(clean, string(filepath.Separator)) {
		clean += string(filepath.Separator)
	}
	return clean
}

func hasInstallDirPrefix(exePath, normInstallDir string) bool {
	if normInstallDir == "" || strings.TrimSpace(exePath) == "" {
		return false
	}
	cleanExe := strings.ToLower(filepath.Clean(exePath))
	return strings.HasPrefix(cleanExe, normInstallDir)
}

func isSafeAppInstallDir(dir string) bool {
	norm := normalizeDirPrefix(dir)
	if norm == "" {
		return false
	}
	trimmed := strings.TrimSuffix(norm, string(filepath.Separator))
	// Reject bare drive roots (e.g. "c:" / "c:\") or UNC root
	if len(trimmed) <= 2 || strings.HasSuffix(trimmed, ":") {
		return false
	}
	// Reject Windows system / PowerShell directories
	winRoot := normalizeDirPrefix(os.Getenv("SystemRoot"))
	if winRoot == "" {
		winRoot = `c:\windows\`
	}
	if norm == winRoot || strings.HasPrefix(norm, winRoot) {
		return false
	}
	if strings.Contains(norm, `\powershell\`) || strings.Contains(norm, `\windowspowershell\`) {
		return false
	}
	// Reject WindowsApps alias folder (%LOCALAPPDATA%\Microsoft\WindowsApps\...) and bare Program Files\WindowsApps root;
	// specific MSIX package roots (e.g. C:\Program Files\WindowsApps\OpenAI.Codex_...\) are safe and allowed.
	if strings.Contains(norm, `\microsoft\windowsapps\`) {
		return false
	}
	// Reject overly broad top-level roots
	broadRoots := []string{
		os.Getenv("ProgramFiles"),
		os.Getenv("ProgramFiles(x86)"),
		filepath.Join(os.Getenv("ProgramFiles"), "WindowsApps"),
		os.Getenv("LOCALAPPDATA"),
		filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs"),
		os.Getenv("APPDATA"),
		os.Getenv("USERPROFILE"),
	}
	for _, r := range broadRoots {
		if rn := normalizeDirPrefix(r); rn != "" && norm == rn {
			return false
		}
	}
	return true
}
