package main

import (
	_ "embed"
	"encoding/json"
	"net/url"
	"regexp"

	"github.com/egoist/mygo"
)

const streamEastNBA = "https://streameasttv.us/#nba"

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

// StreamEast supplies the player domain with the listing. Allow one jump
// to its US sports player, then only reloads of that exact game.
func streamEastNavigation() func(*mygo.NavigateEvent) {
	current := streamEastNBA
	return func(e *mygo.NavigateEvent) {
		if e.URL == current {
			return
		}
		u, err := url.Parse(e.URL)
		if current == streamEastNBA && err == nil && u.Scheme == "https" &&
			u.User == nil && streamEastHost.MatchString(u.Host) && u.Path == "/us/us.html" {
			q := u.Query()
			if q.Get("p") == "us" && q.Get("d") == u.Host && q.Get("ref") == "streameasttv.us" && streamEastID.MatchString(q.Get("id")) {
				current = e.URL
				return
			}
		}
		e.PreventDefault()
	}
}
