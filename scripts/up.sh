#!/bin/bash
# Usage: scripts/up.sh (as root)
# Starts or updates the demo stack, waits until blueprints/frict-demo.yaml has applied, and turns
# off access to applications that have no bindings. Needs the certificates (scripts/certs.sh).
set -euo pipefail
# shellcheck source=scripts/lib.sh
. "$(dirname "$0")/lib.sh"
load_demo_env

compose up --detach --wait --wait-timeout 600 --remove-orphans
compose exec -T worker ak shell < "$REPO/scripts/settings.py"
