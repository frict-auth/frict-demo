#!/bin/bash
# Usage: e2e/run.sh
# Runs the demo stack as scripts/up.sh starts it on the server, with a test CA instead of Let's
# Encrypt, Turnstile's test keys, Mailpit for email and frict-server built from FRICT_SERVER_COMMIT,
# then drives it with e2e/demo_test.go. Needs Docker, Go, openssl, and ports 80, 443, 8025, 8081
# and 9000 free on this host. Leaves the logs in EVIDENCE_DIR (default e2e/work/logs) and tears
# both stacks down.
#   DEMO_ACCOUNT_DAYS  account lifetime under test (default 0.002, about 3 minutes)
set -euo pipefail

FRICT_SERVER_COMMIT=fe0f2190c57a65a6a0c19f55ea324d0d6590fa69

here=$(cd "$(dirname "$0")" && pwd)
repo=$(dirname "$here")
work=$here/work
evidence=${EVIDENCE_DIR:-$work/logs}
export COMPOSE_FILE=$repo/compose.yaml:$here/compose.e2e.yaml
export DEMO_ENV=$work/demo.env
frict() { docker compose --project-directory "$here" -f "$here/frict-compose.yaml" "$@"; }
demo() { docker compose --project-directory "$repo" "$@"; }

rm -rf "${work:?}"
mkdir -p "$work/letsencrypt" "$work/acme" "$work/frict-secrets" "$evidence"

git init -q "$work/frict-server"
git -C "$work/frict-server" fetch -q --depth 1 https://github.com/frict-auth/frict-server "$FRICT_SERVER_COMMIT"
git -C "$work/frict-server" checkout -q FETCH_HEAD

# demo.env: the committed example, with test values.
admin_token=$(openssl rand -hex 32)
sed -e "s/^ACME_EMAIL=.*/ACME_EMAIL=e2e@example.org/" \
    -e "s/^AUTHENTIK_SECRET_KEY=.*/AUTHENTIK_SECRET_KEY=$(openssl rand -hex 32)/" \
    -e "s/^PG_PASS=.*/PG_PASS=$(openssl rand -hex 16)/" \
    -e "s/^AUTHENTIK_BOOTSTRAP_PASSWORD=.*/AUTHENTIK_BOOTSTRAP_PASSWORD=$(openssl rand -hex 16)/" \
    -e "s/^DUO_CLIENT_ID=.*/DUO_CLIENT_ID=DI$(openssl rand -hex 9 | tr a-f A-F)/" \
    -e "s/^DUO_CLIENT_SECRET=.*/DUO_CLIENT_SECRET=$(openssl rand -hex 20)/" \
    -e "s/^TURNSTILE_SITE_KEY=.*/TURNSTILE_SITE_KEY=1x00000000000000000000AA/" \
    -e "s/^TURNSTILE_SECRET_KEY=.*/TURNSTILE_SECRET_KEY=1x0000000000000000000000000000000AA/" \
    -e "s/^SMTP_HOST=.*/SMTP_HOST=mailpit/" -e "s/^SMTP_PORT=.*/SMTP_PORT=1025/" \
    -e "s/^SMTP_USERNAME=.*/SMTP_USERNAME=e2e/" -e "s/^SMTP_PASSWORD=.*/SMTP_PASSWORD=e2e/" \
    -e "s/^SMTP_USE_TLS=.*/SMTP_USE_TLS=false/" -e "s/^SMTP_FROM=.*/SMTP_FROM=demo@example.org/" \
    -e "s/^DEMO_ACCOUNT_DAYS=.*/DEMO_ACCOUNT_DAYS=${DEMO_ACCOUNT_DAYS:-0.002}/" \
    -e "s/^FRICT_APP_SIGNING_CERTS=.*/FRICT_APP_SIGNING_CERTS=21:6D:CF:50:A3:00:A0:40:6A:2C:A0:14:84:D2:99:70:1C:70:BF:FA:3C:2C:66:6C:6C:60:44:3C:F1:E8:59:BB/" \
    -e "s/^FRICT_IOS_APP_IDS=.*/FRICT_IOS_APP_IDS=FAKETEAM42.app.frict.ios/" \
    -e "s/^FRICT_SERVER_COMMIT=.*/FRICT_SERVER_COMMIT=$FRICT_SERVER_COMMIT/" \
    "$repo/demo.env.example" > "$DEMO_ENV"
chmod 600 "$DEMO_ENV"
set -a
# shellcheck source=/dev/null
. "$DEMO_ENV"
set +a
export DEMO_ADMIN_TOKEN=$admin_token
printf '%s' "$DUO_CLIENT_SECRET" > "$work/frict-secrets/duo-client-secret"
chmod 644 "$work/frict-secrets/duo-client-secret"

# Test CA, and a certificate per name where certbot would put it.
openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:P-256 -nodes -days 2 -subj /CN=frict-demo-e2e-ca \
    -keyout "$work/ca.key" -out "$work/ca.pem" 2> /dev/null
for host in "$IDP_HOST" "$API_HOST"; do
    live=$work/letsencrypt/live/$host
    mkdir -p "$live"
    openssl req -newkey ec -pkeyopt ec_paramgen_curve:P-256 -nodes -subj "/CN=$host" \
        -keyout "$live/privkey.pem" -out "$work/$host.csr" 2> /dev/null
    openssl x509 -req -in "$work/$host.csr" -CA "$work/ca.pem" -CAkey "$work/ca.key" -days 2 \
        -extfile <(printf 'subjectAltName=DNS:%s\nextendedKeyUsage=serverAuth\n' "$host") \
        -out "$live/fullchain.pem" 2> /dev/null
    chmod 644 "$live/privkey.pem"
done

collect() {
    for svc in server worker postgresql nginx mailpit; do
        demo logs --no-color --timestamps "$svc" > "$evidence/$svc.log" 2>&1 || echo "logs for $svc failed" >&2
    done
    frict logs --no-color --timestamps > "$evidence/frict-server.log" 2>&1 || echo "logs for frict-server failed" >&2
    demo --profile tools down -v --remove-orphans
    frict down -v --remove-orphans
}
trap collect EXIT

frict up --detach --build --wait
"$repo/scripts/up.sh" 2>&1 | tee "$evidence/up.log"

for svc in server worker; do
    "$work/frict-server/scripts/duo-tls-check.sh" "$(demo ps -q "$svc")" "https://$API_HOST" \
        | tee "$evidence/duo-tls-check-$svc.log"
done

mkdir "$work/frict-server/e2e-demo"
cp "$here/demo_test.go" "$work/frict-server/e2e-demo/"
cd "$work/frict-server"
DEMO_IDP_HOST=$IDP_HOST DEMO_API_HOST=$API_HOST DEMO_CA_FILE=$work/ca.pem \
DEMO_MAILPIT_URL=http://127.0.0.1:8025 \
    go test -tags demo -count=1 -v -timeout 30m ./e2e-demo/ 2>&1 | tee "$evidence/go-test.log"
