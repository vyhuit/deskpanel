#!/bin/sh
# Fail when tracked files contain machine-specific or personal strings:
# absolute home paths, private network hostnames and e-mail addresses.
# Extra patterns (extended regex) can be passed in CHECK_CLEAN_EXTRA, e.g. from a CI secret.
cd "$(dirname "$0")/.." || exit 1
PATTERN='(^|[^.a-z])/(root|home|Users)/|\.ts\.net|[a-z0-9._%+-]+@[a-z0-9-]+\.[a-z.]{2,}'
[ -n "$CHECK_CLEAN_EXTRA" ] && PATTERN="$PATTERN|$CHECK_CLEAN_EXTRA"
if git grep -nIiE "$PATTERN" -- . ':!scripts/check-clean.sh' ':!internal/render/fonts' \
  | grep -viE 'noreply@|@example\.|git@github\.com'; then
  echo "check-clean: private strings found (see above)" >&2
  exit 1
fi
echo "check-clean: ok"
