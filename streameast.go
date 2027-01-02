package main

import (
	_ "embed"
	"encoding/json"
	"net/url"
	"regexp"

	"github.com/egoist/mygo"
)

const streamEastNBA = "https://streamseast.club/#nba"

//go:embed streameast.js
var streamEastScript string

// The listing renders game links asynchronously. Only start it on Watch,
// in a web view without access to the app's Go bindings.
func streamEastOptions(game Game) mygo.WindowOptions {
	teams, _ := json.Marshal([]string{game.Away.Name, game.Home.Name})
	return mygo.WindowOptions{
		Title: game.Title() + " · StreamEast",
		URL:   streamEastNBA,
		Page: mygo.PageOptions{
			Untrusted:        true,
			UserAgent:        userAgent,
			PreloadAllFrames: true,
			PreloadScript:    streamEastScript + "(" + string(teams) + ");",
		},
	}
}

var (
	streamEastHost = regexp.MustCompile(`^([a-z0-9-]+\.)+[a-z]{2,}$`)
	streamEastID   = regexp.MustCompile(`^[1-9][0-9]*$`)
)

// streamEastGuard confines a StreamEast window to the listing and one game.
type streamEastGuard struct {
	listing string // host serving the listing, which game links name in ref
	current string // the only URL that may load again
	loaded  bool   // a page has loaded, so its scripts can navigate
	playing bool
}

func newStreamEastGuard() *streamEastGuard {
	u, _ := url.Parse(streamEastNBA)
	return &streamEastGuard{listing: u.Host, current: streamEastNBA}
}

func (g *streamEastGuard) didNavigate(string) { g.loaded = true }

// StreamEast supplies the player domain with the listing. Allow one jump
// to its US sports player, then only reloads of that exact game.
func (g *streamEastGuard) willNavigate(e *mygo.NavigateEvent) {
	if e.URL == g.current {
		return
	}
	u, err := url.Parse(e.URL)
	if err != nil || g.playing || u.Scheme != "https" || u.User != nil || !streamEastHost.MatchString(u.Host) {
		e.PreventDefault()
		return
	}
	// StreamEast changes domains. Before the first page loads, only the
	// server can navigate, so follow its redirect to the new home page.
	if !g.loaded && (u.Path == "" || u.Path == "/") && u.RawQuery == "" {
		g.listing, g.current = u.Host, e.URL
		return
	}
	q := u.Query()
	if u.Path == "/us/us.html" && q.Get("p") == "us" && q.Get("d") == u.Host &&
		q.Get("ref") == g.listing && streamEastID.MatchString(q.Get("id")) {
		g.current, g.playing = e.URL, true
		return
	}
	e.PreventDefault()
}
