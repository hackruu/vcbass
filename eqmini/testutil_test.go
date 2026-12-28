package main

// Shared test seams: every external effect (capsule command execution) is
// intercepted, so tests never touch a real process or the network.

import (
	"bytes"
	"log"
	"sync"
	"testing"
	"time"
)

// fakeRunner is the injectable local command seam. It records every command
// and returns scripted output.
type fakeRunner struct {
	mu    sync.Mutex
	calls []string
	fn    func(dev Device, cmd string, stdin []byte) (string, error)
}

func (f *fakeRunner) run(dev Device, cmd string, stdin []byte) (string, error) {
	f.mu.Lock()
	f.calls = append(f.calls, cmd)
	fn := f.fn
	f.mu.Unlock()
	if fn != nil {
		return fn(dev, cmd, stdin)
	}
	return "", nil
}

func (f *fakeRunner) cmds() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.calls...)
}

func (f *fakeRunner) countOf(cmd string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, c := range f.calls {
		if c == cmd {
			n++
		}
	}
	return n
}

// newTestServer wires a server with the fake local runner installed.
func newTestServer(t *testing.T) (*Server, *fakeRunner) {
	t.Helper()
	s := newServer()
	f := &fakeRunner{}
	s.runShell = f.run
	return s, f
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("timeout waiting for %s", what)
}

// captureLog redirects the package log into a buffer for the duration of a test.
func captureLog(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	old := log.Writer()
	log.SetOutput(&buf)
	t.Cleanup(func() { log.SetOutput(old) })
	return &buf
}
