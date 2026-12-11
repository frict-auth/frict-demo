#!/bin/bash
# Usage: scripts/certs.sh (as root)
# Gets Let's Encrypt certificates for IDP_HOST and API_HOST over HTTP on port 80. Certificates
# not yet due for renewal are kept; a missing one needs port 80 free, so before nginx starts.
# Checks DNS first (scripts/check-dns.sh).
set -euo pipefail
# shellcheck source=scripts/lib.sh
. "$(dirname "$0")/lib.sh"
load_demo_env
"$REPO/scripts/check-dns.sh"

for host in "$IDP_HOST" "$API_HOST"; do
    compose run --rm certbot certonly --standalone --non-interactive --agree-tos \
        --email "$ACME_EMAIL" --keep-until-expiring --domain "$host"
done
