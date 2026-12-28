package main

import (
	"fmt"
	"strings"
)

// Route repair: make sure the vcbass ladspa sink exists and is default, then
// move every protocol-native.c sink-input onto it. All `pactl list short ...`
// parsing happens here in Go (whitespace split) — no awk on the capsule.

const vcbassSink = "vcbass"

const routeListSinks = "pactl list short sinks"
const routeListInputs = "pactl list short sink-inputs"
const routeSetDefault = "pactl set-default-sink " + vcbassSink

// The exact load-module arguments are the load-module defaults used for the
// local vcbass sink.
const routeLoadModule = "pactl load-module module-ladspa-sink sink_name=" + vcbassSink +
	" plugin=vcbass label=vcbass control=0,0,0,-1,1"

func moveCmd(inputID string) string {
	return "pactl move-sink-input " + inputID + " " + vcbassSink
}

// isProtocolNativeInput reports whether a `pactl list short sink-inputs` line
// is a protocol-native input. An input is movable iff its line carries the
// driver token `protocol-native.c` among fields 2..3 (the driver is the 4th
// column in the live 5-column shape, the 3rd in the legacy 4-column shape);
// lines with fewer than 4 fields never match.
func isProtocolNativeInput(line string) bool {
	f := strings.Fields(line)
	if len(f) < 4 {
		return false
	}
	for _, driver := range f[2:4] {
		if strings.Contains(driver, "protocol-native.c") {
			return true
		}
	}
	return false
}

// routeRepair returns the sink-input ids it moved.
func (s *Server) routeRepair(dev Device) ([]string, error) {
	sinks, err := s.runShell(dev, routeListSinks, nil)
	if err != nil {
		return nil, fmt.Errorf("list sinks: %w", err)
	}
	vcbassIdx := ""
	for _, line := range strings.Split(sinks, "\n") {
		f := strings.Fields(line)
		// pactl list short sinks: <index> <name> <driver> ...
		if len(f) >= 2 && f[1] == vcbassSink {
			vcbassIdx = f[0]
			break
		}
	}
	if vcbassIdx == "" {
		if _, err := s.runShell(dev, routeLoadModule, nil); err != nil {
			return nil, fmt.Errorf("load vcbass sink: %w", err)
		}
		// index of the freshly loaded sink is unknown; move all native inputs
	}
	if _, err := s.runShell(dev, routeSetDefault, nil); err != nil {
		return nil, fmt.Errorf("set default sink: %w", err)
	}
	ins, err := s.runShell(dev, routeListInputs, nil)
	if err != nil {
		return nil, fmt.Errorf("list sink-inputs: %w", err)
	}
	var moved []string
	for _, line := range strings.Split(ins, "\n") {
		if !isProtocolNativeInput(line) {
			continue
		}
		f := strings.Fields(line)
		if vcbassIdx != "" && f[1] == vcbassIdx {
			continue // already on vcbass
		}
		if _, err := s.runShell(dev, moveCmd(f[0]), nil); err != nil {
			return moved, fmt.Errorf("move sink-input %s: %w", f[0], err)
		}
		moved = append(moved, f[0])
	}
	return moved, nil
}
