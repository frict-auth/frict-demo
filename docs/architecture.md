# Architecture

What the demo is made of and why each piece is there. [setup.md](setup.md) builds it.

## Terms

**Authentik** is the identity provider: it shows the sign-up and sign-in pages. Its behaviour is
a set of *flows*, each a sequence of *stages* (a form, a captcha, a second factor).
This repository configures it with a *blueprint*, `blueprints/frict-demo.yaml`: a YAML file of
Authentik objects that Authentik applies on start.

**frict-server** speaks Duo's Auth API, the protocol Authentik's built-in *Duo stages* use to
talk to Duo Security. Here they talk to frict-server instead: the *Duo setup stage* shows a QR
code the Frict app scans to enroll, and the *Duo validation stage* asks frict-server to push a
sign-in request and waits for the answer (60 s by default, `FRICT_CHALLENGE_TTL`). How
frict-server works and what it can't do: [design.md](https://github.com/frict-auth/frict-server/blob/main/docs/design.md).

**Firebase Cloud Messaging (FCM)** wakes the phone. frict-server sends a message to the app's
*FID* (Firebase installation ID, which the app registers at enrollment); FCM delivers it to
Android directly and to iPhones through Apple's push service (APNs). The phone then fetches the
request from frict-server and answers it, signed with a key made at enrollment.

## How they connect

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
for `/whoami`. Not drawn: frict-server checks Android enrollments against Google's key
attestation revocation list.

## Why each piece

| Piece | Why |
|---|---|
| nginx | One TLS endpoint for both names; passes the visitor's address to Authentik and frict-server, and holds Authentik's sign-in request open while the phone answers |
| certbot, Let's Encrypt | Certificates for both names that Authentik's Duo client and browsers accept |
| Authentik worker | Runs Authentik's background tasks, such as deleting expired accounts |
| PostgreSQL | Authentik's database |
| Turnstile | Keeps bots off the public sign-up form |
| FCM, APNs | Wake the phone; without them, users open the app to approve |

## Frict wording on Authentik's Duo screens

Authentik's Duo setup stage says "Duo" under the QR code, and its sign-in push screen says
"Sending Duo push notification...". The blueprint sets the default brand's custom CSS to hide
that text and the link's label and show Frict wording instead; the link and its href are
unchanged. The CSS selects the stages' markup, which an Authentik release can change. CI's e2e
opens both screens in Chrome (`e2e/browser`) and fails if any "Duo" text shows, the Frict
wording doesn't, the link lost its href or focus, or the sign-in no longer reaches /whoami once
the push is approved.

What CSS leaves alone:

- Screen readers announce the QR screen's link as "Duo activation" before "Open in Frict", and
  the QR image as "Duo activation QR code". The push screen reads "Sending a Frict push...".
- Errors on the push screen, such as "Duo denied access", show as Authentik words them; it
  sends a new push straight after a denied or timed-out one, so they rarely stay up.
- Authentik's list of sign-in methods says "Duo push-notifications". The demo never shows it:
  it appears only to users with more than one kind of authenticator.

## What is this?

`/about/` is a static page nginx serves to anyone, signed in or not (`nginx/www/about.html`,
pictures from `docs/screenshots`). A line linking to it heads the sign-up form, a static field
in the blueprint. Authentik's first sign-in screen has no field for text, and CSS can't move the
footer under its title without leaving the link last in tab order, so there the line is the
footer, which every flow page shows. `scripts/settings.py` sets it (system settings, which
blueprints can't set); the brand CSS hides it on sign-up, where the form already shows it, and
gives the footer a background so it reads over the sign-in photo. CI's e2e opens both screens in
Chrome at desktop and phone widths, light and dark, and fails unless there is one link to
`/about/`, uncovered, focusable, overlapping nothing, with WCAG AA contrast, where it belongs, and
opening the about page when clicked.
