#!/usr/bin/env bash
# Copies the canonical importer package (backend/shared/importer) into the
# services that use it. The services build from their own directory (see each
# service's Dockerfile / the deploy scripts), so a shared Go module outside the
# service tree cannot be imported; the repo convention is an in-tree copy under
# <service>/pkg/.
#
#   backend/scripts/sync-importer.sh            copy into every service listed below
#   backend/scripts/sync-importer.sh --check    fail if a copy differs (use in CI)
#
# Only edit backend/shared/importer; the copies are overwritten. Service-local
# files in <service>/pkg/importer whose names start with "local_" are kept.
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
SRC="$ROOT/shared/importer"
# Services that currently use the importer. Add a service here when its first
# module is wired in.
SERVICES=(master-service risk-service)

mode="sync"
[ "${1:-}" = "--check" ] && mode="check"

status=0
for svc in "${SERVICES[@]}"; do
  dst="$ROOT/$svc/pkg/importer"
  if [ "$mode" = "check" ]; then
    for f in "$SRC"/*.go; do
      if ! cmp -s "$f" "$dst/$(basename "$f")"; then
        echo "DIFFERS: $svc/pkg/importer/$(basename "$f")" >&2
        status=1
      fi
    done
    # A file removed from the source must not linger in a copy.
    for f in "$dst"/*.go; do
      [ -e "$f" ] || continue
      case "$(basename "$f")" in local_*) continue ;; esac
      [ -e "$SRC/$(basename "$f")" ] || { echo "STALE: $svc/pkg/importer/$(basename "$f")" >&2; status=1; }
    done
  else
    mkdir -p "$dst"
    for f in "$dst"/*.go; do
      [ -e "$f" ] || continue
      case "$(basename "$f")" in local_*) continue ;; esac
      rm -f "$f"
    done
    cp "$SRC"/*.go "$dst"/
    echo "synced -> $svc/pkg/importer"
  fi
done
exit $status
