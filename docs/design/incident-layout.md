# Incident layout

Status: adopted in 0.1.0 (2026-12-29).

## Problem

Until 0.1.0 the Incident scene replaced the whole screen: a large red count, the items that were down,
and one footer line of local metrics. While an incident lasted (hours, when it was something slow such
as a disk filling up) the panel showed nothing else: no clock, no metrics, no other items. Its owner
reported exactly that: "when there is an issue, it shows nothing else".

A status panel is read at a glance, many times a day, mostly when nothing is wrong. An incident that
lasts half a day turns it into a red poster that answers one question and hides all the others,
including "what time is it" and "is the other machine fine".

## What the field says

- **High-performance HMI** (ISA-101, and the "high-performance HMI" practice from process control):
  operators keep the overview in view at all times; abnormal values are shown *in place* with a
  salient colour, and colour is reserved for abnormal states so it stands out. Replacing the overview
  with an alarm page is the pattern it argues against.
- **Alarm management** (ISA-18.2, EEMUA 191): an alarm is shown with its context, and the display must
  stay usable during an alarm flood; a single alarm must not take over the operator's whole view.
- **Ambient and glanceable displays** (Pousman & Stasko, 2006; Matthews et al., 2004): the display has a
  low-attention state and a notification state; the notification raises salience (colour, contrast,
  brightness) without destroying the information the low-attention state carries.
- **Wall dashboards** (Grafana / Datadog TV mode, status pages): a failing panel turns red where it is,
  and an overall banner or border carries the "something is wrong" signal for viewers across the room.

## Options considered

| | Option | For | Against |
|---|---|---|---|
| A | **Dashboard stays, incident box + red frame** (adopted) | clock, metrics and every other item stay readable; the frame is visible from across the room; one frame, no animation; the Calm frame is reused so most tiles do not change when the scene does | fewer lines of detail (2–5 items, then "+N more") |
| B | Split screen: incident list on the left, compact clock and metrics on the right | more room for incident detail | a second dashboard layout to maintain; everything moves when the scene changes, so the whole panel is redrawn (about 1.8 s) |
| C | Alternate the incident page and the Calm page every few seconds | each page keeps its full layout | each switch is a full redraw (about 1.8 s of tearing on this panel); a glance can land on the "wrong" page; distracting |
| D | Keep the full-screen incident, add a small clock | smallest change | still hides metrics and other items |

## Decision

Option A. The Incident scene is the Calm dashboard with two changes:

1. the box under the clock becomes the incident box: `INCIDENT` tag, "N issues", since when, then the
   items that are down; it grows down to the chips, and ends with "+N more" when it runs out of room;
2. a 3 px red frame around the screen.

Items that are down also keep their red dot in the chips. Brightness rules are unchanged (incident
defaults to full brightness). The No signal scene still replaces the screen: when the data cannot be
vouched for, hiding it is the point.

| Before | After |
|---|---|
| ![before](incident-before.png) | ![after](incident-after.png) |

## Possible next steps

- Severity: a feed item `warn` already shows as amber in the Calm box ("ATTENTION"). Producers can map
  slow problems (disk at 85 %, a failed update) to `warn` and keep `down` for outages, so a full disk
  does not light the red frame. This is a choice of the feed producer, not of deskpanel.
- No signal could keep the local half of the dashboard (local metrics stay trustworthy when the feed
  is lost).
