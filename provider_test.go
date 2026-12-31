package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func mockSourceClient(t *testing.T, transport roundTripFunc) {
	t.Helper()
	oldClient := client
	client = &http.Client{Transport: transport}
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

func TestValidateStreamURL(t *testing.T) {
	for _, valid := range []string{
		"https://cdn.example.com/live/master.m3u8",
		"http://127.0.0.1:8080/stream.mp4?token=abc",
		"  https://media.example.org/hls/index.m3u8  ",
	} {
		if got, err := validateStreamURL(valid); err != nil || got == "" {
			t.Errorf("validateStreamURL(%q) = %q, %v; want valid", valid, got, err)
		}
	}
	for _, invalid := range []string{
		"",
		"   ",
		"javascript:alert(1)",
		"file:///etc/passwd",
		"ftp://example.com/video.mp4",
		"https:///missing-host.m3u8",
		"not-a-url",
	} {
		if got, err := validateStreamURL(invalid); err == nil {
			t.Errorf("validateStreamURL(%q) = %q, nil; want error", invalid, got)
		}
	}
}

func TestValidateTrackers(t *testing.T) {
	got, err := validateTrackers([]string{" wss://tracker.example.com ", "", "ws://localhost:8000/announce", "wss://tracker.example.com"})
	if err != nil {
		t.Fatalf("validateTrackers unexpected error: %v", err)
	}
	want := []string{"wss://tracker.example.com", "ws://localhost:8000/announce"}
	if !slices.Equal(got, want) {
		t.Errorf("validateTrackers = %v, want %v", got, want)
	}

	for _, bad := range [][]string{
		{"https://tracker.example.com"},
		{"wss:///no-host"},
		{"not a tracker"},
	} {
		if _, err := validateTrackers(bad); err == nil {
			t.Errorf("validateTrackers(%v) succeeded, want error", bad)
		}
	}
}

func TestDetectStreamType(t *testing.T) {
	for raw, want := range map[string]string{
		"https://cdn.example.com/live/master.m3u8":        "hls",
		"https://cdn.example.com/live/MASTER.M3U8?a=1":    "hls",
		"https://cdn.example.com/play?src=playlist.m3u8":  "hls",
		"https://cdn.example.com/video/clip.mp4":          "direct",
		"https://cdn.example.com/live/stream":             "direct",
	} {
		if got := detectStreamType(raw); got != want {
			t.Errorf("detectStreamType(%q) = %q, want %q", raw, got, want)
		}
	}
}

func TestCustomURLProviderAndGameEnrichment(t *testing.T) {
	n := newNBA()
	n.settings = Settings{
		Streams: map[string]string{},
		P2P:     P2PSettings{Enabled: true, Trackers: []string{"wss://tracker.example.com"}},
	}

	if _, err := n.SetGameStream("401", "https://cdn.example.com/live/401.m3u8"); err != nil {
		t.Fatal(err)
	}

	game := Game{
		ID: "401", ESPNID: "401",
		Away: Team{Name: "Oklahoma City Thunder", Short: "Thunder"},
		Home: Team{Name: "Cleveland Cavaliers", Short: "Cavaliers"},
	}
	src, ok := n.streamProvider().Resolve(t.Context(), game)
	if !ok {
		t.Fatal("expected provider to resolve saved stream URL")
	}
	if src.URL != "https://cdn.example.com/live/401.m3u8" || src.Type != "hls" || !src.P2P || len(src.Trackers) != 1 {
		t.Fatalf("resolved source = %+v", src)
	}

	e := finalEvent("401")
	e.Start = time.Now()
	e.Date = e.Start.Format(time.RFC3339)
	e.Competitions[0].Status.Type.State = "in"
	e.Competitions[0].Status.Type.Completed = false
	e.Competitions[0].Status.Type.Detail = "Q4"
	board, _ := json.Marshal(map[string]any{"events": []espnEvent{e}})
	today := time.Now().In(eastern).Format("20060102")
	mockSourceClient(t, func(req *http.Request) (*http.Response, error) {
		body := `{"events":[]}`
		if req.URL.Query().Get("dates") == today {
			body = string(board)
		}
		return sourceResponse(req, http.StatusOK, body), nil
	})

	list, err := n.Games(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(list.Games) != 1 || list.Games[0].StreamURL != "https://cdn.example.com/live/401.m3u8" {
		t.Fatalf("Games = %+v, want enriched streamUrl", list.Games)
	}

	// Clearing the stream URL removes it.
	if _, err := n.SetGameStream("401", ""); err != nil {
		t.Fatal(err)
	}
	if _, ok := n.streamProvider().Resolve(context.Background(), game); ok {
		t.Fatal("cleared stream URL still resolved")
	}
}

func TestPlayerPageURLAndNavigationGuard(t *testing.T) {
	route := playerPageURL(StreamSource{
		URL:      "https://cdn.example.com/live/master.m3u8",
		Title:    "Knicks @ 76ers",
		Type:     "hls",
		P2P:      true,
		Trackers: []string{"wss://tracker.example.com"},
	})
	u, err := url.Parse(route)
	if err != nil {
		t.Fatal(err)
	}
	if u.Path != "/player.html" {
		t.Fatalf("path = %q, want /player.html", u.Path)
	}
	q := u.Query()
	if q.Get("url") != "https://cdn.example.com/live/master.m3u8" || q.Get("p2p") != "1" || q.Get("tracker") != "wss://tracker.example.com" {
		t.Fatalf("unexpected query params: %v", q)
	}

	for target, want := range map[string]bool{
		"/player.html?url=https%3A%2F%2Fexample.com%2Fa.m3u8": true,
		"http://localhost:5173/player.html?url=test":          true,
		"mygo://app/player.html?url=test":                     true,
		"about:blank":                                         true,
		"https://external.example.com/player.html":            false,
		"http://localhost:5173/index.html":                    false,
		"javascript:alert(1)":                                 false,
	} {
		if got := allowedPlayerNavigation(target); got != want {
			t.Errorf("allowedPlayerNavigation(%q) = %v, want %v", target, got, want)
		}
	}
}
