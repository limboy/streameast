package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// eastern is the time zone ESPN schedules and dates its games by.
var eastern = func() *time.Location {
	if loc, err := time.LoadLocation("America/New_York"); err == nil {
		return loc
	}
	return time.FixedZone("EDT", -4*3600)
}()

const (
	scoreboardPath = "/apis/site/v2/sports/basketball/nba/scoreboard?dates=%s"
	summaryPath    = "/apis/site/v2/sports/basketball/nba/summary?event=%s"

	espnRegularSeason = 2
	espnPlayoffs      = 3
	espnPlayIn        = 5
)

// espnHosts are tried in order: site.web.api.espn.com serves the same NBA JSON
// endpoints without Akamai blocks that hit site.api.espn.com on some networks.
var espnHosts = []string{
	"site.web.api.espn.com",
	"site.api.espn.com",
}

var espnHostIndex atomic.Int32

func isESPNHost(host string) bool {
	return slices.Contains(espnHosts, host)
}

func espnGet(ctx context.Context, path string) (*http.Response, error) {
	start := int(espnHostIndex.Load()) % len(espnHosts)
	var firstErr error
	for i := range espnHosts {
		if i > 0 && ctx.Err() != nil {
			return nil, firstErr
		}
		idx := (start + i) % len(espnHosts)
		req, err := http.NewRequestWithContext(ctx, "GET", "https://"+espnHosts[idx]+path, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("User-Agent", userAgent)
		req.Header.Set("Accept", "application/json")
		req.Header.Set("Accept-Language", "en-US,en;q=0.9")
		resp, err := client.Do(req)
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			if ctx.Err() != nil {
				return nil, firstErr
			}
			continue
		}
		if resp.StatusCode == http.StatusOK {
			if idx != start {
				espnHostIndex.CompareAndSwap(int32(start), int32(idx))
			}
			return resp, nil
		}
		if firstErr == nil {
			firstErr = fmt.Errorf("ESPN answered %s", resp.Status)
		}
		io.Copy(io.Discard, io.LimitReader(resp.Body, 4<<10))
		resp.Body.Close()
	}
	return nil, firstErr
}

type espnSeason struct {
	Year int `json:"year"`
	Type int `json:"type"`
}

// espnStatus is where a game stands.
type espnStatus struct {
	Period int `json:"period"`
	Type   struct {
		State     string `json:"state"`     // "pre", "in", "post"
		Completed bool   `json:"completed"` // the game is over
		Detail    string `json:"detail"`    // "Final", "Final/OT", "4th Qtr"
	} `json:"type"`
}

// isFinal tells whether the game ended.
func (s espnStatus) isFinal() bool {
	return s.Type.Completed || s.Type.State == "post"
}

// espnTeam is a team as ESPN gives it.
type espnTeam struct {
	ID               string `json:"id"`
	Abbreviation     string `json:"abbreviation"`
	DisplayName      string `json:"displayName"`
	ShortDisplayName string `json:"shortDisplayName"`
	Logo             string `json:"logo"`  // on a scoreboard; a summary lists "logos"
	Color            string `json:"color"` // "4e008e", without the #
}

// espnLine is one period's score.
type espnLine struct {
	DisplayValue string `json:"displayValue"`
}

// espnRecord is a team's win-loss record.
type espnRecord struct {
	Type    string `json:"type"` // "total" or "overall" for the overall record
	Summary string `json:"summary"`
}

// espnCompetitor is one side of a game.
type espnCompetitor struct {
	HomeAway   string          `json:"homeAway"`
	Winner     bool            `json:"winner"`
	Score      string          `json:"score"`
	Team       espnTeam        `json:"team"`
	Linescores []espnLine      `json:"linescores"`
	Record     json.RawMessage `json:"record"`  // a summary's records, or a scoreboard's series record string
	Records    []espnRecord    `json:"records"` // a scoreboard's season records
}

// record returns the team's overall record, e.g. "6-1".
func (c espnCompetitor) record() string {
	records := c.Records
	if len(records) == 0 && len(c.Record) > 0 && c.Record[0] == '[' {
		if err := json.Unmarshal(c.Record, &records); err != nil {
			return ""
		}
	}
	for _, r := range records {
		if r.Type == "total" || r.Type == "overall" {
			return r.Summary
		}
	}
	return ""
}

func (c espnCompetitor) asTeam(standing string) Team {
	t := Team{
		Name: c.Team.DisplayName, Short: c.Team.ShortDisplayName, Logo: c.Team.Logo,
		Color: espnColor(c.Team.Color), Standing: standing,
	}
	if t.Short == "" {
		t.Short = teamShort(t.Name)
	}
	t.setLogos(c.Team.Abbreviation)
	return t
}

// espnSeries gives the score in a best-of-seven series as of this game.
type espnSeries struct {
	Type        string `json:"type"`
	Competitors []struct {
		ID   string `json:"id"`
		Wins *int   `json:"wins"`
	} `json:"competitors"`
}

func (s espnSeries) record(teamID string) string {
	if s.Type != "playoff" || len(s.Competitors) != 2 || teamID == "" {
		return ""
	}
	team, opponent := s.Competitors[0], s.Competitors[1]
	if team.ID != teamID {
		team, opponent = opponent, team
	}
	if team.ID != teamID || opponent.ID == "" || opponent.ID == teamID || team.Wins == nil || opponent.Wins == nil {
		return ""
	}
	return fmt.Sprintf("%d–%d series", *team.Wins, *opponent.Wins)
}

// espnBroadcast lists the networks showing a game.
type espnBroadcast struct {
	Names []string `json:"names"`
}

// espnCompetition is one game of an event; ESPN lists exactly one.
type espnCompetition struct {
	Date        string           `json:"date"` // "2026-10-31T19:00Z"
	Status      espnStatus       `json:"status"`
	Competitors []espnCompetitor `json:"competitors"`
	Broadcasts  []espnBroadcast  `json:"broadcasts"`
	Series      espnSeries       `json:"series"`
	Notes       []struct {
		Type     string `json:"type"`
		Headline string `json:"headline"`
	} `json:"notes"`
}

func (c espnCompetition) round(seasonType int) string {
	for _, note := range c.Notes {
		if note.Type == "event" && note.Headline != "" {
			return postseasonRound(seasonType, note.Headline)
		}
	}
	return postseasonRound(seasonType, "")
}

func postseasonRound(seasonType int, note string) string {
	switch seasonType {
	case espnPlayoffs:
		return cmp.Or(note, "NBA Playoffs")
	case espnPlayIn:
		return cmp.Or(note, "NBA Play-In")
	default:
		return ""
	}
}

func (c espnCompetition) standing(x espnCompetitor, seasonType int, standings map[string]espnStanding) string {
	switch seasonType {
	case espnRegularSeason:
		return standings[x.Team.ID].label(x.record())
	case espnPlayoffs:
		return c.Series.record(x.Team.ID)
	default:
		return ""
	}
}

// espnEvent is a game on ESPN's scoreboard.
type espnEvent struct {
	ID           string            `json:"id"`
	Date         string            `json:"date"` // "2026-10-31T19:00Z"
	Season       espnSeason        `json:"season"`
	Competitions []espnCompetition `json:"competitions"`
	Start        time.Time         `json:"-"` // Date, parsed
	standings    map[string]espnStanding
}

// comp returns the event's game.
func (e espnEvent) comp() (espnCompetition, bool) {
	if len(e.Competitions) == 0 {
		return espnCompetition{}, false
	}
	return e.Competitions[0], true
}

// status returns where the event's game stands.
func (e espnEvent) status() espnStatus {
	c, _ := e.comp()
	return c.Status
}

// scoreboardDays caches the days fetched while the app runs, as the game
// list asks for them again every minute.
var scoreboardDays = struct {
	sync.Mutex
	day map[string]espnDay
}{day: map[string]espnDay{}}

type espnDay struct {
	events []espnEvent
	at     time.Time
}

// espnScoreboard lists the games of date, a US Eastern date such as
// "20261103". It is cached briefly: scores change during a game.
func espnScoreboard(ctx context.Context, date string) ([]espnEvent, error) {
	scoreboardDays.Lock()
	if day, ok := scoreboardDays.day[date]; ok && time.Since(day.at) < 45*time.Second {
		events := day.events
		scoreboardDays.Unlock()
		return events, nil
	}
	scoreboardDays.Unlock()

	events, err := fetchScoreboard(ctx, date)
	if err != nil {
		return nil, err
	}
	scoreboardDays.Lock()
	for d, day := range scoreboardDays.day {
		if time.Since(day.at) > time.Hour {
			delete(scoreboardDays.day, d)
		}
	}
	scoreboardDays.day[date] = espnDay{events: events, at: time.Now()}
	scoreboardDays.Unlock()
	return events, nil
}

// espnTime parses ESPN's dates, "2026-10-31T19:00Z": minutes, not seconds.
func espnTime(s string) (time.Time, error) {
	for _, layout := range []string{"2006-01-02T15:04Z07:00", time.RFC3339} {
		if t, err := time.Parse(layout, s); err == nil {
			return t, nil
		}
	}
	return time.Time{}, fmt.Errorf("ESPN gave an unreadable date %q", s)
}

func fetchScoreboard(ctx context.Context, date string) ([]espnEvent, error) {
	resp, err := espnGet(ctx, fmt.Sprintf(scoreboardPath, date))
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	var board struct {
		Events []espnEvent `json:"events"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&board); err != nil {
		return nil, err
	}
	for i := range board.Events {
		e := &board.Events[i]
		if t, err := espnTime(e.Date); err == nil {
			e.Start = t
		}
	}
	return board.Events, nil
}

// espnToday lists the games that start today, by the user's own clock. A
// game on today's date may be on any of three US Eastern dates, depending on
// the user's time zone.
func espnToday(ctx context.Context) ([]espnEvent, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	today := time.Now()
	var dates []string
	for d := -1; d <= 1; d++ {
		dates = append(dates, today.AddDate(0, 0, d).In(eastern).Format("20060102"))
	}

	var (
		mu     sync.Mutex
		wg     sync.WaitGroup
		events []espnEvent
		errs   []error
		loaded int
	)
	for _, date := range dates {
		wg.Go(func() {
			day, err := espnScoreboard(ctx, date)
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				errs = append(errs, err)
				return
			}
			loaded++
			for _, e := range day {
				if sameDay(e.Start, today) {
					events = append(events, e)
				}
			}
		})
	}
	wg.Wait()
	if loaded == 0 {
		return nil, errors.Join(errs...)
	}
	for i := range events {
		events[i].standings = events[i].Season.standings(ctx)
	}
	return events, nil
}

// sameDay tells whether a and b fall on the same date, where the user is.
func sameDay(a, b time.Time) bool {
	a, b = a.In(time.Local), b.In(time.Local)
	ay, am, ad := a.Date()
	by, bm, bd := b.Date()
	return ay == by && am == bm && ad == bd
}

// mergeEvents keeps stream paths for matched games and adds the scores of
// games the source no longer lists or could not load.
func mergeEvents(events []espnEvent, games []Game) []Game {
	seen := map[string]bool{}
	for i := range games {
		if e, ok := matchEvent(events, games[i]); ok {
			seen[e.ID] = true
			applyEvent(&games[i], e)
		}
	}
	for _, e := range events {
		if seen[e.ID] {
			continue
		}
		if g, ok := gameFromEvent(e); ok {
			games = append(games, g)
		}
	}
	sortGames(games)
	return games
}

// matchEvent finds the ESPN event of game, by its ESPN ID or, for a page
// from an older mirror, by its teams.
func matchEvent(events []espnEvent, game Game) (espnEvent, bool) {
	if game.ESPNID != "" {
		for _, e := range events {
			if e.ID == game.ESPNID {
				return e, true
			}
		}
	}
	if game.Home.Name == "" || game.Away.Name == "" {
		return espnEvent{}, false
	}
	for _, e := range events {
		c, ok := e.comp()
		if !ok || len(c.Competitors) != 2 {
			continue
		}
		var home, away espnCompetitor
		for _, x := range c.Competitors {
			if x.HomeAway == "home" {
				home = x
			} else {
				away = x
			}
		}
		if (sameTeam(game.Home, home) && sameTeam(game.Away, away)) ||
			(sameTeam(game.Home, away) && sameTeam(game.Away, home)) {
			return e, true
		}
	}
	return espnEvent{}, false
}

// sameTeam tells whether a team of the site is the ESPN competitor.
func sameTeam(t Team, c espnCompetitor) bool {
	if code, ok := espnCodes[strings.ToLower(strings.TrimSpace(t.Name))]; ok {
		return strings.EqualFold(code, c.Team.Abbreviation)
	}
	short := t.Short
	if short == "" {
		short = teamShort(t.Name)
	}
	return strings.EqualFold(short, c.Team.ShortDisplayName)
}

// applyEvent updates game with where ESPN says it stands.
func applyEvent(game *Game, e espnEvent) {
	if game.ESPNID == "" {
		game.ESPNID = e.ID
	}
	c, _ := e.comp()
	// The site's home/away labels can be reversed. Align whole teams with
	// ESPN before assigning scores and colors, so they stay with the team.
	for _, x := range c.Competitors {
		if (x.HomeAway == "home" && sameTeam(game.Away, x)) ||
			(x.HomeAway == "away" && sameTeam(game.Home, x)) {
			game.Home, game.Away = game.Away, game.Home
			break
		}
	}
	s := e.status()
	game.Live = s.Type.State == "in"
	game.Final = s.isFinal()
	game.Round = c.round(e.Season.Type)
	if game.Final {
		// ESPN knows "Final" from "Final/OT".
		game.Status = s.Type.Detail
		if game.Status == "" {
			game.Status = "Final"
		}
	} else {
		// Keep the period in sync with the state and scores from ESPN.
		game.Status = s.Type.Detail
	}
	for _, x := range c.Competitors {
		t := &game.Away
		if x.HomeAway == "home" {
			t = &game.Home
		}
		t.Standing = c.standing(x, e.Season.Type, e.standings)
		if !game.Final && !game.Live {
			continue
		}
		if x.Score != "" {
			t.Score = x.Score
		}
		if t.Color == "" {
			t.Color = espnColor(x.Team.Color)
		}
	}
}

// gameFromEvent builds a score card without a stream URL. The frontend only
// offers playback for games that also have a path from the streaming site.
func gameFromEvent(e espnEvent) (Game, bool) {
	c, ok := e.comp()
	if !ok {
		return Game{}, false
	}
	s := e.status()
	g := Game{
		ID: e.ID, ESPNID: e.ID, Start: e.Start.Unix(),
		Live: s.Type.State == "in", Final: s.isFinal(), Status: s.Type.Detail, Round: c.round(e.Season.Type),
	}
	if g.Final && g.Status == "" {
		g.Status = "Final"
	}
	for _, x := range c.Competitors {
		t := x.asTeam(c.standing(x, e.Season.Type, e.standings))
		if g.Live || g.Final {
			t.Score = x.Score
		}
		if x.HomeAway == "home" {
			g.Home = t
		} else {
			g.Away = t
		}
	}
	return g, g.Home.Name != "" && g.Away.Name != ""
}

// sortGames puts the live games first, then today's games still to come,
// and the finished ones last, newest first.
func sortGames(games []Game) {
	rank := func(g Game) int {
		switch {
		case g.Live:
			return 0
		case g.Final:
			return 2
		}
		return 1
	}
	slices.SortStableFunc(games, func(a, b Game) int {
		ra, rb := rank(a), rank(b)
		if ra != rb {
			return ra - rb
		}
		if ra == 2 {
			return int(b.Start - a.Start)
		}
		return int(a.Start - b.Start)
	})
}

// espnColor turns ESPN's "4e008e" into "#4e008e".
func espnColor(c string) string {
	if c == "" || strings.HasPrefix(c, "#") {
		return c
	}
	return "#" + c
}
