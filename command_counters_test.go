package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func counterFixture(t *testing.T) (*App, TwitchEvent, func(string, int)) {
	t.Helper()
	a := testApp(t)
	a.credentials.ClientID, a.credentials.ClientSecret = "client", "secret"
	a.appToken = Credentials{ClientID: "client", AccessToken: "app", ExpiresAt: time.Now().Add(time.Hour)}
	a.settings.Commands = []Command{{Name: "!dead", Reply: "{stream} this stream; {lifetime} lifetime", Counters: true, Enabled: true, Cooldown: 5, Access: "everyone"}, {Name: "!pottybreak", Reply: "{lifetime}/{stream}", Counters: true, Enabled: true, Cooldown: 5, Access: "everyone"}}
	var mu sync.Mutex
	streamID, status := "stream-1", 200
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if r.URL.Path != "/streams" || r.URL.Query().Get("user_id") != a.channelID || r.Header.Get("Authorization") != "Bearer app" {
			t.Error("wrong stream lookup")
		}
		if status != 200 {
			w.WriteHeader(status)
			return
		}
		data := []map[string]string{}
		if streamID != "" {
			data = append(data, map[string]string{"id": streamID, "user_id": a.channelID})
		}
		respond(w, map[string]any{"data": data})
	}))
	old := twitchAPI
	twitchAPI = s.URL + "/"
	t.Cleanup(func() { s.Close(); twitchAPI = old })
	e := TwitchEvent{BroadcasterID: a.channelID, ChatterID: "viewer", ChatterName: "Ada", ChatMessageID: "chat-1", Message: json.RawMessage(`{"text":"!DEAD"}`)}
	return a, e, func(id string, code int) { mu.Lock(); defer mu.Unlock(); streamID, status = id, code }
}
func TestCommandCountersPersistAndResetOnlyForNewBroadcast(t *testing.T) {
	a, e, set := counterFixture(t)
	if err := a.processEvent("delivery-1", "channel.chat.message", e, false); err != nil {
		t.Fatal(err)
	}
	if got := (<-a.chatQueue).Text; got != "1 this stream; 1 lifetime" {
		t.Fatal(got)
	}
	a.cooldowns = map[string]time.Time{}
	if err := a.processEvent("delivery-duplicate", "channel.chat.message", e, false); err != nil {
		t.Fatal(err)
	}
	if len(a.chatQueue) != 0 {
		t.Fatal("duplicate counted")
	}
	if err := a.saveLocked(); err != nil {
		t.Fatal(err)
	}
	b, err := newApp(a.dir, a.addr)
	if err != nil {
		t.Fatal(err)
	}
	b.channelID, b.credentials, b.appToken = a.channelID, a.credentials, a.appToken
	if err := b.processEvent("restart-duplicate", "channel.chat.message", e, false); err != nil {
		t.Fatal(err)
	}
	if len(b.chatQueue) != 0 {
		t.Fatal("restart duplicate counted")
	}
	e.ChatMessageID = "chat-2"
	if err := b.processEvent("delivery-2", "channel.chat.message", e, false); err != nil {
		t.Fatal(err)
	}
	if got := (<-b.chatQueue).Text; got != "2 this stream; 2 lifetime" {
		t.Fatal(got)
	}
	set("", 200)
	b.cooldowns = map[string]time.Time{}
	e.ChatMessageID = "offline"
	if err := b.processEvent("offline", "channel.chat.message", e, false); err != nil {
		t.Fatal(err)
	}
	if got := (<-b.chatQueue).Text; got != "0 this stream; 3 lifetime" {
		t.Fatal(got)
	}
	set("stream-1", 200)
	b.cooldowns = map[string]time.Time{}
	e.ChatMessageID = "reconnect"
	if err := b.processEvent("reconnect", "channel.chat.message", e, false); err != nil {
		t.Fatal(err)
	}
	if got := (<-b.chatQueue).Text; got != "3 this stream; 4 lifetime" {
		t.Fatal(got)
	}
	set("stream-2", 200)
	b.cooldowns = map[string]time.Time{}
	e.ChatMessageID = "new-stream"
	if err := b.processEvent("new-stream", "channel.chat.message", e, false); err != nil {
		t.Fatal(err)
	}
	if got := (<-b.chatQueue).Text; got != "1 this stream; 5 lifetime" {
		t.Fatal(got)
	}
	e.Message = json.RawMessage(`{"text":"!pottybreak"}`)
	e.ChatMessageID = "potty"
	if err := b.processEvent("potty", "channel.chat.message", e, false); err != nil {
		t.Fatal(err)
	}
	if got := (<-b.chatQueue).Text; got != "1/1" {
		t.Fatal("commands share counters", got)
	}
	info, err := os.Stat(filepath.Join(a.dir, "command-counters.json"))
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatal("counter permissions")
	}
}
func TestCommandCounterRestrictions(t *testing.T) {
	for _, name := range []string{"disabled", "cooldown", "restricted", "shared", "bot", "preview", "queue full", "other channel"} {
		t.Run(name, func(t *testing.T) {
			a, e, _ := counterFixture(t)
			switch name {
			case "disabled":
				a.settings.Commands[0].Enabled = false
			case "cooldown":
				a.cooldowns["!dead"] = time.Now().Add(time.Minute)
			case "restricted":
				a.settings.Commands[0].Access = "moderators"
			case "shared":
				e.SourceBroadcasterID = "other"
			case "bot":
				a.credentials.Bot = &Credentials{UserID: chatBotID, Login: chatBotLogin}
				e.ChatterID = chatBotID
			case "other channel":
				e.BroadcasterID = "other"
			case "queue full":
				for i := 0; i < cap(a.chatQueue); i++ {
					a.chatQueue <- chatReply{}
				}
			}
			if err := a.processEvent("event", "channel.chat.message", e, name == "preview"); err != nil {
				t.Fatal(err)
			}
			if len(a.commandCounts.Commands) != 0 {
				t.Fatal("rejected command counted")
			}
		})
	}
}
func TestCommandCounterRetriesAfterAPIFailureAndStorageFailure(t *testing.T) {
	a, e, set := counterFixture(t)
	set("stream-1", 503)
	if err := a.processEvent("retry", "channel.chat.message", e, false); err == nil {
		t.Fatal("failed lookup accepted")
	}
	if len(a.chatQueue) != 0 || len(a.commandCounts.Commands) != 0 {
		t.Fatal("failed lookup counted")
	}
	set("stream-1", 200)
	if err := a.syncCurrentStream(context.Background()); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(a.dir, "command-counters.json")
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
	if err := a.processEvent("retry", "channel.chat.message", e, false); err == nil {
		t.Fatal("storage failure accepted")
	}
	if len(a.chatQueue) != 0 || len(a.commandCounts.Commands) != 0 || len(a.commandCounts.Messages) != 0 {
		t.Fatal("storage failure changed counter")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := a.processEvent("retry", "channel.chat.message", e, false); err != nil {
		t.Fatal(err)
	}
	if a.commandCounts.Commands["!dead"].Lifetime != 1 || len(a.chatQueue) != 1 {
		t.Fatal("retry did not count once")
	}
}
func TestCommandCounterConcurrentDuplicates(t *testing.T) {
	a, e, _ := counterFixture(t)
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := a.processEvent(randomID(), "channel.chat.message", e, false); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if a.commandCounts.Commands["!dead"].Lifetime != 1 || len(a.chatQueue) != 1 {
		t.Fatal("concurrent duplicate count")
	}
	if a.commandCounts.Deaths.Streams["stream-1"] != 1 {
		t.Fatal("concurrent duplicate death statistics")
	}
}
