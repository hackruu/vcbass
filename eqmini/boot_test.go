package main

// The capsule boot sequence — ctl seeding, PulseAudio wait, route repair,
// failure logging. Fake runner + temp-dir ctl file; nothing touches the
// network, the probe interval is shrunk per test and the boot worker is
// called synchronously.

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

// expectedBootCtl is the exact key=value body the seeding must write when the
// ctl file is missing.
const expectedBootCtl = "bass=0\nmid=0\ntreble=0\nlimit=-1\nenable=1\nf_low=90\nf_mid=280\nf_high=8000\n"

// bootCtlMarker is pre-seeded in one case to prove the seeding never
// overwrites an existing file.
const bootCtlMarker = "bass=4\nmid 7\n"

// shrinkProbeInterval collapses the 2 s inter-probe delay so tests are fast.
func shrinkProbeInterval(t *testing.T) {
	t.Helper()
	old := bootProbeInterval
	bootProbeInterval = time.Millisecond
	t.Cleanup(func() { bootProbeInterval = old })
}

// bootRunner wires the fake local runner for the boot tests: PulseAudio
// answers on the first probe (unless paUp=false), the sink/input probes come
// from the routeRepair fixtures, and the load-module probe can be made to
// fail.
func bootRunner(paUp, withVcbass, loadFails bool) func(Device, string, []byte) (string, error) {
	return func(dev Device, cmd string, stdin []byte) (string, error) {
		switch cmd {
		case bootProbeCmd:
			if !paUp {
				return "", errors.New("pactl: unable to connect")
			}
			return "", nil
		case routeListSinks:
			if withVcbass {
				return sinksWithVcbass, nil
			}
			return sinksWithoutVcbass, nil
		case routeListInputs:
			return sinkInputs, nil
		case routeLoadModule:
			if loadFails {
				return "", errors.New("load-module failed")
			}
			return "", nil
		}
		return "", nil
	}
}

// TestBootSeedsCtlFile: ctl seeded with the exact defaults when missing; an
// existing file is never overwritten.
func TestBootSeedsCtlFile(t *testing.T) {
	tests := []struct {
		name        string
		preExisting bool
		wantBody    string
	}{
		{"missing file is seeded with exact defaults", false, expectedBootCtl},
		{"existing file is never overwritten", true, bootCtlMarker},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			shrinkProbeInterval(t)
			s, f := newTestServer(t)
			ctlPath := filepath.Join(t.TempDir(), "vcbass.ctl")
			if tc.preExisting {
				if err := os.WriteFile(ctlPath, []byte(bootCtlMarker), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			f.fn = bootRunner(true, true, false)

			s.runBoot(s.localDev(), time.Second, ctlPath)

			b, err := os.ReadFile(ctlPath)
			if err != nil {
				t.Fatalf("read ctl file: %v", err)
			}
			if string(b) != tc.wantBody {
				t.Errorf("ctl body = %q, want %q", b, tc.wantBody)
			}
		})
	}
}

// TestBootRunsRouteRepair: with PulseAudio up on the first probe the boot
// sequence issues the exact route repair commands (and nothing else).
func TestBootRunsRouteRepair(t *testing.T) {
	tests := []struct {
		name         string
		withVcbass   bool
		loadFails    bool
		badCtlPath   bool
		wantCalls    []string
		wantLogSubstr string
	}{
		{
			name:       "vcbass present: full sequence",
			withVcbass: true,
			wantCalls:  []string{bootProbeCmd, routeListSinks, routeSetDefault, routeListInputs, moveCmd("123")},
		},
		{
			name:       "vcbass missing: module load then repair",
			withVcbass: false,
			wantCalls:  []string{bootProbeCmd, routeListSinks, routeLoadModule, routeSetDefault, routeListInputs, moveCmd("123")},
		},
		{
			name:         "load-module error: log and stop",
			withVcbass:   false,
			loadFails:    true,
			wantCalls:    []string{bootProbeCmd, routeListSinks, routeLoadModule},
			wantLogSubstr: "route repair",
		},
		{
			name:         "ctl path unwritable: seeding logged, boot continues",
			withVcbass:   true,
			badCtlPath:   true,
			wantCalls:    []string{bootProbeCmd, routeListSinks, routeSetDefault, routeListInputs, moveCmd("123")},
			wantLogSubstr: "seed ctl",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			shrinkProbeInterval(t)
			s, f := newTestServer(t)
			tmpDir := t.TempDir()
			ctlPath := filepath.Join(tmpDir, "vcbass.ctl")
			if tc.badCtlPath {
				ctlPath = filepath.Join(tmpDir, "no-such-dir", "vcbass.ctl")
			}
			logBuf := captureLog(t)
			f.fn = bootRunner(true, tc.withVcbass, tc.loadFails)

			s.runBoot(s.localDev(), time.Second, ctlPath)

			if got := f.cmds(); !reflect.DeepEqual(got, tc.wantCalls) {
				t.Errorf("command sequence = %v, want %v", got, tc.wantCalls)
			}
			logOut := logBuf.String()
			if tc.wantLogSubstr != "" && !strings.Contains(logOut, tc.wantLogSubstr) {
				t.Errorf("log = %q, want it to contain %q", logOut, tc.wantLogSubstr)
			}
			if tc.wantLogSubstr == "" && strings.TrimSpace(logOut) != "" {
				t.Errorf("unexpected log output: %q", logOut)
			}
			if tc.badCtlPath {
				if _, err := os.Stat(ctlPath); !os.IsNotExist(err) {
					t.Errorf("ctl file must not exist, err=%v", err)
				}
				return
			}
			b, err := os.ReadFile(ctlPath)
			if err != nil {
				t.Fatalf("read ctl file: %v", err)
			}
			if string(b) != expectedBootCtl {
				t.Errorf("ctl body = %q, want exact defaults", b)
			}
		})
	}
}

// TestBootGivesUpAfterTimeout: a failing pactl info makes boot give up at the
// timeout — no route repair, a logged warning — after seeding the ctl file.
func TestBootGivesUpAfterTimeout(t *testing.T) {
	shrinkProbeInterval(t)
	s, f := newTestServer(t)
	ctlPath := filepath.Join(t.TempDir(), "vcbass.ctl")
	logBuf := captureLog(t)
	f.fn = bootRunner(false, false, false)

	start := time.Now()
	s.runBoot(s.localDev(), 15*time.Millisecond, ctlPath)
	elapsed := time.Since(start)

	for _, cmd := range f.cmds() {
		if cmd != bootProbeCmd {
			t.Errorf("route repair must not run after PulseAudio timeout, cmd = %q", cmd)
		}
	}
	if n := len(f.cmds()); n < 2 {
		t.Errorf("probe loop = %d probes, want at least 2 retries", n)
	}
	if elapsed > time.Second {
		t.Errorf("boot gave up after %s, want well under the 15 ms timeout + slack", elapsed)
	}
	if !strings.Contains(logBuf.String(), "pulseaudio") {
		t.Errorf("log = %q, want a pulseaudio timeout warning", logBuf.String())
	}
	b, err := os.ReadFile(ctlPath)
	if err != nil {
		t.Fatalf("read ctl file: %v", err)
	}
	if string(b) != expectedBootCtl {
		t.Errorf("ctl body = %q, want exact defaults (seeded before the PulseAudio wait)", b)
	}
}

// TestStartBoot: the boot sequence is launched by startBoot in a goroutine;
// the watchdog is disabled here (interval 0) so this test stays about boot.
func TestStartBoot(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s, f := newTestServer(t)
	ctlPath := filepath.Join(t.TempDir(), "vcbass.ctl")
	f.fn = bootRunner(true, true, false)
	startBoot(s, time.Second, ctlPath, 0, ctx)
	waitFor(t, "boot to seed the ctl file", func() bool {
		b, err := os.ReadFile(ctlPath)
		return err == nil && string(b) == expectedBootCtl
	})
	waitFor(t, "boot to run route repair", func() bool {
		return f.countOf(routeListSinks) >= 1
	})
}
