#!/bin/bash
# Usage: scripts/fill-env.sh NAME < value (as root)
# Sets NAME in demo.env to the first line on stdin if it is empty there; a value already set is
# kept. The value never appears on a command line.
set -euo pipefail
env=${DEMO_ENV:-/etc/frict-demo/demo.env}
name=${1:?usage: fill-env.sh NAME < value}
value=$(head -n 1)
[[ -n $value && $value != *"'"* ]] || { echo "$name: want a non-empty value without quotes on stdin" >&2; exit 1; }
lines=()
while IFS= read -r line; do
    [ "$line" != "$name=''" ] || line="$name='$value'"
    lines+=("$line")
done < "$env"
printf '%s\n' "${lines[@]}" > "$env"
