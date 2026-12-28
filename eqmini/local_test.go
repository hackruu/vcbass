package main

import (
	"fmt"
	"strings"
	"testing"
)

// Local mode: commands go through the fake exec seam, and the synthetic local
// device is the only thing the binary serves.

func TestLocalRunnerShCInvocation(t *testing.T) {
	old := runProc
	defer func() { runProc = old }()
	var (
		names []string
		args  [][]string
		stdin [][]byte
	)
	runProc = func(name string, a []string, in []byte) (string, error) {
		names = append(names, name)
		args = append(args, append([]string(nil), a...))
		stdin = append(stdin, in)
		return "OUT", nil
	}
	s := newServer()

	out, err := s.defaultRunLocal(Device{ID: "d"}, "pactl get-sink-volume master", []byte("ctl body"))
	if err != nil || out != "OUT" {
		t.Fatalf("out=%q err=%v", out, err)
	}
	if len(names) != 1 || names[0] != "sh" {
		t.Fatalf("exec name = %v, want sh", names)
	}
	if len(args[0]) != 2 || args[0][0] != "-c" || args[0][1] != "pactl get-sink-volume master" {
		t.Fatalf("exec args = %v, want [-c <cmd>]", args[0])
	}
	if string(stdin[0]) != "ctl body" {
		t.Fatalf("stdin = %q, want the exact bytes", stdin[0])
	}
	// nil stdin passes through as nil (no empty pipe handed to the shell)
	if _, err := s.defaultRunLocal(Device{ID: "d"}, "pactl info", nil); err != nil {
		t.Fatal(err)
	}
	if len(stdin) != 2 || stdin[1] != nil {
		t.Fatalf("stdin[1] = %q, want nil", stdin[1])
	}
	// failures still surface, wrapped with the local shell path
	runProc = func(name string, a []string, in []byte) (string, error) {
		return "", fmt.Errorf("boom")
	}
	if _, err := s.defaultRunLocal(Device{ID: "d"}, "pactl info", nil); err == nil || !strings.Contains(err.Error(), "sh -c") {
		t.Fatalf("err = %v, want a wrapped sh -c error", err)
	}
}

func TestLocalDevReturnsSyntheticDevice(t *testing.T) {
	s := newServer()
	d := s.localDev()
	if d.ID != "local" || d.Name != "Local" {
		t.Fatalf("localDev = %+v, want {ID:local Name:Local}", d)
	}
}
