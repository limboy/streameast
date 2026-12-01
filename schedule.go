package main

import (
	"context"
	"slices"
	"sync"
	"time"
)

// ScheduledGame is an upcoming game from ESPN's schedule.
type ScheduledGame struct {
	ID         string   `json:"id"`
	Home       Team     `json:"home"`
	Away       Team     `json:"away"`
	Start      int64    `json:"start"`      // Unix seconds
	Broadcasts []string `json:"broadcasts"` // "ESPN", "TNT"
	Round      string   `json:"round,omitempty"`
}

var scheduleCache struct {
	sync.Mutex
	events []espnEvent
	at     time.Time
}

// FetchSchedule lists the games ESPN schedules from yesterday to days days
// ahead, US Eastern, which covers the user's own next days in any time
// zone. The page groups them by the user's dates.
func FetchSchedule(ctx context.Context, days int) ([]ScheduledGame, error) {
	events, err := scheduleEvents(ctx, days)
	var games []ScheduledGame
	for _, e := range events {
		e.standings = e.Season.standings(ctx)
		if g, ok := scheduledGame(e); ok {
			games = append(games, g)
		}
	}
	if len(games) == 0 && err != nil {
		return nil, err
	}
	slices.SortFunc(games, func(a, b ScheduledGame) int { return int(a.Start - b.Start) })
	return games, nil
}

// Keep the date queries cached while updating conference standings on each load.
func scheduleEvents(ctx context.Context, days int) ([]espnEvent, error) {
	scheduleCache.Lock()
	defer scheduleCache.Unlock()
	if time.Since(scheduleCache.at) < 10*time.Minute {
		return scheduleCache.events, nil
	}
	today := time.Now().In(eastern)
	var (
		mu     sync.Mutex
		wg     sync.WaitGroup
		events []espnEvent
		errs   []error
	)
	for d := -1; d <= days; d++ {
		date := today.AddDate(0, 0, d).Format("20060102")
		wg.Go(func() {
			day, err := espnScoreboard(ctx, date)
			mu.Lock()
			defer mu.Unlock()
			events = append(events, day...)
			if err != nil {
				errs = append(errs, err)
			}
		})
	}
	wg.Wait()
	if len(errs) > 0 {
		return events, errs[0]
	}
	scheduleCache.events, scheduleCache.at = events, time.Now()
	return events, nil
}

// scheduledGame turns an ESPN event into a row of the schedule.
func scheduledGame(e espnEvent) (ScheduledGame, bool) {
	c, ok := e.comp()
	if !ok || e.Start.IsZero() {
		return ScheduledGame{}, false
	}
	g := ScheduledGame{ID: e.ID, Start: e.Start.Unix(), Broadcasts: []string{}, Round: c.round(e.Season.Type)}
	for _, x := range c.Competitors {
		t := x.asTeam(c.standing(x, e.Season.Type, e.standings))
		if x.HomeAway == "home" {
			g.Home = t
		} else {
			g.Away = t
		}
	}
	for _, b := range c.Broadcasts {
		for _, n := range b.Names {
			if !slices.Contains(g.Broadcasts, n) {
				g.Broadcasts = append(g.Broadcasts, n)
			}
		}
	}
	return g, g.Home.Name != "" && g.Away.Name != ""
}
