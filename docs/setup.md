# Setup

This guide stands up a public Frict demo: an [Authentik](https://goauthentik.io) instance where
anyone can sign up, enroll the Frict phone app and sign in with a push. It is written for an
admin who knows Linux, Docker and DNS but not Authentik, Duo or Frict.

At the end you have, on one server:

- `https://auth.example.org` (`IDP_HOST`): Authentik with self-service sign-up, Frict as the only
  second factor, and a `/whoami` page that only signed-in demo users can open.
- `https://server.example.org` (`API_HOST`): frict-server, which Authentik and the phones talk to.
- Certificates that renew themselves, daily security updates, and accounts that delete themselves
  after `DEMO_ACCOUNT_DAYS`.

Expect about an hour of hands-on work once the external accounts below exist, plus waiting for DNS.

## What you're building

**Authentik** is the identity provider: it shows the sign-up and sign-in pages. Its behaviour is
a set of *flows*, each a sequence of *stages* (a form, a captcha, an email, a second factor).
This repository configures it with a *blueprint*, `blueprints/frict-demo.yaml`: a YAML file of
Authentik objects that Authentik applies on start.

**frict-server** speaks Duo's Auth API, the protocol Authentik's built-in *Duo stages* use to
talk to Duo Security. Here they talk to frict-server instead: the *Duo setup stage* shows a QR
code the Frict app scans to enroll, and the *Duo validation stage* asks frict-server to push a
sign-in request and waits for the answer (60 s by default, `FRICT_CHALLENGE_TTL`). How frict-server works and what it can't
do: [design.md](https://github.com/frict-auth/frict-server/blob/main/docs/design.md).

**Firebase Cloud Messaging (FCM)** wakes the phone. frict-server sends a message to the app's
*FID* (Firebase installation ID, which the app registers at enrollment); FCM delivers it to
Android directly and to iPhones through Apple's push service (APNs). The phone then fetches the
request from frict-server and answers it, signed with a key made at enrollment.

```mermaid
flowchart LR
    browser([Browser])
    phone([Phone with Frict])

    subgraph cloudflare [Cloudflare]
        dns[DNS]
        turnstile[Turnstile]
    end

    subgraph host [Server]
        nginx["nginx<br>TLS for IDP_HOST, API_HOST"]
        certbot[certbot]
        subgraph authentik [Authentik]
            direction TB
            akserver[server]
            akworker[worker]
            pg[(PostgreSQL)]
            akserver --> pg
            akworker --> pg
        end
        frict[frict-server]
    end

    le[Let's Encrypt]
    smtp[SMTP provider]
    fcm[Firebase Cloud Messaging]
    apns[APNs]

    browser -- "HTTPS IDP_HOST" --> nginx
    browser -- captcha --> turnstile
    browser -. "QR code, scanned" .-> phone
    phone -- "signed HTTPS API_HOST" --> nginx
    dns -. "IDP_HOST, API_HOST" .-> nginx
    nginx -- "127.0.0.1:9000" --> authentik
    nginx -- "127.0.0.1:8081" --> frict
    authentik -- "Duo Auth API, HTTPS API_HOST" --> nginx
    authentik -- "captcha check" --> turnstile
    authentik -- "sign-up email" --> smtp
    frict -- push --> fcm
    fcm -- Android --> phone
    fcm --> apns -- iPhone --> phone
    certbot -- ACME --> le
    le -. "HTTP check :80" .-> nginx
```

Everything runs in Docker. Authentik and nginx are this repository's `compose.yaml`; frict-server
is a separate Compose project in `/srv/frict`, installed by its own installer. nginx terminates
TLS for both names and passes the client's address on, so it must be reached directly, not through
a CDN. Authentik reaches frict-server by its public name, like any Duo client. The *embedded
outpost* is the part of Authentik server that answers nginx's "is this visitor signed in?" check
for `/whoami`. Not drawn: Authentik checks sign-up passwords against Have I Been Pwned, and
frict-server checks Android enrollments against Google's key attestation revocation list.

## Before you start

**The server**: Ubuntu 24.04 with a public IPv4 address (IPv6 optional), 2 vCPU and 4 GB RAM
(Authentik alone [needs](https://docs.goauthentik.io/install-config/install/docker-compose/) 2
vCPU and 2 GB), root SSH from your workstation, ports 22, 80 and 443 reachable.

**The workstation**: `ssh` and `git`; `gcloud` for the FCM key (step 7); `adb` and `apksigner`
only if you read the Android app's signing digests from a phone (step 8).

**Given**: frict-server images are published at `ghcr.io/frict-auth/frict-server`, and the Frict
app is on Google Play and TestFlight. Pushes reach those apps only from a server holding the FCM
key of the Firebase project they are built against, so only people with access to that project can do step 7.
Anyone else skips it, and users open the app to approve
([design.md, Limits](https://github.com/frict-auth/frict-server/blob/main/docs/design.md#limits)).

## External setup

Set these up first; each feeds a value into a later step.

| What | Why | Used in |
|---|---|---|
| DNS records | Browsers, phones and Let's Encrypt reach the server by name | Step 9 |
| Turnstile widget | The captcha on the sign-up form | Step 5 (`TURNSTILE_*`) |
| SMTP account | Sends the sign-up confirmation email | Step 5 (`SMTP_*`) |
| Firebase access | frict-server's key to send pushes | Step 7 |
| App identities | frict-server enrolls only the genuine apps | Step 8 |

**DNS.** `A` (and, with IPv6, `AAAA`) records for `IDP_HOST` and `API_HOST`, pointing at the
server. In Cloudflare, set both to **DNS only** (grey cloud): a proxied name ends at Cloudflare,
so nginx would see Cloudflare's address instead of the visitor's (the address the phone shows on
each request), and Authentik's Duo client must get frict-server's own certificate
([install.md, Requirements](https://github.com/frict-auth/frict-server/blob/main/docs/install.md#requirements)).
Check each name with `dig +short` from anywhere: expect the server's address.

**Turnstile.** Cloudflare's captcha, which needs a Cloudflare account but not Cloudflare DNS.
Dashboard → Turnstile → Add widget: hostname `IDP_HOST`, widget mode Managed. Keep the site key
and secret key.

**SMTP.** Any provider with authenticated submission on port 587 (STARTTLS). With Proton Mail,
SMTP needs a paid plan and an address on your own domain; generate an SMTP token for that address
in Proton Mail's settings. The address is the username and the sender, the token the
password. Keep host, username, password and sender address.

**Firebase.** The Firebase project the apps are built against (`frict-auth`). Step 7 creates a
service account in it with role Firebase Cloud Messaging API Admin
(`roles/firebasecloudmessaging.admin`), which can send messages, and a key for it. Whoever runs
step 7 needs, on the project, Owner, or all of: Create Service Accounts
(`roles/iam.serviceAccountCreator`), Project IAM Admin (`roles/resourcemanager.projectIamAdmin`)
and Service Account Key Admin (`roles/iam.serviceAccountKeyAdmin`). If the project belongs to a
Google Cloud organization, its policy `iam.managed.disableServiceAccountKeyCreation` (enforced by
default in organizations created on or after 3 May 2024) blocks the key; an organization policy
admin must lift it for this project.

**App identities.** frict-server enrolls only phones running a known build of the app:
- Android: the SHA-256 digests of the Play build's signing certificate. Read them from a phone
  with the Play app installed, with the block in
  [design.md, Limits](https://github.com/frict-auth/frict-server/blob/main/docs/design.md#limits).
- iOS: the TestFlight build's App ID, `TEAMID.bundleid`, from the Identifiers list of the Apple
  Developer account that publishes it.

**Let's Encrypt** needs no account set up: certbot registers on first run (step 9) with
`ACME_EMAIL`. Let's Encrypt doesn't store that address with the account; it forwards it to its
parent ISRG's mailing list, which may send one onboarding email. It sends no expiry warnings, so
the renewal timer (step 10) is the only thing keeping certificates current.

## Steps

Each step says where it runs. Blocks run in `( … )`, stop at the first error and are safe to run
again.

### 1. Workstation settings (workstation)

Records how to reach the server, for the steps that run on the workstation. In a checkout of this
repository:

```bash
(
set -e
f=~/.config/frict-demo/setup.env
mkdir -p ~/.config/frict-demo
[ -e "$f" ] || install -m 600 setup.env.example "$f"
chmod 600 "$f"
echo "edit $f: BOX"
)
```

Set `BOX` to the server's SSH destination, `root@<address>`. Check with `ssh "$BOX" true`.

### 2. Packages, firewall, repository (server, as root)

Installs Docker, opens only SSH, HTTP and HTTPS, and puts this repository in `/opt/frict-demo`.

```bash
(
set -e
apt-get update
apt-get install -y docker.io docker-compose-v2 docker-buildx git unattended-upgrades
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

Expect the latest commit of `main`.

### 3. Docker log rotation (server, as root)

Caps container logs so they can't fill the disk. Run it before step 6 starts the first container:
existing containers keep their log settings.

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

Expect `json-file`: each container keeps three 50 MB log files.

### 4. Unattended upgrades (server, as root)

Installs security updates daily.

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

Expect `active` and both settings `"1"`. Reboot by hand when `/var/run/reboot-required` exists;
every container comes back by itself.

### 5. demo.env (server, as root)

Creates `/etc/frict-demo/demo.env`, the demo's settings, from `demo.env.example`, and generates
Authentik's secrets. Values already set are kept.

```bash
(
set -e
f=/etc/frict-demo/demo.env
install -d -m 700 /etc/frict-demo
[ -e "$f" ] || install -m 600 /opt/frict-demo/demo.env.example "$f"
chmod 600 "$f"
fill=/opt/frict-demo/scripts/fill-env.sh
$fill AUTHENTIK_SECRET_KEY < <(openssl rand -hex 32)
$fill PG_PASS < <(openssl rand -hex 24)
$fill AUTHENTIK_BOOTSTRAP_PASSWORD < <(openssl rand -hex 16)
echo "still empty:"; grep -E "^[A-Z_]+=''$" "$f" | cut -d= -f1
)
```

Edit it (`editor /etc/frict-demo/demo.env`): set `IDP_HOST` and `API_HOST` to your names and fill
in what the block lists from the external setup, except `DUO_*` (step 6) and `FRICT_*` (step 8).
Each variable's comment says what it is. The scripts refuse to run while a value is empty or the
file isn't mode 600, and name what is missing.

### 6. frict-server (server, as root)

Installs frict-server in `/srv/frict` with its own installer
([install.md, step 1](https://github.com/frict-auth/frict-server/blob/main/docs/install.md#1-install-frict-server-frict-host)),
which `sha256sum` checks before it runs as root. The installer generates the Duo client ID and
secret Authentik uses to sign its requests; the block copies them into demo.env.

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
/opt/frict-demo/scripts/fill-env.sh DUO_CLIENT_ID < <(sed -n 's/^FRICT_CLIENT_ID=//p' /srv/frict/frict.env)
/opt/frict-demo/scripts/fill-env.sh DUO_CLIENT_SECRET < /srv/frict/secrets/duo-client-secret
)
```

Expect `install.sh: OK`, then the installer's summary. Ignore the `gh` commands it prints: they
set up GitHub deploys, and this demo is deployed by hand (step 8).

### 7. FCM sender key (workstation)

Gives frict-server a key that can send pushes through the apps' Firebase project, streamed
straight to the server; it is never written on the workstation. Needs `gcloud auth login` as an
account with the roles listed under [Firebase](#external-setup). Skip it if you don't have them.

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

The first run prints `NOT_FOUND` from `describe` before creating the account. Key creation
refused over an organization policy constraint is the policy under [Firebase](#external-setup). Revoking the key (IAM →
Service accounts → `frict-demo-fcm` → Keys) stops this server's pushes and nothing else.

### 8. App identities and frict-server image (server, as root)

Tells frict-server which apps may enroll, and starts the frict-server image you choose. Set in
demo.env first:

- `FRICT_APP_SIGNING_CERTS` and `FRICT_IOS_APP_IDS`: from [App identities](#external-setup).
- `FRICT_SERVER_COMMIT`: the full SHA of a frict-server `main` commit. Its image is published
  when that commit's deploy workflow run passed its build job; the block refuses one that isn't.

```bash
(
set -eo pipefail
cd /opt/frict-demo
. scripts/lib.sh
load_demo_env
digest=$(docker buildx imagetools inspect "ghcr.io/frict-auth/frict-server:$FRICT_SERVER_COMMIT" | sed -n 's/^Digest: *//p')
scripts/frict-env.sh "FRICT_APP_SIGNING_CERTS=$FRICT_APP_SIGNING_CERTS" "FRICT_IOS_APP_IDS=$FRICT_IOS_APP_IDS"
/usr/local/bin/frict-deploy "${digest:?no published image for frict-server $FRICT_SERVER_COMMIT}"
cd /srv/frict
docker compose up --detach --force-recreate
sleep 5
docker compose logs --tail 20 frict-server
)
```

Expect `OK: … is running and healthy.`, then frict-server's start-up lines: `msg=attestation`
counts the signing digests and `msg="app attest"` lists the App IDs. A failed deploy goes back to
the previous image by itself; its causes are in
[operations.md](https://github.com/frict-auth/frict-server/blob/main/docs/operations.md#deploy-a-new-version).
To move to a newer frict-server, change `FRICT_SERVER_COMMIT` and run it again.

### 9. Certificates (server, as root)

Gets a Let's Encrypt certificate for each name. Let's Encrypt checks each name over port 80, so
DNS must point at the server and nothing may listen on port 80 yet: run it before step 10 starts
nginx. Later runs keep certificates not yet due.

```bash
( set -e; /opt/frict-demo/scripts/certs.sh )
```

Expect `Successfully received certificate` for each name, or `Certificate not yet due for renewal`. A failed challenge usually means DNS
doesn't point here yet, or port 80 is closed.

### 10. Start (server, as root)

Starts Authentik and nginx, applies the blueprint, turns off access to applications without an
access rule, and installs the timer that renews certificates twice a day. Authentik's first start
takes a few minutes. Run it again after every `git pull` (step 2).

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

Expect `applied frict-demo/frict-demo.yaml`, `core_default_app_access: False` and the timer's next
run. If the blueprint doesn't apply within 300 s, the block prints Authentik's errors; container
logs are in `docker compose logs server worker`.

### 11. Duo TLS check (server, as root)

Authentik's Duo client trusts only its own CA bundle, so `compose.yaml` replaces it with the
system's. This checks that both Authentik containers accept frict-server's certificate.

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

Expect `PASS handshake ok, HTTP …` twice. A failure names the TLS error; it usually means
`API_HOST` doesn't resolve to this server or its certificate is missing.

### 12. Admin sign-in (browser, phone)

Proves the admin account works and enrolls a phone for it. Sign in at `https://IDP_HOST` as
`akadmin` with `AUTHENTIK_BOOTSTRAP_PASSWORD` (`grep BOOTSTRAP /etc/frict-demo/demo.env`), then
scan the QR code with Frict: like every account here, akadmin enrolls at first sign-in. Change the
password under User settings if you like; demo.env's value only sets the first one.

### 13. Smoke test (browser, phone)

Walks the path a visitor takes:

1. `https://IDP_HOST` → Sign up, then confirm the email.
2. Sign in and scan the QR code with Frict.
3. Sign in again and approve the push.
4. `https://IDP_HOST/whoami` shows your username.

No email: the worker's log (`docker compose logs worker`) shows the SMTP error. No push: open the
app to approve (it polls while open), then check step 7.

## Updates and backups

To update, run step 2, then step 10. frict-server moves with step 8.

There are no backups: accounts are disposable and the configuration is this repository plus
demo.env. Losing the server means repeating this guide; visitors sign up and enroll again.
frict-server keeps its own copies across deploys
([operations.md](https://github.com/frict-auth/frict-server/blob/main/docs/operations.md#backups-and-retention)).
