#!/usr/bin/env bash
# The check's lints step: lint-context, lint-references, and scripts/lint-secrets.sh at the
# repository root. All three run even when one fails, and the step fails if any fails.
# See architecture/standards/go-elemental/principles/release-and-ci.md
set -u
cd "$(dirname "$0")/../.." || exit
fail=0
for lint in lint-context lint-references; do
  if ! command -v "$lint" >/dev/null; then
    echo "FAIL: $lint is not on PATH; run mise install" >&2
    fail=1
    continue
  fi
  "$lint" || fail=1
done
scripts/lint-secrets.sh || fail=1
exit "$fail"
