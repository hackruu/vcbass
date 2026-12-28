package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"time"
)

// bootSeedCtl returns the ctl values the capsule boot sequence seeds when the
// ctl file does not exist yet — the spec'd capsule boot defaults, distinct
// from the parser's ctlDefaults (which serve reads of the file).
func bootSeedCtl() Ctl {
	return Ctl{Bass: 0, Mid: 0, Treble: 0, Limit: -1, Enable: 1, FLow: 90, FMid: 280, FHigh: 8000}
}

// bootProbeCmd is the PulseAudio readiness probe. It is a shell probe, so —
// like every other capsule command — it goes through s.runShell rather than a
// direct exec call.
const bootProbeCmd = "pactl info"

// bootProbeInterval is the delay between pactl info probes; a package var so
// tests can shrink it.
var bootProbeInterval = 2 * time.Second

// seedBootCtl writes the boot defaults to path when the file does not exist
// yet. It uses the same ctl rendering (serializeCtl) the ctl writer uses, and
// an existing file is never overwritten.
func seedBootCtl(path string) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if errors.Is(err, os.ErrExist) {
		return nil // existing file is never overwritten
	}
	if err != nil {
		return fmt.Errorf("create %s: %w", path, err)
	}
	if _, err := f.Write(serializeCtl(bootSeedCtl())); err != nil {
		f.Close()
		return fmt.Errorf("write %s: %w", path, err)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("close %s: %w", path, err)
	}
	return nil
}

// runBoot performs the one-time capsule boot sequence: seed the ctl file, wait
// for PulseAudio, then run route repair. Every failure is logged via
// log.Printf and the process keeps serving — boot never exits.
func (s *Server) runBoot(dev Device, bootTimeout time.Duration, ctlPath string) {
	// R1a: seed the ctl file (failure logged, boot continues).
	if err := seedBootCtl(ctlPath); err != nil {
		log.Printf("eqmini: boot: seed ctl: %v", err)
	}
	// R1b: wait for PulseAudio (failure logged, route repair skipped).
	if !s.waitForPulseAudio(dev, bootTimeout) {
		log.Printf("eqmini: boot: pulseaudio not ready after %s; skipping route repair", bootTimeout)
		return
	}
	// R1c: route repair (failure logged, boot ends).
	if _, err := s.routeRepair(dev); err != nil {
		log.Printf("eqmini: boot: route repair: %v", err)
	}
}

// waitForPulseAudio probes pactl info every bootProbeInterval until the first
// success or the timeout elapses.
func (s *Server) waitForPulseAudio(dev Device, timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for {
		if _, err := s.runShell(dev, bootProbeCmd, nil); err == nil {
			return true
		}
		if !time.Now().Before(deadline) {
			return false
		}
		time.Sleep(bootProbeInterval)
	}
}

// startBoot launches the one-time capsule boot sequence in a goroutine. It is
// launched before the HTTP server starts serving (R1d); the goroutine logs
// errors and never exits the process. After the boot sequence finishes
// (success or failure), when routeInterval > 0 and ctx is not done, the route
// watchdog starts.
func startBoot(s *Server, bootTimeout time.Duration, ctlPath string, routeInterval time.Duration, ctx context.Context) {
	go func() {
		s.runBoot(s.localDev(), bootTimeout, ctlPath)
		if routeInterval > 0 && ctx.Err() == nil {
			startRouteWatchdog(s, routeInterval, ctx)
		}
	}()
}
