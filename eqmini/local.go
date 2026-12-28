package main

import (
	"fmt"
)

// Local mode: the same binary runs ON the capsule (aarch64, busybox). Every
// operation (ctl read/write, volume, route repair) runs here via sh -c.

const (
	localDeviceID = "local" // synthetic device id
)

// defaultRunLocal is the counterpart of the remote path: the command string is
// executed locally via sh -c. dev is ignored — there is only this machine.
func (s *Server) defaultRunLocal(dev Device, cmd string, stdin []byte) (string, error) {
	out, err := runProc("sh", []string{"-c", cmd}, stdin)
	if err != nil {
		return out, fmt.Errorf("sh -c %q: %w", cmd, err)
	}
	return out, nil
}

// localDev returns the single device of this binary: the synthetic sentinel.
func (s *Server) localDev() Device {
	return Device{ID: localDeviceID, Name: "Local"}
}
