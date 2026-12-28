package main

import (
	"reflect"
	"testing"
)

// pactl list short output, tabs between columns.
const sinksWithVcbass = "0\talsa_output.platform.analog-stereo\tmodule-alsa-card.c\n" +
	"2\tvcbass\tmodule-ladspa-sink.c\n"
const sinksWithoutVcbass = "0\talsa_output.platform.analog-stereo\tmodule-alsa-card.c\n"
// pactl list short sink-input lines, tab separation, as copied from a live
// capsule (SPEC-ROUTE-WATCHDOG): <input_index> <sink_index> <id> <driver> <format>
const sinkInputs = "123\t6\t80\tprotocol-native.c\ts16le 2ch 48000Hz\n" +
	"120\t6\t-\tmodule-ladspa-sink.c\tfloat32le 2ch 48000Hz\n" +
	"121\t0\t-\tmodule-cli-protocol-unix.c\ts16le 2ch 48000Hz\n"

func routeSSHOutputs(t *testing.T) func(Device, string, []byte) (string, error) {
	t.Helper()
	return func(dev Device, cmd string, stdin []byte) (string, error) {
		switch cmd {
		case routeListSinks:
			return sinksWithVcbass, nil
		case routeListInputs:
			return sinkInputs, nil
		}
		return "", nil
	}
}

func TestRouteRepairMovesOnlyWrongSinkInputs(t *testing.T) {
	s, f := newTestServer(t)
	f.fn = routeSSHOutputs(t)

	moved, err := s.routeRepair(s.localDev())
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"123"}; !reflect.DeepEqual(moved, want) {
		t.Fatalf("moved = %v, want %v", moved, want)
	}
	want := []string{
		routeListSinks,
		routeSetDefault,
		routeListInputs,
		moveCmd("123"),
	}
	if got := f.cmds(); !reflect.DeepEqual(got, want) {
		t.Fatalf("command sequence = %v, want %v", got, want)
	}
}

func TestRouteRepairLoadsSinkWhenMissing(t *testing.T) {
	s, f := newTestServer(t)
	f.fn = func(dev Device, cmd string, stdin []byte) (string, error) {
		switch cmd {
		case routeListSinks:
			return sinksWithoutVcbass, nil
		case routeListInputs:
			return sinkInputs, nil
		}
		return "", nil
	}

	moved, err := s.routeRepair(s.localDev())
	if err != nil {
		t.Fatal(err)
	}
	// vcbass index unknown after load → every protocol-native input moves
	if want := []string{"123"}; !reflect.DeepEqual(moved, want) {
		t.Fatalf("moved = %v, want %v", moved, want)
	}
	want := []string{
		routeListSinks,
		routeLoadModule,
		routeSetDefault,
		routeListInputs,
		moveCmd("123"),
	}
	if got := f.cmds(); !reflect.DeepEqual(got, want) {
		t.Fatalf("command sequence = %v, want %v", got, want)
	}
}

func TestRouteRepairNoNativeInputsMovesNothing(t *testing.T) {
	s, f := newTestServer(t)
	f.fn = func(dev Device, cmd string, stdin []byte) (string, error) {
		switch cmd {
		case routeListSinks:
			return sinksWithVcbass, nil
		case routeListInputs:
			return "121\t0\t-\tmodule-cli-protocol-unix.c\ts16le 2ch 48000Hz\n", nil
		}
		return "", nil
	}
	moved, err := s.routeRepair(s.localDev())
	if err != nil {
		t.Fatal(err)
	}
	if len(moved) != 0 {
		t.Fatalf("moved = %v, want none", moved)
	}
}

// TestIsProtocolNativeInput: the driver token must appear among fields 2..3
// (works for the live 5-column shape and the legacy 4-column shape);
// short/malformed lines never match.
func TestIsProtocolNativeInput(t *testing.T) {
	tests := []struct {
		name string
		line string
		want bool
	}{
		{"live 5-column protocol-native", "123\t6\t80\tprotocol-native.c\ts16le 2ch 48000Hz", true},
		{"legacy 4-column protocol-native", "10\t0\tmodule-protocol-native.c\t11", true},
		{"4-column driver in field 3", "123\t6\t80\tprotocol-native.c", true},
		{"ladspa driver never matches", "120\t6\t-\tmodule-ladspa-sink.c\tfloat32le 2ch 48000Hz", false},
		{"cli-unix driver never matches", "121\t0\t-\tmodule-cli-protocol-unix.c\ts16le 2ch 48000Hz", false},
		{"malformed short line", "123\t6", false},
		{"three fields never matches", "123\t6\t80", false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := isProtocolNativeInput(tc.line); got != tc.want {
				t.Errorf("isProtocolNativeInput(%q) = %v, want %v", tc.line, got, tc.want)
			}
		})
	}
}
