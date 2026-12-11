#!/bin/bash
# Usage: scripts/frict-env.sh NAME=VALUE... (as root)
# Sets each NAME in /srv/frict/frict.env: replaces its first line or commented-out line, drops
# other uncommented lines for it, or appends.
set -euo pipefail
env=${FRICT_ENV:-/srv/frict/frict.env}
[ -f "$env" ] || { echo "$env is missing; run frict-server's installer first (docs/setup.md)" >&2; exit 1; }
for pair in "$@"; do
    name=${pair%%=*}
    [[ $pair == *=* && $name =~ ^FRICT_[A-Z0-9_]+$ ]] || { echo "want FRICT_NAME=VALUE, got '$pair'" >&2; exit 2; }
    new=$(LINE="$pair" awk -v name="$name" '
        $0 ~ "^#?" name "=" { if (!done) { print ENVIRON["LINE"]; done = 1; next } if ($0 ~ "^" name "=") next }
        { print }
        END { if (!done) print ENVIRON["LINE"] }' "$env")
    printf '%s\n' "$new" > "$env"
done
