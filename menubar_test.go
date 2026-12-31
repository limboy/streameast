package main

import (
	"bytes"
	"image/png"
	"testing"
	"time"
)

func TestMenuBarTitle(t *testing.T) {
	game := Game{
		Away: Team{Name: "New York Knicks", Short: "Knicks", Score: "86"},
		Home: Team{Name: "Philadelphia 76ers", Short: "76ers", Score: "88"},
	}
	if got := menuBarTitle(game); got != "NY 86–88 PHI" {
		t.Errorf("menuBarTitle = %q, want %q", got, "NY 86–88 PHI")
	}

	game.Away = Team{Name: "Some Team", Short: "Thunder"}
	game.Home = Team{Name: "Utah Jazz", Short: "Jazz", Score: ""}
	if got := menuBarTitle(game); got != "THU 0–0 UTAH" {
		t.Errorf("menuBarTitle fallback = %q, want %q", got, "THU 0–0 UTAH")
	}

	if got := menuBarToolTip(game); got != "Some Team @ Utah Jazz · Live — click to open" {
		t.Errorf("menuBarToolTip = %q", got)
	}

	game.StreamURL = "https://cdn.example.com/live.m3u8"
	if got := menuBarToolTip(game); got != "Some Team @ Utah Jazz · Live — click to watch" {
		t.Errorf("menuBarToolTip with stream = %q", got)
	}
}

func TestPinnedFromEvents(t *testing.T) {
	game := Game{
		ID: "401", ESPNID: "401", Live: true,
		Away: Team{Name: "Oklahoma City Thunder", Short: "Thunder"},
		Home: Team{Name: "Cleveland Cavaliers", Short: "Cavaliers"},
	}
	live := finalEvent("401")
	live.Competitions[0].Status.Type.State = "in"
	live.Competitions[0].Status.Type.Completed = false
	live.Competitions[0].Status.Type.Detail = "3:42 - 4th Quarter"
	updated, ok := pinnedFromEvents([]espnEvent{live}, game)
	if !ok || !updated.Live || updated.Final || updated.Status != "3:42 - 4th Quarter" {
		t.Errorf("pinned live = ok:%v live:%v final:%v status:%q", ok, updated.Live, updated.Final, updated.Status)
	}
	if updated.Home.Score != "98" || updated.Away.Score != "101" {
		t.Errorf("pinned scores = %s-%s; want 98-101", updated.Home.Score, updated.Away.Score)
	}

	updated, ok = pinnedFromEvents([]espnEvent{finalEvent("401")}, game)
	if !ok || updated.Live || !updated.Final {
		t.Errorf("pinned final = ok:%v live:%v final:%v", ok, updated.Live, updated.Final)
	}

	other := finalEvent("other")
	other.Competitions[0].Competitors[0].Team = espnTeam{Abbreviation: "BOS", DisplayName: "Boston Celtics", ShortDisplayName: "Celtics"}
	other.Competitions[0].Competitors[1].Team = espnTeam{Abbreviation: "MIA", DisplayName: "Miami Heat", ShortDisplayName: "Heat"}
	if _, ok := pinnedFromEvents([]espnEvent{other}, game); ok {
		t.Error("matched an unrelated game")
	}
}

func TestPinRejectsNonLive(t *testing.T) {
	n := newNBA()
	for _, game := range []Game{
		{ID: "401", Final: true},
		{ID: "401"},
		{Live: true},
	} {
		if _, err := n.Pin(game); err == nil {
			t.Errorf("Pin(%+v) succeeded, want an error", game)
		}
	}
}

func TestPinUnpin(t *testing.T) {
	n := newNBA()
	game := Game{ID: "401", ESPNID: "401", Live: true}
	settings, err := n.Pin(game)
	if err != nil || settings.Pinned == nil || settings.Pinned.key() != "401" {
		t.Fatalf("Pin = %+v, %v", settings.Pinned, err)
	}
	if len(n.wake) != 1 {
		t.Error("Pin did not wake the menu bar loop")
	}
	if p := n.pinnedGame(); p == nil || p.key() != "401" {
		t.Errorf("pinnedGame = %+v", p)
	}
	<-n.wake
	if settings = n.Unpin(); settings.Pinned != nil || n.pinnedGame() != nil {
		t.Error("Unpin left a pinned game")
	}
	if len(n.wake) != 1 {
		t.Error("Unpin did not wake the menu bar loop")
	}
	<-n.wake
	n.Unpin() // nothing pinned: no wake-up
	if len(n.wake) != 0 {
		t.Error("Unpin of nothing woke the loop")
	}
}

func TestUnpinGameAndUpdatePinnedLive(t *testing.T) {
	n := newNBA()
	a := Game{ID: "401", ESPNID: "401", Live: true}
	b := Game{ID: "402", ESPNID: "402", Live: true}
	n.settings.Pinned = &a

	updated := a
	updated.Status = "Q4"
	if !n.updatePinnedLive(updated) || n.pinnedGame().Status != "Q4" {
		t.Error("updatePinnedLive did not update the pinned game")
	}
	if n.updatePinnedLive(b) || n.pinnedGame().key() != "401" {
		t.Error("updatePinnedLive touched a different game")
	}
	if n.unpinGame(b) || n.pinnedGame() == nil {
		t.Error("unpinGame cleared a different game")
	}
	if !n.unpinGame(a) || n.pinnedGame() != nil {
		t.Error("unpinGame did not clear the pinned game")
	}
	if n.unpinGame(a) || n.updatePinnedLive(a) {
		t.Error("nothing is pinned, but unpinGame or updatePinnedLive reported success")
	}
}

func TestDropStalePin(t *testing.T) {
	now := time.Now()
	tests := []struct {
		name string
		game Game
		keep bool
	}{
		{"live", Game{ID: "401", Live: true, Start: now.Add(-2 * time.Hour).Unix()}, true},
		{"no start", Game{ID: "401", Live: true}, true},
		{"no id", Game{Live: true, Start: now.Unix()}, false},
		{"final", Game{ID: "401", Final: true, Start: now.Unix()}, false},
		{"old", Game{ID: "401", Live: true, Start: now.Add(-13 * time.Hour).Unix()}, false},
	}
	for _, tt := range tests {
		s := Settings{Pinned: &tt.game}
		dropStalePin(&s, now)
		if (s.Pinned != nil) != tt.keep {
			t.Errorf("%s: kept = %v, want %v", tt.name, s.Pinned != nil, tt.keep)
		}
	}
	dropStalePin(&Settings{}, now) // nothing pinned
}

func TestTrayIcon(t *testing.T) {
	if _, err := png.Decode(bytes.NewReader(trayIcon())); err != nil {
		t.Fatalf("tray icon is not a PNG: %v", err)
	}
}
