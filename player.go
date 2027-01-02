package main

import (
	"cmp"
	"net/url"
	"strings"

	"github.com/egoist/mygo"
)

type playerWindow struct {
	win       *mygo.Window
	url       string
	untrusted bool
}

// Only the main thread accesses players, including the window close callbacks.
var players = map[string]*playerWindow{}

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
	openPlayerWindow(cmp.Or(strings.TrimSpace(key), src.URL), mygo.WindowOptions{
		Title:                cmp.Or(src.Title, "Stream Player"),
		URL:                  playerPageURL(src),
		TitleBarStyle:        mygo.TitleBarHidden,
		TitleBarHeight:       40,
		TrafficLightPosition: &mygo.Point{X: 14, Y: 14},
		Page:                 mygo.PageOptions{UserAgent: userAgent},
	})
}

func openPlayerWindow(key string, opts mygo.WindowOptions) {
	mygo.RunOnMain(func() {
		if existing := players[key]; existing != nil && !existing.win.IsDestroyed() {
			if existing.untrusted == opts.Page.Untrusted {
				if existing.url != opts.URL {
					_ = existing.win.Page().LoadURL(opts.URL)
					existing.url = opts.URL
				}
				existing.win.Show()
				existing.win.Focus()
				return
			}
			// Window trust and the title bar are set at creation. Replace the
			// web view when switching between a custom URL and StreamEast.
			existing.win.Destroy()
		}

		opts.Width, opts.Height = 1280, 760
		opts.MinWidth, opts.MinHeight = 480, 300
		opts.BackgroundColor = "#0b0d12"
		opts.StateKey = "player"
		win := mygo.NewWindow(opts)

		players[key] = &playerWindow{win: win, url: opts.URL, untrusted: opts.Page.Untrusted}
		win.OnClosed(func() {
			if cur := players[key]; cur != nil && cur.win == win {
				delete(players, key)
			}
		})

		page := win.Page()
		page.SetWindowOpenHandler(func(mygo.WindowOpenRequest) *mygo.WindowOptions { return nil })
		if opts.Page.Untrusted {
			page.OnPageTitleUpdated(func(e *mygo.TitleEvent) { e.PreventDefault() })
			guard := newStreamEastGuard()
			page.OnWillNavigate(guard.willNavigate)
			page.OnDidNavigate(guard.didNavigate)
			return
		}
		page.OnWillNavigate(func(e *mygo.NavigateEvent) {
			if !allowedPlayerNavigation(e.URL) {
				e.PreventDefault()
			}
		})
	})
}
