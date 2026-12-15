#!/bin/bash
# Usage: scripts/screenshots.sh APK
# Regenerates the README's screenshots in docs/screenshots: runs e2e/run.sh with
# e2e/screenshots_test.go, and APK, frict-android's debug build, on the booted emulator in
# ANDROID_SERIAL, which must be a Google APIs image (adb can root it) and on this host. Needs what
# e2e/run.sh needs, and adb.
set -euo pipefail

apk=${1:?usage: $0 APK}
: "${ANDROID_SERIAL:?set ANDROID_SERIAL to the booted emulator}"
repo=$(cd "$(dirname "$0")/.." && pwd)
package=app.frict.android.dev
export PIN=1111

for _ in $(seq 10); do
    adb root > /dev/null 2>&1 && adb wait-for-device && [ "$(adb shell id -u | tr -d '\r')" = 0 ] && break
    sleep 3
done
adb install -r "$apk"
adb shell pm clear "$package" > /dev/null
adb shell pm grant "$package" android.permission.ACCESS_LOCAL_NETWORK
adb shell pm grant "$package" android.permission.POST_NOTIFICATIONS
adb shell locksettings verify --old "$PIN" > /dev/null || adb shell locksettings set-pin "$PIN"
adb shell svc power stayon true
adb shell input keyevent KEYCODE_WAKEUP
if [[ $(adb shell dumpsys window) == *isKeyguardShowing=true* ]]; then
    adb shell wm dismiss-keyguard
    sleep 1
    adb shell input text "$PIN"
    adb shell input keyevent KEYCODE_ENTER
fi
# Typing the account's label would raise a keyboard over the Save button.
for ime in $(adb shell ime list -s | tr -d '\r'); do adb shell pm disable-user --user 0 "${ime%%/*}" > /dev/null; done
# A status bar with a fixed clock and full signal and battery.
adb shell settings put global sysui_demo_allowed 1
demo() { adb shell am broadcast -a com.android.systemui.demo -e command "$@" > /dev/null; }
demo enter
demo clock -e hhmm 0941
demo network -e wifi show -e level 4 -e fully true -e mobile hide
demo battery -e level 100 -e plugged false
demo notifications -e visible false

# The debug build's versionCode is 1.
FRICT_MIN_APP_VERSION_ANDROID=0 EVIDENCE_DIR=$repo/e2e/work/logs DEMO_PHONE=$repo/e2e/phone.sh DEMO_ACCOUNT_DAYS=30 \
    "$repo/e2e/run.sh" -tags demo,screenshots -run '^TestScreenshots$'

out=$repo/docs/screenshots
mkdir -p "$out"
cp "$repo/e2e/work/logs/stage-screen.png" "$out/authentik-duo-stage.png"
cp "$repo/e2e/work/logs/qr-screen.png" "$out/enroll-qr.png"
cp "$repo/e2e/work/logs/phone-locked.png" "$out/phone-locked.png"
cp "$repo/e2e/work/logs/phone-request.png" "$out/phone-request.png"
ls -l "$out"
