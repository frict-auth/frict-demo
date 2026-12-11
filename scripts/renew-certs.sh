#!/bin/bash
# Usage: scripts/renew-certs.sh (as root; frict-demo-renew.timer runs it)
# Renews certificates due within 30 days through nginx's ACME webroot, then reloads nginx.
set -euo pipefail
# shellcheck source=scripts/lib.sh
. "$(dirname "$0")/lib.sh"
load_demo_env

compose run --rm certbot renew --non-interactive --webroot --webroot-path /var/www/acme
compose exec -T nginx nginx -s reload
