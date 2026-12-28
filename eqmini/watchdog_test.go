package main

// The local route watchdog — one goroutine running route repair every
// interval after the boot sequence finishes, stopped via context cancellation.
// Fake runner + short intervals; nothing touches the network.

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestRouteWatchdogTicks: at least two route-repair cycles are observed within
// a bounded wait, then the watchdog stops via context cancellation.
func TestRouteWatchdogTicks(t *testing.T) {
	s, f := newTestServer(t)
	f.fn = routeSSHOutputs(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	startRouteWatchdog(s, 2*time.Millisecond, ctx)

	waitFor(t, "at least two route-repair cycles", func() bool {
		return f.countOf(routeListSinks) >= 2
	})
	cancel()
	// Let any in-flight tick land, then prove the ticker is stopped.
	time.Sleep(20 * time.Millisecond)
	n := f.countOf(routeListSinks)
	time.Sleep(20 * time.Millisecond)
	if got := f.countOf(routeListSinks); got != n {
		t.Errorf("watchdog kept ticking after cancellation: %d -> %d", n, got)
	}
}

// TestRouteWatchdogLogsAndContinuesOnErrors: a failing tick is logged via
// log.Printf and the ticker keeps running — the process never exits.
func TestRouteWatchdogLogsAndContinuesOnErrors(t *testing.T) {
	s, f := newTestServer(t)
	f.fn = func(dev Device, cmd string, stdin []byte) (string, error) {
		return "", errors.New("pactl: unable to connect")
	}
	logBuf := captureLog(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	startRouteWatchdog(s, 2*time.Millisecond, ctx)

	waitFor(t, "three failing ticks", func() bool {
		return f.countOf(routeListSinks) >= 3
	})
	if !strings.Contains(logBuf.String(), "route watchdog") {
		t.Errorf("log = %q, want a route watchdog error", logBuf.String())
	}
}

// TestRouteWatchdogSerializedWithPerDeviceLock: ticks are serialized with
// other route-repair callers via the per-device mutex (no concurrent pactl).
func TestRouteWatchdogSerializedWithPerDeviceLock(t *testing.T) {
	s, f := newTestServer(t)
	f.fn = routeSSHOutputs(t)
	dev := s.localDev()
	mu := s.devLock(dev.ID)
	mu.Lock()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	startRouteWatchdog(s, 2*time.Millisecond, ctx)

	time.Sleep(30 * time.Millisecond)
	if n := f.countOf(routeListSinks); n != 0 {
		t.Errorf("watchdog ran route repair while the per-device mutex was held: %d calls", n)
	}
	mu.Unlock()
	waitFor(t, "watchdog tick after the lock is released", func() bool {
		return f.countOf(routeListSinks) >= 1
	})
}

// TestRouteWatchdogDisabledAtZeroInterval: 0 disables the watchdog.
func TestRouteWatchdogDisabledAtZeroInterval(t *testing.T) {
	s, f := newTestServer(t)
	f.fn = routeSSHOutputs(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	startRouteWatchdog(s, 0, ctx)
	time.Sleep(30 * time.Millisecond)
	if n := f.countOf(routeListSinks); n != 0 {
		t.Errorf("interval 0 must disable the watchdog, got %d calls", n)
	}
}

// TestRouteWatchdogStartsAfterBootTimeout: the watchdog starts even when the
// PulseAudio wait timed out (and the boot sequence gave up) — the next
// successful tick recovers the route.
func TestRouteWatchdogStartsAfterBootTimeout(t *testing.T) {
	shrinkProbeInterval(t)
	s, f := newTestServer(t)
	f.fn = bootRunner(false, true, false) // PulseAudio never answers
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	startBoot(s, 20*time.Millisecond, filepath.Join(t.TempDir(), "vcbass.ctl"), time.Millisecond, ctx)
	waitFor(t, "watchdog to tick after the boot timeout", func() bool {
		return f.countOf(routeListSinks) >= 1
	})
}
