package network

import (
	"sync"
	"time"

	"golang.org/x/sys/windows"
)

// RouteWatcher monitors Windows IPv4 route changes and notifies when the preferred physical NIC changes.
type RouteWatcher struct {
	mu       sync.Mutex
	handle   windows.Handle
	stopCh   chan struct{}
	notifyCh chan struct{}
	lastBest string
	onChange func(PhysicalAdapter)
	closed   bool
}

// StartRouteWatcher begins listening for Windows route/NIC changes with debouncing.
func StartRouteWatcher(initialBestName string, onChange func(PhysicalAdapter)) (*RouteWatcher, error) {
	w := &RouteWatcher{
		stopCh:   make(chan struct{}),
		notifyCh: make(chan struct{}, 1),
		lastBest: initialBestName,
		onChange: onChange,
	}

	cb := windows.NewCallback(func(callerContext uintptr, row uintptr, notificationType uint32) uintptr {
		select {
		case w.notifyCh <- struct{}{}:
		default:
		}
		return 0
	})

	var handle windows.Handle
	if err := windows.NotifyRouteChange2(windows.AF_INET, cb, nil, false, &handle); err != nil {
		return nil, err
	}
	w.handle = handle
	go w.loop()
	return w, nil
}

func (w *RouteWatcher) loop() {
	const debounce = 1500 * time.Millisecond
	var timer *time.Timer
	var timerC <-chan time.Time

	for {
		select {
		case <-w.stopCh:
			if timer != nil {
				timer.Stop()
			}
			return
		case <-w.notifyCh:
			if timer == nil {
				timer = time.NewTimer(debounce)
			} else {
				if !timer.Stop() {
					select {
					case <-timer.C:
					default:
					}
				}
				timer.Reset(debounce)
			}
			timerC = timer.C
		case <-timerC:
			timerC = nil
			best, err := DetectBestPhysicalAdapter("")
			if err != nil {
				continue
			}
			w.mu.Lock()
			changed := best.FriendlyName != "" && best.FriendlyName != w.lastBest
			if changed {
				w.lastBest = best.FriendlyName
			}
			cb := w.onChange
			w.mu.Unlock()
			if changed && cb != nil {
				cb(best)
			}
		}
	}
}

// Stop cancels the Windows route change notification handle and exits the watcher goroutine.
func (w *RouteWatcher) Stop() {
	w.mu.Lock()
	if w.closed {
		w.mu.Unlock()
		return
	}
	w.closed = true
	handle := w.handle
	w.handle = 0
	close(w.stopCh)
	w.mu.Unlock()

	if handle != 0 {
		_ = windows.CancelMibChangeNotify2(handle)
	}
}
