package main

import (
	"strings"
	"testing"

	"github.com/egoist/mygo"
)

func TestStreamEastWindow(t *testing.T) {
	game := Game{Away: Team{Name: "Houston Rockets", Short: "Rockets"}, Home: Team{Name: "Golden State Warriors", Short: "Warriors"}}
	opts := streamEastOptions(game)
	if opts.URL != "https://streamseast.club/#nba" || !opts.Page.Untrusted || !opts.Page.PreloadAllFrames {
		t.Fatal("StreamEast needs an untrusted window with click protection in every frame")
	}
	if !strings.Contains(opts.Page.PreloadScript, `["Houston Rockets","Golden State Warriors"]`) {
		t.Fatal("missing matchup in listing script")
	}
	if allowedPlayerNavigation(opts.URL) {
		t.Fatal("local media player allowed navigation to StreamEast")
	}
}

func TestStreamEastNavigation(t *testing.T) {
	guard := newStreamEastGuard()
	guard.didNavigate(streamEastNBA)
	const watch = "https://golygoals.com/us/us.html?p=us&d=golygoals.com&id=6785&v=20260917a&ref=streamseast.club"
	for _, step := range []struct {
		url   string
		allow bool
	}{
		{streamEastNBA, true},
		{"javascript:alert(1)", false},
		{"mygo://app/player.html", false},
		{"https://golygoals.com/", false}, // a loaded page cannot move the listing
		{strings.Replace(watch, "https:", "http:", 1), false},
		{strings.Replace(watch, "d=golygoals.com", "d=other.example", 1), false},
		{strings.Replace(watch, "6785", "missing", 1), false},
		{strings.Replace(watch, "ref=streamseast.club", "ref=other.example", 1), false},
		{watch, true},
		{watch, true},
		{strings.Replace(watch, "6785", "6786", 1), false},
		{streamEastNBA, false},
	} {
		e := &mygo.NavigateEvent{URL: step.url}
		guard.willNavigate(e)
		if e.DefaultPrevented() == step.allow {
			t.Errorf("navigate(%q) allowed = %t, want %t", step.url, !e.DefaultPrevented(), step.allow)
		}
	}
}

func TestStreamEastFollowsListingRedirect(t *testing.T) {
	guard := newStreamEastGuard()
	allowed := func(url string) bool {
		e := &mygo.NavigateEvent{URL: url}
		guard.willNavigate(e)
		return !e.DefaultPrevented()
	}
	const moved = "https://streameast.example/#nba"
	const watch = "https://golygoals.com/us/us.html?p=us&d=golygoals.com&id=6785&ref="
	if allowed("http://streameast.example/") || allowed("https://streameast.example/ad?x=1") {
		t.Fatal("followed a redirect to something other than an https home page")
	}
	if !allowed(streamEastNBA) || !allowed(moved) {
		t.Fatal("did not follow the listing to its new domain")
	}
	guard.didNavigate(moved)
	if allowed("https://other.example/") || allowed(watch+"streamseast.club") {
		t.Fatal("listing moved again after loading, or kept its old domain")
	}
	if !allowed(moved) || !allowed(watch+"streameast.example") {
		t.Fatal("new listing cannot reload or open a game")
	}
}

func TestPinnedGameFallsBackToStreamEast(t *testing.T) {
	n := newNBA()
	game := Game{ID: "401", Live: true, StreamURL: "https://example.org/game.m3u8"}
	n.settings.Pinned = &game
	stale := game
	game.StreamURL = ""
	if !n.updatePinnedLive(stale) || n.pinnedGame().StreamURL != "" {
		t.Fatal("score update restored a cleared override")
	}
	if !strings.Contains(menuBarToolTip(*n.pinnedGame()), "click to watch") {
		t.Fatal("pinned live game should offer StreamEast playback")
	}
}
