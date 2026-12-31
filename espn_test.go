package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestESPNTime(t *testing.T) {
	for raw, want := range map[string]time.Time{
		"2026-10-31T19:00Z":    time.Date(2026, 10, 31, 19, 0, 0, 0, time.UTC),
		"2026-10-31T19:00:30Z": time.Date(2026, 10, 31, 19, 0, 30, 0, time.UTC),
	} {
		got, err := espnTime(raw)
		if err != nil || !got.Equal(want) {
			t.Errorf("espnTime(%q) = %v, %v; want %v", raw, got, err, want)
		}
	}
	if _, err := espnTime("tomorrow"); err == nil {
		t.Error("espnTime accepted a date it cannot read")
	}
}

// finalEvent is Cleveland 98, Oklahoma City 101, finished.
func finalEvent(id string) espnEvent {
	var e espnEvent
	e.ID = id
	e.Date = "2026-11-02T19:00Z"
	e.Start, _ = espnTime(e.Date)
	e.Competitions = []espnCompetition{{
		Competitors: []espnCompetitor{
			{
				HomeAway: "home", Score: "98",
				Team: espnTeam{Abbreviation: "CLE", DisplayName: "Cleveland Cavaliers", ShortDisplayName: "Cavaliers"},
			},
			{
				HomeAway: "away", Score: "101", Winner: true,
				Team: espnTeam{Abbreviation: "OKC", DisplayName: "Oklahoma City Thunder", ShortDisplayName: "Thunder"},
			},
		},
	}}
	e.Competitions[0].Status.Type.State = "post"
	e.Competitions[0].Status.Type.Completed = true
	e.Competitions[0].Status.Type.Detail = "Final"
	return e
}

func TestMatchEvent(t *testing.T) {
	events := []espnEvent{finalEvent("401")}
	game := Game{
		Home: Team{Name: "Cleveland Cavaliers", Short: "Cavaliers"},
		Away: Team{Name: "Oklahoma City Thunder", Short: "Thunder"},
	}
	if e, ok := matchEvent(events, game); !ok || e.ID != "401" {
		t.Fatalf("matchEvent by teams = %q, %v; want the event", e.ID, ok)
	}
	// The ESPN ID wins even when the names are not the site's.
	byID := Game{ESPNID: "401", Home: Team{Name: "Cavs"}, Away: Team{Name: "Thunder"}}
	if e, ok := matchEvent(events, byID); !ok || e.ID != "401" {
		t.Fatalf("matchEvent by ID = %q, %v; want the event", e.ID, ok)
	}
	// Mirrors may list the teams in the opposite home/away order.
	swapped := Game{
		Home: Team{Name: "Oklahoma City Thunder", Short: "Thunder"},
		Away: Team{Name: "Cleveland Cavaliers", Short: "Cavaliers"},
	}
	if e, ok := matchEvent(events, swapped); !ok || e.ID != "401" {
		t.Errorf("matchEvent with swapped teams = %q, %v; want the event", e.ID, ok)
	}
	unrelated := Game{Home: game.Home, Away: Team{Name: "Chicago Bulls", Short: "Bulls"}}
	if e, ok := matchEvent(events, unrelated); ok {
		t.Errorf("matchEvent matched different opponents to %q", e.ID)
	}
}

func TestMergeEventsReversedTeams(t *testing.T) {
	bulls := Team{Name: "Chicago Bulls", Short: "Bulls", Score: "101"}
	bulls.setLogos("")
	sixers := Team{Name: "Philadelphia 76ers", Short: "76ers", Score: "116"}
	sixers.setLogos("")
	site := Game{
		ID: "site-game", StreamURL: "https://cdn.example.com/live/bulls-76ers.m3u8",
		Home: bulls, Away: sixers,
		Start: 100, Live: true, Status: "4th",
	}
	for _, state := range []string{"pre", "in", "post"} {
		for _, id := range []string{"", "401"} {
			for _, homeFirst := range []bool{true, false} {
				t.Run(fmt.Sprintf("%s/id=%s/homeFirst=%t", state, id, homeFirst), func(t *testing.T) {
					e := finalEvent("401")
					e.Season.Type = espnRegularSeason
					c := &e.Competitions[0]
					c.Status.Type.State = state
					c.Status.Type.Completed = state == "post"
					c.Status.Type.Detail = "3:39 - 4th Quarter"
					if state == "pre" {
						c.Status.Type.Detail = "7:00 PM ET"
					} else if state == "post" {
						c.Status.Type.Detail = "Final"
					}
					c.Competitors = []espnCompetitor{
						{HomeAway: "home", Score: "116", Team: espnTeam{Abbreviation: "PHI", DisplayName: sixers.Name, ShortDisplayName: sixers.Short, Color: "006bb6"}},
						{HomeAway: "away", Score: "101", Team: espnTeam{Abbreviation: "CHI", DisplayName: bulls.Name, ShortDisplayName: bulls.Short, Color: "ce1141"}},
					}
					c.Competitors[0].Records = []espnRecord{{Type: "total", Summary: "16-5"}}
					c.Competitors[1].Records = []espnRecord{{Type: "total", Summary: "7-12"}}
					if !homeFirst {
						c.Competitors[0], c.Competitors[1] = c.Competitors[1], c.Competitors[0]
					}
					g := site
					g.ESPNID = id
					if state == "pre" {
						g.Home.Score, g.Away.Score = "", ""
					}
					games := mergeEvents([]espnEvent{e}, []Game{g})
					if len(games) != 1 {
						t.Fatalf("got %d games, want the site's one", len(games))
					}
					g = games[0]
					wantHome, wantAway := sixers, bulls
					wantHome.Standing, wantAway.Standing = "16–5", "7–12"
					if state == "pre" {
						wantHome.Score, wantAway.Score = "", ""
					} else {
						wantHome.Color, wantAway.Color = "#006bb6", "#ce1141"
					}
					if g.Home != wantHome || g.Away != wantAway {
						t.Errorf("merged teams = home:%+v away:%+v; want home:%+v away:%+v", g.Home, g.Away, wantHome, wantAway)
					}
					if g.ID != site.ID || g.StreamURL != site.StreamURL || g.Start != site.Start || g.ESPNID != e.ID {
						t.Errorf("stream identity changed: %+v", g)
					}
					if g.Title() != "Bulls @ 76ers" {
						t.Errorf("title = %q, want Bulls @ 76ers", g.Title())
					}
					if g.Live != (state == "in") || g.Final != (state == "post") || g.Status != c.Status.Type.Detail {
						t.Errorf("merged state = live:%v final:%v status:%q", g.Live, g.Final, g.Status)
					}
				})
			}
		}
	}
}

func TestRegularSeasonStandings(t *testing.T) {
	var requests int
	mockSourceClient(t, func(req *http.Request) (*http.Response, error) {
		requests++
		if req.URL.Path != "/apis/v2/sports/basketball/nba/standings" || req.URL.Query().Get("season") != "2027" {
			t.Errorf("unexpected ESPN request: %s", req.URL)
		}
		return sourceResponse(req, http.StatusOK, `{"children":[
		  {"abbreviation":"East","isConference":true,"standings":{"entries":[
		    {"team":{"id":"5"},"stats":[{"type":"playoffseed","displayValue":"3"},{"type":"total","displayValue":"12-8"}]}
		  ]}}
		]}`), nil
	})
	e := finalEvent("401")
	e.Season = espnSeason{Year: 2027, Type: espnRegularSeason}
	e.Competitions[0].Competitors[0].Team.ID = "5"
	e.Competitions[0].Competitors[1].Team.ID = "25"
	e.Competitions[0].Competitors[1].Records = []espnRecord{{Type: "total", Summary: "15-4"}}
	e.standings = e.Season.standings(t.Context())
	card, _ := gameFromEvent(e)
	if card.Home.Standing != "#3 East · 12–8" || card.Away.Standing != "15–4" {
		t.Errorf("card standings = %q and %q; want a conference rank with record and a fallback record", card.Home.Standing, card.Away.Standing)
	}
	e.standings = e.Season.standings(t.Context())
	row, _ := scheduledGame(e)
	if row.Home.Standing != card.Home.Standing || row.Away.Standing != card.Away.Standing || requests != 1 {
		t.Errorf("schedule standings = %q and %q after %d standings requests", row.Home.Standing, row.Away.Standing, requests)
	}
}

func TestStandingsRefreshKeepsRanks(t *testing.T) {
	const initial = `{"children":[{"abbreviation":"East","isConference":true,"standings":{"entries":[
	  {"team":{"id":"5"},"stats":[{"type":"playoffseed","displayValue":"3"}]},
	  {"team":{"id":"11"},"stats":[{"type":"playoffseed","displayValue":"12"}]}
	]}}]}`
	const partial = `{"children":[{"abbreviation":"East","isConference":true,"standings":{"entries":[
	  {"team":{"id":"5"},"stats":[{"type":"playoffseed","displayValue":"4"}]},
	  {"team":{"id":"11"},"stats":[{"type":"total","displayValue":"6-14"}]}
	]}}]}`
	const updated = `{"children":[{"abbreviation":"East","isConference":true,"standings":{"entries":[
	  {"team":{"id":"5"},"stats":[{"type":"playoffseed","displayValue":"4"}]},
	  {"team":{"id":"11"},"stats":[{"type":"playoffseed","displayValue":"11"}]}
	]}}]}`
	season := espnSeason{Year: 2027, Type: espnRegularSeason}
	status, body := http.StatusOK, initial
	mockSourceClient(t, func(req *http.Request) (*http.Response, error) {
		return sourceResponse(req, status, body), nil
	})
	expire := func() {
		standingsCache.Lock()
		defer standingsCache.Unlock()
		snapshot := standingsCache.seasons[season.Year]
		snapshot.at = time.Time{}
		standingsCache.seasons[season.Year] = snapshot
	}
	check := func(t *testing.T, ctx context.Context, cavaliers, pacers int) {
		t.Helper()
		teams := season.standings(ctx)
		if teams["5"].rank != cavaliers || teams["11"].rank != pacers {
			t.Errorf("refreshed ranks = %d and %d; want %d and %d", teams["5"].rank, teams["11"].rank, cavaliers, pacers)
		}
	}
	check(t, t.Context(), 3, 12)
	for _, tt := range []struct {
		name   string
		status int
		body   string
	}{
		{"unavailable", http.StatusServiceUnavailable, ""},
		{"malformed", http.StatusOK, `{"children":`},
		{"empty", http.StatusOK, `{"children":[]}`},
		{"partial", http.StatusOK, partial},
	} {
		t.Run(tt.name, func(t *testing.T) {
			expire()
			status, body = tt.status, tt.body
			check(t, t.Context(), 3, 12)
		})
	}
	t.Run("canceled", func(t *testing.T) {
		expire()
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		check(t, ctx, 3, 12)
	})
	expire()
	status, body = http.StatusOK, updated
	check(t, t.Context(), 4, 11)
}

func TestPostseasonScoreboard(t *testing.T) {
	var e espnEvent
	if err := json.Unmarshal([]byte(`{
	  "season":{"type":3,"year":2026},
	  "competitions":[{
	    "competitors":[
	      {"homeAway":"away","team":{"id":"20","displayName":"Philadelphia 76ers"},"record":"0-2","records":[{"type":"total","summary":"45-37"}]},
	      {"homeAway":"home","team":{"id":"18","displayName":"New York Knicks"},"records":[{"type":"total","summary":"53-29"}]}
	    ],
	    "series":{"type":"playoff","competitors":[{"id":"18","wins":2},{"id":"20","wins":0}]},
	    "notes":[{"type":"event","headline":"East Semifinals - Game 2"}]
	  }]
	}`), &e); err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		seasonType        int
		round, home, away string
	}{
		{espnPlayoffs, "East Semifinals - Game 2", "2–0 series", "0–2 series"},
		// ESPN can include a playoff series for the same opponents in an NBA Cup game.
		{espnRegularSeason, "", "53–29", "45–37"},
	} {
		e.Season.Type = tt.seasonType
		g, ok := gameFromEvent(e)
		if !ok || g.Round != tt.round || g.Home.Standing != tt.home || g.Away.Standing != tt.away {
			t.Errorf("season type %d: round %q, home %q, away %q", tt.seasonType, g.Round, g.Home.Standing, g.Away.Standing)
		}
	}
}

func TestPlayoffSummaryUsesPlayoffSeries(t *testing.T) {
	mockSourceClient(t, func(req *http.Request) (*http.Response, error) {
		return sourceResponse(req, http.StatusOK, `{"header":{
		  "season":{"type":3,"year":2026},
		  "gameNote":"East Semifinals - Game 2",
		  "competitions":[{
		    "status":{"type":{"state":"post","detail":"Final"}},
		    "competitors":[
		      {"homeAway":"home","team":{"id":"18","displayName":"New York Knicks"},"score":"108","record":[{"type":"total","summary":"53-29"}]},
		      {"homeAway":"away","team":{"id":"20","displayName":"Philadelphia 76ers"},"score":"102","record":[{"type":"total","summary":"45-37"}]}
		    ],
		    "series":[
		      {"type":"season","competitors":[{"id":"18","wins":2},{"id":"20","wins":2}]},
		      {"type":"playoff","competitors":[{"id":"20","wins":0},{"id":"18","wins":2}]}
		    ]
		  }]
		}}`), nil
	})
	detail, err := fetchSummary(t.Context(), "401871160")
	if err != nil {
		t.Fatal(err)
	}
	if detail.Round != "East Semifinals - Game 2" || detail.Home.Standing != "2–0 series" || detail.Away.Standing != "0–2 series" {
		t.Errorf("playoff detail = %+v", detail)
	}
	if detail.HomeRecord != "53-29" || detail.AwayRecord != "45-37" {
		t.Errorf("summary records = %q and %q", detail.HomeRecord, detail.AwayRecord)
	}
	if detail.Live || !detail.Final {
		t.Errorf("final detail = live:%v final:%v; want live:false final:true", detail.Live, detail.Final)
	}
}

func TestLiveSummary(t *testing.T) {
	mockSourceClient(t, func(req *http.Request) (*http.Response, error) {
		return sourceResponse(req, http.StatusOK, `{"header":{
		  "season":{"type":2,"year":2026},
		  "competitions":[{
		    "status":{"period":3,"type":{"state":"in","detail":"4:12 - 3rd Quarter"}},
		    "competitors":[
		      {"homeAway":"home","team":{"id":"18","abbreviation":"NY","displayName":"New York Knicks"},"score":"78","linescores":[{"displayValue":"25"},{"displayValue":"28"},{"displayValue":"25"}]},
		      {"homeAway":"away","team":{"id":"20","abbreviation":"PHI","displayName":"Philadelphia 76ers"},"score":"74","linescores":[{"displayValue":"22"},{"displayValue":"26"},{"displayValue":"26"}]}
		    ]
		  }]
		},"boxscore":{"teams":[
		  {"team":{"abbreviation":"NY"},"statistics":[{"name":"fieldGoalsMade-fieldGoalsAttempted","displayValue":"30-60"},{"name":"fieldGoalPct","displayValue":"50.0"}]},
		  {"team":{"abbreviation":"PHI"},"statistics":[{"name":"fieldGoalsMade-fieldGoalsAttempted","displayValue":"28-62"},{"name":"fieldGoalPct","displayValue":"45.2"}]}
		]}}`), nil
	})
	detail, err := fetchSummary(t.Context(), "401")
	if err != nil {
		t.Fatal(err)
	}
	if !detail.Live || detail.Final || detail.Status != "4:12 - 3rd Quarter" {
		t.Errorf("live status = live:%v final:%v status:%q", detail.Live, detail.Final, detail.Status)
	}
	if detail.Home.Score != "78" || detail.Away.Score != "74" {
		t.Errorf("live scores = %s-%s; want 78-74", detail.Home.Score, detail.Away.Score)
	}
	if len(detail.Periods) != 3 || len(detail.HomeLine) != 3 || detail.HomeLine[2] != "25" {
		t.Errorf("live line score = periods:%v home:%v", detail.Periods, detail.HomeLine)
	}
	if len(detail.Stats) != 1 || detail.Stats[0].Home != "30-60 (50.0%)" || detail.Stats[0].HomeValue != 50 {
		t.Errorf("live stats = %+v", detail.Stats)
	}
}

func TestMergeEvents(t *testing.T) {
	site := Game{
		ID:        "47990",
		StreamURL: "https://cdn.example.com/live/okc-cle.m3u8",
		Home:      Team{Name: "Cleveland Cavaliers", Short: "Cavaliers"},
		Away:      Team{Name: "Oklahoma City Thunder", Short: "Thunder"},
		Live:      true, Status: "4th",
	}
	games := mergeEvents([]espnEvent{finalEvent("401")}, []Game{site})
	if len(games) != 1 {
		t.Fatalf("got %d games, want the site's one", len(games))
	}
	g := games[0]
	if !g.Final || g.Live || g.Status != "Final" || g.ESPNID != "401" {
		t.Errorf("finished game = %+v; want it final, on ESPN's ID", g)
	}
	if g.Home.Score != "98" || g.Away.Score != "101" {
		t.Errorf("scores = %s-%s, want 98-101", g.Home.Score, g.Away.Score)
	}

	// A game the site no longer lists is added from ESPN.
	games = mergeEvents([]espnEvent{finalEvent("402")}, nil)
	if len(games) != 1 || games[0].ID != "402" || !games[0].Final {
		t.Fatalf("finished game missing from the list: %+v", games)
	}
	if games[0].Home.Name != "Cleveland Cavaliers" || games[0].Away.Score != "101" {
		t.Errorf("finished game = %+v; want ESPN's teams and score", games[0])
	}
}

func TestApplyEventStatus(t *testing.T) {
	for _, tt := range []struct {
		name, state, detail, oldStatus string
		wantLive, wantFinal            bool
		wantStatus                     string
	}{
		{"live period", "in", "3:42 - 4th Quarter", "Halftime", true, false, "3:42 - 4th Quarter"},
		{"missing live period", "in", "", "Halftime", true, false, ""},
		{"pregame", "pre", "7:00 PM ET", "Final", false, false, "7:00 PM ET"},
		{"final overtime", "post", "Final/OT", "4th", false, true, "Final/OT"},
		{"missing final detail", "post", "", "4th", false, true, "Final"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			e := finalEvent("401")
			e.Competitions[0].Status.Type.State = tt.state
			e.Competitions[0].Status.Type.Completed = tt.wantFinal
			e.Competitions[0].Status.Type.Detail = tt.detail
			g := Game{Status: tt.oldStatus}
			applyEvent(&g, e)
			if g.Live != tt.wantLive || g.Final != tt.wantFinal || g.Status != tt.wantStatus {
				t.Fatalf("merged state = live:%v final:%v status:%q; want live:%v final:%v status:%q", g.Live, g.Final, g.Status, tt.wantLive, tt.wantFinal, tt.wantStatus)
			}
			if tt.wantLive && (g.Home.Score != "98" || g.Away.Score != "101") {
				t.Fatalf("live scores = %s-%s; want 98-101", g.Home.Score, g.Away.Score)
			}
		})
	}
}

func TestSortGames(t *testing.T) {
	games := []Game{
		{ID: "final", Final: true, Start: 100},
		{ID: "upcoming", Start: 300},
		{ID: "live", Live: true, Start: 200},
	}
	sortGames(games)
	want := []string{"live", "upcoming", "final"}
	for i, id := range want {
		if games[i].ID != id {
			t.Errorf("games[%d] = %q, want %q", i, games[i].ID, id)
		}
	}
}

func TestESPNHostFallback(t *testing.T) {
	var (
		mu       sync.Mutex
		hosts    []string
		statuses = map[string]int{
			"site.web.api.espn.com": http.StatusOK,
			"site.api.espn.com":     http.StatusOK,
		}
		lastHeader http.Header
	)
	boardJSON, err := json.Marshal(map[string]any{"events": []espnEvent{finalEvent("401")}})
	if err != nil {
		t.Fatal(err)
	}
	mockSourceClient(t, func(req *http.Request) (*http.Response, error) {
		mu.Lock()
		hosts = append(hosts, req.URL.Host)
		status := statuses[req.URL.Host]
		lastHeader = req.Header.Clone()
		mu.Unlock()
		if err := req.Context().Err(); err != nil {
			return nil, err
		}
		if status != http.StatusOK {
			return sourceResponse(req, status, "blocked"), nil
		}
		return sourceResponse(req, http.StatusOK, string(boardJSON)), nil
	})

	takeHosts := func() []string {
		mu.Lock()
		defer mu.Unlock()
		out := slices.Clone(hosts)
		hosts = nil
		return out
	}

	// 1. Primary host succeeds in 1 request with expected browser/JSON headers.
	events, err := fetchScoreboard(t.Context(), "20261102")
	if err != nil || len(events) != 1 {
		t.Fatalf("primary fetchScoreboard = %d events, %v", len(events), err)
	}
	if got := takeHosts(); !slices.Equal(got, []string{"site.web.api.espn.com"}) {
		t.Fatalf("primary hosts = %v, want [site.web.api.espn.com]", got)
	}
	mu.Lock()
	hdr := lastHeader
	mu.Unlock()
	if hdr.Get("User-Agent") != userAgent ||
		hdr.Get("Accept") != "application/json" ||
		hdr.Get("Accept-Language") != "en-US,en;q=0.9" {
		t.Fatalf("unexpected ESPN request headers: %+v", hdr)
	}

	// 2. Primary 403 falls back to site.api.espn.com and sticks to it.
	mu.Lock()
	statuses["site.web.api.espn.com"] = http.StatusForbidden
	statuses["site.api.espn.com"] = http.StatusOK
	mu.Unlock()
	if events, err := fetchScoreboard(t.Context(), "20261102"); err != nil || len(events) != 1 {
		t.Fatalf("fallback fetchScoreboard = %d events, %v", len(events), err)
	}
	if got := takeHosts(); !slices.Equal(got, []string{"site.web.api.espn.com", "site.api.espn.com"}) {
		t.Fatalf("fallback hosts = %v, want [site.web.api.espn.com site.api.espn.com]", got)
	}
	if events, err := fetchScoreboard(t.Context(), "20261102"); err != nil || len(events) != 1 {
		t.Fatalf("sticky fallback fetchScoreboard = %d events, %v", len(events), err)
	}
	if got := takeHosts(); !slices.Equal(got, []string{"site.api.espn.com"}) {
		t.Fatalf("sticky fallback hosts = %v, want [site.api.espn.com]", got)
	}

	// 3. When sticky fallback returns 403, switches back to site.web.api.espn.com.
	mu.Lock()
	statuses["site.api.espn.com"] = http.StatusForbidden
	statuses["site.web.api.espn.com"] = http.StatusOK
	mu.Unlock()
	if events, err := fetchScoreboard(t.Context(), "20261102"); err != nil || len(events) != 1 {
		t.Fatalf("switch-back fetchScoreboard = %d events, %v", len(events), err)
	}
	if got := takeHosts(); !slices.Equal(got, []string{"site.api.espn.com", "site.web.api.espn.com"}) {
		t.Fatalf("switch-back hosts = %v, want [site.api.espn.com site.web.api.espn.com]", got)
	}
	if events, err := fetchScoreboard(t.Context(), "20261102"); err != nil || len(events) != 1 {
		t.Fatalf("post-switch fetchScoreboard = %d events, %v", len(events), err)
	}
	if got := takeHosts(); !slices.Equal(got, []string{"site.web.api.espn.com"}) {
		t.Fatalf("post-switch hosts = %v, want [site.web.api.espn.com]", got)
	}

	// 4. When both hosts fail, returns the primary error rather than the fallback's 403.
	mu.Lock()
	statuses["site.web.api.espn.com"] = http.StatusNotFound
	statuses["site.api.espn.com"] = http.StatusForbidden
	mu.Unlock()
	_, err = fetchScoreboard(t.Context(), "20261102")
	if err == nil || !strings.Contains(err.Error(), "Not Found") {
		t.Fatalf("both-failed error = %v, want Not Found from primary", err)
	}
	if got := takeHosts(); !slices.Equal(got, []string{"site.web.api.espn.com", "site.api.espn.com"}) {
		t.Fatalf("both-failed hosts = %v, want [site.web.api.espn.com site.api.espn.com]", got)
	}

	// 5. Already-canceled context does not retry the second host.
	canceledCtx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := fetchScoreboard(canceledCtx, "20261102"); err == nil {
		t.Fatal("canceled fetchScoreboard succeeded")
	}
	if got := takeHosts(); len(got) > 1 {
		t.Fatalf("canceled hosts = %v, want at most 1 attempt without retry", got)
	}

	// 6. FetchSchedule succeeds across host fallback.
	espnHostIndex.Store(0)
	mu.Lock()
	statuses["site.web.api.espn.com"] = http.StatusForbidden
	statuses["site.api.espn.com"] = http.StatusOK
	mu.Unlock()
	games, err := FetchSchedule(t.Context(), 1)
	if err != nil || len(games) == 0 {
		t.Fatalf("FetchSchedule = %d games, %v", len(games), err)
	}
	got := takeHosts()
	if !slices.Contains(got, "site.web.api.espn.com") || !slices.Contains(got, "site.api.espn.com") {
		t.Fatalf("FetchSchedule hosts = %v, want fallback from primary to secondary", got)
	}
}
