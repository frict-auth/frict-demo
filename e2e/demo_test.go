//go:build demo

// Package demo drives the demo stack the way a visitor does, through nginx:
// sign-up with captcha into Frict enrollment with a fake phone and a push it
// must approve, a push login, enrollment at sign-in and from user settings, the
// demo application, an application with no bindings, and the account's expiry.
// e2e/run.sh copies
// this file into a frict-server checkout at a pinned commit so that it can use
// frict-server's fake phone (internal/fakephone), and runs it there.
package demo

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/frict-auth/frict-server/internal/fakephone"
)

// Cloudflare's dummy token, which Turnstile's test secret keys accept.
const turnstileTestToken = "XXXX.DUMMY.TOKEN.XXXX"

var env struct {
	idpHost, apiHost string
	adminToken       string
	browserCheck     string
	devtools         string
	screenshots      string
	accountDays      float64
	tlsClient        *http.Transport
	suffix           string
}

func TestMain(m *testing.M) {
	if err := setup(); err != nil {
		fmt.Fprintln(os.Stderr, "demo e2e setup:", err)
		os.Exit(1)
	}
	os.Exit(m.Run())
}

func setup() error {
	for name, dst := range map[string]*string{
		"DEMO_IDP_HOST": &env.idpHost, "DEMO_API_HOST": &env.apiHost,
		"DEMO_ADMIN_TOKEN": &env.adminToken, "DEMO_BROWSER_CHECK": &env.browserCheck,
		"DEMO_DEVTOOLS": &env.devtools, "DEMO_SCREENSHOTS": &env.screenshots,
	} {
		if *dst = os.Getenv(name); *dst == "" {
			return fmt.Errorf("%s must be set (use e2e/run.sh)", name)
		}
	}
	days, err := strconv.ParseFloat(os.Getenv("DEMO_ACCOUNT_DAYS"), 64)
	if err != nil {
		return fmt.Errorf("DEMO_ACCOUNT_DAYS: %w", err)
	}
	env.accountDays = days
	caPEM, err := os.ReadFile(os.Getenv("DEMO_CA_FILE"))
	if err != nil {
		return fmt.Errorf("DEMO_CA_FILE: %w", err)
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(caPEM) {
		return fmt.Errorf("no certificates in DEMO_CA_FILE")
	}
	// Both names are served by nginx on this host's port 443.
	var d net.Dialer
	env.tlsClient = &http.Transport{
		TLSClientConfig: &tls.Config{RootCAs: roots},
		DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
			return d.DialContext(ctx, network, "127.0.0.1:443")
		},
	}
	env.suffix = strconv.FormatInt(time.Now().Unix(), 36)
	return nil
}

func idpURL(path string) string { return "https://" + env.idpHost + path }

// admin calls the Authentik API with the bootstrap token and decodes a 2xx
// JSON reply into out (if non-nil).
func admin(method, path string, body, out any) error {
	var rd io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rd = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, idpURL(path), rd)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+env.adminToken)
	req.Header.Set("Content-Type", "application/json")
	resp, err := (&http.Client{Transport: env.tlsClient, Timeout: 30 * time.Second}).Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}
	if resp.StatusCode/100 != 2 {
		return fmt.Errorf("%s %s: %d %s", method, path, resp.StatusCode, raw)
	}
	if out != nil {
		return json.Unmarshal(raw, out)
	}
	return nil
}

// challenge is the subset of Authentik's flow challenge JSON the tests read.
type challenge struct {
	Component string `json:"component"`
	FlowInfo  struct {
		Title string `json:"title"`
	} `json:"flow_info"`
	To             string `json:"to"`
	ActivationCode string `json:"activation_code"`
	Fields         []struct {
		FieldKey     string `json:"field_key"`
		Type         string `json:"type"`
		InitialValue string `json:"initial_value"`
	} `json:"fields"`
	DeviceChallenges []struct {
		DeviceClass string          `json:"device_class"`
		DeviceUID   json.RawMessage `json:"device_uid"`
	} `json:"device_challenges"`
	ResponseErrors map[string][]struct {
		String string `json:"string"`
	} `json:"response_errors"`
	raw string
}

// browser is one visitor: a cookie jar, and a flow it runs through the
// flow executor API as Authentik's login page does.
type browser struct {
	t      *testing.T
	client *http.Client
	flow   string
}

func newBrowser(t *testing.T, slug, query string) *browser {
	t.Helper()
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	b := &browser{t: t, client: &http.Client{Jar: jar, Transport: env.tlsClient, Timeout: 5 * time.Minute}}
	b.start(slug, query)
	return b
}

func (b *browser) start(slug, query string) {
	b.flow = idpURL("/api/v3/flows/executor/" + slug + "/?query=" + url.QueryEscape(query))
}

func (b *browser) do(method string, body any) challenge {
	b.t.Helper()
	var rd io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			b.t.Fatal(err)
		}
		rd = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, b.flow, rd)
	if err != nil {
		b.t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", idpURL(""))
	req.Header.Set("Referer", idpURL("/"))
	// As Authentik's web interface does; a signed-in session needs it.
	for _, c := range b.client.Jar.Cookies(req.URL) {
		if c.Name == "authentik_csrf" {
			req.Header.Set("X-authentik-CSRF", c.Value)
		}
	}
	resp, err := b.client.Do(req)
	if err != nil {
		b.t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		b.t.Fatal(err)
	}
	if resp.StatusCode != 200 {
		b.t.Fatalf("%s flow executor: %d %s", method, resp.StatusCode, raw)
	}
	var c challenge
	if err := json.Unmarshal(raw, &c); err != nil {
		b.t.Fatalf("flow executor returned non-JSON: %s", raw)
	}
	c.raw = string(raw)
	return c
}

func (b *browser) expect(c challenge, component string) challenge {
	b.t.Helper()
	if c.Component != component {
		b.t.Fatalf("got component %q, want %q; full challenge: %s", c.Component, component, c.raw)
	}
	return c
}

// get fetches an IdP URL, following redirects until a page of Authentik's
// flow interface, which it runs through the executor before carrying on to
// where the flow sends it. It returns the final status and body.
func (b *browser) get(target string) (int, string) {
	b.t.Helper()
	for range 20 {
		req, err := http.NewRequest("GET", target, nil)
		if err != nil {
			b.t.Fatal(err)
		}
		client := *b.client
		client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
		resp, err := client.Do(req)
		if err != nil {
			b.t.Fatal(err)
		}
		raw, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode/100 != 3 {
			return resp.StatusCode, string(raw)
		}
		loc, err := resp.Request.URL.Parse(resp.Header.Get("Location"))
		if err != nil {
			b.t.Fatal(err)
		}
		if slug, ok := strings.CutPrefix(loc.Path, "/if/flow/"); ok {
			b.start(strings.TrimSuffix(slug, "/"), loc.RawQuery)
			c := b.do("GET", nil)
			if c.Component != "xak-flow-redirect" {
				return 0, c.raw
			}
			if loc, err = resp.Request.URL.Parse(c.To); err != nil {
				b.t.Fatal(err)
			}
		}
		target = loc.String()
	}
	b.t.Fatalf("too many redirects, last %s", target)
	return 0, ""
}

type user struct {
	PK         int            `json:"pk"`
	Username   string         `json:"username"`
	IsActive   bool           `json:"is_active"`
	Attributes map[string]any `json:"attributes"`
}

func findUser(t *testing.T, username string) (user, bool) {
	t.Helper()
	var out struct{ Results []user }
	if err := admin("GET", "/api/v3/core/users/?username="+url.QueryEscape(username), nil, &out); err != nil {
		t.Fatal(err)
	}
	if len(out.Results) == 0 {
		return user{}, false
	}
	return out.Results[0], true
}

func password() string { return "Demo-" + rand.Text() }

// TestSignupRequiresCaptcha: the sign-up flow opens with the captcha, and
// an empty token does not get past it.
func TestSignupRequiresCaptcha(t *testing.T) {
	b := newBrowser(t, "demo-enrollment", "")
	b.expect(b.do("GET", nil), "ak-stage-captcha")
	c := b.expect(b.do("POST", map[string]any{"component": "ak-stage-captcha", "token": ""}), "ak-stage-captcha")
	if len(c.ResponseErrors["token"]) == 0 {
		t.Fatalf("empty captcha token: no error on token: %s", c.raw)
	}
}

// TestSignupLowercasesUsername: a username typed with capitals is stored in
// lowercase.
func TestSignupLowercasesUsername(t *testing.T) {
	typed := "MixedCase-" + env.suffix
	u, _, _ := signUp(t, typed, password())
	if want := strings.ToLower(typed); u.Username != want {
		t.Fatalf("signed up as %q: username %q, want %q", typed, u.Username, want)
	}
}

// TestInitialSetupClosed: nobody can claim akadmin through the initial-setup
// flow. Once setup is done it answers 404 or access denied.
func TestInitialSetupClosed(t *testing.T) {
	resp, err := (&http.Client{Transport: env.tlsClient, Timeout: 30 * time.Second}).Get(idpURL("/api/v3/flows/executor/initial-setup/?query="))
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	var c challenge
	if resp.StatusCode == 404 || resp.StatusCode == 200 && json.Unmarshal(body, &c) == nil && c.Component == "ak-stage-access-denied" {
		return
	}
	t.Fatalf("initial-setup flow is open: %d %s", resp.StatusCode, body)
}

// signUp runs the sign-up form as a new visitor and returns the user it
// creates, and the browser at the next stage, the get-Frict page.
func signUp(t *testing.T, username, pw string) (user, *browser, challenge) {
	t.Helper()
	b := newBrowser(t, "demo-enrollment", "")
	b.expect(b.do("GET", nil), "ak-stage-captcha")
	checkSignupForm(t, b.expect(b.do("POST", map[string]any{"component": "ak-stage-captcha", "token": turnstileTestToken}), "ak-stage-prompt"))
	signup := func(name, pass string) challenge {
		return b.do("POST", map[string]any{
			"component": "ak-stage-prompt", "username": name,
			"password": pass, "password_repeat": pass,
		})
	}
	for _, bad := range []struct{ name, pass, why string }{
		{"Admin", pw, "username policy"},
		{"akadmin", pw, "reserved username"},
	} {
		if c := signup(bad.name, bad.pass); c.Component != "ak-stage-prompt" || len(c.ResponseErrors) == 0 {
			t.Fatalf("%s: sign-up as %q went on: %s", bad.why, bad.name, c.raw)
		}
	}
	c := signup(username, pw)

	u, ok := findUser(t, strings.ToLower(username))
	if !ok || !u.IsActive {
		t.Fatalf("after sign-up: user found %v, active %v; want an active user", ok, u.IsActive)
	}
	return u, b, c
}

const uniqueCredentialsHint = "Use a username and password you don't use anywhere else. This is a demo, so there are no password rules. Obviously, don't do that in real life."

// aboutLine heads the sign-up form, and is the footer of other flow pages.
const aboutLine = `A public demo of Frict, push sign-in for Authentik. <a href="/about/">What is this?</a>`

// checkSignupForm: the sign-up form is the about line, the hint to pick a
// username and password used nowhere else, the username and the two passwords.
func checkSignupForm(t *testing.T, c challenge) {
	t.Helper()
	var keys []string
	for _, f := range c.Fields {
		keys = append(keys, f.FieldKey)
	}
	if !slices.Equal(keys, []string{"about", "unique_credentials", "username", "password", "password_repeat"}) ||
		c.Fields[0].Type != "static" || c.Fields[0].InitialValue != aboutLine ||
		c.Fields[1].Type != "static" || c.Fields[1].InitialValue != uniqueCredentialsHint {
		t.Fatalf("sign-up form: want static %q, static %q, username, password, password_repeat: %s", aboutLine, uniqueCredentialsHint, c.raw)
	}
}

// TestAboutPage: the about page opens without signing in and says what
// Frict is; /whoami still sends a visitor to sign in.
func TestAboutPage(t *testing.T) {
	client := &http.Client{Transport: env.tlsClient, Timeout: 30 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	get := func(path string) (*http.Response, string) {
		resp, err := client.Get(idpURL(path))
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(resp.Body)
		return resp, string(body)
	}
	const intro = "Imagine running your own version of Google Accounts or Apple ID"
	if resp, body := get("/about/"); resp.StatusCode != 200 || !strings.Contains(body, intro) {
		t.Fatalf("/about/ signed out: %d, want 200 with %q:\n%s", resp.StatusCode, intro, body)
	}
	if resp, body := get("/whoami"); resp.StatusCode != 302 || !strings.HasPrefix(resp.Header.Get("Location"), idpURL("/outpost.goauthentik.io/start")) {
		t.Fatalf("/whoami signed out: %d to %q, want 302 to sign-in:\n%s", resp.StatusCode, resp.Header.Get("Location"), body)
	}
}

// waitForFooter waits for the sign-in page to carry the about line in its
// footer: Authentik's server caches system settings, where
// scripts/settings.py sets it, for 30 s.
func waitForFooter(t *testing.T) {
	t.Helper()
	client := &http.Client{Transport: env.tlsClient, Timeout: 30 * time.Second}
	var body []byte
	for deadline := time.Now().Add(time.Minute); time.Now().Before(deadline); time.Sleep(2 * time.Second) {
		resp, err := client.Get(idpURL("/if/flow/default-authentication-flow/"))
		if err != nil {
			t.Fatal(err)
		}
		body, _ = io.ReadAll(resp.Body)
		resp.Body.Close()
		if strings.Contains(string(body), "What is this?") {
			return
		}
	}
	t.Fatalf("sign-in page has no about line in its footer after a minute:\n%s", body)
}

// TestAboutLine: in Chrome, the first sign-in screen has the about line in
// its footer and the sign-up form has it at the top, each a working link to
// /about/ (e2e/browser -screen about).
func TestAboutLine(t *testing.T) {
	waitForFooter(t)
	for _, tc := range []struct{ name, slug, placement string }{
		{"sign-in", "default-authentication-flow", "footer"},
		{"sign-up", "demo-enrollment", "top"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := newBrowser(t, tc.slug, "")
			if tc.placement == "top" {
				b.expect(b.do("GET", nil), "ak-stage-captcha")
				checkSignupForm(t, b.expect(b.do("POST", map[string]any{"component": "ak-stage-captcha", "token": turnstileTestToken}), "ak-stage-prompt"))
			}
			out, err := browserCheck(t, b, "/if/flow/"+tc.slug+"/", "about", "-placement", tc.placement).CombinedOutput()
			t.Logf("e2e/browser:\n%s", out)
			if err != nil {
				t.Fatalf("about line on %s in Chrome: %v", tc.name, err)
			}
		})
	}
}

// appLinks are the get-Frict page's links, in order: the Android testers'
// group, Google Play's opt-in, TestFlight.
var appLinks = []string{
	"https://groups.google.com/g/frict-testers",
	"https://play.google.com/apps/testing/app.frict.android",
	"https://testflight.apple.com/join/SZGZdw3s",
}

var hrefRE = regexp.MustCompile(`href="([^"]*)"`)

// getFrict checks that c is the page saying where to get the app, with exactly
// the app links, continues, and expects Frict enrollment next.
func getFrict(b *browser, c challenge) challenge {
	b.t.Helper()
	b.expect(c, "ak-stage-prompt")
	if len(c.Fields) != 1 {
		b.t.Fatalf("get-Frict page: %d fields, want 1: %s", len(c.Fields), c.raw)
	}
	var hrefs []string
	for _, m := range hrefRE.FindAllStringSubmatch(c.Fields[0].InitialValue, -1) {
		hrefs = append(hrefs, m[1])
	}
	if !slices.Equal(hrefs, appLinks) {
		b.t.Fatalf("get-Frict page links %q, want %q: %s", hrefs, appLinks, c.raw)
	}
	return b.expect(b.do("POST", map[string]any{"component": "ak-stage-prompt"}), "ak-stage-authenticator-duo")
}

// checkQRScreen opens the Duo setup challenge c of the flow slug in Chrome,
// with b's session, and runs e2e/browser's checks of what a visitor sees.
func checkQRScreen(t *testing.T, b *browser, c challenge, slug string) {
	t.Helper()
	b.expect(c, "ak-stage-authenticator-duo")
	cmd := browserCheck(t, b, "/if/flow/"+slug+"/", "qr", "-href", c.ActivationCode)
	out, err := cmd.CombinedOutput()
	t.Logf("e2e/browser:\n%s", out)
	if err != nil {
		t.Fatalf("QR screen in Chrome: %v", err)
	}
}

// signInInChrome continues b's sign-in, at the push, in Chrome: e2e/browser checks the push screen, approve approves
// the push Chrome sent, and Chrome reaches /whoami naming username.
func signInInChrome(t *testing.T, b *browser, username string, approve func() error) {
	t.Helper()
	cmd := browserCheck(t, b, "/if/flow/default-authentication-flow/?next=%2Fwhoami", "push", "-username", username)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	lines := bufio.NewScanner(stdout)
	for lines.Scan() {
		fmt.Fprintln(&out, lines.Text())
		if lines.Text() == "screen ok" {
			if err := approve(); err != nil {
				t.Error(err)
			}
		}
	}
	err = cmd.Wait()
	t.Logf("e2e/browser:\n%s%s", out.String(), stderr.String())
	if err != nil {
		t.Fatalf("sign-in push in Chrome: %v", err)
	}
}

// browserCheck is e2e/browser checking screen on the IdP's page path, with
// b's session cookies on its stdin.
func browserCheck(t *testing.T, b *browser, path, screen string, args ...string) *exec.Cmd {
	t.Helper()
	var cookies []map[string]string
	for _, k := range b.client.Jar.Cookies(&url.URL{Scheme: "https", Host: env.idpHost, Path: "/"}) {
		cookies = append(cookies, map[string]string{"name": k.Name, "value": k.Value})
	}
	raw, err := json.Marshal(cookies)
	if err != nil {
		t.Fatal(err)
	}
	args = append([]string{"-devtools", env.devtools, "-page", idpURL(path), "-screen", screen,
		"-screenshot", filepath.Join(env.screenshots, screen+"-screen.png")}, args...)
	cmd := exec.Command(env.browserCheck, args...)
	cmd.Stdin = bytes.NewReader(raw)
	return cmd
}

// enroll enrolls a new fake phone from a Duo setup challenge, against
// frict-server, and expects the push that confirms it next.
func enroll(t *testing.T, b *browser, c challenge) (*fakephone.Phone, fakephone.Activation, challenge) {
	t.Helper()
	act, err := fakephone.ParseActivation(c.ActivationCode)
	if err != nil {
		t.Fatalf("activation_code: %v; challenge %s", err, c.raw)
	}
	if act.Host != env.apiHost {
		t.Fatalf("activation host %q, want %q", act.Host, env.apiHost)
	}
	phone, err := fakephone.New()
	if err != nil {
		t.Fatal(err)
	}
	if status, body := phoneDo(t, func(now time.Time) (*http.Request, error) { return phone.EnrollRequest(act, now) }); status != 200 {
		t.Fatalf("phone enroll: %d %s", status, body)
	}
	c = b.expect(b.do("POST", map[string]any{"component": "ak-stage-authenticator-duo"}), "ak-stage-authenticator-validate")
	return phone, act, c
}

// push takes the Duo device a validation challenge offers (Authentik offers
// one per class: the user's first), has the phone answer its push with
// decision and reason, and returns the device and the flow's next challenge.
func push(t *testing.T, b *browser, c challenge, phone *fakephone.Phone, act fakephone.Activation, decision, reason string) (string, challenge) {
	t.Helper()
	uid := duoDevice(t, c)
	answered := make(chan error, 1)
	go func() { answered <- answer(t, phone, act, decision, reason) }()
	next := b.do("POST", map[string]any{"component": "ak-stage-authenticator-validate", "duo": json.RawMessage(uid)})
	if err := <-answered; err != nil {
		t.Fatal(err)
	}
	return uid, next
}

// duoDevice is the device of validation challenge c's Duo device challenge.
func duoDevice(t *testing.T, c challenge) string {
	t.Helper()
	for _, dc := range c.DeviceChallenges {
		if dc.DeviceClass == "duo" {
			return string(dc.DeviceUID)
		}
	}
	t.Fatalf("no duo device challenge: %s", c.raw)
	return ""
}

func expectWhoami(t *testing.T, b *browser, username string) {
	t.Helper()
	status, page := b.get(idpURL("/whoami"))
	if status != 200 || !strings.Contains(page, ">"+username+"<") {
		t.Fatalf("/whoami: %d, want 200 naming %s:\n%s", status, username, page)
	}
	if days := os.Getenv("DEMO_ACCOUNT_DAYS") + " days after you signed up"; !strings.Contains(page, days) {
		t.Fatalf("/whoami doesn't say %q:\n%s", days, page)
	}
}

// TestVisitor: a visitor signs up with a short, leaked password, is told where to get Frict,
// sees the QR screen in Frict's words in Chrome, enrolls the fake phone and is signed in once it
// approves a push. They sign in again in Chrome, which shows the pending push in Frict's words,
// and again with a push, enroll a second phone from user settings, which ends with a push too,
// open the demo application, are refused an application with no bindings, and are deleted once
// the account expires.
func TestVisitor(t *testing.T) {
	username := "visitor-" + env.suffix
	pw := "1234"

	signedUp := time.Now()
	u, b, c := signUp(t, username, pw)
	checkExpiry(t, u, signedUp)

	c = getFrict(b, c)
	checkQRScreen(t, b, c, "demo-enrollment")
	phone, act, c := enroll(t, b, c)
	_, c = push(t, b, c, phone, act, "approve", "")
	b.expect(c, "xak-flow-redirect")
	expectWhoami(t, b, username)

	// Sign-in with password, and the push in Chrome. Signing in gives Chrome
	// a new session cookie, which b doesn't see.
	b = newBrowser(t, "default-authentication-flow", "next=/")
	b.expect(passwordStep(b, username, pw), "ak-stage-authenticator-validate")
	signInInChrome(t, b, username, func() error { return answer(t, phone, act, "approve", "") })

	// Sign-in with password and push.
	b = newBrowser(t, "default-authentication-flow", "next=/")
	c = b.expect(passwordStep(b, username, pw), "ak-stage-authenticator-validate")
	first, c := push(t, b, c, phone, act, "approve", "")
	b.expect(c, "xak-flow-redirect")
	expectWhoami(t, b, username)

	// User settings: enrolling a second phone ends with a push, to the first
	// phone, the device Authentik offers.
	b.start("frict-setup", "")
	_, _, c = enroll(t, b, getFrict(b, b.do("GET", nil)))
	uid, c := push(t, b, c, phone, act, "approve", "")
	if uid != first {
		t.Fatalf("settings enrollment pushed to device %s, want the first phone's %s", uid, first)
	}
	b.expect(c, "xak-flow-redirect")

	expectUnboundAppRefused(t, b)
	expectDeleted(t, username, signedUp)
}

// TestDeniedPushLeavesSignedOut: a sign-up whose first push is denied stays
// at the push and is not signed in.
func TestDeniedPushLeavesSignedOut(t *testing.T) {
	username := "denied-" + env.suffix
	_, b, c := signUp(t, username, password())

	phone, act, c := enroll(t, b, getFrict(b, c))
	_, c = push(t, b, c, phone, act, "deny", "cancel")
	b.expect(c, "ak-stage-authenticator-validate")
	if status, page := b.get(idpURL("/whoami")); status == 200 {
		t.Fatalf("/whoami after a denied push: 200, want a sign-in page:\n%s", page)
	}
}

// TestSignInWithoutFrict: a visitor who leaves sign-up before enrolling
// Frict enrolls at their next sign-in, approves a push and is signed in.
func TestSignInWithoutFrict(t *testing.T) {
	username := "noapp-" + env.suffix
	pw := password()
	signUp(t, username, pw)

	b := newBrowser(t, "default-authentication-flow", "next=/")
	phone, act, c := enroll(t, b, getFrict(b, passwordStep(b, username, pw)))
	_, c = push(t, b, c, phone, act, "approve", "")
	b.expect(c, "xak-flow-redirect")
	expectWhoami(t, b, username)
}

func passwordStep(b *browser, username, pw string) challenge {
	b.t.Helper()
	c := b.expect(b.do("GET", nil), "ak-stage-identification")
	if want := "Welcome to the Frict demo"; c.FlowInfo.Title != want {
		b.t.Fatalf("sign-in title %q, want %q", c.FlowInfo.Title, want)
	}
	b.expect(b.do("POST", map[string]any{"component": "ak-stage-identification", "uid_field": username}), "ak-stage-password")
	return b.do("POST", map[string]any{"component": "ak-stage-password", "password": pw})
}

func checkExpiry(t *testing.T, u user, signedUp time.Time) {
	t.Helper()
	if u.Attributes["goauthentik.io/user/generated"] != true {
		t.Errorf("goauthentik.io/user/generated = %v, want true; attributes %v", u.Attributes["goauthentik.io/user/generated"], u.Attributes)
	}
	expires, _ := u.Attributes["goauthentik.io/user/expires"].(float64)
	want := signedUp.Add(time.Duration(env.accountDays * float64(24*time.Hour)))
	if d := time.Unix(int64(expires), 0).Sub(want); d < -time.Minute || d > time.Minute {
		t.Errorf("goauthentik.io/user/expires = %v, want about %d (DEMO_ACCOUNT_DAYS=%v after sign-up)", expires, want.Unix(), env.accountDays)
	}
}

// phoneDo sends a request the fake phone signs at the current time to the
// API host through nginx.
func phoneDo(t *testing.T, sign func(time.Time) (*http.Request, error)) (int, string) {
	t.Helper()
	req, err := sign(time.Now())
	if err != nil {
		t.Fatal(err)
	}
	resp, err := (&http.Client{Transport: env.tlsClient, Timeout: 30 * time.Second}).Do(req)
	if err != nil {
		return 0, err.Error()
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, strings.TrimSpace(string(body))
}

// answer waits for the account's push and answers it.
func answer(t *testing.T, phone *fakephone.Phone, act fakephone.Activation, decision, reason string) error {
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		status, body := phoneDo(t, func(now time.Time) (*http.Request, error) { return phone.PendingRequest(act, now) })
		if status != 200 {
			return fmt.Errorf("pending: %d %s", status, body)
		}
		var p fakephone.Pending
		if err := json.Unmarshal([]byte(body), &p); err != nil {
			return err
		}
		if len(p.ChallengeIDs) > 0 {
			id := p.ChallengeIDs[0]
			status, body = phoneDo(t, func(now time.Time) (*http.Request, error) {
				return phone.AnswerRequest(act, id, decision, reason, now)
			})
			if status != 200 {
				return fmt.Errorf("%s: %d %s", decision, status, body)
			}
			return nil
		}
		time.Sleep(500 * time.Millisecond)
	}
	return fmt.Errorf("no push for %s within 30 s", act.UserID)
}

// expectUnboundAppRefused: an OAuth2 application with no bindings shows the
// signed-in visitor Authentik's access-denied page and issues no code.
func expectUnboundAppRefused(t *testing.T, b *browser) {
	t.Helper()
	flow := func(slug string) string {
		var f struct{ PK string }
		if err := admin("GET", "/api/v3/flows/instances/"+slug+"/", nil, &f); err != nil {
			t.Fatal(err)
		}
		return f.PK
	}
	clientID := "unbound-" + env.suffix
	var prov struct{ PK int }
	if err := admin("POST", "/api/v3/providers/oauth2/", map[string]any{
		"name": clientID, "client_id": clientID, "client_type": "confidential", "grant_types": []string{"authorization_code"},
		"authorization_flow": flow("default-provider-authorization-implicit-consent"),
		"invalidation_flow":  flow("default-provider-invalidation-flow"),
		"redirect_uris":      []map[string]string{{"matching_mode": "strict", "url": "https://example.org/cb"}},
	}, &prov); err != nil {
		t.Fatal(err)
	}
	if err := admin("POST", "/api/v3/core/applications/", map[string]any{"name": clientID, "slug": clientID, "provider": prov.PK}, nil); err != nil {
		t.Fatal(err)
	}
	q := url.Values{"client_id": {clientID}, "response_type": {"code"}, "redirect_uri": {"https://example.org/cb"}, "scope": {"openid"}, "state": {"x"}}
	req, err := http.NewRequest("GET", idpURL("/application/o/authorize/?"+q.Encode()), nil)
	if err != nil {
		t.Fatal(err)
	}
	client := *b.client
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode == 200 && strings.Contains(string(body), "Request has been denied.") {
		return
	}
	loc, _ := resp.Request.URL.Parse(resp.Header.Get("Location"))
	if loc != nil && strings.HasPrefix(loc.Path, "/if/flow/") {
		b.start(strings.TrimSuffix(strings.TrimPrefix(loc.Path, "/if/flow/"), "/"), loc.RawQuery)
		if c := b.do("GET", nil); strings.Contains(c.To, "code=") {
			t.Fatalf("application %s with no bindings issued a code to a signed-up user: %s", clientID, c.To)
		} else {
			t.Fatalf("application %s with no bindings ran its authorization flow: %s", clientID, c.raw)
		}
	}
	t.Fatalf("authorize %s: %d %s, want Authentik's access-denied page", clientID, resp.StatusCode, resp.Header.Get("Location"))
}

// expectDeleted waits for Authentik's clean_temporary_users task, scheduled
// at minutes 9-59/5 (up to 10 minutes apart), to delete the user after it
// expires.
func expectDeleted(t *testing.T, username string, signedUp time.Time) {
	t.Helper()
	expires := signedUp.Add(time.Duration(env.accountDays * float64(24*time.Hour)))
	deadline := expires.Add(11 * time.Minute)
	for time.Now().Before(deadline) {
		if _, ok := findUser(t, username); !ok {
			t.Logf("%s deleted %s after it expired", username, time.Since(expires).Round(time.Second))
			return
		}
		time.Sleep(10 * time.Second)
	}
	t.Fatalf("%s still exists 11 minutes after it should have expired", username)
}
