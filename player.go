package main

import (
	"cmp"
	"net/url"
	"strings"
	"sync"

	"github.com/egoist/mygo"
)

type playerWindow struct {
	win *mygo.Window
	url string
}

var players = struct {
	sync.Mutex
	byKey map[string]*playerWindow
}{byKey: map[string]*playerWindow{}}

// playerPageURL builds the app-internal player page route for src.
func playerPageURL(src StreamSource) string {
	q := url.Values{}
	q.Set("url", src.URL)
	if src.Title != "" {
		q.Set("title", src.Title)
	}
	if src.Type != "" {
		q.Set("type", src.Type)
	}
	if src.P2P {
		q.Set("p2p", "1")
	} else {
		q.Set("p2p", "0")
	}
	for _, tracker := range src.Trackers {
		q.Add("tracker", tracker)
	}
	return "/player.html?" + q.Encode()
}

// allowedPlayerNavigation keeps the player window confined to the app's own
// local/embedded player page.
func allowedPlayerNavigation(target string) bool {
	u, err := url.Parse(target)
	if err != nil {
		return false
	}
	if u.Scheme == "about" {
		return u.Opaque == "blank"
	}
	if u.Scheme == "" && u.Host == "" {
		return strings.HasPrefix(u.Path, "/player.html")
	}
	if u.Scheme == "mygo" {
		return strings.HasPrefix(u.Path, "/player.html")
	}
	if (u.Scheme == "http" || u.Scheme == "https") && (u.Hostname() == "localhost" || u.Hostname() == "127.0.0.1") {
		return strings.HasPrefix(u.Path, "/player.html")
	}
	return false
}

// openStreamPlayer opens src in a dedicated player window, or focuses and
// updates the existing window for key.
func openStreamPlayer(key string, src StreamSource) {
	route := playerPageURL(src)
	key = cmp.Or(strings.TrimSpace(key), src.URL)

	players.Lock()
	existing := players.byKey[key]
	if existing != nil && !existing.win.IsDestroyed() {
		changed := existing.url != route
		existing.url = route
		win := existing.win
		players.Unlock()
		if changed {
			_ = win.Page().LoadURL(route)
		}
		win.Show()
		win.Focus()
		return
	}
	players.Unlock()

	win := mygo.NewWindow(mygo.WindowOptions{
		Title:                cmp.Or(src.Title, "Stream Player"),
		Width:                1280,
		Height:               760,
		MinWidth:             480,
		MinHeight:            300,
		BackgroundColor:      "#0b0d12",
		StateKey:             "player",
		TitleBarStyle:        mygo.TitleBarHidden,
		TitleBarHeight:       40,
		TrafficLightPosition: &mygo.Point{X: 14, Y: 14},
		URL:                  route,
		Page: mygo.PageOptions{
			UserAgent: userAgent,
		},
	})

	players.Lock()
	players.byKey[key] = &playerWindow{win: win, url: route}
	players.Unlock()

	win.OnClosed(func() {
		players.Lock()
		if cur := players.byKey[key]; cur != nil && cur.win == win {
			delete(players.byKey, key)
		}
		players.Unlock()
	})

	page := win.Page()
	page.SetWindowOpenHandler(func(mygo.WindowOpenRequest) *mygo.WindowOptions { return nil })
	page.OnWillNavigate(func(e *mygo.NavigateEvent) {
		if !allowedPlayerNavigation(e.URL) {
			e.PreventDefault()
		}
	})
}
