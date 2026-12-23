package main

import (
	"context"
	_ "embed"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/cdproto/emulation"
	"github.com/chromedp/cdproto/network"
	"github.com/chromedp/chromedp"
	"github.com/chromedp/chromedp/remote"
)

//go:embed about.js
var aboutJS string

// aboutLine is the about line's text: a sentence and the link to /about/.
const aboutLine = "A public demo of Frict, push sign-in for Authentik. What is this?"

type rect struct{ Top, Bottom, Left, Right float64 }

func (r *rect) String() string {
	if r == nil {
		return "none"
	}
	return fmt.Sprintf("{top %.0f bottom %.0f left %.0f right %.0f}", r.Top, r.Bottom, r.Left, r.Right)
}

// aboutSeen is what about.js reports.
type aboutSeen struct {
	Links          int
	Text, Line     string
	Href           string
	Link           *rect
	Center         struct{ X, Y float64 }
	OnTop, Focused bool
	Title, Control *rect
	Main           *rect
	Overlaps       []string
	Contrast       *contrast
	Trace          []string
}

// contrast is the WCAG contrast ratio of the line's text and of its link.
type contrast struct{ Text, Link float64 }

func (c *contrast) String() string {
	if c == nil {
		return "unknown"
	}
	return fmt.Sprintf("{text %.2f link %.2f}", c.Text, c.Link)
}

type viewport struct {
	name          string
	width, height int64
}

var viewports = []viewport{{"desktop", 1280, 900}, {"phone", 390, 844}}

// runAbout checks the about line on o.page at each viewport, light and dark:
// one visible link to /about/ on the line, uncovered, focusable, overlapping
// no other text or control, legible (WCAG AA contrast), placed as placement says (top: below the title, above the stage's first control;
// footer: below the card), and that clicking it opens the about page.
func runAbout(o options, placement string, cookies []struct{ Name, Value string }) error {
	ctx, cancelAlloc := remote.NewAllocator(context.Background(), o.devtools)
	defer cancelAlloc()
	ctx, cancelTab := chromedp.NewContext(ctx, chromedp.WithNewBrowserContext())
	defer cancelTab()
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	u, err := url.Parse(o.page)
	if err != nil {
		return err
	}
	if err := chromedp.Do(ctx, chromedp.Func(func(ctx context.Context, t *chromedp.Target) error {
		for _, c := range cookies {
			p := network.SetCookieParams{Name: c.Name, Value: c.Value, URL: u.Scheme + "://" + u.Host + "/"}
			if _, err := cdp.Call(ctx, t, network.SetCookie, p); err != nil {
				return fmt.Errorf("cookie %s: %w", c.Name, err)
			}
		}
		return nil
	})); err != nil {
		return err
	}
	for _, v := range viewports {
		for _, scheme := range []string{"light", "dark"} {
			name := fmt.Sprintf("%s %s %s", placement, v.name, scheme)
			shot := strings.TrimSuffix(o.shot, ".png") + "-" + strings.ReplaceAll(name, " ", "-") + ".png"
			if err := checkAbout(ctx, o.page, placement, v, scheme, shot, u.Scheme+"://"+u.Host+"/about/"); err != nil {
				return fmt.Errorf("%s: %w", name, err)
			}
			fmt.Printf("about line ok: %s\n", name)
		}
	}
	return nil
}

func checkAbout(ctx context.Context, page, placement string, v viewport, scheme, shot, aboutURL string) error {
	media := chromedp.Func(func(ctx context.Context, t *chromedp.Target) error {
		p := emulation.SetEmulatedMediaParams{Features: []*emulation.MediaFeature{{Name: "prefers-color-scheme", Value: scheme}}}
		_, err := cdp.Call(ctx, t, emulation.SetEmulatedMedia, p)
		return err
	})
	if err := chromedp.Do(ctx, media, chromedp.EmulateViewport(v.width, v.height, chromedp.EmulateScale(2)), chromedp.Navigate(page)); err != nil {
		return err
	}
	var s *aboutSeen
	script := fmt.Sprintf("(%s)(%q)", aboutJS, placement)
	for deadline := time.Now().Add(time.Minute); s == nil || s.Links == 0; {
		if time.Now().After(deadline) {
			return fmt.Errorf("no stage form with a visible link to /about/ within a minute: %+v", s)
		}
		time.Sleep(time.Second)
		var err error
		if s, err = chromedp.Run(ctx, chromedp.Evaluate[*aboutSeen](script)); err != nil {
			return err
		}
	}
	// A full-page screenshot resets the scroll about.js set, so the boxes are
	// measured again after it.
	if err := screenshot(ctx, shot); err != nil {
		return err
	}
	s, err := chromedp.Run(ctx, chromedp.Evaluate[*aboutSeen](script))
	if err != nil {
		return err
	}
	if s == nil {
		return fmt.Errorf("the stage's form went away after the screenshot")
	}
	fmt.Printf("about line: %+v\n", *s)
	switch {
	case s.Links != 1:
		return fmt.Errorf("%d visible links to /about/, want 1", s.Links)
	case s.Text != "What is this?" || s.Line != aboutLine:
		return fmt.Errorf("link %q on line %q, want \"What is this?\" on %q", s.Text, s.Line, aboutLine)
	case s.Href != aboutURL:
		return fmt.Errorf("link goes to %s, want %s", s.Href, aboutURL)
	case !s.OnTop:
		return fmt.Errorf("something covers the link at %+v", s.Center)
	case !s.Focused:
		return fmt.Errorf("the link doesn't take focus")
	case len(s.Overlaps) > 0:
		return fmt.Errorf("the line overlaps %q", s.Overlaps)
	case s.Contrast == nil:
		return fmt.Errorf("no opaque background behind the line; from the line up: %q", s.Trace)
	case s.Contrast.Text < 4.5 || s.Contrast.Link < 4.5:
		return fmt.Errorf("contrast %v, want at least 4.5 for the text and the link", s.Contrast)
	}
	switch placement {
	case "top":
		if s.Title == nil || s.Control == nil || s.Link.Top < s.Title.Bottom || s.Link.Bottom > s.Control.Top {
			return fmt.Errorf("link %+v not between the title %+v and the first control %+v", s.Link, s.Title, s.Control)
		}
	case "footer":
		if s.Main == nil || s.Link.Top < s.Main.Bottom {
			return fmt.Errorf("link %+v not below the card %+v", s.Link, s.Main)
		}
	}

	if err := chromedp.Do(ctx, chromedp.MouseClickXY(s.Center.X, s.Center.Y)); err != nil {
		return err
	}
	var last string
	for deadline := time.Now().Add(30 * time.Second); ; {
		got, err := chromedp.Run(ctx, chromedp.Evaluate[string](`location.href + "\n" + (document.querySelector("h1")?.textContent ?? "")`))
		if err != nil {
			return err
		}
		if got == aboutURL+"\nWhat is Frict?" {
			return nil
		}
		last = got
		if time.Now().After(deadline) {
			return fmt.Errorf("clicking the link didn't open the about page within 30 s; last saw %q", last)
		}
		time.Sleep(500 * time.Millisecond)
	}
}
