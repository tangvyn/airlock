package state

import (
	"fmt"
	"sync"
	"time"
)

// Status represents the lifecycle state of the Airlock isolation gateway.
type Status string

const (
	StatusIdle       Status = "IDLE"
	StatusConnecting Status = "CONNECTING"
	StatusChecking   Status = "CHECKING"
	StatusReady      Status = "READY"
	StatusRunning    Status = "RUNNING"
	StatusFrozen     Status = "FROZEN"
	StatusError      Status = "ERROR"
)

// Snapshot is an immutable view of the current gateway state.
type Snapshot struct {
	Status          Status    `json:"status"`
	PrevStatus      Status    `json:"prevStatus"`
	Message         string    `json:"message"`
	ErrorCode       string    `json:"errorCode,omitempty"`
	ProfileID       string    `json:"profileId,omitempty"`
	ProfileName     string    `json:"profileName,omitempty"`
	UpdatedAt       time.Time `json:"updatedAt"`
	BlockedPackets  uint64    `json:"blockedPackets"`
	TrackedPIDCount int       `json:"trackedPidCount"`
}

var allowedTransitions = map[Status]map[Status]bool{
	StatusIdle: {
		StatusConnecting: true,
		StatusError:      true,
	},
	StatusConnecting: {
		StatusChecking: true,
		StatusFrozen:   true,
		StatusError:    true,
		StatusIdle:     true,
	},
	StatusChecking: {
		StatusReady:   true,
		StatusRunning: true,
		StatusFrozen:  true,
		StatusError:   true,
		StatusIdle:    true,
	},
	StatusReady: {
		StatusRunning:    true,
		StatusIdle:       true,
		StatusFrozen:     true,
		StatusError:      true,
		StatusConnecting: true,
	},
	StatusRunning: {
		StatusFrozen: true,
		StatusReady:  true,
		StatusIdle:   true,
		StatusError:  true,
	},
	StatusFrozen: {
		StatusConnecting: true,
		StatusIdle:       true,
		StatusError:      true,
	},
	StatusError: {
		StatusIdle:       true,
		StatusConnecting: true,
	},
}

// Machine manages state transitions and notifies subscribers safely.
type Machine struct {
	mu          sync.RWMutex
	snapshot    Snapshot
	nextSubID   int
	subscribers map[int]func(Snapshot)
}

// NewMachine constructs a state machine initialized at IDLE.
func NewMachine() *Machine {
	return &Machine{
		snapshot: Snapshot{
			Status:    StatusIdle,
			Message:   "未连接，等待启动专用隔离通道",
			UpdatedAt: time.Now(),
		},
		subscribers: make(map[int]func(Snapshot)),
	}
}

// Current returns the latest state snapshot.
func (m *Machine) Current() Snapshot {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.snapshot
}

// SetProfile updates the active profile metadata on the snapshot.
func (m *Machine) SetProfile(id, name string) {
	m.mu.Lock()
	m.snapshot.ProfileID = id
	m.snapshot.ProfileName = name
	snap := m.snapshot
	subs := m.copySubscribersLocked()
	m.mu.Unlock()
	notifySubscribers(subs, snap)
}

// UpdateCounters updates tracked PID count and frozen/blocked packet count.
func (m *Machine) UpdateCounters(trackedPIDs int, blockedPackets uint64) {
	m.mu.Lock()
	m.snapshot.TrackedPIDCount = trackedPIDs
	m.snapshot.BlockedPackets = blockedPackets
	snap := m.snapshot
	subs := m.copySubscribersLocked()
	m.mu.Unlock()
	notifySubscribers(subs, snap)
}

// Transition validates and performs a state transition.
func (m *Machine) Transition(next Status, message string, errCode ...string) (Snapshot, error) {
	m.mu.Lock()
	cur := m.snapshot.Status
	if cur != next && !allowedTransitions[cur][next] {
		m.mu.Unlock()
		return Snapshot{}, fmt.Errorf("invalid state transition: %s -> %s", cur, next)
	}

	code := ""
	if len(errCode) > 0 {
		code = errCode[0]
	}

	m.snapshot.PrevStatus = cur
	m.snapshot.Status = next
	m.snapshot.Message = message
	m.snapshot.ErrorCode = code
	m.snapshot.UpdatedAt = time.Now()
	if next != StatusFrozen && next != StatusRunning {
		m.snapshot.BlockedPackets = 0
	}

	snap := m.snapshot
	subs := m.copySubscribersLocked()
	m.mu.Unlock()

	notifySubscribers(subs, snap)
	return snap, nil
}

// Subscribe registers a listener invoked on state changes and returns an unsubscribe handle.
func (m *Machine) Subscribe(fn func(Snapshot)) func() {
	m.mu.Lock()
	id := m.nextSubID
	m.nextSubID++
	m.subscribers[id] = fn
	m.mu.Unlock()

	return func() {
		m.mu.Lock()
		delete(m.subscribers, id)
		m.mu.Unlock()
	}
}

func (m *Machine) copySubscribersLocked() []func(Snapshot) {
	subs := make([]func(Snapshot), 0, len(m.subscribers))
	for _, fn := range m.subscribers {
		subs = append(subs, fn)
	}
	return subs
}

func notifySubscribers(subs []func(Snapshot), snap Snapshot) {
	for _, fn := range subs {
		fn(snap)
	}
}
