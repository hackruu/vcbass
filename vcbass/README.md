# VC Bass EQ (`vcbass`)

Lightweight 3-band bass EQ + peak limiter as a single LADSPA plugin, built to
replace PulseAudio's glitchy `module-equalizer-sink` on a VK Capsula smart
speaker (RK3308 / Cortex-A35, aarch64). Three RBJ biquads (low shelf 90 Hz,
low-mid peak 280 Hz, high shelf 8 kHz) plus a feed-forward limiter — O(1)
math per sample, no FFT, no threads. Runtime control is a text file, because
`pactl` cannot touch LADSPA parameters: the plugin re-reads `/tmp/vcbass.ctl`
every ~85 ms and all changes are smoothed, so tweaks are click-free.

## Build & install

```sh
make cross                 # -> build/vcbass-aarch64.so
scp build/vcbass-aarch64.so root@capsule:/usr/lib/ladspa/vcbass.so
```

## Route audio through it

```sh
pactl load-module module-ladspa-sink plugin=vcbass label=vcbass sink_name=bass master=master
pactl move-sink-input <input-id> bass          # find ids: pacmd list-sink-inputs
```

Rollback:

```sh
pactl move-sink-input <input-id> master
pactl unload-module <id>                        # id printed by load-module
```

## Control file

`/tmp/vcbass.ctl`, one `key=value` per line (CRLF tolerated, unknown/garbage
lines ignored, missing keys fall back to the LADSPA port values):

```
bass=6          # low shelf,  dB, -12..+12
mid=-2          # 280 Hz peak, dB, -12..+6
treble=3        # high shelf, dB, -12..+12
limit=-0.3      # limiter ceiling, dB, -12..0
enable=1        # 1 = EQ active, 0 = straight passthrough
```

Example: `echo bass=8 > /tmp/vcbass.ctl`

Build-time path override:
`make cross EXTRA_CFLAGS='-DVCBASS_CTL=\"/etc/vcbass.ctl\"'`
(the macro adds its own quotes around the path).

## Tests

```sh
make test     # builds native .so, runs /usr/bin/python3 -m pytest -q tests/
```

The pytest suite drives the plugin through ctypes (`ladspa_descriptor` →
`instantiate` → `run`) with pure-Python tone/Goertzel helpers and checks
frequency responses, limiter ceiling, ctl-file override precedence, garbage
tolerance, and click-free parameter changes.
