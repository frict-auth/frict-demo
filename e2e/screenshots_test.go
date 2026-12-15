//go:build screenshots

package demo

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// TestScreenshots takes the README's screenshots into DEMO_SCREENSHOTS, with
// the real Frict app on an emulator, which the DEMO_PHONE command drives
// (scripts/screenshots.sh runs it): the admin's view of the Frict stage
// (stage-screen.png); alice's sign-up at the QR code (qr-screen.png), the
// phone enrolling from its link; her sign-in in Chrome, its push on the locked
// phone (phone-locked.png) and, unlocked, the request in the app
// (phone-request.png), which approves it.
func TestScreenshots(t *testing.T) {
	phone := func(args ...string) error {
		out, err := exec.Command(os.Getenv("DEMO_PHONE"), args...).CombinedOutput()
		t.Logf("DEMO_PHONE %v:\n%s", args, out)
		return err
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}

	// akadmin has no Frict, so signs in by enrolling, as a sign-up left
	// before enrollment does.
	b := newBrowser(t, "default-authentication-flow", "next=/")
	fake, act, c := enroll(t, b, getFrict(b, passwordStep(b, "akadmin", os.Getenv("AUTHENTIK_BOOTSTRAP_PASSWORD"))))
	_, c = push(t, b, c, fake, act, "approve", "")
	b.expect(c, "xak-flow-redirect")
	out, err := browserCheck(t, b, "/if/admin/flow/stages?q=frict-setup", "stage", "-stage", "frict-setup").CombinedOutput()
	t.Logf("e2e/browser:\n%s", out)
	must(err)

	pw := password()
	_, b, c = signUp(t, "alice", pw)
	c = getFrict(b, c)
	checkQRScreen(t, b, c, "demo-enrollment")
	must(phone("enroll", c.ActivationCode))
	c = b.expect(b.do("POST", map[string]any{"component": "ak-stage-authenticator-duo"}), "ak-stage-authenticator-validate")
	approved := make(chan error, 1)
	go func() { approved <- phone("approve") }()
	c = b.do("POST", map[string]any{"component": "ak-stage-authenticator-validate", "duo": json.RawMessage(duoDevice(t, c))})
	must(<-approved)
	b.expect(c, "xak-flow-redirect")

	b = newBrowser(t, "default-authentication-flow", "next=/")
	b.expect(passwordStep(b, "alice", pw), "ak-stage-authenticator-validate")
	signInInChrome(t, b, "alice", func() error {
		return phone("approve", filepath.Join(env.screenshots, "phone-locked.png"), filepath.Join(env.screenshots, "phone-request.png"))
	})
}
