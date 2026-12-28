#!/bin/sh
# tests/test_eq.sh — TDD tests for eq.sh v3. Run: sh tests/test_eq.sh
# Must print PASS at the end. Works on a normal Linux box: pactl/load-module
# are stubbed (echo + exit 0) via a PATH prepended stub bin dir, and the ctl
# path is overridden via the CTL env var so the real /tmp/vcbass.ctl is safe.

cd "$(dirname "$0")/.." || exit 1
EQ=$PWD/eq.sh

TMP=$(mktemp -d) || exit 1
trap 'rm -rf "$TMP"' EXIT INT TERM

fail=0
ok(){  echo "ok - $1"; }
bad(){ echo "FAIL - $1"; fail=$((fail+1)); }

# chk <desc> <file> <key> <expected>
chk(){
  got=$(grep "^$3=" "$2" | head -1 | cut -d= -f2-)
  if [ "$got" = "$4" ]; then ok "$1"; else bad "$1 (expected $3=$4, got $3=$got)"; fi
}

# has <desc> <text> <grep-pattern>
has(){
  if printf '%s\n' "$2" | grep -q "$3"; then ok "$1"; else bad "$1 (no match: $3)"; fi
}

# --- stub dirs -------------------------------------------------------------
mkdir -p "$TMP/bin" "$TMP/webbin" || exit 1

# plain stubs: just echo and exit 0
printf '#!/bin/sh\necho "stub pactl $*"\nexit 0\n'        > "$TMP/bin/pactl"
printf '#!/bin/sh\necho "stub load-module $*"\nexit 0\n'  > "$TMP/bin/load-module"

# webbin: like above, but every pactl call (i.e. every route()) also rewrites
# the CTL file — simulates the web admin writing concurrently mid-session.
# Without this there is no way to interleave an external write between the
# piped commands of a single eq.sh session.
printf '#!/bin/sh\necho "stub pactl $*"\n[ -n "${CTL:-}" ] && printf "bass=7\\nmid=0\\ntreble=0\\nlimit=-1\\nenable=1\\nf_low=90\\nf_mid=280\\nf_high=8000\\n" > "$CTL"\nexit 0\n' > "$TMP/webbin/pactl"

chmod +x "$TMP/bin/pactl" "$TMP/bin/load-module" "$TMP/webbin/pactl"

# run_eq <ctl> <stubdir> — commands come from this function's stdin
run_eq(){
  CTL="$1" PATH="$2:$PATH" sh "$EQ"
}

# full old-format ctl (five keys) with given bass
write_ctl5(){ printf 'bass=%s\nmid=0\ntreble=0\nlimit=-1\nenable=1\n' "$2" > "$1"; }

# --- a) quit must not clobber external values with startup defaults --------
CTL_A=$TMP/ctl_a; write_ctl5 "$CTL_A" 3
printf 'q\n' | run_eq "$CTL_A" "$TMP/bin" >/dev/null
chk "a) q on a file with bass=3 keeps bass=3 (not default 9)" "$CTL_A" bass 3

# a2) true live-refresh test: the fake web admin rewrites CTL (bass=7) on
# every route(). Session starts from bass=3; "b 5" saves bass=5, route()
# clobbers it with 7, and only a session that RE-READS before the next
# prompt/exit will finish with bass=7. v2 (stale snapshot) ends with bass=5.
CTL_A2=$TMP/ctl_a2; write_ctl5 "$CTL_A2" 3
printf 'b 5\nq\n' | run_eq "$CTL_A2" "$TMP/webbin" >/dev/null
chk "a2) mid-session external rewrite is picked up before the next save" "$CTL_A2" bass 7

# --- b) "b 5" applies AND preserves pre-existing freq keys -----------------
CTL_B=$TMP/ctl_b
printf 'bass=1\nmid=2\ntreble=3\nlimit=-2\nenable=0\nf_low=100\nf_mid=300\nf_high=6000\n' > "$CTL_B"
printf 'b 5\nq\n' | run_eq "$CTL_B" "$TMP/bin" >/dev/null
chk "b) 'b 5' applied"                "$CTL_B" bass   5
chk "b) mid untouched"                "$CTL_B" mid    2
chk "b) enable untouched"             "$CTL_B" enable 0
chk "b) f_low preserved"              "$CTL_B" f_low  100
chk "b) f_mid preserved"              "$CTL_B" f_mid  300
chk "b) f_high preserved"             "$CTL_B" f_high 6000

# --- c) ctl without freq keys -> all eight keys, freq defaults -------------
CTL_C=$TMP/ctl_c
printf 'bass=4\nmid=1\ntreble=2\nlimit=-3\nenable=1\n' > "$CTL_C"
printf 'q\n' | run_eq "$CTL_C" "$TMP/bin" >/dev/null
chk "c) bass preserved"     "$CTL_C" bass   4
chk "c) f_low default 90"   "$CTL_C" f_low  90
chk "c) f_mid default 280"  "$CTL_C" f_mid  280
chk "c) f_high default 8000" "$CTL_C" f_high 8000
n=$(grep -c '=' "$CTL_C")
if [ "$n" = 8 ]; then ok "c) file has all eight keys"; else bad "c) expected 8 keys, got $n"; fi

# c2) no ctl file at all -> created with all eight defaults
CTL_C2=$TMP/no_such_ctl
printf 'q\n' | run_eq "$CTL_C2" "$TMP/bin" >/dev/null
chk "c2) missing ctl created: bass default"    "$CTL_C2" bass   9
chk "c2) missing ctl created: f_low default"   "$CTL_C2" f_low  90
chk "c2) missing ctl created: f_mid default"   "$CTL_C2" f_mid  280
chk "c2) missing ctl created: f_high default"  "$CTL_C2" f_high 8000

# --- d) prompt reflects externally-set value -------------------------------
CTL_D=$TMP/ctl_d; write_ctl5 "$CTL_D" -4
out=$(printf 'q\n' | run_eq "$CTL_D" "$TMP/bin")
has "d) prompt shows externally-set bass=-4" "$out" 'b-4'

# --- s prints the raw file -------------------------------------------------
CTL_S=$TMP/ctl_s
printf 'bass=3\nmid=0\ntreble=0\nlimit=-1\nenable=1\nf_low=100\nf_mid=400\nf_high=6000\n' > "$CTL_S"
out=$(printf 's\nq\n' | run_eq "$CTL_S" "$TMP/bin")
has "s) prints raw ctl content" "$out" '^f_mid=400$'

# --- presets 1/2/3 reset freq keys to defaults -----------------------------
CTL_P=$TMP/ctl_p
printf 'bass=1\nmid=0\ntreble=0\nlimit=-1\nenable=1\nf_low=150\nf_mid=500\nf_high=5000\n' > "$CTL_P"
printf '2\nq\n' | run_eq "$CTL_P" "$TMP/bin" >/dev/null
chk "preset) 2 applies bass=6"      "$CTL_P" bass   6
chk "preset) 2 resets f_low"        "$CTL_P" f_low  90
chk "preset) 2 resets f_mid"        "$CTL_P" f_mid  280
chk "preset) 2 resets f_high"       "$CTL_P" f_high 8000

# --- result ----------------------------------------------------------------
if [ "$fail" -eq 0 ]; then
  echo "PASS"
else
  echo "FAILED: $fail check(s)"
  exit 1
fi
