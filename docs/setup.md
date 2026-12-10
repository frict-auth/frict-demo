# Setup

Sets up the demo on a fresh Ubuntu 24.04 server named `frict-demo` (2 vCPU, 4 GB): Authentik at
`IDP_HOST` (default `auth.frict.app`), frict-server at `API_HOST` (default `server.frict.app`),
nginx with Let's Encrypt in front of both. Each step names where it runs. Blocks run in `( … )`,
stop at the first error, and are safe to run again.

## 1. Setup values

Runs on: workstation, in a checkout of this repository.

```bash
(
set -e
f=~/.config/frict-demo/setup.env
mkdir -p ~/.config/frict-demo
[ -e "$f" ] || install -m 600 setup.env.example "$f"
chmod 600 "$f"
echo "edit $f: BOX and PROD_BOX"
)
```

## 2. DNS and Turnstile

Runs on: Cloudflare.

1. DNS: `A` (and `AAAA`) records for both names to the server,
   **DNS only** (grey cloud). Authentik's Duo client accepts only certificates from its CA bundle
   on port 443, so the API name must reach the server directly; Let's Encrypt's HTTP check needs
   port 80 on both.
2. Turnstile → Add widget: hostname `IDP_HOST`, mode Managed. Keep the site key and secret key
   for step 6.

## 3. Packages, firewall, repository

Runs on: server, as root.

```bash
(
set -e
apt-get update
apt-get install -y docker.io docker-compose-v2 git unattended-upgrades
ufw allow OpenSSH
ufw allow 80/tcp
ufw allow 443/tcp
ufw --force enable
if [ -d /opt/frict-demo ]; then
    git -C /opt/frict-demo pull --ff-only
else
    git clone https://github.com/frict-auth/frict-demo /opt/frict-demo
fi
git -C /opt/frict-demo log -1 --format='%h %s'
)
```

## 4. Docker log rotation

Runs on: server, as root, before step 9 starts the first container (existing containers keep their
log options).

```bash
(
set -e
cd /opt/frict-demo
dockerd --validate --config-file docker/daemon.json
if ! cmp -s docker/daemon.json /etc/docker/daemon.json; then
    install -m 644 docker/daemon.json /etc/docker/daemon.json
    systemctl restart docker
fi
docker info --format '{{.LoggingDriver}}'
)
```

Expect `json-file`; each container keeps three 50 MB log files.

## 5. Unattended upgrades

Runs on: server, as root.

```bash
(
set -e
printf 'APT::Periodic::Update-Package-Lists "1";\nAPT::Periodic::Unattended-Upgrade "1";\n' > /etc/apt/apt.conf.d/20auto-upgrades
systemctl enable --now unattended-upgrades
systemctl is-active unattended-upgrades
apt-config dump APT::Periodic::Update-Package-Lists APT::Periodic::Unattended-Upgrade
ls /var/run/reboot-required 2>/dev/null || echo "no reboot pending"
)
```

Expect `active` and both settings `"1"`. Security updates install daily; reboots are by hand when
`/var/run/reboot-required` exists (every container comes back by itself).

## 6. demo.env

Runs on: server, as root. Creates `/etc/frict-demo/demo.env` (root, 0600) from
`demo.env.example` and generates the Authentik secrets. Values already set are kept.

```bash
(
set -e
f=/etc/frict-demo/demo.env
install -d -m 700 /etc/frict-demo
[ -e "$f" ] || install -m 600 /opt/frict-demo/demo.env.example "$f"
chmod 600 "$f"
fill() { if grep -qx "$1=''" "$f"; then sed -i "s|^$1=''\$|$1='$2'|" "$f"; fi; }
fill AUTHENTIK_SECRET_KEY "$(openssl rand -hex 32)"
fill PG_PASS "$(openssl rand -hex 24)"
fill AUTHENTIK_BOOTSTRAP_PASSWORD "$(openssl rand -hex 16)"
echo "still empty:"; grep -E "^[A-Z_]+=''$" "$f" | cut -d= -f1
)
```

Fill in what it lists with `editor /etc/frict-demo/demo.env`, except the `DUO_` values, which
step 7 copies: `ACME_EMAIL`, the Turnstile keys from step 2, and the SMTP account that sends the
confirmation emails. `IDP_HOST` and `API_HOST` hold the two names. The scripts refuse to run while
any value is empty or the file isn't mode 600.

## 7. frict-server

Runs on: server, as root. frict-server's own installer
([docs/install.md](https://github.com/frict-auth/frict-server/blob/main/docs/install.md)), named
by git blob id and checked by sha256, with no deploy key: the demo is deployed by hand (step 9).
Then copies its Duo client ID and secret into demo.env.

```bash
(
set -e
f=/etc/frict-demo/demo.env
host=$(sed -n "s/^API_HOST=//p" "$f" | tr -d "'")
dir=$(mktemp -d)
trap 'rm -rf "${dir:?}"' EXIT
cd "$dir"
curl -fsSLo install.sh -H 'Accept: application/vnd.github.raw+json' \
  https://api.github.com/repos/frict-auth/frict-server/git/blobs/73bb2d902a1ed2d344ab2e67e3171222b29a212f
echo '6a21e99f0d3a8cccc58c4c319be4e5f9019dde885f31256ec1bcf6abebcc8773  install.sh' | sha256sum --check --strict
bash install.sh "${host:?API_HOST in $f}"
fill() { if grep -qx "$1=''" "$f"; then sed -i "s|^$1=''\$|$1='$2'|" "$f"; fi; }
fill DUO_CLIENT_ID "$(sed -n 's/^FRICT_CLIENT_ID=//p' /srv/frict/frict.env)"
fill DUO_CLIENT_SECRET "$(cat /srv/frict/secrets/duo-client-secret)"
)
```

Ignore the `gh` commands it prints.

## 8. FCM sender key

Runs on: workstation, with `gcloud` signed in as an owner of the Firebase project `frict-auth`.
Creates service account `frict-demo-fcm` with `roles/firebasecloudmessaging.admin` and, when the
server has no key yet, streams a new key straight to it; the key is never written on the
workstation. Revoking that key (IAM → Service accounts → `frict-demo-fcm` → Keys) stops the demo's
pushes and nothing else.

```bash
(
set -e
f=~/.config/frict-demo/setup.env; [ "$(stat -c %a "$f")" = 600 ] || { echo "$f: missing or not mode 600" >&2; exit 1; }; set -a; . "$f"; set +a
: "${BOX:?set BOX in $f}"
project=frict-auth
sa=frict-demo-fcm@$project.iam.gserviceaccount.com
gcloud iam service-accounts describe "$sa" --project "$project" > /dev/null ||
    gcloud iam service-accounts create frict-demo-fcm --project "$project" --display-name "frict-demo FCM sender"
gcloud projects add-iam-policy-binding "$project" --member "serviceAccount:$sa" \
    --role roles/firebasecloudmessaging.admin --condition None > /dev/null
if ssh "$BOX" test -s /srv/frict/secrets/fcm-sa.json; then
    echo "the server already has a key"
else
    gcloud iam service-accounts keys create /dev/stdout --iam-account "$sa" --project "$project" |
        ssh "$BOX" 'install -o 65532 -g 65532 -m 0400 /dev/stdin /srv/frict/secrets/fcm-sa.json'
fi
ssh "$BOX" /opt/frict-demo/scripts/frict-env.sh FRICT_FCM_PROJECT_ID=$project FRICT_FCM_CREDENTIALS_FILE=/secrets/fcm-sa.json
)
```

The first `describe` prints `NOT_FOUND` when the account doesn't exist yet.

## 9. App identities and image

Runs on: workstation. Copies `FRICT_APP_SIGNING_CERTS` and `FRICT_IOS_APP_IDS` from the production
frict-server, so the same Play and TestFlight builds enroll, and deploys the image digest it runs.

```bash
(
set -e
f=~/.config/frict-demo/setup.env; [ "$(stat -c %a "$f")" = 600 ] || { echo "$f: missing or not mode 600" >&2; exit 1; }; set -a; . "$f"; set +a
: "${BOX:?set BOX in $f}" "${PROD_BOX:?set PROD_BOX in $f}"
ids=$(ssh "$PROD_BOX" sudo -n grep -E '^FRICT_(APP_SIGNING_CERTS|IOS_APP_IDS)=.' /srv/frict/frict.env)
[ "$(wc -l <<< "$ids")" = 2 ] || { echo "production frict.env lacks FRICT_APP_SIGNING_CERTS or FRICT_IOS_APP_IDS" >&2; exit 1; }
digest=$(ssh "$PROD_BOX" sudo -n sed -n 's/^FRICT_DIGEST=//p' /srv/frict/.env)
# shellcheck disable=SC2086
ssh "$BOX" /opt/frict-demo/scripts/frict-env.sh $ids
ssh "$BOX" /usr/local/bin/frict-deploy "${digest:?no FRICT_DIGEST on the production server}"
ssh "$BOX" 'cd /srv/frict && docker compose up --detach --force-recreate && sleep 5 && docker compose logs --tail 20 frict-server'
)
```

Expect `OK: … is running and healthy.`, then frict-server's start-up lines: `msg=attestation`
counts the signing digests and `msg="app attest"` lists the App IDs. Later, deploy a new production digest the same way.

## 10. Certificates

Runs on: server, as root. Needs port 80 free, so before step 11 starts nginx; later runs keep
certificates not yet due.

```bash
( set -e; /opt/frict-demo/scripts/certs.sh )
```

## 11. Start

Runs on: server, as root. Starts Authentik and nginx, applies `blueprints/frict-demo.yaml` and turns
off access to applications without bindings, then installs the renewal timer. Run it again after
every `git pull` (step 3).

```bash
(
set -e
cd /opt/frict-demo
scripts/up.sh
install -m 644 systemd/frict-demo-renew.service systemd/frict-demo-renew.timer /etc/systemd/system/
systemctl daemon-reload
systemctl enable --now frict-demo-renew.timer
systemctl start frict-demo-renew.service
systemctl list-timers frict-demo-renew.timer --no-pager
)
```

Expect `applied frict-demo/frict-demo.yaml` and `core_default_app_access: False`.

## 12. Duo TLS check

Runs on: server, as root. Checks that Authentik's Duo client accepts frict-server's certificate
from both containers.

```bash
(
set -e
src=$(mktemp -d)
trap 'rm -rf "${src:?}"' EXIT
git clone -q --depth 1 https://github.com/frict-auth/frict-server "$src"
host=$(sed -n "s/^API_HOST=//p" /etc/frict-demo/demo.env | tr -d "'")
cd /opt/frict-demo
for s in server worker; do "$src/scripts/duo-tls-check.sh" "$(docker compose ps -q "$s")" "https://${host:?}"; done
)
```

Expect `PASS handshake ok, HTTP …` twice.

## 13. Admin sign-in

Runs on: Authentik UI. Sign in at `https://IDP_HOST` as `akadmin` with
`AUTHENTIK_BOOTSTRAP_PASSWORD` from demo.env (`grep BOOTSTRAP /etc/frict-demo/demo.env`). Like
every account here, akadmin enrolls Frict at first sign-in. Then User settings → change the
password if you prefer your own; demo.env's value is used only when akadmin is first created.

## 14. Smoke test

Runs on: a phone with Frict, and a browser.

1. `https://IDP_HOST` → Sign up; confirm the email.
2. Sign in: scan the QR code with Frict.
3. Sign in again and approve the push.
4. `https://IDP_HOST/whoami` shows your username.

## Backups

None. Accounts are disposable and deleted after `DEMO_ACCOUNT_DAYS`; the configuration is this
repository plus demo.env. Losing the server means repeating this runbook, and visitors sign up and
enroll again. frict-server's deploys keep their own copies of its data (frict-server's
[operations.md](https://github.com/frict-auth/frict-server/blob/main/docs/operations.md)).
