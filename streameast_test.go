package main

import (
	"strings"
	"testing"

	"github.com/egoist/mygo"
)

func TestStreamEastWindow(t *testing.T) {
	game := Game{Away: Team{Name: "Houston Rockets", Short: "Rockets"}, Home: Team{Name: "Golden State Warriors", Short: "Warriors"}}
	opts := streamEastOptions(game)
	if opts.URL != "https://streameasttv.us/#nba" || !opts.Page.Untrusted || opts.Page.PreloadAllFrames {
		t.Fatal("StreamEast must open the NBA listing in an untrusted window with only a top-frame preload")
	}
	if !strings.Contains(opts.Page.PreloadScript, `["Houston Rockets","Golden State Warriors"]`) {
		t.Fatal("missing matchup in listing script")
	}
	if allowedPlayerNavigation(opts.URL) {
		t.Fatal("local media player allowed navigation to StreamEast")
	}
}

func TestStreamEastNavigation(t *testing.T) {
	navigate := streamEastNavigation()
	const watch = "https://golygoals.com/us/us.html?p=us&d=golygoals.com&id=6785&v=20260917a&ref=streameasttv.us"
	for _, step := range []struct {
		url   string
		allow bool
	}{
		{streamEastNBA, true},
		{"javascript:alert(1)", false},
		{"mygo://app/player.html", false},
		{"https://golygoals.com/", false},
		{strings.Replace(watch, "https:", "http:", 1), false},
		{strings.Replace(watch, "d=golygoals.com", "d=other.example", 1), false},
		{strings.Replace(watch, "6785", "missing", 1), false},
		{strings.Replace(watch, "ref=streameasttv.us", "ref=other.example", 1), false},
		{watch, true},
		{watch, true},
		{strings.Replace(watch, "6785", "6786", 1), false},
		{streamEastNBA, false},
	} {
		e := &mygo.NavigateEvent{URL: step.url}
		navigate(e)
		if e.DefaultPrevented() == step.allow {
			t.Errorf("navigate(%q) allowed = %t, want %t", step.url, !e.DefaultPrevented(), step.allow)
		}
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
