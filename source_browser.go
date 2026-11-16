package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"golang.org/x/net/html"
)

// Only an explicit VerifySource action opens a browser. Background mirror
// checks never open windows or try to complete an interactive challenge.
var sourceBrowsers = struct {
	sync.Mutex
	bySite map[string]*sourceBrowser
}{bySite: map[string]*sourceBrowser{}}

type sourceBrowser struct {
	win      *mygo.Window
	gate     chan struct{}
	closed   chan struct{}
	verified bool // guarded by sourceBrowsers
}

func sourceBrowserFor(site string) *sourceBrowser {
	var browser *sourceBrowser
	mygo.RunOnMain(func() {
		sourceBrowsers.Lock()
		browser = sourceBrowsers.bySite[site]
		sourceBrowsers.Unlock()
		if browser != nil {
			return
		}
		browser = &sourceBrowser{
			win: mygo.NewWindow(mygo.WindowOptions{
				Title: "Verify streaming source", Width: 900, Height: 700,
				Hidden: true, URL: "about:blank",
				Page: mygo.PageOptions{UserAgent: userAgent, Untrusted: true},
			}),
			gate: make(chan struct{}, 1), closed: make(chan struct{}),
		}
		browser.gate <- struct{}{}
		sourceBrowsers.Lock()
		sourceBrowsers.bySite[site] = browser
		sourceBrowsers.Unlock()
		browser.win.OnClosed(func() {
			sourceBrowsers.Lock()
			for origin, b := range sourceBrowsers.bySite {
				if b == browser {
					delete(sourceBrowsers.bySite, origin)
				}
			}
			sourceBrowsers.Unlock()
			close(browser.closed)
		})
		page := browser.win.Page()
		page.SetWindowOpenHandler(func(mygo.WindowOpenRequest) *mygo.WindowOptions { return nil })
		siteURL, _ := url.Parse(site)
		page.OnWillNavigate(func(e *mygo.NavigateEvent) {
			if !allowedNavigation(siteURL, "/nba-streams/", e.URL) {
				e.PreventDefault()
			}
		})
	})
	return browser
}

func (b *sourceBrowser) acquire(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-b.closed:
		return errors.New("source verification window was closed")
	case <-b.gate:
		return nil
	}
}

func verifySource(ctx context.Context, site string) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	b := sourceBrowserFor(site)
	if b == nil {
		return "", errors.New("couldn't open the source verification window")
	}
	if err := b.acquire(ctx); err != nil {
		return "", err
	}
	defer func() { b.gate <- struct{}{} }()
	sourceBrowsers.Lock()
	b.verified = false
	sourceBrowsers.Unlock()
	complete := false
	defer func() {
		if !complete {
			b.win.Destroy()
		}
	}()
	b.win.Show()
	b.win.Focus()
	if err := b.win.Page().LoadURL(site + "/nba-streams/"); err != nil {
		return "", err
	}
	tick := time.NewTicker(750 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			if errors.Is(ctx.Err(), context.DeadlineExceeded) {
				return "", errors.New("source verification timed out; retry and complete the verification in the window")
			}
			return "", ctx.Err()
		case <-b.closed:
			return "", errors.New("source verification was cancelled")
		case <-tick.C:
			value, err := b.win.Page().EvalContext(ctx, `JSON.stringify({url: location.href, html: document.documentElement.outerHTML})`)
			if err != nil {
				continue // Navigating between the challenge and the source.
			}
			_, origin, err := browserGames(value)
			if err != nil {
				continue
			}
			sourceBrowsers.Lock()
			b.verified = true
			sourceBrowsers.bySite[origin] = b
			sourceBrowsers.Unlock()
			b.win.Hide()
			complete = true
			return origin, nil
		}
	}
}

// Read through the verified browser rather than copying its cookies to the
// Go HTTP client: clearance can depend on the browser's transport as well.
func fetchVerifiedGames(ctx context.Context, site string) ([]Game, string, bool, error) {
	sourceBrowsers.Lock()
	b := sourceBrowsers.bySite[site]
	ready := b != nil && b.verified
	sourceBrowsers.Unlock()
	if !ready {
		return nil, "", false, nil
	}
	if err := b.acquire(ctx); err != nil {
		return nil, site, true, err
	}
	defer func() { b.gate <- struct{}{} }()
	value, err := b.win.Page().EvalContext(ctx, `fetch(new URL('/nba-streams/', location.href)).then(async r => JSON.stringify({url: r.url, status: r.status, challenge: r.headers.get('cf-mitigated') === 'challenge', html: await r.text()}))`)
	if err != nil {
		return nil, site, true, err
	}
	games, origin, err := browserGames(value)
	if needsVerification(err) {
		sourceBrowsers.Lock()
		b.verified = false
		sourceBrowsers.Unlock()
	}
	return games, origin, true, err
}

func browserGames(value any) ([]Game, string, error) {
	raw, ok := value.(string)
	if !ok || len(raw) > 8<<20 {
		return nil, "", errors.New("couldn't read the source page")
	}
	var response struct {
		URL       string `json:"url"`
		HTML      string `json:"html"`
		Status    int    `json:"status"`
		Challenge bool   `json:"challenge"`
	}
	if err := json.Unmarshal([]byte(raw), &response); err != nil {
		return nil, "", err
	}
	final, err := url.Parse(response.URL)
	if err != nil || final.Host == "" || (final.Scheme != "https" && final.Scheme != "http") {
		return nil, "", errors.New("the source page is still loading")
	}
	origin := final.Scheme + "://" + final.Host
	if response.Challenge || (response.Status != 0 && response.Status != http.StatusOK) {
		return nil, origin, &SourceError{
			Host: final.Host, Status: fmt.Sprintf("%d %s", response.Status, http.StatusText(response.Status)),
			NeedsVerification: response.Challenge,
		}
	}
	doc, err := html.Parse(strings.NewReader(response.HTML))
	if err != nil {
		return nil, origin, err
	}
	games, err := parseGamesPage(doc, final)
	return games, origin, err
}
