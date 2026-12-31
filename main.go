package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"log"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
)

// Settings are the user's choices, kept in settings.json in the user data
// directory.
type Settings struct {
	Streams map[string]string `json:"streams,omitempty"` // game ID -> user-supplied stream URL
	P2P     P2PSettings       `json:"p2p"`               // optional P2P player settings
	Pinned  *Game             `json:"pinned,omitempty"`  // game whose live score is in the menu bar
}

// NBA is the service the frontend calls.
type NBA struct {
	mu       sync.Mutex
	settings Settings
	provider StreamProvider
	wake     chan struct{} // tells the menu bar loop to update now
}

func newNBA() *NBA {
	n := &NBA{wake: make(chan struct{}, 1)}
	n.provider = &CustomURLProvider{Lookup: n.streamConfig}
	return n
}

func (n *NBA) streamProvider() StreamProvider {
	if n.provider != nil {
		return n.provider
	}
	return &CustomURLProvider{Lookup: n.streamConfig}
}

func (n *NBA) streamConfig() (map[string]string, P2PSettings) {
	n.mu.Lock()
	defer n.mu.Unlock()
	return maps.Clone(n.settings.Streams), P2PSettings{
		Enabled:  n.settings.P2P.Enabled,
		Trackers: slices.Clone(n.settings.P2P.Trackers),
	}
}

func settingsPath() string {
	dir, err := mygo.App.Path(mygo.PathUserData)
	if err != nil {
		return ""
	}
	return filepath.Join(dir, "settings.json")
}

func loadSettings() Settings {
	s := Settings{
		Streams: map[string]string{},
		P2P:     P2PSettings{Enabled: true},
	}
	if data, err := os.ReadFile(settingsPath()); err == nil {
		_ = json.Unmarshal(data, &s)
	}
	if s.Streams == nil {
		s.Streams = map[string]string{}
	}
	dropStalePin(&s, time.Now())
	return s
}

// dropStalePin forgets a pinned game that cannot be shown any more: without an
// identifier, final, or started over 12 hours ago.
func dropStalePin(s *Settings, now time.Time) {
	p := s.Pinned
	if p != nil && (p.key() == "" || p.Final ||
		(p.Start > 0 && now.Sub(time.Unix(p.Start, 0)) > 12*time.Hour)) {
		s.Pinned = nil
	}
}

func (n *NBA) save() {
	path := settingsPath()
	if path == "" {
		return
	}
	_ = os.MkdirAll(filepath.Dir(path), 0o755)
	data, _ := json.MarshalIndent(n.settings, "", "  ")
	if err := os.WriteFile(path, data, 0o644); err != nil {
		log.Println("saving settings:", err)
	}
}

// Settings returns a snapshot of the current settings.
func (n *NBA) Settings() Settings {
	n.mu.Lock()
	defer n.mu.Unlock()
	s := Settings{
		Streams: maps.Clone(n.settings.Streams),
		P2P: P2PSettings{
			Enabled:  n.settings.P2P.Enabled,
			Trackers: slices.Clone(n.settings.P2P.Trackers),
		},
	}
	if s.Streams == nil {
		s.Streams = map[string]string{}
	}
	if n.settings.Pinned != nil {
		g := *n.settings.Pinned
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
func (n *NBA) Pin(game Game) (Settings, error) {
	if !game.Live || game.Final || game.key() == "" {
		return n.Settings(), errors.New("only live games can be pinned")
	}
	n.mu.Lock()
	if game.StreamURL == "" && n.settings.Streams != nil {
		game.StreamURL = n.settings.Streams[game.key()]
	}
	g := game
	n.settings.Pinned = &g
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

// SetGameStream attaches or clears a user-supplied stream URL for a game.
func (n *NBA) SetGameStream(gameID, streamURL string) (Settings, error) {
	gameID = strings.TrimSpace(gameID)
	if gameID == "" {
		return n.Settings(), errors.New("game ID is required")
	}
	streamURL = strings.TrimSpace(streamURL)
	if streamURL != "" {
		var err error
		streamURL, err = validateStreamURL(streamURL)
		if err != nil {
			return n.Settings(), err
		}
	}

	n.mu.Lock()
	if n.settings.Streams == nil {
		n.settings.Streams = map[string]string{}
	}
	if streamURL == "" {
		delete(n.settings.Streams, gameID)
	} else {
		n.settings.Streams[gameID] = streamURL
	}
	pinnedChanged := false
	if n.settings.Pinned != nil && (n.settings.Pinned.key() == gameID || n.settings.Pinned.ID == gameID) {
		n.settings.Pinned.StreamURL = streamURL
		pinnedChanged = true
	}
	n.save()
	n.mu.Unlock()
	if pinnedChanged {
		n.signalPinned()
	}
	return n.Settings(), nil
}

// SetP2PSettings saves optional P2P playback preferences for the player.
func (n *NBA) SetP2PSettings(cfg P2PSettings) (Settings, error) {
	trackers, err := validateTrackers(cfg.Trackers)
	if err != nil {
		return n.Settings(), err
	}
	n.mu.Lock()
	n.settings.P2P = P2PSettings{
		Enabled:  cfg.Enabled,
		Trackers: trackers,
	}
	n.save()
	n.mu.Unlock()
	return n.Settings(), nil
}

// GameList holds today's ESPN games and the currently pinned menu bar game.
type GameList struct {
	Games  []Game `json:"games"`
	Pinned *Game  `json:"pinned,omitempty"`
}

// Games lists today's NBA games from ESPN and enriches them with any
// user-configured stream URLs from the active StreamProvider.
func (n *NBA) Games(ctx context.Context) (GameList, error) {
	events, err := espnToday(ctx)
	result := GameList{Games: []Game{}, Pinned: n.pinnedGame()}
	if err != nil {
		return result, err
	}
	games := mergeEvents(events, nil)
	provider := n.streamProvider()
	for i := range games {
		if src, ok := provider.Resolve(ctx, games[i]); ok {
			games[i].StreamURL = src.URL
		}
	}
	if games != nil {
		result.Games = games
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

// Watch opens the resolved stream for game in the built-in player window.
func (n *NBA) Watch(ctx context.Context, game Game) error {
	if src, ok := n.streamProvider().Resolve(ctx, game); ok {
		openStreamPlayer(game.key(), *src)
		return nil
	}
	if game.Final || game.key() == "" || game.Home.Name == "" || game.Away.Name == "" {
		return errors.New("no stream available for this game")
	}
	openPlayerWindow(game.key(), streamEastOptions(game))
	return nil
}

// OpenStream opens any validated user-supplied stream URL in the built-in player window.
func (n *NBA) OpenStream(title, streamURL string) error {
	normalized, err := validateStreamURL(streamURL)
	if err != nil {
		return err
	}
	_, p2p := n.streamConfig()
	src := StreamSource{
		URL:      normalized,
		Title:    cmp.Or(strings.TrimSpace(title), "Stream Player"),
		Type:     detectStreamType(normalized),
		P2P:      p2p.Enabled,
		Trackers: p2p.Trackers,
	}
	openStreamPlayer(normalized, src)
	return nil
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
	nba := newNBA()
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
