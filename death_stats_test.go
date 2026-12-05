package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestDeathStatisticsCalendarBoundaries(t *testing.T) {
	for _, tc := range []struct{ now, totals string }{
		{"2027-01-01T04:59:59Z", "YTD: 9; MTD: 7"},
		{"2027-01-01T05:00:00Z", "YTD: 3; MTD: 3"},
		{"2027-03-01T04:59:59Z", "YTD: 8; MTD: 5"},
		{"2027-03-01T05:00:00Z", "YTD: 19; MTD: 11"},
		{"2027-04-01T03:59:59Z", "YTD: 19; MTD: 11"},
		{"2027-04-01T04:00:00Z", "YTD: 32; MTD: 13"},
	} {
		t.Run(tc.now, func(t *testing.T) {
			a := testApp(t)
			now, _ := time.Parse(time.RFC3339, tc.now)
			s := newDeathStatistics(time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC))
			s.Days = map[string]uint64{"2025-12-31": 100, "2026-11-01": 2, "2026-12-31": 7, "2027-01-01": 3, "2027-02-28": 5, "2027-03-01": 11, "2027-04-01": 13}
			s.Streams = map[string]uint64{"one": 5, "two": 0}
			a.commandCounts.Deaths = s
			a.queueDeathStatisticsLocked(now)
			got := (<-a.chatQueue).Text
			if !strings.Contains(got, tc.totals) || !strings.Contains(got, "avg 2.50 per stream (2 tracked streams)") || !strings.Contains(got, "Tracking since 2026-11-01 (Eastern Time)") {
				t.Fatal(got)
			}
		})
	}
}

func TestDeathStatisticsResetOnceAndTrackZeroDeathStreams(t *testing.T) {
	a, e, set := counterFixture(t)
	a.commandCounts.Commands["!dead"] = CommandCount{Lifetime: 5, Stream: 2}
	a.commandCounts.Commands["!pottybreak"] = CommandCount{Lifetime: 7, Stream: 3}
	a.commandCounts.StreamID = "stream-1"
	a.commandCounts.Messages["123:old"] = true
	if err := a.syncCurrentStream(context.Background()); err != nil {
		t.Fatal(err)
	}
	if a.commandCounts.Commands["!dead"] != (CommandCount{}) || a.commandCounts.Commands["!pottybreak"] != (CommandCount{Lifetime: 7, Stream: 3}) || !a.commandCounts.Messages["123:old"] {
		t.Fatal("reset changed unrelated counters or receipts")
	}
	if err := a.processEvent("one", "channel.chat.message", e, false); err != nil {
		t.Fatal(err)
	}
	<-a.chatQueue
	a.cooldowns = map[string]time.Time{}
	if err := a.processEvent("duplicate-envelope", "channel.chat.message", e, false); err != nil {
		t.Fatal(err)
	}
	if len(a.chatQueue) != 0 {
		t.Fatal("duplicate death replied")
	}
	set("stream-2", 200)
	if err := a.syncCurrentStream(context.Background()); err != nil {
		t.Fatal(err)
	}
	set("", 200)
	e.ChatMessageID = "offline"
	if err := a.processEvent("offline", "channel.chat.message", e, false); err != nil {
		t.Fatal(err)
	}
	<-a.chatQueue
	s := a.commandCounts.Deaths
	if len(s.Streams) != 2 || s.Streams["stream-1"] != 1 || s.Streams["stream-2"] != 0 || s.Days[time.Now().In(deathStatsLocation).Format("2006-01-02")] != 2 {
		t.Fatal(s)
	}
	if err := a.saveLocked(); err != nil {
		t.Fatal(err)
	}
	b, err := newApp(a.dir, a.addr)
	if err != nil {
		t.Fatal(err)
	}
	b.channelID, b.credentials, b.appToken = a.channelID, a.credentials, a.appToken
	set("stream-2", 200)
	if err := b.syncCurrentStream(context.Background()); err != nil {
		t.Fatal(err)
	}
	if b.commandCounts.Commands["!dead"].Lifetime != 2 || len(b.commandCounts.Deaths.Streams) != 2 || !b.commandCounts.Deaths.StartedAt.Equal(s.StartedAt) {
		t.Fatal("restart reset counts or duplicated a stream")
	}
	b.queueDeathStatisticsLocked(time.Now())
	if got := (<-b.chatQueue).Text; !strings.Contains(got, "avg 0.50 per stream") || !strings.Contains(got, "YTD: 2; MTD: 2") {
		t.Fatal(got)
	}
}

func TestDeathStatisticsStorageRollback(t *testing.T) {
	a, e, _ := counterFixture(t)
	a.commandCounts.Commands["!dead"] = CommandCount{Lifetime: 5}
	path := filepath.Join(a.dir, "command-counters.json")
	if err := os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
	if a.syncCurrentStream(context.Background()) == nil {
		t.Fatal("failed reset accepted")
	}
	if a.commandCounts.Deaths != nil || a.commandCounts.Commands["!dead"].Lifetime != 5 {
		t.Fatal("failed reset changed memory")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := a.syncCurrentStream(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
	if a.processEvent("retry", "channel.chat.message", e, false) == nil {
		t.Fatal("failed death write accepted")
	}
	if len(a.commandCounts.Deaths.Days) != 0 || a.commandCounts.Deaths.Streams["stream-1"] != 0 || len(a.commandCounts.Messages) != 0 {
		t.Fatal("failed write changed statistics")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := a.processEvent("retry", "channel.chat.message", e, false); err != nil {
		t.Fatal(err)
	}
	if a.commandCounts.Deaths.Streams["stream-1"] != 1 {
		t.Fatal("retry did not count once")
	}
}

func TestDeathStatisticsCommandGuards(t *testing.T) {
	for _, guard := range []string{"normal", "preview", "bot", "shared", "foreign", "queue"} {
		t.Run(guard, func(t *testing.T) {
			a := testApp(t)
			e := shoutoutEvent("upsidedowniDEATHSTATS", false)
			switch guard {
			case "bot":
				a.credentials.Bot = &Credentials{UserID: chatBotID, Login: chatBotLogin}
				e.ChatterID = chatBotID
			case "shared":
				e.SourceBroadcasterID = "other"
			case "foreign":
				e.BroadcasterID = "other"
			case "queue":
				for len(a.chatQueue) < cap(a.chatQueue) {
					a.chatQueue <- chatReply{}
				}
			}
			before := len(a.chatQueue)
			if err := a.processEvent("stats", "channel.chat.message", e, guard == "preview"); err != nil {
				t.Fatal(err)
			}
			if guard == "normal" {
				if len(a.chatQueue) != 1 {
					t.Fatal("missing reply")
				}
				if got := (<-a.chatQueue).Text; !strings.Contains(got, "aren't tracking yet") {
					t.Fatal(got)
				}
				e.Message = json.RawMessage(`{"text":"!deathstats"}`)
				if _, ok := a.matchingChatCommandLocked(e); ok {
					t.Fatal("shared cooldown bypassed")
				}
			} else if len(a.chatQueue) != before || !a.cooldowns["!deathstats"].IsZero() {
				t.Fatal("guard bypassed")
			}
			if a.commandCounts.Deaths != nil || len(a.commandCounts.Commands) != 0 {
				t.Fatal("stats command changed counts")
			}
		})
	}
	a := testApp(t)
	a.settings.Commands[0].Name = "!deathstats"
	if validateSettings(a.settings) == nil {
		t.Fatal("reserved name accepted")
	}
	a.commandCounts.Deaths = newDeathStatistics(time.Now())
	a.queueDeathStatisticsLocked(time.Now())
	if got := (<-a.chatQueue).Text; !strings.Contains(got, "avg n/a per stream (0 tracked streams); YTD: 0; MTD: 0") {
		t.Fatal(got)
	}
}
