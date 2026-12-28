package main

import (
	"context"
	"errors"
	"flag"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
)

func main() {
	listen := flag.String("listen", ":9141", "HTTP listen address")
	bootTimeout := flag.Int("boot-timeout", 60, "seconds to wait for PulseAudio at boot before giving up")
	routeInterval := flag.Int("route-interval", 10, "seconds between route-repair ticks after boot (0 disables)")
	ctl := flag.String("ctl", defaultCtlPath, "ctl file path")
	flag.Parse()

	ctlPath = *ctl
	ctlWriteCmd = "cat > " + ctlPath + ".tmp && mv " + ctlPath + ".tmp " + ctlPath

	s := newServer()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// Capsule boot sequence, running in a background goroutine started
	// before the HTTP server goes up; failures are logged and never stop the
	// process.
	startBoot(s, time.Duration(*bootTimeout)*time.Second, ctlPath, time.Duration(*routeInterval)*time.Second, ctx)

	srv := &http.Server{
		Addr:              *listen,
		Handler:           s.newMux(),
		ReadHeaderTimeout: 10 * time.Second,
	}
	go func() {
		log.Printf("eqmini listening on %s", *listen)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Printf("eqmini: http: %v", err)
			stop()
		}
	}()

	<-ctx.Done()
	sctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := srv.Shutdown(sctx); err != nil {
		log.Printf("eqmini: shutdown: %v", err)
	}
}
