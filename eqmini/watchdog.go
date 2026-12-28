package main

import (
	"context"
	"log"
	"time"
)

// startRouteWatchdog keeps the route repaired continuously: after startBoot
// finishes, a single goroutine runs one routeRepair per interval for the
// process lifetime. interval <= 0
// disables the watchdog. Each tick's error is logged via log.Printf and the
// ticker keeps running — the tick never exits the process. Ticks are
// serialized with other route-repair callers via the per-device mutex and
// stop on ctx cancellation. The goroutine is fire-and-forget; it never
// returns control to the caller.
func startRouteWatchdog(s *Server, interval time.Duration, ctx context.Context) {
	if interval <= 0 {
		return
	}
	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if ctx.Err() != nil {
					return
				}
				dev := s.localDev()
				mu := s.devLock(dev.ID)
				mu.Lock()
				if _, err := s.routeRepair(dev); err != nil {
					log.Printf("eqmini: route watchdog: %v", err)
				}
				mu.Unlock()
			}
		}
	}()
}
