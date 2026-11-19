package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"golang.org/x/net/html"
)

// Only an explicit VerifySource action shows a browser, and only while the
// site asks for interaction. Background checks never show windows; the
// selected source may restore a hidden one, as its web view keeps the
// clearance cookies between launches.
var sourceBrowsers = struct {
	sync.Mutex
	bySite map[string]*sourceBrowser
}{bySite: map[string]*sourceBrowser{}}

type sourceBrowser struct {
	win    *mygo.Window
	page   sourcePage
	gate   chan struct{}
	closed chan struct{}
	last   sourceSnapshot // guarded by gate
}

type sourceSnapshot struct {
	games  []Game
	origin string
	at     time.Time
}

// sourcePage keeps navigation and DOM reads together. A normal navigation
// follows the site's handoff without fetch's CORS and connection policies.
type sourcePage interface {
	LoadURL(string) error
	Reload()
	Stop()
	OnDOMReady(func()) func()
	OnDidFailLoad(func(*mygo.LoadError)) func()
	EvalContext(context.Context, string) (any, error)
}

const sourceDocumentScript = `JSON.stringify({url: location.href, html: document.documentElement.outerHTML})`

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
				Page: mygo.PageOptions{
					UserAgent: userAgent, Untrusted: true,
					BackgroundThrottling: mygo.ThrottlingOff,
				},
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
		browser.page = page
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
	b.last = sourceSnapshot{}
	complete := false
	defer func() {
		if !complete {
			b.win.Destroy()
		}
	}()
	if err := b.page.LoadURL(site + "/nba-streams/"); err != nil {
		return "", err
	}
	// The web view usually still has its clearance, or the challenge clears
	// itself. Show the window only when the site waits for the user.
	start, shown := time.Now(), false
	games, origin, err := waitForSource(ctx, b.page, b.closed, true, func(challenged bool) {
		if !shown && (challenged && time.Since(start) > 1500*time.Millisecond || time.Since(start) > 5*time.Second) {
			shown = true
			b.win.Show()
			b.win.Focus()
		}
	})
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return "", errors.New("source verification timed out; retry and complete the verification in the window")
		}
		return "", err
	}
	b.remember(games, origin)
	b.win.Hide()
	complete = true
	return origin, nil
}

// restoreSourceBrowser loads the source in a hidden browser, without
// interaction, for a source the app's HTTP client can't pass. It succeeds
// when the web view kept its clearance from an earlier verification.
func restoreSourceBrowser(ctx context.Context, site string) ([]Game, string, error) {
	b := sourceBrowserFor(site)
	if b == nil {
		return nil, "", errors.New("couldn't open the source browser")
	}
	if err := b.acquire(ctx); err != nil {
		return nil, "", err
	}
	defer func() { b.gate <- struct{}{} }()
	err := b.page.LoadURL(site + "/nba-streams/")
	var games []Game
	origin := ""
	if err == nil {
		games, origin, err = waitForSource(ctx, b.page, b.closed, true, nil)
	}
	if err != nil {
		// Later refreshes use the faster HTTP path until the user verifies.
		b.win.Destroy()
		return nil, origin, err
	}
	b.remember(games, origin)
	return games, origin, nil
}

// restoreSource is replaced in tests, which have no web views.
var restoreSource = restoreSourceBrowser

func hasSourceBrowser(site string) bool {
	sourceBrowsers.Lock()
	defer sourceBrowsers.Unlock()
	return sourceBrowsers.bySite[site] != nil
}

// remember caches a page read and registers the origin it ended at. The
// caller holds the gate.
func (b *sourceBrowser) remember(games []Game, origin string) {
	b.last = sourceSnapshot{games: slices.Clone(games), origin: origin, at: time.Now()}
	sourceBrowsers.Lock()
	sourceBrowsers.bySite[origin] = b
	sourceBrowsers.Unlock()
}

// waitForSource polls the page until it shows the game list. Cloudflare's
// challenge often clears itself after a few seconds, so a challenge keeps
// waiting until ctx ends; onWait, if set, learns whether one is showing.
// Without persist, other failures return at once.
func waitForSource(ctx context.Context, page sourcePage, closed <-chan struct{}, persist bool, onWait func(challenged bool)) ([]Game, string, error) {
	tick := time.NewTicker(500 * time.Millisecond)
	defer tick.Stop()
	var (
		lastErr    error
		lastOrigin string
		challenged bool
	)
	for {
		value, err := page.EvalContext(ctx, sourceDocumentScript)
		if err == nil {
			var games []Game
			var origin string
			games, origin, err = browserGames(value)
			if err == nil {
				return games, origin, nil
			}
			lastOrigin = origin
			if needsVerification(err) {
				challenged = true
			}
		}
		if ctx.Err() == nil {
			lastErr = err
		}
		// Between the challenge and the source, reads can fail mid-navigation.
		if !persist && !challenged {
			return nil, lastOrigin, err
		}
		if onWait != nil {
			onWait(needsVerification(err))
		}
		select {
		case <-ctx.Done():
			if needsVerification(lastErr) {
				return nil, lastOrigin, lastErr
			}
			return nil, lastOrigin, ctx.Err()
		case <-closed:
			return nil, lastOrigin, errors.New("source verification was cancelled")
		case <-tick.C:
		}
	}
}

// Refresh by navigating the verified browser rather than issuing fetch in
// the site's scripts. Its cookies and redirects stay with the web view.
func fetchVerifiedGames(ctx context.Context, site string) ([]Game, string, bool, error) {
	sourceBrowsers.Lock()
	b := sourceBrowsers.bySite[site]
	sourceBrowsers.Unlock()
	// A browser that met a challenge stays in use: the challenge often clears
	// itself, and the HTTP client never passes it.
	if b == nil {
		return nil, "", false, nil
	}
	if err := b.acquire(ctx); err != nil {
		return nil, site, true, err
	}
	defer func() { b.gate <- struct{}{} }()
	// Games and the mirror speed test run together. Share a recent page load
	// so they do not interrupt or queue a second navigation unnecessarily.
	if !b.last.at.IsZero() && time.Since(b.last.at) < 2*time.Second {
		return slices.Clone(b.last.games), b.last.origin, true, nil
	}
	games, origin, err := reloadSourcePage(ctx, b.page, b.closed)
	if err == nil {
		b.remember(games, origin)
	}
	return games, origin, true, err
}

func reloadSourcePage(ctx context.Context, page sourcePage, closed <-chan struct{}) ([]Game, string, error) {
	if err := ctx.Err(); err != nil {
		return nil, "", err
	}
	loaded := make(chan struct{}, 1)
	failed := make(chan error, 1)
	offReady := page.OnDOMReady(func() {
		select {
		case loaded <- struct{}{}:
		default:
		}
	})
	defer offReady()
	offFailed := page.OnDidFailLoad(func(err *mygo.LoadError) {
		// Reloading can cancel the preceding navigation.
		if err.Code == -999 || err.Code == -3 {
			return
		}
		select {
		case failed <- err:
		default:
		}
	})
	defer offFailed()
	page.Reload()
	select {
	case <-ctx.Done():
		page.Stop()
		return nil, "", ctx.Err()
	case <-closed:
		return nil, "", errors.New("the source browser was closed; reconnect to reload streams")
	case err := <-failed:
		return nil, "", err
	case <-loaded:
		return waitForSource(ctx, page, closed, false, nil)
	}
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
