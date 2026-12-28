package main

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestCtlEmptyFileIsDefaults(t *testing.T) {
	got := parseCtl("")
	if got != ctlDefaults() {
		t.Fatalf("empty file: got %+v, want defaults %+v", got, ctlDefaults())
	}
}

func TestCtlGarbageAndMissingKeysFallBackToDefaults(t *testing.T) {
	in := "\n# comment\n; other comment\nbass notanumber\nthis is garbage\nmid\nf_mid 250\n"
	got := parseCtl(in)
	want := ctlDefaults()
	want.FMid = 250 // the one valid non-default key
	if got != want {
		t.Fatalf("garbage input: got %+v, want %+v", got, want)
	}
}

func TestCtlClampsOutOfRange(t *testing.T) {
	in := `bass 20
mid -30
treble 99
limit 5
enable 0.7
f_low 10
f_mid 9999
f_high 100
unknown_key 5
`
	got := parseCtl(in)
	want := Ctl{Bass: 12, Mid: -12, Treble: 12, Limit: 0, Enable: 1, FLow: 30, FMid: 1000, FHigh: 2000}
	if got != want {
		t.Fatalf("clamping: got %+v, want %+v", got, want)
	}
}

func TestCtlKeyEqualsValueFormAlsoAccepted(t *testing.T) {
	got := parseCtl("bass=3.5\nlimit=-1\n")
	if got.Bass != 3.5 || got.Limit != -1 {
		t.Fatalf("key=value form: got %+v", got)
	}
}

func TestCtlRoundtrip(t *testing.T) {
	in := Ctl{Bass: 4.5, Mid: -3.25, Treble: 6, Limit: -0.5, Enable: 1, FLow: 120, FMid: 700.5, FHigh: 12000}
	got := parseCtl(string(serializeCtl(in)))
	if got != in {
		t.Fatalf("roundtrip: got %+v, want %+v", got, in)
	}
	s := string(serializeCtl(in))
	for _, k := range []string{"bass", "mid", "treble", "limit", "enable", "f_low", "f_mid", "f_high"} {
		if !strings.Contains(s, k+"=") {
			t.Fatalf("serialized ctl missing key %q:\n%s", k, s)
		}
	}
}

func TestCtlParseAcceptsBothSeparatorsForEveryKey(t *testing.T) {
	cases := []struct {
		key  string
		val  string
		want float64
	}{
		{"bass", "3.5", 3.5},
		{"mid", "-2.5", -2.5},
		{"treble", "6", 6},
		{"limit", "-1", -1},
		{"enable", "1", 1},
		{"f_low", "150", 150},
		{"f_mid", "750", 750},
		{"f_high", "12000", 12000},
	}
	for _, c := range cases {
		for _, form := range []string{
			c.key + "=" + c.val + "\n",   // device format: key=value
			c.key + " " + c.val + "\n",  // legacy format: key value
			c.key + " = " + c.val + "\n", // '=' with surrounding spaces
		} {
			got := ctlToMap(parseCtl(form))[c.key]
			if got != c.want {
				t.Fatalf("parse %q: %s = %v, want %v", form, c.key, got, c.want)
			}
		}
	}
}

func TestCtlBassAcceptsMinusTwelve(t *testing.T) {
	// vcbass accepts -12..+12 dB on bass (verified on device); 0 was never a bound.
	got := parseCtl("bass -12\n")
	if got.Bass != -12 {
		t.Fatalf("parseCtl bass=-12: got %v, want -12", got.Bass)
	}
	if lo, hi, ok := ctlBound("bass"); !ok || lo != -12 || hi != 12 {
		t.Fatalf("ctlBound(bass): got lo=%v hi=%v ok=%v, want -12,12,true", lo, hi, ok)
	}
	// below-range must clamp to -12, not to 0
	if v := parseCtl("bass -20").Bass; v != -12 {
		t.Fatalf("bass -20: got %v, want clamp to -12", v)
	}
	// ctlApply must accept -12 as well
	res, err := ctlApply(ctlDefaults(), map[string]interface{}{"bass": num("-12")})
	if err != nil || res.Bass != -12 {
		t.Fatalf("ctlApply bass=-12: got %v err %v", res.Bass, err)
	}
	// round-trip through the serialize path
	in := Ctl{Bass: -12, Mid: -12, Treble: 0, Limit: 0, Enable: 1, FLow: 120, FMid: 600, FHigh: 8000}
	if back := parseCtl(string(serializeCtl(in))); back != in {
		t.Fatalf("roundtrip bass=-12: got %+v, want %+v", back, in)
	}
}

func num(s string) json.Number { return json.Number(s) }

func TestCtlApplySubsetClamps(t *testing.T) {
	base := ctlDefaults()
	got, err := ctlApply(base, map[string]interface{}{"bass": num("20"), "mid": num("-4")})
	if err != nil {
		t.Fatal(err)
	}
	if got.Bass != 12 || got.Mid != -4 {
		t.Fatalf("apply: got bass=%v mid=%v", got.Bass, got.Mid)
	}
	if got.Treble != base.Treble || got.FHigh != base.FHigh {
		t.Fatal("apply must leave untouched keys alone")
	}
}

func TestCtlApplyRejectsBadInput(t *testing.T) {
	base := ctlDefaults()
	if _, err := ctlApply(base, map[string]interface{}{"nope": num("1")}); err == nil {
		t.Fatal("unknown key must error")
	}
	if _, err := ctlApply(base, map[string]interface{}{"bass": "loud"}); err == nil {
		t.Fatal("string value must error")
	}
	if _, err := ctlApply(base, map[string]interface{}{"bass": num("NaN")}); err == nil {
		t.Fatal("NaN must error")
	}
	got, err := ctlApply(base, map[string]interface{}{"enable": true})
	if err != nil || got.Enable != 1 {
		t.Fatalf("bool enable: got %v err %v", got.Enable, err)
	}
	got, err = ctlApply(base, map[string]interface{}{"enable": false})
	if err != nil || got.Enable != 0 {
		t.Fatalf("bool enable false: got %v err %v", got.Enable, err)
	}
}
