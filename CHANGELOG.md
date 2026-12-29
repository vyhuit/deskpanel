# Changelog

All notable changes are listed here. The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/)
and the project uses [Semantic Versioning](https://semver.org/).

## [0.1.0] - 2026-12-29

First public release.

### Changed

- The Incident scene keeps the whole dashboard (clock, cards, chips): the box under the clock becomes
  the incident box (count, since when, the items that are down) and a red frame runs around the
  screen. Before, an incident replaced the whole screen and hid everything else while it lasted.
  Design notes: `docs/design/incident-layout.md`.

### Added

- Driver for the Turing Smart Screen 3.5" revision A over USB serial: changed-tile updates, brightness,
  screen on/off, reopen with back-off and reset after a failed write, two mounting directions (`flip`).
- Scenes: Calm, Incident, No signal, Night, and a "stopped" frame left behind on exit.
- Status source: a JSON document (items with label, state `ok|warn|down`, value) read from a file or
  polled from a URL; staleness and reachability limits; optional TCP probe.
- Local metrics from `/proc` and `/sys`: CPU, memory, temperature, disk usage (root and extra mount
  points), load, uptime.
- JSON config file: pages of cards and chips, title, time zone, night window, brightness per scene.
- `--preview out.png` (live data or `--fixture` demo data) and `--check`; no hardware needed.
- Optional: power button wakes the Night screen; HTTP API to turn the screen on or off.
- systemd unit, udev rule and logind examples with placeholders.
