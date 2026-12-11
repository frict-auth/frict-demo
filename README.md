# Frict

Frict is a Duo-compatible push second factor for self-hosted
[Authentik](https://goauthentik.io), plus an Android app. When someone signs
in, their phone shows the request (username, IP address, site) and they
approve or deny it with their fingerprint or screen lock. Firebase Cloud
Messaging wakes the phone, carrying only random IDs.

frict-server speaks Duo's Auth API, so Authentik's built-in Duo stages point
at it instead of at Duo; Authentik itself is unchanged. Phones enroll by
scanning the QR code Authentik's Duo setup stage shows, and Linux password
logins (console, SSH and sudo) through Authentik's LDAP outpost and SSSD wait
for the same push. The name comes from the Greek φρυκτός (*phryktós*), a
signal fire or beacon.

Frict is approve-only: Authentik's Duo stage can't show a number to match, so
Frict caps and pauses pushes instead of preventing push fatigue. Android
only. The Play build of the app gets pushes only from servers run by its
publisher; on any other server, users open the app to approve. Free software
under the GNU GPL v3, with no support.
[Design and limits](https://github.com/frict-auth/frict-server/blob/main/docs/design.md).

This repository is the public demo: an Authentik instance at
`auth.frict.app` where anyone can sign up, enroll the Frict app and sign
in with it, and the frict-server it uses. Accounts expire after 30 days.

- [docs/architecture.md](docs/architecture.md): what the demo is made of, and why.
- [docs/setup.md](docs/setup.md): stand up your own.
- `e2e/run.sh`: runs the stack with test keys, a local mail sink and frict-server's fake phone,
  and signs up, enrolls, signs in and waits for the account's deletion. CI runs it on every pull
  request.
