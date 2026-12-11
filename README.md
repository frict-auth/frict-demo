# Frict

Frict is a self-hosted push second factor: a server that implements the
enrollment-and-push subset of Duo's Auth API, plus apps for iOS and Android.
When someone signs in, their phone shows the request (username, IP address,
site) and they approve or deny it with their fingerprint, face or screen
lock. Firebase Cloud Messaging wakes the phone, carrying only random IDs.

Frict is designed as a stand-in for Duo's service behind
[Authentik](https://goauthentik.io)'s built-in Duo stage: set the stage's API
hostname and leave Authentik otherwise unchanged. It could in theory work with
other Duo Auth API clients, subject to some limitations; details are in
[Design and limits](https://github.com/frict-auth/frict-server/blob/main/docs/design.md#how-it-plugs-into-authentik).
Phones enroll with the Frict app
(not Duo Mobile) by scanning the QR code the client shows, and Linux password
logins (console, SSH and sudo) through Authentik's LDAP outpost and SSSD wait
for the same push. The name comes from the Greek φρυκτός (*phryktós*), a
signal fire or beacon.

Frict is approve-only: Authentik's Duo stage can't show a number to match, so
Frict caps and pauses pushes instead of preventing push fatigue. The store
builds of the apps (Google Play, TestFlight) get pushes only from servers run
by their publisher; on any other server, users open the app to approve. Free software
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

Duo is a trademark of Cisco Systems, Inc. Frict is not affiliated with or endorsed by Cisco or Duo.
