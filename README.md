# Frict

Frict is a self-hosted push second factor: a server that implements the
enrollment-and-push subset of Duo's Auth API, plus apps for [iOS](https://github.com/frict-auth/frict-ios) and [Android](https://github.com/frict-auth/frict-android).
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

## What it looks like

![Authentik's admin interface editing the Duo Authenticator Setup stage, its API hostname server.example.org](docs/screenshots/authentik-duo-stage.png)

Authentik's own Duo stage, pointed at a Frict server by its API hostname.

| Enroll | Locked | Unlocked |
| --- | --- | --- |
| <img src="docs/screenshots/enroll-qr.png" width="250" alt="Sign-up page with a QR code to scan with the Frict app"> | <img src="docs/screenshots/phone-locked.png" width="250" alt="Android lock screen with a Frict notification: Sign-in request, Tap to approve or deny"> | <img src="docs/screenshots/phone-request.png" width="250" alt="The Frict app showing a sign-in request for alice from 203.0.113.7, with Approve, Deny and Not me"> |
| Scan the QR code with the Frict app. | Locked, the phone shows only that a sign-in is waiting; details appear after unlocking. | Unlocked, Frict shows who is signing in, from where, and to what. |

## Get the apps

The apps are in testing.

- Android:
  1. Join the [frict-testers group](https://groups.google.com/g/frict-testers).
  2. [Opt in to testing](https://play.google.com/apps/testing/app.frict.android), then install
     Frict from Google Play.
- iPhone: [join the TestFlight beta](https://testflight.apple.com/join/SZGZdw3s).

## This repository

This repository is the public demo: an Authentik instance at
`auth.frict.app` where anyone can sign up, enroll the Frict app and sign
in with it, and the frict-server it uses. Accounts expire after 30 days.

- [docs/architecture.md](docs/architecture.md): what the demo is made of, and why.
- [docs/setup.md](docs/setup.md): stand up your own.
- `e2e/run.sh`: runs the stack with test keys and frict-server's fake phone,
  and signs up, enrolls, signs in and waits for the account's deletion. CI runs it on every pull
  request.
- `scripts/screenshots.sh`: regenerates the screenshots above from that stack, Chrome, and
  frict-android's debug build on an Android emulator.

## Run Frict yourself

To add Frict to your own Authentik, start with frict-server's
[docs/install.md](https://github.com/frict-auth/frict-server/blob/main/docs/install.md), and read
its [limits](https://github.com/frict-auth/frict-server/blob/main/docs/design.md#limits) first.
The ones that decide whether it fits:

- The published apps get pushes only from a server holding their publisher's Firebase key. On
  your server, users open the app to approve, unless you build and publish the apps against your
  own Firebase project.
- frict-server enrolls only the app builds you list: the Android build's signing-certificate
  digests, the iOS build's App ID.
- Free software under the GNU GPL v3, with no support.

To run a copy of this demo instead, follow [docs/setup.md](docs/setup.md).

Duo is a trademark of Cisco Systems, Inc. Frict is not affiliated with or endorsed by Cisco or Duo.
