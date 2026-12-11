#!/bin/bash
# Usage: scripts/renew-certs.sh [certbot option...] (as root; frict-demo-renew.timer runs it)
# Renews certificates due within 30 days through nginx's ACME webroot, then reloads nginx.
# --dry-run renews every certificate against Let's Encrypt's staging server and keeps none.
set -euo pipefail
# shellcheck source=scripts/lib.sh
. "$(dirname "$0")/lib.sh"
load_demo_env

compose run --rm certbot renew --non-interactive --webroot --webroot-path /var/www/acme "$@"
compose exec -T nginx nginx -s reload
