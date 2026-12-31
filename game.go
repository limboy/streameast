package main

import (
	"cmp"
	"net/http"
	"time"
)

// userAgent is sent with ESPN API requests.
const userAgent = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.0 Safari/605.1.15"

var client = &http.Client{Timeout: 20 * time.Second}

// Team is one side of a game.
type Team struct {
	Name     string `json:"name"`  // "Philadelphia 76ers"
	Short    string `json:"short"` // "76ers"
	Logo     string `json:"logo"`  // an absolute URL, or ""
	LogoDark string `json:"logoDark"`
	Score    string `json:"score"`              // "" before the game
	Color    string `json:"color"`              // the team's primary color, "#008ca8", or ""
	Standing string `json:"standing,omitempty"` // "#3 East · 12–8" or "2–1 series"
}

// Game is an NBA game from ESPN, optionally paired with a user-supplied stream URL.
type Game struct {
	ID        string `json:"id"`
	ESPNID    string `json:"espnId"`              // ESPN's event ID, for game details
	StreamURL string `json:"streamUrl,omitempty"` // user-supplied stream URL for this game
	Home      Team   `json:"home"`
	Away      Team   `json:"away"`
	Start     int64  `json:"start"`           // Unix seconds
	Live      bool   `json:"live"`            // being played now
	Final     bool   `json:"final"`           // the game ended
	Status    string `json:"status"`          // "4th", "Halftime", or "Final"
	Round     string `json:"round,omitempty"` // e.g. "East Semifinals - Game 2"
}

// Title is how windows name the game.
func (g Game) Title() string { return g.Away.Short + " @ " + g.Home.Short }

// key returns the game's stable identifier across ESPN updates, pins, and stream bindings.
func (g Game) key() string { return cmp.Or(g.ESPNID, g.ID) }
