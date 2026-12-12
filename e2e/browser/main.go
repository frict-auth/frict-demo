// Command browser checks what a visitor sees on the Frict QR screen, Authentik's
// Duo setup stage with the brand CSS from blueprints/frict-demo.yaml: the Frict
// wording, no "Duo", and the activation link with its href, focusable.
//
// Usage: browser -devtools URL -page URL -href ACTIVATION_CODE [-screenshot FILE] < cookies.json
//
// cookies.json is [{"name": ..., "value": ...}] for the page's host: a session
// whose flow is at the Duo setup stage. demo_test.go runs it.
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

var want = []string{"On this phone? Tap below to open Frict:", "Open in Frict"}

const wantLink = "Open in Frict"

//go:embed screen.js
var screenJS string

// screen is what screen.js reports: the text a visitor sees, in page order,
// and the activation link.
type screen struct {
	Texts []string `json:"texts"`
	Link  *struct {
		Text      string `json:"text"`
		Rendered  bool   `json:"rendered"`
		Focusable bool   `json:"focusable"`
	} `json:"link"`
}

func main() {
	devtools := flag.String("devtools", "", "Chrome DevTools HTTP endpoint")
	page := flag.String("page", "", "flow page to open")
	href := flag.String("href", "", "activation link's expected href")
	shot := flag.String("screenshot", "", "write a PNG of the page here")
	flag.Parse()
	if *devtools == "" || *page == "" || *href == "" {
		flag.Usage()
		os.Exit(2)
	}
	var cookies []struct{ Name, Value string }
	if err := json.NewDecoder(os.Stdin).Decode(&cookies); err != nil {
		fmt.Fprintln(os.Stderr, "cookies on stdin:", err)
		os.Exit(2)
	}
	if err := run(*devtools, *page, *href, *shot, cookies); err != nil {
		fmt.Fprintln(os.Stderr, "FAIL:", err)
		os.Exit(1)
	}
	fmt.Println("ok: Frict wording, no Duo, activation link focusable with its href")
}

func run(devtools, page, href, shot string, cookies []struct{ Name, Value string }) error {
	ctx, cancelAlloc := remote.NewAllocator(context.Background(), devtools)
	defer cancelAlloc()
	ctx, cancelTab := chromedp.NewContext(ctx)
	defer cancelTab()
	if err := chromedp.Do(ctx); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()

	u, err := url.Parse(page)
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
	if err := chromedp.Do(ctx, setCookies, chromedp.EmulateViewport(500, 900), chromedp.Navigate(page)); err != nil {
		return err
	}

	// The flow executor renders the stage after its API call; screen.js
	// returns null until the stage's form is there.
	var s *screen
	for deadline := time.Now().Add(time.Minute); s == nil; {
		if time.Now().After(deadline) {
			return errors.New("no ak-stage-authenticator-duo with a form on the page within a minute")
		}
		time.Sleep(time.Second)
		if s, err = chromedp.Run(ctx, chromedp.Evaluate[*screen](fmt.Sprintf("(%s)(%q)", screenJS, href))); err != nil {
			return err
		}
	}
	if shot != "" {
		png, err := chromedp.Run(ctx, chromedp.FullScreenshot(100))
		if err != nil {
			return err
		}
		if err := os.WriteFile(shot, png, 0o644); err != nil {
			return err
		}
	}
	fmt.Printf("visible text: %q\n", s.Texts)
	printLinkNames(ctx)

	var problems []string
	duo := regexp.MustCompile(`(?i)duo`)
	for _, t := range s.Texts {
		if duo.MatchString(t) {
			problems = append(problems, fmt.Sprintf("visible: %q", t))
		}
	}
	for _, w := range want {
		if !slices.ContainsFunc(s.Texts, func(t string) bool { return strings.Contains(t, w) }) {
			problems = append(problems, fmt.Sprintf("not visible: %q", w))
		}
	}
	switch {
	case s.Link == nil:
		problems = append(problems, "no link with href "+href)
	case !s.Link.Rendered || !s.Link.Focusable:
		problems = append(problems, fmt.Sprintf("activation link rendered %v, focusable %v", s.Link.Rendered, s.Link.Focusable))
	case s.Link.Text != wantLink:
		problems = append(problems, fmt.Sprintf("activation link reads %q, want %q", s.Link.Text, wantLink))
	}
	if problems != nil {
		return errors.New(strings.Join(problems, "; "))
	}
	return nil
}

// printLinkNames prints the accessible names of the page's links and images:
// what a screen reader announces, which brand CSS does not fully control.
func printLinkNames(ctx context.Context) {
	tree, err := chromedp.Run(ctx, func(ctx context.Context, t *chromedp.Target) (accessibility.GetFullAXTreeResult, error) {
		return cdp.Call(ctx, t, accessibility.GetFullAXTree, accessibility.GetFullAXTreeParams{})
	})
	if err != nil {
		fmt.Println("accessibility tree:", err)
		return
	}
	for _, n := range tree.Nodes {
		if n.Role != nil && n.Name != nil && slices.Contains([]string{`"link"`, `"image"`}, string(n.Role.Value)) {
			fmt.Printf("%s accessible name: %s\n", n.Role.Value, n.Name.Value)
		}
	}
}
