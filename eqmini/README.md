# eqmini

Standalone, self-contained web admin for a vcbass LADSPA EQ chain on a capsule.
It runs on the capsule itself (aarch64, busybox, PulseAudio) as a single static
Go binary (stdlib only) with no external dependencies: no SSH, no network push,
no config file — it serves an embedded web UI and a JSON API on the capsule.

On boot it seeds the ctl file, waits for PulseAudio, repairs the PulseAudio
route (load the vcbass sink, set it default, move protocol-native inputs back)
and keeps the route repaired on a timer.

## Build

```
make            # go build -o build/eqmini .
make build-arm64   # cross-compile: CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -o build/eqmini .
```

`make test` and `make vet` run the standard suite.

## Run

```
./build/eqmini
```

Listens on `:9141`. Options: `-listen`, `-boot-timeout` (seconds to wait for
PulseAudio before giving up, default 60), `-route-interval` (seconds between
route-repair ticks after boot, `0` disables, default 10), `-ctl` (ctl file
path used by the LADSPA plugin).

## JSON API

| Method | Path          | Notes |
|---|---------------|---|
| GET  | /              | embedded web UI |
| GET  | /api/state     | `{eq, volume:{pct}}` — current EQ + volume |
| POST | /api/eq        | any subset of the 8 ctl keys → clamped; writes the full ctl file atomically (tmp + rename) |
| POST | /api/route     | route repair → `{moved:[ids]}` |
| GET  | /api/volume    | `{pct}` — current volume |
| POST | /api/volume    | `{"pct":0..100}` → sets the sink volume |

Errors are JSON `{"error":"..."}` with an appropriate status code.

## License

MIT
