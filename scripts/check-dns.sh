#!/bin/bash
# Usage: scripts/check-dns.sh (as root; scripts/certs.sh runs it)
# Checks that IDP_HOST and API_HOST resolve to this server: at least one A record, and every A and
# AAAA record an address of this host. Let's Encrypt's challenge fails otherwise.
set -euo pipefail
# shellcheck source=scripts/lib.sh
. "$(dirname "$0")/lib.sh"
load_demo_env

mapfile -t here < <(ip -o addr show scope global | awk '{ sub(/\/.*/, "", $4); print $4 }')
wrong=()
for host in "$IDP_HOST" "$API_HOST"; do
    for type in A AAAA; do
        mapfile -t addrs < <(dig +short "$type" "$host" | grep -E '^[0-9a-fA-F.:]+$')
        [ "$type" = AAAA ] || [ "${#addrs[@]}" -gt 0 ] || wrong+=("$host has no A record")
        for addr in "${addrs[@]}"; do
            printf '%s\n' "${here[@]}" | grep -qxF "$addr" || wrong+=("$host $type $addr is not this server")
        done
    done
done
[ "${#wrong[@]}" -eq 0 ] || die "$(printf '%s; ' "${wrong[@]}")this server has ${here[*]}"
echo "DNS ok: $IDP_HOST and $API_HOST resolve to this server"
