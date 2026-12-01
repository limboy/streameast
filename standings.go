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

func (s espnStanding) label(fallbackRecord string) string {
	record := strings.ReplaceAll(cmp.Or(s.record, fallbackRecord), "-", "–")
	if s.rank <= 0 || s.conference == "" {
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
	at    time.Time
}

var standingsCache = struct {
	sync.Mutex
	seasons map[int]standingsSnapshot
}{seasons: map[int]standingsSnapshot{}}

// The scoreboard dates and detail view share this lookup. Standings are
// optional, so limit how long they can delay scores and fall back to the
// competitor's record if the conference standings are unavailable.
func (s espnSeason) standings(ctx context.Context) map[string]espnStanding {
	if s.Type != espnRegularSeason || s.Year <= 0 {
		return nil
	}
	standingsCache.Lock()
	defer standingsCache.Unlock()
	if snapshot := standingsCache.seasons[s.Year]; time.Since(snapshot.at) < time.Minute {
		return snapshot.teams
	}
	if ctx.Err() != nil {
		return nil
	}
	requestCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	teams := fetchStandings(requestCtx, s.Year)
	if ctx.Err() == nil {
		standingsCache.seasons[s.Year] = standingsSnapshot{teams: teams, at: time.Now()}
	}
	return teams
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
