package main

import (
	"bytes"
	"fmt"
	"os/exec"
	"strings"
)

// runProc is the exec seam for every subprocess the server spawns: it captures
// the command's stdout and stderr, with stdin piped through when non-nil.
// Tests replace it so no real process is ever launched.
var runProc = defaultRunProc

func defaultRunProc(name string, args []string, stdin []byte) (string, error) {
	cmd := exec.Command(name, args...)
	if stdin != nil {
		cmd.Stdin = bytes.NewReader(stdin)
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg != "" {
			return stdout.String(), fmt.Errorf("%s: %s (%v)", name, msg, err)
		}
		return stdout.String(), fmt.Errorf("%s: %w", name, err)
	}
	return stdout.String(), nil
}
