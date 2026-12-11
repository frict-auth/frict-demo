#!/bin/bash
# Usage: scripts/latest-frict-server.sh [N]
# Prints the newest of frict-server main's last N commits (default 20) with a published image, a
# value for FRICT_SERVER_COMMIT. Only commits that change what the image is built from publish one.
set -euo pipefail
n=${1:-20}
src=$(mktemp -d)
trap 'rm -rf "${src:?}"' EXIT
git -C "$src" init -q
git -C "$src" fetch -q --depth "$n" https://github.com/frict-auth/frict-server main
for commit in $(git -C "$src" rev-list --first-parent FETCH_HEAD); do
    image=ghcr.io/frict-auth/frict-server:$commit
    if out=$(docker buildx imagetools inspect "$image" 2>&1 > /dev/null); then
        echo "$commit"
        exit 0
    fi
    [[ $out == *"$image: not found"* ]] || { echo "$out" >&2; exit 1; }
done
echo "$(basename "$0"): no published image for any of frict-server main's last $n commits" >&2
exit 1
