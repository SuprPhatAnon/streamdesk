package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func greetingFixture(t *testing.T) (*App, TwitchEvent, func(string, int)) {
	t.Helper()
	a, e, set := counterFixture(t)
	r := a.settings.Rules["follow"]
	r.Template = "Welcome {user} to {channel}!"
	a.settings.FirstChats = []FirstChatRule{{Login: "ada", Enabled: true, MessageEnabled: true, Message: "Hello {user}!", Alert: r}}
	e.ChatterLogin = "Ada"
	e.Message = json.RawMessage(`{"text":"hello everyone"}`)
	return a, e, set
}

func TestFirstChatOncePerBroadcastAndRestart(t *testing.T) {
	a, e, set := greetingFixture(t)
	if err := a.processEvent("one", "channel.chat.message", e, false); err != nil {
		t.Fatal(err)
	}
	if len(a.chatQueue) != 1 || len(a.history) != 1 || a.history[0].Kind != "firstchat" {
		t.Fatal("missing greeting")
	}
	if got := (<-a.chatQueue).Text; got != "Hello Ada!" {
		t.Fatal(got)
	}
	e.ChatMessageID = "second"
	if err := a.processEvent("two", "channel.chat.message", e, false); err != nil {
		t.Fatal(err)
	}
	if len(a.chatQueue) != 0 || len(a.history) != 1 {
		t.Fatal("greeted twice")
	}
	if err := a.saveLocked(); err != nil {
		t.Fatal(err)
	}
	b, err := newApp(a.dir, a.addr)
	if err != nil {
		t.Fatal(err)
	}
	b.channelID, b.credentials, b.appToken = a.channelID, a.credentials, a.appToken
	if err := b.processEvent("restart", "channel.chat.message", e, false); err != nil {
		t.Fatal(err)
	}
	if len(b.chatQueue) != 0 || len(b.history) != 0 {
		t.Fatal("restart repeated greeting")
	}
	set("", 200)
	e.ChatMessageID = "offline"
	if err := b.processEvent("offline", "channel.chat.message", e, false); err != nil {
		t.Fatal(err)
	}
	set("stream-1", 200)
	if err := b.processEvent("reconnect", "channel.chat.message", e, false); err != nil {
		t.Fatal(err)
	}
	if len(b.chatQueue) != 0 {
		t.Fatal("reconnect repeated greeting")
	}
	set("stream-2", 200)
	e.ChatMessageID = "chat-1"
	if err := b.processEvent("old-message", "channel.chat.message", e, false); err != nil {
		t.Fatal(err)
	}
	if len(b.chatQueue) != 0 {
		t.Fatal("old delivery greeted in new stream")
	}
	e.ChatMessageID = "new-stream"
	if err := b.processEvent("new-stream", "channel.chat.message", e, false); err != nil {
		t.Fatal(err)
	}
	if len(b.chatQueue) != 1 || len(b.history) != 1 {
		t.Fatal("new broadcast did not greet")
	}
	info, err := os.Stat(filepath.Join(a.dir, "first-chats.json"))
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatal("history permissions")
	}
}

func TestFirstChatIndependentOptionsAndGuards(t *testing.T) {
	for _, mode := range []string{"alert only", "message only", "master off", "both off", "disabled", "offline", "foreign", "shared", "bot", "display name only", "preview"} {
		t.Run(mode, func(t *testing.T) {
			a, e, set := greetingFixture(t)
			wantChat, wantAlert := 1, 1
			switch mode {
			case "alert only":
				a.settings.FirstChats[0].MessageEnabled = false
				wantChat = 0
			case "message only":
				a.settings.FirstChats[0].Alert.Enabled = false
				wantAlert = 0
			case "master off":
				a.settings.Enabled = false
				wantAlert = 0
			case "both off":
				a.settings.FirstChats[0].Alert.Enabled = false
				a.settings.FirstChats[0].MessageEnabled = false
				wantChat, wantAlert = 0, 0
			default:
				wantChat, wantAlert = 0, 0
				switch mode {
				case "disabled":
					a.settings.FirstChats[0].Enabled = false
				case "offline":
					set("", 200)
				case "foreign":
					e.BroadcasterID = "other"
				case "shared":
					e.SourceBroadcasterID = "other"
				case "bot":
					e.ChatterID = a.botID
				case "display name only":
					e.ChatterLogin = "someoneelse"
				}
			}
			if err := a.processEvent(mode, "channel.chat.message", e, mode == "preview"); err != nil {
				t.Fatal(err)
			}
			if len(a.chatQueue) != wantChat || len(a.history) != wantAlert {
				t.Fatal("wrong effects", len(a.chatQueue), len(a.history))
			}
		})
	}
}

func TestFirstChatStorageAndQueueRetry(t *testing.T) {
	a, e, set := greetingFixture(t)
	set("stream-1", 503)
	if a.processEvent("retry", "channel.chat.message", e, false) == nil {
		t.Fatal("API failure accepted")
	}
	set("stream-1", 200)
	path := filepath.Join(a.dir, "first-chats.json")
	if err := os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
	if a.processEvent("retry", "channel.chat.message", e, false) == nil {
		t.Fatal("storage failure accepted")
	}
	if len(a.history) != 0 || len(a.chatQueue) != 0 || len(a.firstChats.Streams) != 0 || len(a.firstChats.Messages) != 0 {
		t.Fatal("failed save emitted greeting")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	for len(a.chatQueue) < cap(a.chatQueue) {
		a.chatQueue <- chatReply{}
	}
	if a.processEvent("retry", "channel.chat.message", e, false) == nil {
		t.Fatal("full queue accepted")
	}
	if len(a.firstChats.Streams) != 0 || len(a.history) != 0 {
		t.Fatal("full queue consumed greeting")
	}
	for len(a.chatQueue) > 0 {
		<-a.chatQueue
	}
	if err := a.processEvent("retry", "channel.chat.message", e, false); err != nil {
		t.Fatal(err)
	}
	if len(a.chatQueue) != 1 || len(a.history) != 1 {
		t.Fatal("retry did not greet once")
	}
}

func TestFirstChatConcurrentAndCommand(t *testing.T) {
	a, e, _ := greetingFixture(t)
	var wg sync.WaitGroup
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := a.processEvent(randomID(), "channel.chat.message", e, false); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if len(a.chatQueue) != 1 || len(a.history) != 1 {
		t.Fatal("concurrent repeat")
	}
	a, e, _ = greetingFixture(t)
	e.Message = json.RawMessage(`{"text":"upsidedownidead"}`)
	rule := a.settings.Rules["follow"]
	a.settings.Commands[0].Alert = &rule
	if err := a.processEvent("command", "channel.chat.message", e, false); err != nil {
		t.Fatal(err)
	}
	if len(a.chatQueue) != 2 || len(a.history) != 2 || a.history[0].ID == a.history[1].ID || a.commandCounts.Commands["!dead"].Lifetime != 1 {
		t.Fatal("greeting interfered with command")
	}
}

func TestFirstChatValidationPreviewAndMedia(t *testing.T) {
	a, _, _ := greetingFixture(t)
	if err := validateSettings(a.settings); err != nil {
		t.Fatal(err)
	}
	a.settings.FirstChats = append(a.settings.FirstChats, a.settings.FirstChats[0])
	a.settings.FirstChats[1].Login = "ADA"
	if validateSettings(a.settings) == nil {
		t.Fatal("duplicate accepted")
	}
	a.settings.FirstChats = a.settings.FirstChats[:1]
	a.settings.FirstChats[0].Login = "@ada"
	if validateSettings(a.settings) == nil {
		t.Fatal("invalid login accepted")
	}
	a.settings.FirstChats[0].Login = "ada"
	a.settings.FirstChats[0].Message = " "
	if validateSettings(a.settings) == nil {
		t.Fatal("blank enabled message accepted")
	}
	a.settings.FirstChats[0].Message = "Hello {user}"
	f := uploadTestMedia(t, a)
	a.settings.FirstChats[0].Alert.Media = &AlertMedia{Audio: f.ID, Volume: 100}
	a.settings.FirstChats[0].Alert.HideNotification = true
	if w := request(a, "POST", "/api/test", `{"kind":"firstchat","login":"ADA"}`, "", "1"); w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	if len(a.history) != 1 || !a.history[0].Test || !a.history[0].HideNotification || a.history[0].Media.Audio != f.ID || len(a.chatQueue) != 0 || len(a.firstChats.Streams) != 0 {
		t.Fatal("invalid preview")
	}
	if w := request(a, "DELETE", "/api/media/"+f.ID, "", "", "1"); w.Code != 409 {
		t.Fatal("deleted assigned media")
	}
	a.settings.FirstChats[0].Alert.Media.Audio = strings.Repeat("a", 64) + "-missing.mp3"
	if a.checkMediaFiles(a.settings) == nil {
		t.Fatal("missing media accepted")
	}
}
