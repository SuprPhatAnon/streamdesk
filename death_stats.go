package main

import (
	"fmt"
	"maps"
	"strings"
	"time"
	_ "time/tzdata"
)

// Include zone data in the binary: the production container has no zoneinfo files.
var deathStatsLocation = func() *time.Location {
	location, err := time.LoadLocation("America/New_York")
	if err != nil {
		panic(err)
	}
	return location
}()

type DeathStatistics struct {
	StartedAt time.Time         `json:"startedAt"`
	Days      map[string]uint64 `json:"days"`
	Streams   map[string]uint64 `json:"streams"`
}

func newDeathStatistics(now time.Time) *DeathStatistics {
	return &DeathStatistics{StartedAt: now, Days: map[string]uint64{}, Streams: map[string]uint64{}}
}

func cloneDeathStatistics(s *DeathStatistics) *DeathStatistics {
	return &DeathStatistics{StartedAt: s.StartedAt, Days: maps.Clone(s.Days), Streams: maps.Clone(s.Streams)}
}

func deathCounterEnabled(s Settings) bool {
	for _, c := range s.Commands {
		if c.Name == "!dead" {
			return c.Enabled && c.Counters
		}
	}
	return false
}

func (a *App) queueDeathStatisticsLocked(now time.Time) {
	if len(a.chatQueue) == cap(a.chatQueue) {
		return
	}
	message := "Death stats aren't tracking yet. Enable counting for !dead in the dashboard."
	if s := a.commandCounts.Deaths; s != nil {
		local := now.In(deathStatsLocation)
		var ytd, mtd uint64
		for day, count := range s.Days {
			if day > local.Format("2006-01-02") {
				continue
			}
			if strings.HasPrefix(day, local.Format("2006-")) {
				ytd += count
			}
			if strings.HasPrefix(day, local.Format("2006-01-")) {
				mtd += count
			}
		}
		var liveDeaths uint64
		for _, count := range s.Streams {
			liveDeaths += count
		}
		average := "n/a"
		if len(s.Streams) > 0 {
			average = fmt.Sprintf("%.2f", float64(liveDeaths)/float64(len(s.Streams)))
		}
		message = fmt.Sprintf("Deaths: avg %s per stream (%d tracked streams); YTD: %d; MTD: %d. Tracking since %s (Eastern Time).", average, len(s.Streams), ytd, mtd, s.StartedAt.In(deathStatsLocation).Format("2006-01-02"))
	}
	a.chatQueue <- chatReply{Text: message, UserID: a.credentials.UserID}
	a.cooldowns["!deathstats"] = now.Add(5 * time.Second)
}
