package main

import (
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
)

// Ctl mirrors /tmp/vcbass.ctl — the live EQ state of the vcbass LADSPA plugin.
// All eight values are floats; enable is normalized to 0 or 1.
type Ctl struct {
	Bass   float64
	Mid    float64
	Treble float64
	Limit  float64
	Enable float64
	FLow   float64
	FMid   float64
	FHigh  float64
}

// ctlDefaults is used for every key that is missing or unparseable.
func ctlDefaults() Ctl {
	return Ctl{Bass: 0, Mid: 0, Treble: 0, Limit: 0, Enable: 0, FLow: 120, FMid: 600, FHigh: 8000}
}

func clampRange(v, def, lo, hi float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return def
	}
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// ctlBound reports the spec bounds for one ctl key.
func ctlBound(key string) (lo, hi float64, ok bool) {
	switch key {
	case "bass":
		return -12, 12, true
	case "mid":
		return -12, 6, true
	case "treble":
		return -12, 12, true
	case "limit":
		return -12, 0, true
	case "enable":
		return 0, 1, true
	case "f_low":
		return 30, 300, true
	case "f_mid":
		return 150, 1000, true
	case "f_high":
		return 2000, 16000, true
	}
	return 0, 0, false
}

// set clamps one key into Ctl; unknown keys are ignored.
func (c *Ctl) set(key string, v float64) {
	switch key {
	case "bass":
		c.Bass = clampRange(v, 0, -12, 12)
	case "mid":
		c.Mid = clampRange(v, 0, -12, 6)
	case "treble":
		c.Treble = clampRange(v, 0, -12, 12)
	case "limit":
		c.Limit = clampRange(v, 0, -12, 0)
	case "enable":
		if math.IsNaN(v) || math.IsInf(v, 0) || v < 0.5 {
			c.Enable = 0
		} else {
			c.Enable = 1
		}
	case "f_low":
		c.FLow = clampRange(v, 120, 30, 300)
	case "f_mid":
		c.FMid = clampRange(v, 600, 150, 1000)
	case "f_high":
		c.FHigh = clampRange(v, 8000, 2000, 16000)
	}
}

// parseCtl parses a vcbass.ctl file. Accepted lines are "key=value" (the
// device format) and the legacy "key value"; the value is taken after '=' if
// present, else after the first run of whitespace. Blank lines, #/; comments
// and unknown keys are skipped, and missing or garbage values fall back to
// defaults. Out-of-range values are clamped.
func parseCtl(s string) Ctl {
	c := ctlDefaults()
	for _, line := range strings.Split(s, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, ";") {
			continue
		}
		var key, val string
		if i := strings.Index(line, "="); i >= 0 {
			key = strings.TrimSpace(line[:i])
			f := strings.Fields(line[i+1:])
			if len(f) == 0 {
				continue
			}
			val = f[0]
		} else {
			f := strings.Fields(line)
			if len(f) < 2 {
				continue
			}
			key, val = f[0], f[1]
		}
		v, err := strconv.ParseFloat(val, 64)
		if err != nil {
			continue // garbage value → keep the default for this key
		}
		c.set(key, v)
	}
	return c
}

func ctlNum(v float64) string {
	return strconv.FormatFloat(v, 'g', -1, 64)
}

// serializeCtl renders all eight keys as "key=value", one per line, in spec
// order — the format the vcbass LADSPA plugin on the capsule parses.
func serializeCtl(c Ctl) []byte {
	var b strings.Builder
	fmt.Fprintf(&b, "bass=%s\n", ctlNum(c.Bass))
	fmt.Fprintf(&b, "mid=%s\n", ctlNum(c.Mid))
	fmt.Fprintf(&b, "treble=%s\n", ctlNum(c.Treble))
	fmt.Fprintf(&b, "limit=%s\n", ctlNum(c.Limit))
	fmt.Fprintf(&b, "enable=%d\n", int64(c.Enable))
	fmt.Fprintf(&b, "f_low=%s\n", ctlNum(c.FLow))
	fmt.Fprintf(&b, "f_mid=%s\n", ctlNum(c.FMid))
	fmt.Fprintf(&b, "f_high=%s\n", ctlNum(c.FHigh))
	return []byte(b.String())
}

func ctlToMap(c Ctl) map[string]float64 {
	return map[string]float64{
		"bass": c.Bass, "mid": c.Mid, "treble": c.Treble, "limit": c.Limit,
		"enable": c.Enable, "f_low": c.FLow, "f_mid": c.FMid, "f_high": c.FHigh,
	}
}

// ctlApply applies a subset of ctl keys (as decoded from a POST /api/eq body
// with UseNumber) onto c, clamping each. Unknown keys and non-numeric,
// non-boolean values are rejected.
func ctlApply(c Ctl, in map[string]interface{}) (Ctl, error) {
	for k, v := range in {
		var f float64
		switch tv := v.(type) {
		case json.Number:
			pf, err := tv.Float64()
			if err != nil || math.IsNaN(pf) || math.IsInf(pf, 0) {
				return c, fmt.Errorf("bad value for %q", k)
			}
			f = pf
		case bool:
			f = 0
			if tv {
				f = 1
			}
		default:
			return c, fmt.Errorf("bad value for %q", k)
		}
		if _, _, ok := ctlBound(k); !ok {
			return c, fmt.Errorf("unknown ctl key %q", k)
		}
		c.set(k, f)
	}
	return c, nil
}
