# deskpanel

A status panel for the small 3.5" USB "smart screen" that many mini-PC cases and desks carry
(Turing Smart Screen, revision A). One glance tells you whether your things are fine:

- **Calm** when everything is fine: clock, a headline, a few local metrics, your own status items.
- **Incident** as soon as one item is down: the dashboard stays, the box under the clock turns red with
  the count and the items that are down, a red frame runs around the screen, full brightness.
- **No signal** when the status cannot be vouched for (source unreachable, stale or unreadable).
  The panel never keeps showing "healthy" from old data.
- **Night**: a dim clock during the hours you choose. An incident or a lost signal still breaks through.

It is one static Go binary built to be light: it draws 480×320 frames itself, sends only the tiles
that changed, and renders only when something visible changed (the program it was extracted from
measured about 15 MB of memory and well under 1 % of one small x86 core).

What it shows comes from two places:

1. **Local metrics** of the machine it runs on (CPU, memory, temperature, disk, load, uptime).
2. **A status document** you provide: a small JSON file with a list of items
   (`label`, `state` = `ok|warn|down`, `value`). Write it with a cron job, serve it from your monitoring,
   generate it however you like. deskpanel reads a file or polls a URL.

Rendered frames (these are the test fixtures, not photos):

| Calm | Warning | Incident | No signal |
|---|---|---|---|
| ![calm](internal/render/testdata/calm.png) | ![warn](internal/render/testdata/warn.png) | ![incident](internal/render/testdata/incident.png) | ![no signal](internal/render/testdata/nosignal.png) |

## Supported hardware

| Panel | Status |
|---|---|
| Turing Smart Screen 3.5", **revision A** (USB serial, 320×480, usually reports the serial `USB35INCHIPSV2`) | supported; developed and run on one such unit |
| "UsbMonitor" 3.5" clones that speak the same revision A protocol | expected to work, not tested |
| Revision B, C, D panels, 5" / 7" / 8.8" panels, XuanFang, other brands | **not supported** (different protocols) |

- Linux only for the panel itself (the serial port code uses Linux termios). `--preview` also builds on
  macOS.
- The panel is a portrait device used in landscape. By default the picture is turned 90° counter-clockwise;
  set `"flip": true` if yours comes out upside down.
- A full frame takes about 1.8 s over the panel's serial link. This is a status display, not a video one.

## Quick start

You need Go (the version in `go.mod`, or any recent Go: the toolchain is fetched automatically).

```sh
git clone https://github.com/vyhuit/deskpanel && cd deskpanel
go build -o deskpanel ./cmd/deskpanel
```

**1. Preview first (no hardware needed)**

```sh
./deskpanel --preview preview.png --fixture calm        # made-up demo data
./deskpanel --preview preview.png                       # live local metrics of this machine
./deskpanel --preview preview.png --config examples/config.json --fixture calm --page 2
```

Fixtures: `calm`, `warn`, `incident`, `nosignal`, `night`, `local`, `stopped`.

**2. Then the panel**

```sh
ls /dev/serial/by-id/                  # find the port; revision A: usb-…USB35INCHIPSV2-if00
sudo usermod -aG dialout "$USER"       # serial port access (log in again afterwards)
./deskpanel                            # local metrics only, default layout, default port
./deskpanel --config my.json           # your layout and status source
./deskpanel --device /dev/ttyACM0      # another port
```

**3. Feed it your own status**

```sh
cp examples/status.json /tmp/status.json
echo '{"source": {"file": "/tmp/status.json"}}' > my.json
./deskpanel --config my.json --preview preview.png
```

Stop it with Ctrl-C: it leaves a "deskpanel stopped · not live" frame, so a frozen picture is never
mistaken for live data.

### Run as a service

`deploy/` has examples with placeholders:

- `deploy/deskpanel.service`: a sandboxed systemd unit (own user, watchdog, memory and CPU caps).
  Install steps are in its header.
- `deploy/99-deskpanel.rules`: optional udev rule for a stable `/dev/deskpanel` name.
- `deploy/10-power-key.conf`: logind setting, only for `"power_button": true`.

`scripts/build.sh` builds a static binary into `dist/`.

## Command line

| Flag | Meaning |
|---|---|
| `--config FILE` | JSON config. Without it: local metrics only, default layout. |
| `--device PATH` | Serial port of the panel (overrides the config). |
| `--preview OUT.png` | Render one frame to a PNG and exit. Live data unless `--fixture` is given. |
| `--fixture NAME` | With `--preview`: draw made-up demo data (UTC clock). |
| `--page N` | With `--preview`: which page of the config to draw (default 1). |
| `--check` | Validate the config and exit. |
| `--selftest-reset` | Send a RESET to the panel once after the first frame, to test recovery. |
| `--version` | Print the version. |

## Config reference

The config is one JSON object. Every field is optional. Unknown fields are errors, so a typo is reported
instead of ignored. A complete example is `examples/config.json`; the smallest useful one is
`examples/config.minimal.json`.

| Field | Default | Meaning |
|---|---|---|
| `device` | `/dev/serial/by-id/usb-Turing_UsbMonitor_USB35INCHIPSV2-if00` | Serial port of the panel. |
| `flip` | `false` | Panel mounted the other way round (turns the picture 180°). |
| `title` | `All systems OK` | Calm headline. Without a source the headline is `This machine`. |
| `timezone` | system zone | IANA name such as `Europe/Berlin` (needs the system's time zone database). |
| `night` | none | `{"from": "23:00", "to": "07:00"}`: dim clock during these hours. May cross midnight. |
| `brightness` | `calm` 40, `incident` 100, `nosignal` 70, `night` 5, `stopped` 20 | Backlight in percent per scene. |
| `source` | none | Where the status document comes from, see below. Without it: local metrics only. |
| `probe` | none | `{"label": "Internet", "addr": "host:port"}`: a TCP connect test, run only during No signal, to tell "the source is down" from "this machine is offline". |
| `pages` | one default page | Layout of the Calm scene, see below. |
| `page_seconds` | `20` | With several pages: how long each one stays (at least 5). |
| `power_button` | `false` | A short press of the machine's power button wakes the Night screen (and puts it back to sleep). Needs the `input` group and `deploy/10-power-key.conf`. |
| `control` | none | `{"listen": "127.0.0.1:9010", "allow": ["127.0.0.1", "::1"]}`: HTTP API to turn the screen on/off, see below. |

### `source`

| Field | Default | Meaning |
|---|---|---|
| `url` or `file` | required, exactly one | `http(s)` URL to poll with GET, or a file path to read. |
| `headers` | none | Extra request headers for `url`, for example `Authorization`. |
| `interval` | `60s` | How often to fetch (at least `5s`). After a failure the next try comes after 15 s. |
| `timeout` | `10s` | Limit for one fetch. |
| `stale_after` | `12m` | The data is older than this → No signal ("source data is stale"). |
| `unreachable_after` | 5/3 of `interval` (`100s`) | No successful fetch for this long → No signal ("can't reach the source"). Must be longer than `interval`. |

Durations are strings such as `"45s"` or `"12m"`.

### `pages`

A page describes the right-hand cards and the bottom chips of the Calm scene. The clock and the headline
box on the left are fixed.

```json
{
  "cards": [
    { "title": "SYSTEM", "tag": "local", "metrics": ["cpu", "mem", "temp"], "sparkline": "load" },
    { "title": "SERVICES", "metrics": ["item:web", "item:database", "item:queue"] }
  ],
  "chips": ["item:backup", "disk:/mnt/data", "uptime"]
}
```

- `cards`: each has a `title`, an optional `tag` (small note at the top right), 1 to 3 `metrics`, and an
  optional `sparkline` (`cpu`, `mem`, `temp`, `disk` or `load`: 24 hours of history, one sample every
  5 minutes, kept in memory only).
- `chips`: up to 6 references shown as "label ● value", three per row. Leave `chips` out to get the
  items of the status document in order; use `[]` for none.
- A metric column is about 60 px wide: values of roughly 6 characters fit, longer ones are cut with "…".
  Chips have more room (about 20 characters for label and value together).
- Room: a card is 70 px high, 92 px with a sparkline. Three plain cards, or one with a sparkline plus two
  plain ones, fit above one row of chips; with two rows of chips there is room for two cards. A layout
  that does not fit is rejected when the config is loaded.

References:

| Reference | Shows | Colours |
|---|---|---|
| `cpu` | CPU use in percent | amber from 80 %, red from 95 % |
| `mem` | memory in use (total − available) | amber from 85 %, red from 95 % |
| `temp` | CPU package temperature (`coretemp` sensor); "—" when the machine has none | amber from 70°, red from 85° |
| `disk`, `disk:/mount/point` | used share of the root filesystem or of another mount point | amber from 75 %, red from 85 % |
| `load` | 1-minute load average, judged per CPU | amber from 0.8, red from 1.2 per CPU |
| `uptime` | time since boot | none |
| `latency` | how long the last fetch of the source took | none |
| `item:<label>` | the item with that label from the status document (case-insensitive) | green / amber / red by its state |

Local metrics only colour their own value. They never cause the Incident scene: only a `down` item in
the status document does. A reference with no data shows "—".

## Status document (JSON source)

```json
{
  "v": 1,
  "generated_at": 1767225600,
  "now": 1767225630,
  "since": 1767139200,
  "note": "alert sent 12:03",
  "items": [
    { "label": "web", "state": "ok", "value": "200 · 41 ms" },
    { "label": "database", "state": "ok", "value": "up" },
    { "label": "backup", "state": "warn", "value": "27h ago" }
  ]
}
```

| Field | Required | Meaning |
|---|---|---|
| `items` | yes | List of at most 64 items. May be empty. |
| `items[].label` | yes | Short name. Also the key for `item:<label>`. |
| `items[].state` | yes | `ok`, `warn` or `down`. Anything else makes the whole document invalid. |
| `items[].value` | no | Short free text shown next to the label. |
| `v` | no | Schema version. Only `1` is accepted. |
| `generated_at` | no, recommended | Unix seconds when the producer wrote the document. Enables the staleness check. |
| `now` | no | The producer's clock when it answered. With it, age is `now − generated_at` on the producer's clock, so clock differences between the two machines do not matter. |
| `since` | no | Unix seconds since when the overall state (incident or not) has held. Without it deskpanel counts from when it first saw the state, so the count restarts when deskpanel restarts. |
| `note` | no | One line shown under the list during an incident, for example that an alert went out. |

Other fields are ignored, so a producer can add its own. The document may be at most 1 MiB.

How it is read:

- **Any `down` item** → Incident, listing the `down` items (four lines, then "+N more").
- **`warn` items** → the Calm scene with an amber "ATTENTION" headline box naming the first warning.
- **Age**: `generated_at` given → as above. A file without `generated_at` → the file's modification
  time. A URL without `generated_at` → the age is unknown and only reachability is checked, so a producer
  that keeps serving an old document would go unnoticed. Send `generated_at`.
- **Missing file, invalid JSON, unknown state, unsupported version** → No signal at once
  ("source sent no usable data"). Write files atomically (write to a temporary name, then rename), or a
  half-written file will flash No signal until the next read.
- **Fetch fails** (timeout, refused, HTTP status other than 200) → retried after 15 s; No signal once
  `unreachable_after` has passed.

A producer can be as small as a shell script run from cron:

```sh
#!/bin/sh
state=down; curl -fsS -m 5 -o /dev/null https://example.com/health && state=ok
printf '{"generated_at": %s, "items": [{"label": "web", "state": "%s", "value": "health"}]}\n' \
  "$(date +%s)" "$state" > /run/deskpanel/status.json.tmp
mv /run/deskpanel/status.json.tmp /run/deskpanel/status.json
```

## Control API (optional)

With `control` set, deskpanel serves:

```
GET  /screen               → {"on":true,"panel_ok":true,"scene":"calm","since":"…","version":"…"}
POST /screen {"on":false}  → the same, after the panel has followed
```

Off means off: the panel goes dark and nothing is drawn, also during an incident. The choice survives
restarts when systemd provides a state directory (`StateDirectory=deskpanel`). With `power_button`, a
short press turns the screen back on.

## How rendering and the golden tests work

- `internal/render` is pure: a `Model` (scene, time, local metrics, status document, page layout) goes
  in, a 480×320 RGBA image comes out. Fonts (Inter, JetBrains Mono) are embedded; no system font is read,
  so the output is the same on every machine.
- `internal/scene` picks the scene. Order: No signal > Incident > Night > Calm.
- `internal/app` is the loop: fetch on the configured interval, read local metrics every 30 s, render
  only when new data arrived, the minute changed, the scene or page changed, or the panel state is
  unknown. `internal/diff` compares the new frame with the last one in 32×16 tiles and only changed runs
  of tiles are rotated and sent by `internal/lcd`.
- `internal/render/fixtures.go` holds made-up models (`calm`, `warn`, `incident`, …). The golden test
  renders each and compares it pixel by pixel with `internal/render/testdata/<name>.png`. The same
  fixtures back `--preview --fixture`.

```sh
go test ./...                                           # everything, no hardware needed
go test ./internal/render/ -run Golden -args -update    # rewrite the golden PNGs after an intended change
```

Look at the changed PNGs before committing them.

## Limits

- One panel type (revision A, 3.5"). No auto-detection of the port or the model.
- No hardware was available when this repository was prepared from the program it comes from. The
  driver code is unchanged from a version that runs daily on a revision A panel; the `flip` option, the
  page rotation and the generic layout are covered by tests and previews only. Please report what you see.
- The layout is a fixed grid (cards and chips), not a free canvas. Texts are English.
- Local metrics are Linux-only; temperature needs the `coretemp` sensor (Intel CPUs). There are no
  network or GPU metrics; feed those through the status document.
- The sparkline history lives in memory and starts empty after a restart.
- Fetching runs inside the main loop: while a slow fetch is in progress (up to `timeout`) the clock on
  the panel does not advance.
- The config is JSON, not YAML, to keep the dependencies at `golang.org/x`.

## Security notes

- The status document and the config decide what the panel shows; protect who can write them.
- A token in `source.headers` sits in the config file: make it readable only by the service user.
- The control API has no login. It only checks the caller's source IP against `allow` (default: loopback).
  Listen on loopback, or on an interface whose source addresses you trust.
- Reporting a vulnerability: see `SECURITY.md`.

## Dependencies

Go standard library plus `golang.org/x/image` (font parsing and text drawing) and `golang.org/x/sys`
(serial port settings, disk usage). `golang.org/x/text` comes in indirectly through `x/image`.

## Credits

- The revision A serial protocol was learned from
  [turing-smart-screen-python](https://github.com/mathoudebine/turing-smart-screen-python) by Matthieu
  Houdebine and contributors. It supports many more panels than this program and is the place to go for
  them. Details in `THIRD_PARTY.md`.
- Fonts: [Inter](https://github.com/rsms/inter) and
  [JetBrains Mono](https://github.com/JetBrains/JetBrainsMono), both under the SIL Open Font License 1.1.

## Licence

MIT, see `LICENSE`. The bundled fonts keep their own licence (OFL 1.1, `internal/render/fonts/`);
see `THIRD_PARTY.md`.
