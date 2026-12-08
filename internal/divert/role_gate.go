package divert

import (
	"fmt"
	"io"
	"net"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// NormalizeRoleKey maps a runtime role (such as "app:codex" or "app:codex-sidecar")
// to its canonical environment key ("app:codex").
func NormalizeRoleKey(role string) string {
	clean := strings.TrimSpace(role)
	return strings.TrimSuffix(clean, "-sidecar")
}

// RoleLoopbackGate is a lightweight loopback TCP relay listening on 127.0.0.1:<port>
// for a single isolated environment, forwarding traffic to its bound mihomo listener.
// Freezing the gate immediately severs active tunnels and rejects new connections with zero
// disruption to other environments sharing the same mihomo instance.
type RoleLoopbackGate struct {
	role     string
	ln       net.Listener
	port     int
	upstream atomic.Value // string "127.0.0.1:<mihomoPort>"
	frozen   atomic.Bool
	closed   atomic.Bool

	mu          sync.Mutex
	activeConns map[net.Conn]struct{}
	wg          sync.WaitGroup
}

// NewRoleLoopbackGate binds an ephemeral loopback TCP port for role and starts relaying to upstreamAddr.
func NewRoleLoopbackGate(role, upstreamAddr string) (*RoleLoopbackGate, error) {
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return nil, fmt.Errorf("监听应用回环闸门失败 (%s): %w", role, err)
	}
	tcpAddr, ok := ln.Addr().(*net.TCPAddr)
	if !ok || tcpAddr.Port <= 0 {
		_ = ln.Close()
		return nil, fmt.Errorf("解析应用回环闸门端口失败 (%s)", role)
	}

	g := &RoleLoopbackGate{
		role:        NormalizeRoleKey(role),
		ln:          ln,
		port:        tcpAddr.Port,
		activeConns: make(map[net.Conn]struct{}),
	}
	g.upstream.Store(strings.TrimSpace(upstreamAddr))

	g.wg.Add(1)
	go g.acceptLoop()
	return g, nil
}

// Role returns the canonical role key of this gate.
func (g *RoleLoopbackGate) Role() string {
	return g.role
}

// Port returns the local loopback TCP port assigned to this gate.
func (g *RoleLoopbackGate) Port() int {
	return g.port
}

// IsFrozen reports whether this gate is currently frozen.
func (g *RoleLoopbackGate) IsFrozen() bool {
	return g.frozen.Load()
}

// UpdateUpstream updates the target mihomo loopback address for subsequent connections.
func (g *RoleLoopbackGate) UpdateUpstream(upstreamAddr string) {
	trimmed := strings.TrimSpace(upstreamAddr)
	if trimmed != "" {
		g.upstream.Store(trimmed)
	}
}

// SetFrozen activates or clears per-environment kill-switch mode on this loopback gate.
// When frozen=true, all active relay connections are terminated immediately while keeping the
// listener bound so unfreezing resumes instantaneously with zero port-rebind race.
func (g *RoleLoopbackGate) SetFrozen(frozen bool) {
	was := g.frozen.Swap(frozen)
	if frozen && !was {
		g.closeActiveConns()
	}
}

// Close shuts down the listener and terminates every active relay connection.
func (g *RoleLoopbackGate) Close() {
	if g.closed.Swap(true) {
		return
	}
	g.frozen.Store(true)
	_ = g.ln.Close()
	g.closeActiveConns()
	g.wg.Wait()
}

func (g *RoleLoopbackGate) acceptLoop() {
	defer g.wg.Done()
	for {
		client, err := g.ln.Accept()
		if err != nil {
			if g.closed.Load() {
				return
			}
			// Transient error backoff
			time.Sleep(15 * time.Millisecond)
			continue
		}
		if g.closed.Load() || g.frozen.Load() {
			_ = client.Close()
			continue
		}
		g.wg.Add(1)
		go g.handleConn(client)
	}
}

func (g *RoleLoopbackGate) handleConn(client net.Conn) {
	defer g.wg.Done()
	if !g.trackConn(client) {
		_ = client.Close()
		return
	}
	defer func() {
		g.untrackConn(client)
		_ = client.Close()
	}()

	if g.closed.Load() || g.frozen.Load() {
		return
	}

	upstreamAddr, _ := g.upstream.Load().(string)
	if upstreamAddr == "" {
		return
	}

	remote, err := net.DialTimeout("tcp4", upstreamAddr, 8*time.Second)
	if err != nil {
		return
	}
	if !g.trackConn(remote) {
		_ = remote.Close()
		return
	}
	defer func() {
		g.untrackConn(remote)
		_ = remote.Close()
	}()

	if g.closed.Load() || g.frozen.Load() {
		return
	}

	var bridgeWG sync.WaitGroup
	bridgeWG.Add(2)
	go func() {
		defer bridgeWG.Done()
		_, _ = io.Copy(remote, client)
		_ = remote.SetReadDeadline(time.Now().Add(150 * time.Millisecond))
	}()
	go func() {
		defer bridgeWG.Done()
		_, _ = io.Copy(client, remote)
		_ = client.SetReadDeadline(time.Now().Add(150 * time.Millisecond))
	}()
	bridgeWG.Wait()
}

func (g *RoleLoopbackGate) trackConn(c net.Conn) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.closed.Load() || g.frozen.Load() {
		return false
	}
	g.activeConns[c] = struct{}{}
	return true
}

func (g *RoleLoopbackGate) untrackConn(c net.Conn) {
	g.mu.Lock()
	delete(g.activeConns, c)
	g.mu.Unlock()
}

func (g *RoleLoopbackGate) closeActiveConns() {
	g.mu.Lock()
	conns := make([]net.Conn, 0, len(g.activeConns))
	for c := range g.activeConns {
		conns = append(conns, c)
	}
	g.activeConns = make(map[net.Conn]struct{})
	g.mu.Unlock()

	for _, c := range conns {
		_ = c.Close()
	}
}

// RoleGateManager owns per-environment loopback TCP gates keyed by normalized role.
type RoleGateManager struct {
	mu    sync.Mutex
	gates map[string]*RoleLoopbackGate
}

// NewRoleGateManager creates a RoleGateManager.
func NewRoleGateManager() *RoleGateManager {
	return &RoleGateManager{
		gates: make(map[string]*RoleLoopbackGate),
	}
}

// EnsureGate returns the loopback gate port for role, creating it or updating its upstream if already open.
func (m *RoleGateManager) EnsureGate(role, upstreamAddr string) (int, error) {
	base := NormalizeRoleKey(role)
	if base == "" {
		return 0, fmt.Errorf("role 不能为空")
	}

	m.mu.Lock()
	existing := m.gates[base]
	m.mu.Unlock()
	if existing != nil {
		existing.UpdateUpstream(upstreamAddr)
		return existing.Port(), nil
	}

	gate, err := NewRoleLoopbackGate(base, upstreamAddr)
	if err != nil {
		return 0, err
	}

	m.mu.Lock()
	if raceExisting := m.gates[base]; raceExisting != nil {
		m.mu.Unlock()
		gate.Close()
		raceExisting.UpdateUpstream(upstreamAddr)
		return raceExisting.Port(), nil
	}
	m.gates[base] = gate
	m.mu.Unlock()
	return gate.Port(), nil
}

// UpdateUpstream updates an open gate's upstream address without disturbing active listeners.
func (m *RoleGateManager) UpdateUpstream(role, upstreamAddr string) {
	base := NormalizeRoleKey(role)
	if base == "" {
		return
	}
	m.mu.Lock()
	gate := m.gates[base]
	m.mu.Unlock()
	if gate != nil {
		gate.UpdateUpstream(upstreamAddr)
	}
}

// SetRoleFrozen freezes or resumes the loopback gate for role without affecting any other role.
func (m *RoleGateManager) SetRoleFrozen(role string, frozen bool) {
	base := NormalizeRoleKey(role)
	if base == "" {
		return
	}
	m.mu.Lock()
	gate := m.gates[base]
	m.mu.Unlock()
	if gate != nil {
		gate.SetFrozen(frozen)
	}
}

// IsRoleFrozen reports whether role's loopback gate exists and is frozen.
func (m *RoleGateManager) IsRoleFrozen(role string) bool {
	base := NormalizeRoleKey(role)
	m.mu.Lock()
	gate := m.gates[base]
	m.mu.Unlock()
	return gate != nil && gate.IsFrozen()
}

// SetAllFrozen freezes or unfreezes all open loopback gates.
func (m *RoleGateManager) SetAllFrozen(frozen bool) {
	m.mu.Lock()
	list := make([]*RoleLoopbackGate, 0, len(m.gates))
	for _, g := range m.gates {
		list = append(list, g)
	}
	m.mu.Unlock()

	for _, g := range list {
		g.SetFrozen(frozen)
	}
}

// CloseRole tears down and removes the loopback gate for role.
func (m *RoleGateManager) CloseRole(role string) {
	base := NormalizeRoleKey(role)
	if base == "" {
		return
	}
	m.mu.Lock()
	gate := m.gates[base]
	delete(m.gates, base)
	m.mu.Unlock()
	if gate != nil {
		gate.Close()
	}
}

// CloseAll tears down and removes every managed loopback gate.
func (m *RoleGateManager) CloseAll() {
	m.mu.Lock()
	list := make([]*RoleLoopbackGate, 0, len(m.gates))
	for k, g := range m.gates {
		list = append(list, g)
		delete(m.gates, k)
	}
	m.mu.Unlock()

	for _, g := range list {
		g.Close()
	}
}
