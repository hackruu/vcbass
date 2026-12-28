package main

import (
	"fmt"
	"regexp"
	"strconv"
)

// pactl get-sink-volume output looks like:
//   Volume: front-left: 45875 /  70% / -9.25 dB,   front-right: 45875 /  70% / -9.25 dB
// Some busybox builds additionally print a "Muted: yes|no" line.

var (
	pctRe    = regexp.MustCompile(`(\d{1,3})\s*%`)
	mutedRe  = regexp.MustCompile(`(?i)muted:\s*(yes|true|1)\b`)
	notMuted = regexp.MustCompile(`(?i)muted:\s*(no|false|0)\b`)
)

// parseVolume averages every channel percentage it finds. When the output
// says the sink is muted, muted is true; a muted sink with no percentages
// parses as 0.
func parseVolume(out string) (pct int, muted bool, err error) {
	muted = mutedRe.MatchString(out)
	ms := pctRe.FindAllStringSubmatch(out, -1)
	if len(ms) == 0 {
		if muted || notMuted.MatchString(out) {
			return 0, muted, nil
		}
		return 0, false, fmt.Errorf("no volume percentage in %q", out)
	}
	sum := 0
	for _, m := range ms {
		n, cerr := strconv.Atoi(m[1])
		if cerr != nil {
			continue
		}
		sum += n
	}
	pct = (sum + len(ms)/2) / len(ms) // rounded average across channels
	if pct > 100 {
		pct = 100
	}
	return pct, muted, nil
}

func volumeSetCmd(pct int) string {
	if pct < 0 {
		pct = 0
	}
	if pct > 100 {
		pct = 100
	}
	return fmt.Sprintf("pactl set-sink-volume master %d%%", pct)
}

func (s *Server) getVolume(dev Device) int {
	out, err := s.runShell(dev, "pactl get-sink-volume master", nil)
	if err != nil {
		return 0
	}
	pct, _, err := parseVolume(out)
	if err != nil {
		return 0
	}
	return pct
}

func (s *Server) setVolume(dev Device, pct int) (int, error) {
	if pct < 0 {
		pct = 0
	}
	if pct > 100 {
		pct = 100
	}
	if _, err := s.runShell(dev, volumeSetCmd(pct), nil); err != nil {
		return pct, err
	}
	return pct, nil
}
