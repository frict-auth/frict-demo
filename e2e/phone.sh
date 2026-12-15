#!/bin/bash
# Drives frict-android's debug build on the emulator in ANDROID_SERIAL for e2e/screenshots_test.go,
# as a user would. scripts/screenshots.sh installs the app and sets the screen lock PIN.
#   phone.sh enroll LINK      trusts DEMO_CA_FILE, maps LINK's host to this host (10.0.2.2), opens
#                             LINK in the app, enrolls, saves the suggested label and starts the
#                             app again
#   phone.sh approve [LOCKED REQUEST]
#                             approves the next sign-in request with the PIN. With LOCKED and
#                             REQUEST (absolute paths), locks the phone first, delivers the push
#                             of frict-server's latest challenge, and writes screenshots of the lock
#                             screen down to its notification to LOCKED, and of the request in the
#                             unlocked app down to its version line to REQUEST, both without the
#                             status bar.
set -euo pipefail

PACKAGE=app.frict.android.dev
here=$(cd "$(dirname "$0")" && pwd)
: "${ANDROID_SERIAL:?}" "${PIN:?}"

# ui_dump: the screen's UI hierarchy, one node per line. uiautomator fails now and then while the
# screen animates.
ui_dump() {
    local out
    for _ in 1 2 3 4 5; do
        if out=$(adb exec-out uiautomator dump /dev/tty 2>&1) && [[ $out == *"</hierarchy>"* ]]; then
            tr '>' '\n' <<< "$out"
            return 0
        fi
        sleep 1
    done
    echo "uiautomator dump failed 5 times; last output: $out" >&2
    return 1
}

# wait_for_text TEXT [SECONDS]: waits until a node's text is exactly TEXT.
wait_for_text() {
    local i screen
    for ((i = 0; i < ${2:-30}; i++)); do
        screen=$(ui_dump)
        grep -qF "text=\"$1\"" <<< "$screen" && return 0
        sleep 1
    done
    echo "no \"$1\" on screen within ${2:-30}s; it shows:" >&2
    grep -o 'text="[^"]\+"' <<< "$screen" >&2
    return 1
}

# bottom_of PATTERN: the bottom edge of the first node on screen whose attributes match PATTERN.
bottom_of() {
    local screen
    screen=$(ui_dump)
    grep -m1 -e "$1" <<< "$screen" | grep -o 'bounds="[^"]*"' | grep -o '[0-9]\+' | sed -n 4p
}

# top_of PATTERN: the top edge of the first node on screen whose attributes match PATTERN.
top_of() {
    local screen
    screen=$(ui_dump)
    grep -m1 -e "$1" <<< "$screen" | grep -o 'bounds="[^"]*"' | grep -o '[0-9]\+' | sed -n 2p
}

# crop FILE TOP BOTTOM: keeps rows TOP to BOTTOM of the PNG FILE.
crop() {
    go run -C "$here/crop" . "$@"
}

# tap_text TEXT: taps the centre of the first node whose text is TEXT.
tap_text() {
    local x1 y1 x2 y2
    read -r x1 y1 x2 y2 <<< "$(ui_dump | grep -m1 -F "text=\"$1\"" | grep -o 'bounds="[^"]*"' | grep -o '[0-9]\+' | tr '\n' ' ')"
    [[ -n $y2 ]] || { echo "no node with text \"$1\"" >&2; return 1; }
    adb shell input tap $(((x1 + x2) / 2)) $(((y1 + y2) / 2))
}

case ${1:-} in
enroll)
    link=${2:?usage: $0 enroll LINK}
    host=$(sed -n 's/.*[?&]host=\([^&]*\).*/\1/p' <<< "$link")
    : "${DEMO_CA_FILE:?}"
    # Android trusts user-added CAs from this directory, named by OpenSSL's old subject hash; the
    # debug build trusts user CAs.
    ca=$(openssl x509 -subject_hash_old -noout -in "$DEMO_CA_FILE").0
    adb push "$DEMO_CA_FILE" "/data/local/tmp/$ca" > /dev/null
    adb shell "mkdir -p /data/misc/user/0/cacerts-added && mv /data/local/tmp/$ca /data/misc/user/0/cacerts-added/ &&
        chown -R system:system /data/misc/user/0/cacerts-added && chmod 644 /data/misc/user/0/cacerts-added/$ca &&
        restorecon -R /data/misc/user/0/cacerts-added"
    adb shell "if grep -q ' /system/etc/hosts ' /proc/self/mountinfo; then umount /system/etc/hosts; fi &&
        cp /system/etc/hosts /data/local/tmp/hosts && echo '10.0.2.2 $host' >> /data/local/tmp/hosts &&
        chmod 644 /data/local/tmp/hosts && chcon u:object_r:system_file:s0 /data/local/tmp/hosts &&
        mount -o bind /data/local/tmp/hosts /system/etc/hosts"
    adb shell am start -W -a android.intent.action.VIEW -d "'$link'" "$PACKAGE" > /dev/null
    wait_for_text Enroll
    tap_text Enroll
    wait_for_text Save 60
    tap_text Save
    wait_for_text "No sign-in requests"
    # Started again, the app no longer offers Back to sign-up.
    adb shell am force-stop "$PACKAGE"
    adb shell am start -W -n "$PACKAGE/app.frict.android.MainActivity" > /dev/null
    wait_for_text "No sign-in requests"
    ;;
approve)
    windows=$(adb shell dumpsys window)
    status_bar=$(sed -n 's/.*type=statusBars frame=\[0,0\]\[[0-9]*,\([0-9]*\)\].*/\1/p' <<< "$windows" | sed -n 1p)
    if [[ -n ${2:-} ]]; then
        adb shell input keyevent KEYCODE_SLEEP
        for ((i = 0; ; i++)); do
            [[ $(adb shell dumpsys window) == *isKeyguardShowing=true* ]] && break
            ((i < 30)) || { echo "the phone is not locked 30 s after sleeping" >&2; exit 1; }
            sleep 1
        done
        # The e2e frict-server has no FCM credentials: deliver the push it would send (its challenge
        # log names the same challenge_id and user_id) as Play services does, through
        # firebase-messaging's receiver, which root may call.
        server=$(docker ps -q --filter label=com.docker.compose.service=frict-server)
        created=$(docker logs "$server" 2>&1 | grep 'msg="challenge created"' | tail -1)
        user_id=$(sed -n 's/.* user_id=\([^ ]*\).*/\1/p' <<< "$created")
        challenge_id=$(sed -n 's/.* challenge_id=\([^ ]*\).*/\1/p' <<< "$created")
        [[ -n $challenge_id ]] || { echo "no challenge in frict-server's log" >&2; exit 1; }
        adb shell am broadcast -n "$PACKAGE/com.google.firebase.iid.FirebaseInstanceIdReceiver" \
            -a com.google.android.c2dm.intent.RECEIVE --es google.message_id "screenshot-$RANDOM" \
            --es challenge_id "$challenge_id" --es user_id "$user_id" > /dev/null
        adb shell input keyevent KEYCODE_WAKEUP
        wait_for_text "Sign-in request"
        sleep 2
        adb exec-out screencap -p > "$2"
        crop "$2" "$status_bar" $(($(bottom_of 'resource-id="android:id/status_bar_latest_event_content"') + 42))
        adb shell wm dismiss-keyguard
        sleep 1
        adb shell input text "$PIN"
        adb shell input keyevent KEYCODE_ENTER
    fi
    wait_for_text Approve 60
    # A touch leaves the keyboard navigation the PIN's key events started, and its focus highlight.
    tap_text Frict
    if [[ -n ${3:-} ]]; then
        adb exec-out screencap -p > "$3"
        crop "$3" "$status_bar" "$(top_of 'text="Frict [0-9]')"
    fi
    tap_text Approve
    wait_for_text "Approve this sign-in"
    adb shell input text "$PIN"
    adb shell input keyevent KEYCODE_ENTER
    wait_for_text Approved.
    ;;
*)
    echo "usage: $0 enroll LINK | approve [LOCKED REQUEST]" >&2
    exit 2
    ;;
esac
