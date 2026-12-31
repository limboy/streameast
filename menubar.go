package main

import (
	"bytes"
	"cmp"
	"context"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"log"
	"math"
	"runtime"
	"strings"
	"time"

	"github.com/egoist/mygo"
)

// pinnedPollEvery is how often the menu bar score is refreshed from ESPN.
const pinnedPollEvery = 20 * time.Second

// pinnedMaxMisses is how many polls in a row may fail, or not find the game,
// before it is unpinned instead of showing a frozen score (about 5 minutes).
const pinnedMaxMisses = 15

// runMenuBar shows the pinned game's live score in the menu bar and keeps it
// fresh until the game ends. The tray icon exists only while a game is pinned.
//
// This runs on its own goroutine: mygo forwards every Tray call to the main
// thread and waits for it, so that is safe.
func (n *NBA) runMenuBar() {
	var (
		tray    *mygo.Tray
		trayKey string
		misses  int
	)
	destroy := func() {
		if tray != nil {
			tray.Destroy()
			tray = nil
		}
		// Forget the attempt, failed or not, so pinning again retries.
		trayKey = ""
	}
	ticker := time.NewTicker(pinnedPollEvery)
	defer ticker.Stop()
	for {
		game := n.pinnedGame()
		if game == nil {
			destroy()
			misses = 0
		} else {
			if trayKey != game.key() {
				destroy()
				misses = 0
				tray = n.newPinnedTray(*game)
				// Remember the attempt too: a failed tray (such as Linux
				// without AppIndicator) is not retried every few seconds.
				trayKey = game.key()
			} else if tray != nil {
				updatePinnedTray(tray, *game)
			}

			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			updated, ok := fetchPinnedGame(ctx, *game)
			cancel()
			if !ok {
				// Offline, blocked, or the game left the scoreboard: do not
				// leave a frozen score in the menu bar forever.
				if misses++; misses >= pinnedMaxMisses && n.unpinGame(*game) {
					destroy()
					continue
				}
			} else {
				misses = 0
				if !updated.Live {
					// The game is final (or no longer being played): show
					// only live scores in the menu bar.
					if n.unpinGame(*game) {
						destroy()
						continue
					}
				} else if n.updatePinnedLive(updated) && tray != nil {
					// Only while updated is still the pinned game, so a game
					// pinned meanwhile never gets this one's score.
					updatePinnedTray(tray, updated)
				}
			}
		}
		select {
		case <-n.wake:
		case <-ticker.C:
		}
	}
}

// fetchPinnedGame gets game's latest score and state from ESPN.
func fetchPinnedGame(ctx context.Context, game Game) (Game, bool) {
	start := time.Now()
	if game.Start > 0 {
		start = time.Unix(game.Start, 0)
	}
	dates := []string{start.In(eastern).Format("20060102")}
	if today := time.Now().In(eastern).Format("20060102"); today != dates[0] {
		dates = append(dates, today)
	}
	for _, date := range dates {
		events, err := fetchScoreboard(ctx, date)
		if err != nil {
			continue
		}
		if updated, ok := pinnedFromEvents(events, game); ok {
			return updated, true
		}
	}
	return game, false
}

// pinnedFromEvents applies game's ESPN event, if events has it.
func pinnedFromEvents(events []espnEvent, game Game) (Game, bool) {
	e, ok := matchEvent(events, game)
	if !ok {
		return game, false
	}
	applyEvent(&game, e)
	return game, true
}

// unpinGame clears the pinned game if it is still game, reporting whether it
// did.
func (n *NBA) unpinGame(game Game) bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.settings.Pinned == nil || n.settings.Pinned.key() != game.key() {
		return false
	}
	n.settings.Pinned = nil
	n.save()
	return true
}

// updatePinnedLive keeps the latest score of the pinned game in memory,
// without writing settings.json on every score change. It reports whether
// game is still the pinned game.
func (n *NBA) updatePinnedLive(game Game) bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.settings.Pinned == nil || n.settings.Pinned.key() != game.key() {
		return false
	}
	if game.StreamURL == "" && n.settings.Streams != nil {
		game.StreamURL = n.settings.Streams[game.key()]
	}
	g := game
	n.settings.Pinned = &g
	return true
}

// newPinnedTray makes the menu bar item showing game's score. Clicking it
// opens the game's player if a stream URL is configured, or brings the main
// window forward.
func (n *NBA) newPinnedTray(game Game) *mygo.Tray {
	opts := mygo.TrayOptions{
		ID:             "pinned-score",
		Icon:           trayIcon(),
		IconIsTemplate: runtime.GOOS == "darwin",
		Title:          menuBarTitle(game),
		ToolTip:        menuBarToolTip(game),
	}
	if runtime.GOOS == "linux" {
		// AppIndicator only shows menus; its items open the player or main window.
		opts.Menu = n.pinnedMenu()
	}
	tray, err := mygo.NewTray(opts)
	if err != nil {
		log.Println("menu bar:", err)
		return nil
	}
	if runtime.GOOS != "linux" {
		tray.OnClick(n.openPinnedGame)
		tray.OnRightClick(func() {
			// The menu is for this right-click only, so that a left click
			// keeps opening the game directly.
			tray.SetMenu(n.pinnedMenu())
			tray.PopUpMenu()
			tray.SetMenu(nil)
		})
	}
	return tray
}

func (n *NBA) pinnedMenu() *mygo.Menu {
	items := []*mygo.MenuItem{}
	if game := n.pinnedGame(); game != nil && game.StreamURL != "" {
		items = append(items, &mygo.MenuItem{
			Label: "Watch Stream",
			Click: func(*mygo.MenuItem, *mygo.Window) { n.openPinnedGame() },
		})
	}
	items = append(items,
		&mygo.MenuItem{Label: "Show Main Window", Click: func(*mygo.MenuItem, *mygo.Window) { showMainWindow() }},
		&mygo.MenuItem{Label: "Unpin from Menu Bar", Click: func(*mygo.MenuItem, *mygo.Window) { n.Unpin() }},
		mygo.Separator(),
		&mygo.MenuItem{Role: mygo.RoleQuit},
	)
	return mygo.NewMenu(items)
}

func updatePinnedTray(tray *mygo.Tray, game Game) {
	tray.SetTitle(menuBarTitle(game))
	tray.SetToolTip(menuBarToolTip(game))
}

// openPinnedGame opens the player when the pinned game has a stream URL,
// otherwise brings the main window forward.
func (n *NBA) openPinnedGame() {
	game := n.pinnedGame()
	if game == nil {
		showMainWindow()
		return
	}
	if !game.Final && n.Watch(context.Background(), *game) == nil {
		return
	}
	showMainWindow()
}

// menuBarTitle is the compact score shown next to the menu bar icon, such as
// "NY 86–88 PHI".
func menuBarTitle(game Game) string {
	return fmt.Sprintf("%s %s–%s %s",
		teamCode(game.Away), cmp.Or(game.Away.Score, "0"),
		cmp.Or(game.Home.Score, "0"), teamCode(game.Home))
}

func menuBarToolTip(game Game) string {
	status := cmp.Or(game.Status, "Live")
	action := "click to open"
	if game.StreamURL != "" {
		action = "click to watch"
	}
	return fmt.Sprintf("%s @ %s · %s — %s", game.Away.Name, game.Home.Name, status, action)
}

// teamCode is the team's short code for the menu bar, such as "NY" or "PHI".
func teamCode(t Team) string {
	if code, ok := espnCodes[strings.ToLower(strings.TrimSpace(t.Name))]; ok {
		return strings.ToUpper(code)
	}
	short := strings.ToUpper(strings.TrimSpace(t.Short))
	if short == "" {
		short = strings.ToUpper(strings.TrimSpace(t.Name))
	}
	if runes := []rune(short); len(runes) > 4 {
		return string(runes[:3])
	}
	return short
}

// trayIcon draws a basketball, black on transparent for macOS to tint, and
// in the app's accent color elsewhere.
func trayIcon() []byte {
	const size = 32
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	ink := color.NRGBA{R: 249, G: 115, B: 22, A: 255}
	if runtime.GOOS == "darwin" {
		ink = color.NRGBA{A: 255}
	}
	inBall := func(x, y float64) bool {
		dx, dy := x-16, y-16
		r := math.Hypot(dx, dy)
		if r > 13 {
			return false
		}
		if r >= 10.5 {
			return true // outline
		}
		if math.Abs(dy) <= 1.1 {
			return true // horizontal seam
		}
		// A curved seam on each side, bowing toward the middle of the ball.
		if r < 9.4 && (math.Abs(dx-(5.4-0.03*dy*dy)) <= 1.1 || math.Abs(dx+(5.4-0.03*dy*dy)) <= 1.1) {
			return true
		}
		return false
	}
	for y := range size {
		for x := range size {
			hits := 0
			for sy := range 4 {
				for sx := range 4 {
					px := float64(x) + (float64(sx)+0.5)/4
					py := float64(y) + (float64(sy)+0.5)/4
					if inBall(px, py) {
						hits++
					}
				}
			}
			if hits > 0 {
				img.SetNRGBA(x, y, color.NRGBA{R: ink.R, G: ink.G, B: ink.B, A: uint8(hits * 255 / 16)})
			}
		}
	}
	var b bytes.Buffer
	_ = png.Encode(&b, img)
	return b.Bytes()
}
