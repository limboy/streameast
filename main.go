package main

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"maps"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
)

// defaultSite is where the app looks for streams until the user picks
// another domain; the site moves between domains often.
const defaultSite = "https://v2.streameast.ga"

// Settings are the user's choices, kept in settings.json in the user data
// directory.
type Settings struct {
	Site     string `json:"site"`               // an origin, e.g. "https://v2.streameast.ga"
	Provider string `json:"provider,omitempty"` // provider ID: "streameast"
	Server   int    `json:"server,omitempty"`   // the server last watched, 1 when 0
	Pinned   *Game  `json:"pinned,omitempty"`   // game whose live score is in the menu bar
}

// NBA is the service the game list calls.
type NBA struct {
	mu       sync.Mutex
	settings Settings
	restored map[string]bool // sites tried in a hidden browser
	wake     chan struct{}   // tells the menu bar loop to update now
}

func settingsPath() string {
	dir, err := mygo.App.Path(mygo.PathUserData)
	if err != nil {
		return ""
	}
	return filepath.Join(dir, "settings.json")
}

func loadSettings() Settings {
	s := Settings{Site: defaultSite}
	if data, err := os.ReadFile(settingsPath()); err == nil {
		json.Unmarshal(data, &s)
	}
	if s.Site == "" || strings.Contains(s.Site, "streamseaste") {
		s.Site = defaultSite
	}
	dropStalePin(&s, time.Now())
	return s
}

// dropStalePin forgets a pinned game that cannot be shown any more: without a
// stream, final, or started over 12 hours ago.
func dropStalePin(s *Settings, now time.Time) {
	p := s.Pinned
	if p != nil && (p.Path == "" || p.Final ||
		(p.Start > 0 && now.Sub(time.Unix(p.Start, 0)) > 12*time.Hour)) {
		s.Pinned = nil
	}
}

func (n *NBA) save() {
	path := settingsPath()
	if path == "" {
		return
	}
	os.MkdirAll(filepath.Dir(path), 0o755)
	data, _ := json.MarshalIndent(n.settings, "", "  ")
	if err := os.WriteFile(path, data, 0o644); err != nil {
		log.Println("saving settings:", err)
	}
}

func (n *NBA) site() string {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.settings.Site
}

// Settings returns the current settings.
func (n *NBA) Settings() Settings {
	n.mu.Lock()
	defer n.mu.Unlock()
	s := n.settings
	if s.Pinned != nil {
		g := *s.Pinned
		s.Pinned = &g
	}
	return s
}

// pinnedGame returns the pinned game, or nil when none is pinned.
func (n *NBA) pinnedGame() *Game {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.settings.Pinned == nil {
		return nil
	}
	g := *n.settings.Pinned
	return &g
}

// signalPinned wakes the menu bar loop to show, update or remove its tray icon.
func (n *NBA) signalPinned() {
	if n.wake == nil {
		return
	}
	select {
	case n.wake <- struct{}{}:
	default:
	}
}

// Pin puts game's live score in the menu bar, replacing any pinned game.
// Clicking the menu bar score opens the game's player.
func (n *NBA) Pin(game Game) (Settings, error) {
	if !game.Live || game.Final || game.Path == "" {
		return n.Settings(), errors.New("only live games with a stream can be pinned")
	}
	n.mu.Lock()
	n.settings.Pinned = &game
	n.save()
	n.mu.Unlock()
	n.signalPinned()
	return n.Settings(), nil
}

// Unpin removes the pinned game's score from the menu bar.
func (n *NBA) Unpin() Settings {
	n.mu.Lock()
	had := n.settings.Pinned != nil
	if had {
		n.settings.Pinned = nil
		n.save()
	}
	n.mu.Unlock()
	if had {
		n.signalPinned()
	}
	return n.Settings()
}

// SetSite checks that site, a domain or URL such as "streameast.ga", lists
// NBA games, and makes it the site the app uses.
func (n *NBA) SetSite(ctx context.Context, site string) (Settings, error) {
	u, err := sourceURL(site)
	if err != nil {
		return n.Settings(), err
	}

	p := findProvider(u.Host)
	_, origin, err := p.FetchGames(ctx, u.Scheme+"://"+u.Host)
	if err != nil {
		// If preferred provider failed, try other providers in case it's a mirror of another site
		for _, alt := range providers {
			if alt.ID() == p.ID() {
				continue
			}
			if _, o, e := alt.FetchGames(ctx, u.Scheme+"://"+u.Host); e == nil {
				p = alt
				origin = o
				err = nil
				break
			}
		}
	}
	if err != nil {
		return n.Settings(), err
	}
	return n.selectSource(origin, p.ID()), nil
}

func sourceURL(site string) (*url.URL, error) {
	site = strings.TrimSpace(site)
	if !strings.Contains(site, "://") {
		site = "https://" + site
	}
	u, err := url.Parse(site)
	if err != nil || u.Host == "" || u.User != nil || (u.Scheme != "https" && u.Scheme != "http") {
		return nil, errors.New("that doesn't look like a domain")
	}
	return &url.URL{Scheme: u.Scheme, Host: u.Host}, nil
}

// shouldRestore reports whether to try the selected source in a hidden
// browser: once per site per launch, as it takes a few seconds when the
// browser isn't verified either.
func (n *NBA) shouldRestore(site string) bool {
	if hasSourceBrowser(site) {
		return false
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.restored == nil {
		n.restored = map[string]bool{}
	}
	if n.restored[site] {
		return false
	}
	n.restored[site] = true
	return true
}

func (n *NBA) selectSource(origin, provider string) Settings {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.settings.Site = origin
	n.settings.Provider = provider
	n.save()
	return n.settings
}

// VerifySource opens the source in the app's browser so the user can complete
// its verification. Subsequent list requests use that same browser session.
func (n *NBA) VerifySource(ctx context.Context, site string) (Settings, error) {
	u, err := sourceURL(site)
	if err != nil {
		return n.Settings(), err
	}
	origin, err := verifySource(ctx, u.String())
	if err != nil {
		return n.Settings(), err
	}
	return n.selectSource(origin, findProvider(origin).ID()), nil
}

// Domain is the result of checking a streaming source.
type Domain struct {
	Site              string `json:"site"`     // the origin it ended at, e.g. "https://v2.streameast.ga"
	Host              string `json:"host"`     // "v2.streameast.ga"
	Provider          string `json:"provider"` // "StreamEast"
	Latency           int    `json:"latency"`  // how long the NBA page took, in milliseconds
	Games             int    `json:"games"`
	Available         bool   `json:"available"`
	NeedsVerification bool   `json:"needsVerification"`
	Error             string `json:"error"`
}

// Domains checks the known domains, and the current one, at once, and lists
// their availability, with working sources first.
func (n *NBA) Domains(ctx context.Context) []Domain {
	// Working domains answer in a few seconds; dead ones hang until this.
	ctx, cancel := context.WithTimeout(ctx, 7*time.Second)
	defer cancel()

	candidates := []string{n.site()}
	for _, p := range providers {
		for _, host := range p.KnownSites() {
			candidates = append(candidates, "https://"+host)
		}
	}
	slices.Sort(candidates)
	candidates = slices.Compact(candidates)

	var (
		mu    sync.Mutex
		wg    sync.WaitGroup
		found = map[string]Domain{}
	)
	for _, site := range candidates {
		site := site
		wg.Go(func() {
			start := time.Now()
			p := findProvider(site)
			games, origin, err := p.FetchGames(ctx, site)
			if origin == "" || err != nil {
				origin = site
			}
			d := Domain{
				Site:              origin,
				Provider:          p.Name(),
				Latency:           int(time.Since(start).Milliseconds()),
				Games:             len(games),
				Available:         err == nil,
				NeedsVerification: needsVerification(err),
			}
			if err != nil {
				d.Error = err.Error()
			}
			if u, err := url.Parse(origin); err == nil {
				d.Host = u.Host
			}
			mu.Lock()
			defer mu.Unlock()
			// Domains that redirect to the same site count once, at their
			// fastest.
			if old, ok := found[origin]; !ok || (d.Available && !old.Available) || (d.Available == old.Available && d.Latency < old.Latency) {
				found[origin] = d
			}
		})
	}
	wg.Wait()
	domains := slices.Collect(maps.Values(found))
	slices.SortFunc(domains, func(a, b Domain) int {
		if a.Available != b.Available {
			if a.Available {
				return -1
			}
			return 1
		}
		return a.Latency - b.Latency
	})
	if domains == nil {
		domains = []Domain{}
	}
	return domains
}

// GameList keeps scores available when the selected streaming source fails.
type GameList struct {
	Games             []Game `json:"games"`
	Site              string `json:"site"`
	SourceError       string `json:"sourceError"`
	NeedsVerification bool   `json:"needsVerification"`
	Pinned            *Game  `json:"pinned,omitempty"`
}

// Games lists today's NBA games from the site and ESPN independently, and
// reports source failures separately so scores remain available.
func (n *NBA) Games(ctx context.Context) (GameList, error) {
	site := n.site()
	p := findProvider(site)
	var (
		games               []Game
		origin              string
		sourceErr, scoreErr error
		events              []espnEvent
		wg                  sync.WaitGroup
	)
	wg.Go(func() {
		sourceCtx, cancel := context.WithTimeout(ctx, 7*time.Second)
		defer cancel()
		games, origin, sourceErr = p.FetchGames(sourceCtx, site)
		if needsVerification(sourceErr) && n.shouldRestore(site) {
			// The web view may still be verified from an earlier launch.
			restoreCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
			defer cancel()
			if g, o, err := restoreSource(restoreCtx, site); err == nil {
				games, origin, sourceErr = g, o, nil
			}
		}
	})
	wg.Go(func() { events, scoreErr = espnToday(ctx) })
	wg.Wait()
	result := GameList{Site: site, Games: []Game{}, Pinned: n.pinnedGame()}
	if ctx.Err() != nil {
		return result, ctx.Err()
	}
	if sourceErr != nil {
		result.SourceError = sourceErr.Error()
		result.NeedsVerification = needsVerification(sourceErr)
		if scoreErr != nil {
			return result, errors.Join(sourceErr, scoreErr)
		}
	} else {
		// A refresh started before a source change must not undo that change.
		n.mu.Lock()
		if n.settings.Site == site && origin != site {
			n.settings.Site = origin
			n.settings.Provider = p.ID()
			n.save()
		}
		n.mu.Unlock()
		result.Site = origin
	}
	if merged := mergeEvents(events, games); merged != nil {
		result.Games = merged
	}
	return result, nil
}

// Schedule lists the games of the next few days, from ESPN.
func (n *NBA) Schedule(ctx context.Context) ([]ScheduledGame, error) {
	games, err := FetchSchedule(ctx, 3)
	if games == nil {
		games = []ScheduledGame{}
	}
	return games, err
}

// Watch opens the game in a player window, or brings its window forward
// when it is already open.
func (n *NBA) Watch(game Game) {
	if game.Path == "" || game.Final {
		return
	}
	s := n.Settings()
	openPlayer(s.Site, game, max(s.Server, 1), n.setServer)
}

// setServer remembers the server the user picked, which the next game
// opens on: some servers are down more often than others.
func (n *NBA) setServer(server int) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.settings.Server != server {
		n.settings.Server = server
		n.save()
	}
}

// mainWindow is the game list's window, nil until it opens. Only the main
// thread touches it: WhenReady, menu clicks and Dock clicks run there.
var mainWindow *mygo.Window

// showMainWindow brings the game list forward, opening it again when the
// user closed it.
func showMainWindow() {
	if mainWindow != nil && !mainWindow.IsDestroyed() {
		mainWindow.Show()
		mainWindow.Focus()
		return
	}
	mainWindow = mygo.NewWindow(mygo.WindowOptions{
		Title:                "NBA",
		Width:                920,
		Height:               680,
		MinWidth:             420,
		MinHeight:            360,
		BackgroundColor:      "light-dark(#f4f5f7, #0b0d12)", // the page's --bg in src/style.css
		StateKey:             "main",
		TitleBarStyle:        mygo.TitleBarHidden,
		TitleBarHeight:       40,
		TrafficLightPosition: &mygo.Point{X: 14, Y: 14},
		URL:                  "/",
		// Scores keep refreshing while the window is hidden, minimized or
		// covered by another window, such as the player.
		Page: mygo.PageOptions{BackgroundThrottling: mygo.ThrottlingOff},
	})
}

// appMenu is MyGo's default menu bar with Show Main Window in the File
// menu, to get the game list back once its window is closed.
func appMenu() *mygo.Menu {
	return mygo.NewMenu([]*mygo.MenuItem{
		applicationMenu(),
		{Label: "File", Submenu: []*mygo.MenuItem{
			{
				Label:       "Show Main Window",
				Accelerator: "CmdOrCtrl+1",
				Click:       func(*mygo.MenuItem, *mygo.Window) { showMainWindow() },
			},
			mygo.Separator(),
			{Role: mygo.RoleClose},
		}},
		{Role: mygo.RoleEditMenu},
		{Role: mygo.RoleViewMenu},
		{Role: mygo.RoleWindowMenu},
	})
}

func main() {
	configureUpdates()
	nba := &NBA{wake: make(chan struct{}, 1)}
	mygo.Bind(nba)
	mygo.App.SetMenu(appMenu())
	if runtime.GOOS == "darwin" {
		// Stay in the Dock once the last window closes, as Mac apps do;
		// a listener keeps the app running. Elsewhere it quits.
		mygo.App.OnWindowAllClosed(func() {})
	}
	// Clicking the Dock icon with no window showing opens the game list.
	mygo.App.OnActivate(func(hasVisibleWindows bool) {
		if !hasVisibleWindows {
			showMainWindow()
		}
	})

	mygo.App.WhenReady(func() {
		nba.settings = loadSettings()
		showMainWindow()
		go nba.runMenuBar()
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
