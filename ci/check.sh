#!/bin/bash
# Usage: ci/check.sh compose|nginx|shellcheck|gitleaks|blueprint|lib
# Runs one CI check from anywhere in the repo; CI and local runs use this.
set -euo pipefail

SHELLCHECK=docker.io/koalaman/shellcheck:v0.11.0@sha256:61862eba1fcf09a484ebcc6feea46f1782532571a34ed51fedf90dd25f925a8d
GITLEAKS=docker.io/zricethezav/gitleaks:v8.30.1@sha256:c00b6bd0aeb3071cbcb79009cb16a60dd9e0a7c60e2be9ab65d25e6bc8abbb7f

cd "$(dirname "$0")/.."
tmp=$(mktemp -d)
trap 'rm -rf "${tmp:?}"' EXIT

# demo.env.example with every empty value set, as scripts/lib.sh requires.
test_env() {
    sed -e "s/=''$/=ci-$(openssl rand -hex 8)/" -e 's/^SMTP_FROM=.*/SMTP_FROM=ci@example.org/' demo.env.example > "$tmp/demo.env"
    chmod 600 "$tmp/demo.env"
}

case "${1:-}" in
compose)
    test_env
    docker compose --env-file "$tmp/demo.env" config --quiet
    DEMO_ADMIN_TOKEN=ci docker compose --env-file "$tmp/demo.env" -f compose.yaml -f e2e/compose.e2e.yaml config --quiet
    ;;
nginx)
    test_env
    set -a
    # shellcheck source=/dev/null
    . "$tmp/demo.env"
    set +a
    for host in "$IDP_HOST" "$API_HOST"; do
        mkdir -p "$tmp/live/$host"
        openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:P-256 -nodes -days 1 -subj "/CN=$host" \
            -keyout "$tmp/live/$host/privkey.pem" -out "$tmp/live/$host/fullchain.pem" 2> /dev/null
        chmod 644 "$tmp/live/$host/privkey.pem"
    done
    image=$(docker compose --env-file "$tmp/demo.env" config --images | grep /nginx:)
    docker run --rm -e IDP_HOST -e API_HOST -e DEMO_ACCOUNT_DAYS -e 'NGINX_ENVSUBST_FILTER=^(IDP_HOST|API_HOST|DEMO_ACCOUNT_DAYS)$' \
        -v "$PWD/nginx/templates:/etc/nginx/templates:ro" \
        -v "$PWD/nginx/empty.conf:/etc/nginx/conf.d/default.conf:ro" \
        -v "$tmp/live:/etc/letsencrypt/live:ro" \
        "$image" nginx -T > "$tmp/nginx-T.txt"
    python3 ci/nginx-headers.py < "$tmp/nginx-T.txt"
    ;;
shellcheck)
    mapfile -t scripts < <(git ls-files '*.sh')
    docker run --rm -v "$PWD:/repo:ro" -w /repo "$SHELLCHECK" --external-sources "${scripts[@]}"
    ;;
gitleaks)
    # gitleaks exits 0 when git fails inside the container, so require a non-zero commit count.
    docker run --rm -v "$PWD:/repo:ro" "$GITLEAKS" git --redact --verbose --no-color --no-banner /repo 2>&1 | tee "$tmp/gitleaks.log"
    grep -qE ' [1-9][0-9]* commits scanned' "$tmp/gitleaks.log"
    ;;
blueprint)
    # Applies blueprints/frict-demo.yaml as scripts/up.sh does, on a throwaway Authentik.
    test_env
    export DEMO_ENV=$tmp/demo.env COMPOSE_PROJECT_NAME=frict-demo-ci
    . scripts/lib.sh
    load_demo_env
    trap 'compose down -v --remove-orphans; rm -rf "${tmp:?}"' EXIT
    compose up --detach --wait --wait-timeout 600 postgresql worker
    compose exec -T worker ak shell < scripts/settings.py
    ;;
lib)
    # load_demo_env: either app identity may be empty, not both.
    test_env
    export DEMO_ENV=$tmp/demo.env
    load() { (. scripts/lib.sh && load_demo_env) 2>&1; }
    sed -i 's/^FRICT_IOS_APP_IDS=.*/FRICT_IOS_APP_IDS=/' "$tmp/demo.env"
    load
    sed -i -e 's/^FRICT_IOS_APP_IDS=.*/FRICT_IOS_APP_IDS=TEAMID.app.frict.ios/' -e 's/^FRICT_APP_SIGNING_CERTS=.*/FRICT_APP_SIGNING_CERTS=/' "$tmp/demo.env"
    load
    sed -i 's/^FRICT_IOS_APP_IDS=.*/FRICT_IOS_APP_IDS=/' "$tmp/demo.env"
    if out=$(load); then
        echo "load_demo_env accepted both app identities empty" >&2
        exit 1
    fi
    grep -q 'both empty' <<< "$out" || { echo "unexpected refusal: $out" >&2; exit 1; }
    echo "ok: either app identity may be empty, not both"
    ;;
*)
    echo "usage: $0 compose|nginx|shellcheck|gitleaks|blueprint|lib" >&2
    exit 2
    ;;
esac
