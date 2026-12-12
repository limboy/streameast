package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo"
)

type sourceTransport func(*http.Request) (*http.Response, error)

func (f sourceTransport) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func mockSourceClient(t *testing.T, transport sourceTransport) {
	t.Helper()
	oldClient := client
	client = &http.Client{Transport: transport}
	oldRestore := restoreSource
	restoreSource = func(context.Context, string) ([]Game, string, error) {
		return nil, "", &SourceError{Host: "browser", NeedsVerification: true}
	}
	oldESPNHost := espnHostIndex.Swap(0)
	scoreboardDays.Lock()
	oldDays := scoreboardDays.day
	scoreboardDays.day = map[string]espnDay{}
	scoreboardDays.Unlock()
	standingsCache.Lock()
	oldStandings := standingsCache.seasons
	standingsCache.seasons = map[int]standingsSnapshot{}
	standingsCache.Unlock()
	scheduleCache.Lock()
	oldScheduleEvents, oldScheduleAt := scheduleCache.events, scheduleCache.at
	scheduleCache.events, scheduleCache.at = nil, time.Time{}
	scheduleCache.Unlock()
	t.Cleanup(func() {
		client = oldClient
		restoreSource = oldRestore
		espnHostIndex.Store(oldESPNHost)
		scoreboardDays.Lock()
		scoreboardDays.day = oldDays
		scoreboardDays.Unlock()
		standingsCache.Lock()
		standingsCache.seasons = oldStandings
		standingsCache.Unlock()
		scheduleCache.Lock()
		scheduleCache.events, scheduleCache.at = oldScheduleEvents, oldScheduleAt
		scheduleCache.Unlock()
	})
}

func sourceResponse(req *http.Request, status int, body string) *http.Response {
	return &http.Response{
		StatusCode: status, Status: http.StatusText(status), Request: req,
		Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body)),
	}
}

func sourceFixture(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile("testdata/nba-streams.html")
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestFetchGamesRecognizesSourcePages(t *testing.T) {
	for _, tt := range []struct {
		name, body           string
		status               int
		challenge, wantError bool
	}{
		{"Cloudflare challenge", "verification", 403, true, true},
		{"ordinary forbidden response", "forbidden", 403, false, true},
		{"healthy empty list", `<div id="se-live-matches"></div>`, 200, false, false},
		{"healthy page with Cloudflare detection", `<div id="se-live-matches"></div><script src="/cdn-cgi/challenge-platform/scripts/jsd/main.js"></script>`, 200, false, false},
		{"parked domain", `<h1>Domain for sale</h1>`, 200, false, true},
		{"challenge with OK status", `<form id="challenge-form"></form>`, 200, true, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			mockSourceClient(t, func(req *http.Request) (*http.Response, error) {
				resp := sourceResponse(req, tt.status, tt.body)
				if tt.challenge && tt.status != 200 {
					resp.Header.Set("Cf-Mitigated", "challenge")
				}
				return resp, nil
			})
			games, origin, err := FetchGames(t.Context(), defaultSite)
			if (err != nil) != tt.wantError || needsVerification(err) != tt.challenge {
				t.Fatalf("FetchGames error = %v, verification = %v", err, needsVerification(err))
			}
			if origin != defaultSite || len(games) != 0 {
				t.Fatalf("FetchGames = %d games, %q", len(games), origin)
			}
		})
	}
}

func TestGamesKeepsScoresWhenSourceNeedsVerification(t *testing.T) {
	var events []espnEvent
	for _, state := range []string{"pre", "in", "post"} {
		e := finalEvent(state)
		e.Start = time.Now()
		e.Date = e.Start.Format(time.RFC3339)
		e.Competitions[0].Status.Type.State = state
		e.Competitions[0].Status.Type.Completed = state == "post"
		e.Competitions[0].Status.Type.Detail = state
		events = append(events, e)
	}
	board, _ := json.Marshal(map[string]any{"events": events})
	date := time.Now().In(eastern).Format("20060102")
	mockSourceClient(t, func(req *http.Request) (*http.Response, error) {
		if isESPNHost(req.URL.Host) {
			body := `{"events":[]}`
			if req.URL.Query().Get("dates") == date {
				body = string(board)
			}
			return sourceResponse(req, 200, body), nil
		}
		resp := sourceResponse(req, 403, "verification")
		resp.Header.Set("Cf-Mitigated", "challenge")
		return resp, nil
	})
	restores := 0
	restoreSource = func(_ context.Context, site string) ([]Game, string, error) {
		restores++
		return nil, site, &SourceError{Host: "browser", NeedsVerification: true}
	}
	n := &NBA{settings: Settings{Site: defaultSite}}
	result, err := n.Games(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := n.Games(t.Context()); err != nil {
		t.Fatal(err)
	}
	if restores != 1 {
		t.Fatalf("tried restoring the hidden browser %d times, want once per launch", restores)
	}
	if len(result.Games) != 3 || !result.NeedsVerification || result.SourceError == "" || result.Site != defaultSite {
		t.Fatalf("Games = %+v", result)
	}
	for _, g := range result.Games {
		if g.Path != "" || g.Live != (g.ID == "in") || g.Final != (g.ID == "post") {
			t.Errorf("score-only game has incorrect playback/state: %+v", g)
		}
		if g.ID == "pre" && (g.Home.Score != "" || g.Away.Score != "") {
			t.Error("upcoming game should not show scores")
		}
	}
	if n.site() != defaultSite {
		t.Fatal("failed source changed the selected site")
	}
}

func TestGamesHandlesEmptyAndFailedServices(t *testing.T) {
	for _, failESPN := range []bool{false, true} {
		t.Run(map[bool]string{false: "healthy empty lists", true: "both services failed"}[failESPN], func(t *testing.T) {
			mockSourceClient(t, func(req *http.Request) (*http.Response, error) {
				if failESPN {
					return sourceResponse(req, 503, "unavailable"), nil
				}
				if isESPNHost(req.URL.Host) {
					return sourceResponse(req, 200, `{"events":[]}`), nil
				}
				return sourceResponse(req, 200, `<div id="se-live-matches"></div>`), nil
			})
			n := &NBA{settings: Settings{Site: defaultSite}}
			result, err := n.Games(t.Context())
			if (err != nil) != failESPN || result.Games == nil || len(result.Games) != 0 {
				t.Fatalf("Games = %+v, %v", result, err)
			}
		})
	}
}

func TestDomainsReportsVerificationAndFailures(t *testing.T) {
	mockSourceClient(t, func(req *http.Request) (*http.Response, error) {
		if req.URL.Host == "v2.streameast.ga" {
			return sourceResponse(req, 200, `<div id="se-live-matches"></div>`), nil
		}
		resp := sourceResponse(req, 403, "forbidden")
		if req.URL.Host == "v2.streameast.ch" {
			resp.Header.Set("Cf-Mitigated", "challenge")
		}
		return resp, nil
	})
	n := &NBA{settings: Settings{Site: defaultSite}}
	domains := n.Domains(t.Context())
	if len(domains) < 3 || domains[0].Site != defaultSite || !domains[0].Available {
		t.Fatalf("healthy source missing or sorted behind failed sources: %+v", domains)
	}
	var challenge, unavailable bool
	for _, d := range domains {
		if d.Host == "v2.streameast.ch" {
			challenge = d.NeedsVerification && !d.Available && d.Error != ""
		}
		if d.Host == "v2.thestreameast.fun" {
			unavailable = !d.Available && !d.NeedsVerification && d.Error != ""
		}
	}
	if !challenge || !unavailable {
		t.Fatalf("missing source statuses: %+v", domains)
	}
}

func TestGamesOldRedirectDoesNotReplaceNewSelection(t *testing.T) {
	body := sourceFixture(t)
	started, release := make(chan struct{}), make(chan struct{})
	mockSourceClient(t, func(req *http.Request) (*http.Response, error) {
		switch {
		case isESPNHost(req.URL.Host):
			return sourceResponse(req, 200, `{"events":[]}`), nil
		case req.URL.Host == "old.streameast.test":
			close(started)
			<-release
			resp := sourceResponse(req, 302, "")
			resp.Header.Set("Location", "https://redirect.streameast.test/nba-streams/")
			return resp, nil
		default:
			return sourceResponse(req, 200, body), nil
		}
	})
	n := &NBA{settings: Settings{Site: "https://old.streameast.test"}}
	done := make(chan error, 1)
	go func() { _, err := n.Games(t.Context()); done <- err }()
	<-started
	n.mu.Lock()
	n.settings.Site = "https://new.streameast.test"
	n.mu.Unlock()
	close(release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if got := n.site(); got != "https://new.streameast.test" {
		t.Fatalf("old refresh replaced the user's selection with %q", got)
	}
}

func TestBrowserGames(t *testing.T) {
	fixture := sourceFixture(t)
	for _, tt := range []struct {
		name, url, body          string
		status                   int
		challenge, wantChallenge bool
		wantGames                int
	}{
		{"verified page", defaultSite + "/nba-streams/", fixture, 200, false, false, 2},
		{"clearance expired", defaultSite + "/nba-streams/", "verify", 403, true, true, 0},
		{"challenge in loaded DOM", defaultSite, `<script src="/cdn-cgi/challenge-platform/test"></script>`, 0, false, true, 0},
	} {
		t.Run(tt.name, func(t *testing.T) {
			data, _ := json.Marshal(map[string]any{"url": tt.url, "html": tt.body, "status": tt.status, "challenge": tt.challenge})
			games, origin, err := browserGames(string(data))
			if (err != nil) != tt.wantChallenge || needsVerification(err) != tt.wantChallenge || len(games) != tt.wantGames || origin != defaultSite {
				t.Fatalf("browserGames = %d games, %q, %v", len(games), origin, err)
			}
		})
	}
	for _, invalid := range []any{nil, 123, "not JSON", `{"url":"about:blank"}`} {
		if _, _, err := browserGames(invalid); err == nil {
			t.Fatalf("accepted unreadable browser response: %v", invalid)
		}
	}
}

func TestSourceBrowserWaitCanBeCancelled(t *testing.T) {
	b := &sourceBrowser{gate: make(chan struct{}), closed: make(chan struct{})}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := b.acquire(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("acquire = %v, want cancellation", err)
	}
	close(b.closed)
	if err := b.acquire(t.Context()); err == nil {
		t.Fatal("acquired a closed source browser")
	}
}

type fakeSourcePage struct {
	ready    func()
	failed   func(*mygo.LoadError)
	onReload func()
	value    any
	lock     *sync.Mutex // guards value, when set
	stopped  bool
	evals    int
	loads    int
}

func (p *fakeSourcePage) LoadURL(string) error {
	p.Reload()
	return nil
}

func (p *fakeSourcePage) Reload() {
	p.loads++
	if p.onReload != nil {
		p.onReload()
	} else {
		p.ready()
	}
}
func (p *fakeSourcePage) Stop() { p.stopped = true }
func (p *fakeSourcePage) OnDOMReady(f func()) func() {
	p.ready = f
	return func() { p.ready = nil }
}
func (p *fakeSourcePage) OnDidFailLoad(f func(*mygo.LoadError)) func() {
	p.failed = f
	return func() { p.failed = nil }
}
func (p *fakeSourcePage) EvalContext(context.Context, string) (any, error) {
	p.evals++
	if p.lock != nil {
		p.lock.Lock()
		defer p.lock.Unlock()
	}
	return p.value, nil
}

func browserDocument(t *testing.T, body string) string {
	t.Helper()
	data, err := json.Marshal(map[string]any{"url": defaultSite + "/nba-streams/", "html": body})
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestSourceReloadWaitsForNewDocument(t *testing.T) {
	p := &fakeSourcePage{value: browserDocument(t, `<h1>Old page</h1>`)}
	started := make(chan struct{})
	evaluate := make(chan struct{})
	p.onReload = func() {
		close(started)
		<-evaluate
		p.ready()
	}
	done := make(chan error, 1)
	go func() {
		games, _, err := reloadSourcePage(t.Context(), p, make(chan struct{}))
		if err == nil && len(games) != 2 {
			err = errors.New("the reloaded game list was not read")
		}
		done <- err
	}()
	<-started
	if p.evals != 0 {
		t.Fatal("read the old DOM before navigation completed")
	}
	p.value = browserDocument(t, sourceFixture(t))
	close(evaluate)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if p.ready != nil || p.failed != nil {
		t.Fatal("navigation listeners were not removed")
	}
}

func TestSourceReloadReportsFailureAndCancellation(t *testing.T) {
	for _, mode := range []string{"network", "cancelled", "closed"} {
		t.Run(mode, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			closed := make(chan struct{})
			p := &fakeSourcePage{}
			p.onReload = func() {
				// Cancellation of an earlier load must not mask this one.
				p.failed(&mygo.LoadError{Code: -999})
				switch mode {
				case "network":
					p.failed(&mygo.LoadError{Code: -1009, Description: "offline"})
				case "cancelled":
					cancel()
				case "closed":
					close(closed)
				}
			}
			if _, _, err := reloadSourcePage(ctx, p, closed); err == nil {
				t.Fatal("failed navigation returned a successful list")
			}
			if mode == "cancelled" && !p.stopped {
				t.Fatal("cancelled navigation was left loading")
			}
			if p.evals != 0 || p.ready != nil || p.failed != nil {
				t.Fatal("failed navigation read stale data or retained listeners")
			}
		})
	}
}

func registerTestBrowser(t *testing.T, p sourcePage) *sourceBrowser {
	t.Helper()
	b := &sourceBrowser{page: p, gate: make(chan struct{}, 1), closed: make(chan struct{})}
	b.gate <- struct{}{}
	sourceBrowsers.Lock()
	old := sourceBrowsers.bySite
	sourceBrowsers.bySite = map[string]*sourceBrowser{defaultSite: b}
	sourceBrowsers.Unlock()
	t.Cleanup(func() {
		sourceBrowsers.Lock()
		sourceBrowsers.bySite = old
		sourceBrowsers.Unlock()
	})
	return b
}

func TestVerifiedSourceSharesFreshNavigationWithoutSharingMutableGames(t *testing.T) {
	p := &fakeSourcePage{value: browserDocument(t, sourceFixture(t))}
	b := registerTestBrowser(t, p)
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			games, origin, ok, err := fetchVerifiedGames(t.Context(), defaultSite)
			if err != nil || !ok || origin != defaultSite || len(games) != 2 {
				t.Errorf("verified source = %d games, %q, %v, %v", len(games), origin, ok, err)
				return
			}
			games[0].Home.Name = "changed by score merge"
		})
	}
	wg.Wait()
	if p.loads != 1 || p.evals != 1 {
		t.Fatalf("simultaneous games/mirror requests caused %d loads and %d reads", p.loads, p.evals)
	}
	if b.last.games[0].Home.Name == "changed by score merge" {
		t.Fatal("a caller mutated the cached source game list")
	}
}

func TestVerifiedSourceReportsChallengeThatDoesNotClear(t *testing.T) {
	p := &fakeSourcePage{value: browserDocument(t, `<form id="challenge-form"></form>`)}
	registerTestBrowser(t, p)
	for range 2 {
		ctx, cancel := context.WithTimeout(t.Context(), 700*time.Millisecond)
		_, _, ok, err := fetchVerifiedGames(ctx, defaultSite)
		cancel()
		if !ok || !needsVerification(err) {
			t.Fatalf("expired source = ok:%v, error:%v", ok, err)
		}
	}
	if p.stopped {
		t.Fatal("stopped the page while its challenge could still clear")
	}
}

func TestVerifiedSourceWaitsForChallengeToClear(t *testing.T) {
	p := &fakeSourcePage{value: browserDocument(t, `<form id="challenge-form"></form>`)}
	registerTestBrowser(t, p)
	cleared := browserDocument(t, sourceFixture(t))
	var mu sync.Mutex
	p.onReload = func() {
		p.ready()
		go func() {
			time.Sleep(600 * time.Millisecond)
			mu.Lock()
			p.value = cleared
			mu.Unlock()
		}()
	}
	p.lock = &mu
	games, _, ok, err := fetchVerifiedGames(t.Context(), defaultSite)
	if !ok || err != nil || len(games) != 2 {
		t.Fatalf("source after a self-clearing challenge = %d games, %v, %v", len(games), ok, err)
	}
}

func TestVerifiedSourceFollowsNewOriginWithoutLosingBrowser(t *testing.T) {
	const next = "https://new.streameast.test"
	value, err := json.Marshal(map[string]any{"url": next + "/nba-streams/", "html": sourceFixture(t)})
	if err != nil {
		t.Fatal(err)
	}
	p := &fakeSourcePage{value: string(value)}
	registerTestBrowser(t, p)
	for _, site := range []string{defaultSite, next} {
		games, origin, ok, err := fetchVerifiedGames(t.Context(), site)
		if err != nil || !ok || origin != next || len(games) != 2 {
			t.Fatalf("source %q = %d games, %q, %v, %v", site, len(games), origin, ok, err)
		}
	}
	if p.loads != 1 {
		t.Fatalf("redirected source should retain its browser and recent page, loaded %d times", p.loads)
	}
}
