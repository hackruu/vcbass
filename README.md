# vcbass

A LADSPA bass-EQ chain for a capsule, plus a standalone capsule web admin.

## Components

- `vcbass/` — C LADSPA plugin (bass EQ + peak limiter) and `eq.sh`, an interactive mixer.
- `eqmini/` — a static Go binary web admin (embedded UI and JSON API), runs on the capsule itself.

## Prebuilt binaries

The `binary/` folder mirrors the capsule filesystem:

- `binary/root/eqmini` → `/root/eqmini`
- `binary/usr/lib/ladspa/vcbass.so` → `/usr/lib/ladspa/vcbass.so`

Copy them onto the capsule (e.g. with `scp`, or `ssh` + `cat`):

```sh
scp binary/root/eqmini root@<capsule-ip>:/root/eqmini
scp binary/usr/lib/ladspa/vcbass.so root@<capsule-ip>:/usr/lib/ladspa/vcbass.so
```

If your device exposes adb, you can use `adb push` instead of `scp`:

```sh
adb push binary/root/eqmini /root/eqmini
adb push binary/usr/lib/ladspa/vcbass.so /usr/lib/ladspa/vcbass.so
```

ADB is only available on devices that expose it — not on the stock capsule.
Check that your device is visible with `adb devices`.

## How to run

This is NOT a finished product. Autostart and everything beyond the minimal
commands below are the user's own responsibility. You can either build
everything from source (see Build) or take the prebuilt binaries as-is — but
the prebuilt binaries come WITHOUT any guarantees.

On the capsule, make `eqmini` executable and start it in the background:

```sh
chmod +x /root/eqmini
nohup /root/eqmini >/tmp/eqmini.log 2>&1 &
```

At startup eqmini seeds the ctl file, waits for PulseAudio, repairs the route
(loads the vcbass sink, sets it as default, moves inputs back) and keeps the
route alive on a timer.

## Web interface

Open `http://<capsule-ip>:9141/` in any LAN browser — EQ sliders and volume only,
no external dependencies.

## Build

```sh
cd eqmini && make build-arm64   # static aarch64 Go binary (CGO_ENABLED=0)
cd vcbass && make cross         # aarch64 .so; needs an aarch64 cross toolchain
                                # (default: aarch64-linux-gnu-gcc)
```

## License

MIT
