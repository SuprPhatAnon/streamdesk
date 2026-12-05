package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestWatchTimeIntervalsPersistenceAndGaps(t *testing.T) {
	a := testApp(t)
	now := time.Now()
	sample := func(stream string, seconds int, ids ...string) {
		t.Helper()
		present := map[string]bool{}
		for _, id := range ids {
			present[id] = true
		}
		if err := a.recordWatchSampleLocked(stream, present, now.Add(time.Duration(seconds)*time.Second)); err != nil {
			t.Fatal(err)
		}
	}
	sample("one", 0, "alice", "bob", a.botID)
	sample("one", 30, "alice", "carol", a.botID)
	sample("one", 60, "alice", "carol", a.botID)
	if a.watchTime.Seconds["alice"] != 60 || a.watchTime.Seconds["carol"] != 30 || a.watchTime.Seconds["bob"] != 0 || a.watchTime.Seconds[a.botID] != 0 {
		t.Fatal(a.watchTime)
	}
	info, err := os.Stat(filepath.Join(a.dir, "watchtime.json"))
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatal("private storage missing")
	}
	restored, err := newApp(a.dir, a.addr)
	if err != nil {
		t.Fatal(err)
	}
	if restored.watchTime.Seconds["alice"] != 60 || !restored.watchSampleAt.IsZero() {
		t.Fatal("restart changed total or resumed elapsed timer")
	}
	if err := restored.recordWatchSampleLocked("one", map[string]bool{"alice": true}, now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if restored.watchTime.Seconds["alice"] != 60 {
		t.Fatal("restart credited downtime")
	}
	sample("one", 200, "alice") // Long gap establishes a new baseline.
	sample("", 230)
	sample("one", 260, "alice") // Offline never carries elapsed time.
	sample("two", 290, "alice") // New broadcast never carries elapsed time.
	if a.watchTime.Seconds["alice"] != 60 {
		t.Fatal("gap/offline/new stream credited")
	}
	sample("two", 320, "alice")
	if a.watchTime.Seconds["alice"] != 90 {
		t.Fatal("new stream failed to accumulate")
	}
	// Failed storage must neither commit totals nor retain elapsed credit.
	if err := os.Mkdir(filepath.Join(a.dir, "broken"), 0700); err != nil {
		t.Fatal(err)
	}
	a.dir = filepath.Join(a.dir, "broken", "missing")
	if err := a.recordWatchSampleLocked("two", map[string]bool{"alice": true}, now.Add(350*time.Second)); err == nil {
		t.Fatal("failed storage accepted")
	}
	if a.watchTime.Seconds["alice"] != 90 || !a.watchSampleAt.IsZero() {
		t.Fatal("failed storage advanced state")
	}
}
func TestWatchTimeChattersPaginationAndFailures(t *testing.T) {
	a := testApp(t)
	a.credentials.ClientID = "client"
	a.credentials.AccessToken = "user-token"
	a.credentials.ExpiresAt = time.Now().Add(time.Hour)
	a.commandCounts.Live = true
	a.commandCounts.StreamID = "one"
	a.streamChecked = time.Now()
	a.watchStreamID = "one"
	a.watchSampleAt = time.Now().Add(-30 * time.Second)
	a.watchPresent = map[string]bool{"alice": true, "bob": true}
	fail, calls := false, 0
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.URL.Path != "/chat/chatters" || r.URL.Query().Get("broadcaster_id") != a.channelID || r.URL.Query().Get("moderator_id") != a.channelID || r.URL.Query().Get("first") != "1000" || r.Header.Get("Authorization") != "Bearer user-token" {
			t.Error("invalid chatters request")
		}
		if r.URL.Query().Get("after") == "" {
			respond(w, map[string]any{"data": []map[string]string{{"user_id": "alice"}}, "pagination": map[string]string{"cursor": "next"}})
		} else if fail {
			w.WriteHeader(503)
		} else {
			respond(w, map[string]any{"data": []map[string]string{{"user_id": "bob"}, {"user_id": "alice"}}, "pagination": map[string]string{}})
		}
	}))
	old := twitchAPI
	twitchAPI = s.URL + "/"
	defer func() { twitchAPI = old; s.Close() }()
	if err := a.sampleWatchTime(context.Background()); err != nil {
		t.Fatal(err)
	}
	if calls != 2 || a.watchTime.Seconds["alice"] != 30 || a.watchTime.Seconds["bob"] != 30 {
		t.Fatal("pagination or deduplication failed", a.watchTime)
	}
	fail = true
	if err := a.sampleWatchTime(context.Background()); err == nil {
		t.Fatal("partial result accepted")
	}
	if !a.watchSampleAt.IsZero() || a.watchError == "" || a.watchTime.Seconds["alice"] != 30 {
		t.Fatal("failure state incorrect")
	}
	fail = false
	if err := a.sampleWatchTime(context.Background()); err != nil {
		t.Fatal(err)
	}
	if a.watchTime.Seconds["alice"] != 30 || a.watchError != "" {
		t.Fatal("recovery credited failed interval")
	}
	a.commandCounts.Live = false
	calls = 0
	if err := a.sampleWatchTime(context.Background()); err != nil {
		t.Fatal(err)
	}
	if calls != 0 || !a.watchSampleAt.IsZero() {
		t.Fatal("offline polling")
	}
}
func TestWatchTimeCommandAndGuards(t *testing.T) {
	for _, guard := range []string{"normal", "other channel", "shared chat", "bot", "preview"} {
		t.Run(guard, func(t *testing.T) {
			a := testApp(t)
			a.watchTime.Seconds["viewer"] = 7500
			e := TwitchEvent{BroadcasterID: a.channelID, ChatterID: "viewer", ChatterName: "Ada", Message: json.RawMessage(`{"text":"!WATCHTIME"}`)}
			switch guard {
			case "other channel":
				e.BroadcasterID = "other"
			case "shared chat":
				e.SourceBroadcasterID = "other"
			case "bot":
				a.credentials.Bot = &Credentials{UserID: chatBotID, Login: chatBotLogin}
				e.ChatterID = chatBotID
			}
			if err := a.processEvent("watch", "channel.chat.message", e, guard == "preview"); err != nil {
				t.Fatal(err)
			}
			if guard != "normal" {
				if len(a.chatQueue) != 0 {
					t.Fatal("guard bypass")
				}
				return
			}
			if len(a.chatQueue) != 1 {
				t.Fatal("reply missing")
			}
			if got := (<-a.chatQueue).Text; !strings.Contains(got, "Ada has 2h 5m") {
				t.Fatal(got)
			}
			if err := a.processEvent("again", "channel.chat.message", e, false); err != nil {
				t.Fatal(err)
			}
			if len(a.chatQueue) != 0 {
				t.Fatal("cooldown bypass")
			}
			a.settings.Commands[0].Name = "!watchtime"
			if validateSettings(a.settings) == nil {
				t.Fatal("reserved override")
			}
			a.cooldowns = map[string]time.Time{}
			a.watchTime.Seconds = map[string]uint64{}
			if err := a.processEvent("new", "channel.chat.message", e, false); err != nil {
				t.Fatal(err)
			}
			if got := (<-a.chatQueue).Text; !strings.Contains(got, "less than 1 minute") {
				t.Fatal(got)
			}
		})
	}
}
