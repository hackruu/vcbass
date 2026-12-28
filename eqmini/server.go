package main

import (
	"sync"
)

// defaultCtlPath is the default ctl file the vcbass LADSPA plugin reads.
const defaultCtlPath = "/tmp/vcbass.ctl"

// ctlPath is the live ctl file path; ctlWriteCmd writes the file atomically
// through it (stdin carries the full body, the side writes a tmp file and
// renames it). ctlPath is set from the -ctl flag in main before serving.
var (
	ctlPath    = defaultCtlPath
	ctlWriteCmd = "cat > " + ctlPath + ".tmp && mv " + ctlPath + ".tmp " + ctlPath
)

// Device is one audio capsule. Exactly one exists here — the local sentinel;
// no remote address is used anywhere (see local.go).
type Device struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Host    string `json:"host"`
	SSHPort int    `json:"ssh_port"`
}

// Server holds all state and the injectable seams. Tests replace runShell so
// no real process is ever launched.
type Server struct {
	// runShell executes one capsule command (the local default: sh -c).
	runShell func(dev Device, cmd string, stdin []byte) (string, error)

	// mu serializes ctl writes and route repairs on the single device.
	mu sync.Mutex
}

func newServer() *Server {
	s := &Server{}
	s.runShell = s.defaultRunLocal
	return s
}

// devLock returns the single device mutex guarding ctl writes and route repair.
func (s *Server) devLock(id string) *sync.Mutex {
	return &s.mu
}

func (s *Server) readCtl(dev Device) (Ctl, error) {
	out, err := s.runShell(dev, "cat "+ctlPath, nil)
	if err != nil {
		return ctlDefaults(), err
	}
	return parseCtl(out), nil
}

func (s *Server) writeCtl(dev Device, c Ctl) error {
	_, err := s.runShell(dev, ctlWriteCmd, serializeCtl(c))
	return err
}
