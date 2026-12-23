// Command browser checks what a visitor sees on a Frict screen, an Authentik
// Duo stage with the brand CSS from blueprints/frict-demo.yaml: the Frict
// wording and no "Duo" anywhere on the page.
//
//	-screen qr: the Duo setup stage; also the activation link (-href), with
//	its href, focusable.
//	-screen push: the sign-in push, while it is pending; then, after printing
//	"screen ok", waits for the flow to reach /whoami naming -username.
//	-screen stage: no check; an admin's view of the Duo stage -stage in the
//	admin interface, for -screenshot.
//	-screen about: the line linking to the about page, at desktop and phone
//	widths, light and dark (-placement top or footer); see runAbout. Writes
//	-screenshot's name with each variant added.
//
// Usage: browser -devtools URL -page URL -screen qr|push|stage|about [-href CODE] [-username NAME] [-stage NAME] [-placement top|footer] [-screenshot FILE] < cookies.json
//
// cookies.json is [{"name": ..., "value": ...}] for the page's host: a session
// whose flow is at that stage. demo_test.go runs it.
package main

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/chromedp/cdproto/accessibility"
	"github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/cdproto/network"
	"github.com/chromedp/chromedp"
	"github.com/chromedp/chromedp/remote"
)

// A screen is a stage's custom element, ready once its shadow root holds
// ready, and the text it must show.
type screen struct {
	tag, ready string
	want       []string
}

var screens = map[string]screen{
	"qr":   {"ak-stage-authenticator-duo", "form", []string{"Open Frict, tap \"Add an account\" if shown, then \"Scan QR code\", and scan this code. If you're seeing this screen on your phone, tap below to open Frict:\nIn a private tab? Allow your browser to open Frict.", "Open in Frict"}},
	"push": {"ak-stage-authenticator-validate-duo", "ak-empty-state[loading]", []string{"Sending you a Frict push to validate that notifications work..."}},
}

const wantLink = "Open in Frict"

//go:embed screen.js
var screenJS string

// seen is what screen.js reports: the text a visitor sees on the page, in
// order, and the link with the given href.
type seen struct {
	Texts []string `json:"texts"`
	Link  *struct {
		Text      string `json:"text"`
		Rendered  bool   `json:"rendered"`
		Focusable bool   `json:"focusable"`
	} `json:"link"`
}

type options struct {
	devtools, page, href, username, stage, shot string
	screen                                      screen
}

func main() {
	var o options
	flag.StringVar(&o.devtools, "devtools", "", "Chrome DevTools HTTP endpoint")
	flag.StringVar(&o.page, "page", "", "flow page to open")
	name := flag.String("screen", "", "qr, push or stage")
	flag.StringVar(&o.href, "href", "", "qr: activation link's expected href")
	flag.StringVar(&o.username, "username", "", "push: user /whoami names once the push is approved")
	flag.StringVar(&o.stage, "stage", "", "stage: name of the Duo stage to show")
	flag.StringVar(&o.shot, "screenshot", "", "write a PNG of the page here")
	placement := flag.String("placement", "", "about: where the about line is, top or footer")
	flag.Parse()
	s, ok := screens[*name]
	o.screen = s
	if o.devtools == "" || o.page == "" || !ok && *name != "stage" && *name != "about" ||
		(*name == "about") != (*placement == "top" || *placement == "footer") || *name == "about" && o.shot == "" ||
		(*name == "qr") != (o.href != "") ||
		(*name == "push") != (o.username != "") || (*name == "stage") != (o.stage != "" && o.shot != "") {
		flag.Usage()
		os.Exit(2)
	}
	var cookies []struct{ Name, Value string }
	if err := json.NewDecoder(os.Stdin).Decode(&cookies); err != nil {
		fmt.Fprintln(os.Stderr, "cookies on stdin:", err)
		os.Exit(2)
	}
	var err error
	if *name == "about" {
		err = runAbout(o, *placement, cookies)
	} else {
		err = run(o, cookies)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "FAIL:", err)
		os.Exit(1)
	}
}

func run(o options, cookies []struct{ Name, Value string }) error {
	width, height := int64(500), int64(900)
	if o.stage != "" {
		width, height = 1280, 1000
	}
	ctx, cancelAlloc := remote.NewAllocator(context.Background(), o.devtools)
	defer cancelAlloc()
	ctx, cancelTab := chromedp.NewContext(ctx)
	defer cancelTab()
	if err := chromedp.Do(ctx); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()

	u, err := url.Parse(o.page)
	if err != nil {
		return err
	}
	setCookies := chromedp.Func(func(ctx context.Context, t *chromedp.Target) error {
		for _, c := range cookies {
			p := network.SetCookieParams{Name: c.Name, Value: c.Value, URL: u.Scheme + "://" + u.Host + "/"}
			if _, err := cdp.Call(ctx, t, network.SetCookie, p); err != nil {
				return fmt.Errorf("cookie %s: %w", c.Name, err)
			}
		}
		return nil
	})
	if err := chromedp.Do(ctx, setCookies, chromedp.EmulateViewport(width, height, chromedp.EmulateScale(2)), chromedp.Navigate(o.page)); err != nil {
		return err
	}
	if o.stage != "" {
		return stageScreenshot(ctx, o.stage, o.shot)
	}

	// The flow executor renders the stage after its API call; screen.js
	// returns null until the stage is ready.
	var s *seen
	script := fmt.Sprintf("(%s)(%q, %q, %q)", screenJS, o.screen.tag, o.screen.ready, o.href)
	for deadline := time.Now().Add(time.Minute); s == nil; {
		if time.Now().After(deadline) {
			return fmt.Errorf("no %s with %s on the page within a minute", o.screen.tag, o.screen.ready)
		}
		time.Sleep(time.Second)
		if s, err = chromedp.Run(ctx, chromedp.Evaluate[*seen](script)); err != nil {
			return err
		}
	}
	if o.shot != "" {
		if err := screenshot(ctx, o.shot); err != nil {
			return err
		}
	}
	fmt.Printf("visible text: %q\n", s.Texts)
	printAccessibleNames(ctx)

	if err := problems(o, s); err != nil {
		return err
	}
	fmt.Println("screen ok")
	if o.username != "" {
		return waitSignedIn(ctx, o.username)
	}
	return nil
}

func screenshot(ctx context.Context, file string) error {
	png, err := chromedp.Run(ctx, chromedp.FullScreenshot(100))
	if err != nil {
		return err
	}
	return os.WriteFile(file, png, 0o644)
}

//go:embed stage.js
var stageJS string

// stageScreenshot opens the edit form of the stage named name from the
// admin interface's stage list on the page, and writes a PNG of it to file
// once the form shows the stage's API hostname.
func stageScreenshot(ctx context.Context, name, file string) error {
	script := fmt.Sprintf("(%s)(%q)", stageJS, name)
	var state string
	for deadline := time.Now().Add(time.Minute); state != "ready"; {
		if time.Now().After(deadline) {
			return fmt.Errorf("no edit form of stage %s within a minute; last state %q", name, state)
		}
		time.Sleep(time.Second)
		var err error
		if state, err = chromedp.Run(ctx, chromedp.Evaluate[string](script)); err != nil {
			return err
		}
	}
	// The modal fades in.
	time.Sleep(time.Second)
	png, err := chromedp.Run(ctx, chromedp.CaptureScreenshot())
	if err != nil {
		return err
	}
	return os.WriteFile(file, png, 0o644)
}

func problems(o options, s *seen) error {
	var p []string
	duo := regexp.MustCompile(`(?i)duo`)
	for _, t := range s.Texts {
		if duo.MatchString(t) {
			p = append(p, fmt.Sprintf("visible: %q", t))
		}
	}
	for _, w := range o.screen.want {
		if !slices.ContainsFunc(s.Texts, func(t string) bool { return strings.Contains(t, w) }) {
			p = append(p, fmt.Sprintf("not visible: %q", w))
		}
	}
	if o.href != "" {
		switch {
		case s.Link == nil:
			p = append(p, "no link with href "+o.href)
		case !s.Link.Rendered || !s.Link.Focusable:
			p = append(p, fmt.Sprintf("activation link rendered %v, focusable %v", s.Link.Rendered, s.Link.Focusable))
		case s.Link.Text != wantLink:
			p = append(p, fmt.Sprintf("activation link reads %q, want %q", s.Link.Text, wantLink))
		}
	}
	if p != nil {
		return errors.New(strings.Join(p, "; "))
	}
	return nil
}

// waitSignedIn waits for the tab to show /whoami naming username: the flow
// went on once the push was approved.
func waitSignedIn(ctx context.Context, username string) error {
	const js = `location.pathname + "\n" + (document.getElementById("username")?.textContent ?? "")`
	var last string
	for deadline := time.Now().Add(2 * time.Minute); time.Now().Before(deadline); time.Sleep(time.Second) {
		got, err := chromedp.Run(ctx, chromedp.Evaluate[string](js))
		if err != nil {
			continue // navigating
		}
		last = got
		if got == "/whoami\n"+username {
			fmt.Println("signed in: /whoami names", username)
			return nil
		}
	}
	return fmt.Errorf("no /whoami naming %s within two minutes; last saw %q", username, last)
}

// printAccessibleNames prints the accessible names of the page's links,
// images and status regions, and any that say Duo: what a screen reader
// announces, which brand CSS does not fully control.
func printAccessibleNames(ctx context.Context) {
	tree, err := chromedp.Run(ctx, func(ctx context.Context, t *chromedp.Target) (accessibility.GetFullAXTreeResult, error) {
		return cdp.Call(ctx, t, accessibility.GetFullAXTree, accessibility.GetFullAXTreeParams{})
	})
	if err != nil {
		fmt.Println("accessibility tree:", err)
		return
	}
	duo := regexp.MustCompile(`(?i)duo`)
	for _, n := range tree.Nodes {
		if n.Role == nil || n.Name == nil || n.Ignored {
			continue
		}
		role, name := strings.Trim(string(n.Role.Value), `"`), string(n.Name.Value)
		if slices.Contains([]string{"link", "image", "status"}, role) || duo.MatchString(name) {
			fmt.Printf("%s accessible name: %s\n", role, name)
		}
	}
}
