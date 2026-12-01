package main

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

const standingsURL = "https://site.api.espn.com/apis/v2/sports/basketball/nba/standings?season=%d&seasontype=2"

type espnStanding struct {
	conference string
	rank       int
	record     string
}

func (s espnStanding) hasRank() bool {
	return s.rank > 0 && s.conference != ""
}

func (s espnStanding) label(fallbackRecord string) string {
	record := strings.ReplaceAll(cmp.Or(s.record, fallbackRecord), "-", "–")
	if !s.hasRank() {
		return record
	}
	rank := fmt.Sprintf("#%d %s", s.rank, s.conference)
	if record == "" {
		return rank
	}
	return rank + " · " + record
}

type standingsSnapshot struct {
	teams map[string]espnStanding
	at    time.Time // last refresh attempt
}

var standingsCache = struct {
	sync.Mutex
	seasons map[int]standingsSnapshot
}{seasons: map[int]standingsSnapshot{}}

// The game list, schedule, and detail view share the last usable standings
// for each season. Limit refresh time so standings cannot hold up scores.
func (s espnSeason) standings(ctx context.Context) map[string]espnStanding {
	if s.Type != espnRegularSeason || s.Year <= 0 {
		return nil
	}
	standingsCache.Lock()
	defer standingsCache.Unlock()
	snapshot := standingsCache.seasons[s.Year]
	now := time.Now()
	if now.Sub(snapshot.at) < time.Minute || ctx.Err() != nil {
		return snapshot.teams
	}
	requestCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	teams := fetchStandings(requestCtx, s.Year)
	if ctx.Err() != nil {
		return snapshot.teams
	}
	if canReplaceStandings(snapshot.teams, teams) {
		snapshot.teams = teams
	}
	snapshot.at = now
	standingsCache.seasons[s.Year] = snapshot
	return snapshot.teams
}

// Keep ranks from a single table so a partial refresh cannot remove ranks
// or mix teams' positions from different points in time.
func canReplaceStandings(previous, next map[string]espnStanding) bool {
	if len(next) == 0 {
		return false
	}
	for id, standing := range previous {
		if standing.hasRank() && !next[id].hasRank() {
			return false
		}
	}
	return true
}

func fetchStandings(ctx context.Context, year int) map[string]espnStanding {
	req, err := http.NewRequestWithContext(ctx, "GET", fmt.Sprintf(standingsURL, year), nil)
	if err != nil {
		return nil
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil
	}
	var table struct {
		Children []struct {
			IsConference bool   `json:"isConference"`
			Abbreviation string `json:"abbreviation"`
			Standings    struct {
				Entries []struct {
					Team  espnTeam `json:"team"`
					Stats []struct {
						Type         string `json:"type"`
						DisplayValue string `json:"displayValue"`
					} `json:"stats"`
				} `json:"entries"`
			} `json:"standings"`
		} `json:"children"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&table); err != nil {
		return nil
	}
	teams := map[string]espnStanding{}
	for _, group := range table.Children {
		if !group.IsConference {
			continue
		}
		for _, entry := range group.Standings.Entries {
			if entry.Team.ID == "" {
				continue
			}
			standing := espnStanding{conference: group.Abbreviation}
			for _, stat := range entry.Stats {
				switch stat.Type {
				case "playoffseed":
					standing.rank, _ = strconv.Atoi(stat.DisplayValue)
				case "total":
					standing.record = stat.DisplayValue
				}
			}
			teams[entry.Team.ID] = standing
		}
	}
	return teams
}
