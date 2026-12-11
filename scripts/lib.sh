# shellcheck shell=bash
# Sourced by the scripts that need demo.env. Values already in the environment win over the file.
REPO=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
DEMO_ENV=${DEMO_ENV:-/etc/frict-demo/demo.env}

die() {
    echo "$(basename "$0"): $*" >&2
    exit 1
}

load_demo_env() {
    local name kept=() empty=()
    [ "$(stat -c %a "$DEMO_ENV" 2> /dev/null)" = 600 ] \
        || die "$DEMO_ENV is missing or not mode 600; create it (docs/setup.md, step 5)"
    while read -r name; do
        [ -z "${!name+x}" ] || kept+=("$name=${!name}")
    done < <(sed -n 's/^\([A-Za-z_][A-Za-z0-9_]*\)=.*/\1/p' "$DEMO_ENV")
    set -a
    # shellcheck source=/dev/null
    . "$DEMO_ENV"
    set +a
    [ "${#kept[@]}" -eq 0 ] || export "${kept[@]}"
    while read -r name; do
        [ -n "${!name:-}" ] || empty+=("$name")
    done < <(sed -n 's/^\([A-Za-z_][A-Za-z0-9_]*\)=.*/\1/p' "$REPO/demo.env.example" \
        | grep -vxE 'FRICT_APP_SIGNING_CERTS|FRICT_IOS_APP_IDS')
    [ "${#empty[@]}" -eq 0 ] || die "empty or missing in $DEMO_ENV: ${empty[*]}"
    [ -n "${FRICT_APP_SIGNING_CERTS:-}${FRICT_IOS_APP_IDS:-}" ] \
        || die "FRICT_APP_SIGNING_CERTS and FRICT_IOS_APP_IDS are both empty in $DEMO_ENV: set at least one"
    [[ $DEMO_ACCOUNT_DAYS =~ ^[0-9]+(\.[0-9]+)?$ ]] \
        || die "DEMO_ACCOUNT_DAYS must be a number of days, not '$DEMO_ACCOUNT_DAYS'"
}

compose() { docker compose --project-directory "$REPO" "$@"; }
