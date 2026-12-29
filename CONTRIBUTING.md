# Contributing

- Code, comments, messages and docs are in English.
- Dependencies stay at the Go standard library plus `golang.org/x`. A new module needs a strong reason:
  the program is meant to be one small static binary.
- Rule number one of the panel: **never show "healthy" from data that cannot be vouched for.** Unknown,
  stale, unreadable or half-understood data leads to the No signal scene, not to a guess. A change that
  weakens this needs a very good argument and a test.
- `internal/render` is pure (model in, image out) and is covered by golden frames in
  `internal/render/testdata/`. When a change alters a frame on purpose:

  ```sh
  go test ./internal/render/ -run Golden -args -update
  ```

  Look at every changed PNG before committing it. Fixture data is made up; keep it that way (no real
  host names, addresses or services).
- The panel is slow (a full frame takes about 1.8 s). Keep redraws small and rare: the loop renders only
  when something visible can have changed.
- Hardware changes (`internal/lcd`): say in the pull request which panel you tested on. Do not copy code
  from GPL projects into this repository; see `THIRD_PARTY.md`.
- Before opening a pull request run:

  ```sh
  gofmt -l . ; go vet ./... && go test ./...
  sh scripts/check-clean.sh
  ```

- Commit subjects follow Conventional Commits (`feat: …`, `fix: …`, `docs: …`).
