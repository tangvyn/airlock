package probe

import (
	"context"
	"sync"
	"time"
)

// HeartbeatMonitor periodically verifies exit IP liveness while the gateway is active.
type HeartbeatMonitor struct {
	mu     sync.Mutex
	cancel context.CancelFunc
	done   chan struct{}
}

// NewHeartbeatMonitor constructs a HeartbeatMonitor.
func NewHeartbeatMonitor() *HeartbeatMonitor {
	return &HeartbeatMonitor{}
}

// Start begins periodic heartbeat checks every intervalSec seconds.
func (m *HeartbeatMonitor) Start(
	mixedPort int,
	expectedExit func() (string, bool),
	intervalSec int,
	onTick func(IPCheckResult, time.Time),
	onLinkLost func(context.Context, string),
) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.stopLocked()

	if intervalSec < 10 {
		intervalSec = 30
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	m.cancel = cancel
	m.done = done

	go func() {
		defer close(done)
		ticker := time.NewTicker(time.Duration(intervalSec) * time.Second)
		defer ticker.Stop()

		consecutiveFailures := 0
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				expectedIP, strictMatch := expectedExit()
				checkCtx, checkCancel := context.WithTimeout(ctx, 12*time.Second)
				res := CheckExitIP(checkCtx, mixedPort, expectedIP, strictMatch)
				checkCancel()
				if ctx.Err() != nil {
					return
				}

				if res.OK {
					consecutiveFailures = 0
					if onTick != nil {
						onTick(res, time.Now())
					}
					continue
				}

				consecutiveFailures++
				if res.MatchMode == "mismatch" || consecutiveFailures >= 2 {
					if onLinkLost != nil {
						// The controller can stop or replace this monitor while handling the notification.
						go onLinkLost(ctx, res.Message)
					}
					return
				}
			}
		}
	}()
}

// Stop stops the background heartbeat monitor and waits for it to exit.
func (m *HeartbeatMonitor) Stop() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.stopLocked()
}

func (m *HeartbeatMonitor) stopLocked() {
	if m.cancel != nil {
		m.cancel()
		<-m.done
		m.cancel = nil
		m.done = nil
	}
}
