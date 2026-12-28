package main

import "testing"

func TestParseVolumeSingleChannelPct(t *testing.T) {
	out := "Volume: front-left: 45875 /  70% / -9.25 dB,   front-right: 45875 /  70% / -9.25 dB"
	pct, muted, err := parseVolume(out)
	if err != nil {
		t.Fatal(err)
	}
	if pct != 70 || muted {
		t.Fatalf("got pct=%d muted=%v, want 70 false", pct, muted)
	}
}

func TestParseVolumeAveragesChannels(t *testing.T) {
	out := "Volume: front-left: 26214 /  40% / -23.87 dB,   front-right: 39321 /  60% / -13.87 dB"
	pct, _, err := parseVolume(out)
	if err != nil {
		t.Fatal(err)
	}
	if pct != 50 {
		t.Fatalf("got %d, want 50", pct)
	}
}

func TestParseVolumeMuted(t *testing.T) {
	out := "Muted: yes\nVolume: front-left: 0 /   0% / -inf dB,   front-right: 0 /   0% / -inf dB"
	pct, muted, err := parseVolume(out)
	if err != nil {
		t.Fatal(err)
	}
	if !muted || pct != 0 {
		t.Fatalf("got pct=%d muted=%v, want 0 true", pct, muted)
	}
	// muted line without any percentage still parses cleanly
	pct, muted, err = parseVolume("Muted: yes")
	if err != nil || !muted || pct != 0 {
		t.Fatalf("bare muted: got pct=%d muted=%v err=%v", pct, muted, err)
	}
	// "Muted: no" must not report muted
	_, muted, err = parseVolume("Muted: no\nVolume: front-left: 65536 / 100% / 0.00 dB")
	if err != nil || muted {
		t.Fatalf("Muted: no: muted=%v err=%v", muted, err)
	}
}

func TestParseVolumeGarbageErrors(t *testing.T) {
	if _, _, err := parseVolume("pactl: command not found"); err == nil {
		t.Fatal("expected error for unparseable output")
	}
}

func TestVolumeSetClamps(t *testing.T) {
	if got := volumeSetCmd(137); got != "pactl set-sink-volume master 100%" {
		t.Fatalf("clamp hi: %s", got)
	}
	if got := volumeSetCmd(-5); got != "pactl set-sink-volume master 0%" {
		t.Fatalf("clamp lo: %s", got)
	}
	if got := volumeSetCmd(42); got != "pactl set-sink-volume master 42%" {
		t.Fatalf("in range: %s", got)
	}
}
