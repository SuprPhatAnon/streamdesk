package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func testApp(t *testing.T) *App {
	t.Helper()
	a, err := newApp(t.TempDir(), "127.0.0.1:8095")
	if err != nil {
		t.Fatal(err)
	}
	a.channelID = "123"
	a.channelLogin = "streamer"
	a.credentials = Credentials{UserID: "123", Login: "streamer"}
	return a
}
func event(t *testing.T, body string) TwitchEvent {
	t.Helper()
	var e TwitchEvent
	if err := json.Unmarshal([]byte(body), &e); err != nil {
		t.Fatal(err)
	}
	return e
}
func TestTwitchEvents(t *testing.T) {
	tests := []struct{ kind, body, want, detail string }{
		{"channel.follow", `{"broadcaster_user_id":"123","user_name":"Ada"}`, "Ada just followed", ""},
		{"channel.cheer", `{"broadcaster_user_id":"123","user_name":"Hidden","is_anonymous":true,"bits":250,"message":"Nice!"}`, "Anonymous cheered 250 bits", "Nice!"},
		{"channel.chat.notification", `{"broadcaster_user_id":"123","chatter_user_name":"Ada","notice_type":"sub","sub":{"sub_tier":"2000","is_prime":false}}`, "Ada subscribed · Tier 2", ""},
		{"channel.subscription.gift", `{"broadcaster_user_id":"123","is_anonymous":true,"total":5}`, "Anonymous gifted 5 subscriptions", ""},
		{"channel.chat.notification", `{"broadcaster_user_id":"123","chatter_user_name":"Ada","notice_type":"resub","resub":{"sub_tier":"1000","is_prime":false,"cumulative_months":12},"message":{"text":"Hello"}}`, "Ada is back · 12 months", "Hello"},
		{"channel.channel_points_custom_reward_redemption.add", `{"broadcaster_user_id":"123","user_name":"Ada","reward":{"id":"r1","title":"Hydrate"},"user_input":"Water time"}`, "Ada redeemed Hydrate", "Water time"},
	}
	for _, tt := range tests {
		t.Run(tt.kind, func(t *testing.T) {
			a := testApp(t)
			e := event(t, tt.body)
			a.processEvent("unique", tt.kind, e, false)
			a.processEvent("unique", tt.kind, e, false)
			if len(a.history) != 1 || a.history[0].Message != tt.want || a.history[0].Detail != tt.detail {
				t.Fatalf("unexpected alert: %+v", a.history)
			}
		})
	}
}
func TestFiltersAndRewardOverride(t *testing.T) {
	a := testApp(t)
	e := TwitchEvent{BroadcasterID: "other", User: "Ada"}
	a.processEvent("wrong", "channel.follow", e, false)
	e.BroadcasterID = "123"
	e.Gift = true
	a.processEvent("gift", "channel.subscribe", e, false)
	e.Bits = 0
	a.processEvent("low-bits", "channel.cheer", e, false)
	if len(a.history) != 0 {
		t.Fatal("filtered events produced alerts")
	}
	e.Reward.ID = "r1"
	e.Reward.Title = "Hydrate"
	a.settings.Rewards = []RewardRule{{ID: "r1", AlertRule: AlertRule{Enabled: true, Template: "Water for {user}", Duration: 3, Color: "#123456", MinBits: 0}}}
	a.processEvent("reward", "channel.channel_points_custom_reward_redemption.add", e, false)
	if a.history[0].Message != "Water for Ada" || a.history[0].Duration != 3 {
		t.Fatal(a.history)
	}
	a.settings.Enabled = false
	a.processEvent("off", "channel.follow", e, false)
	if len(a.history) != 1 {
		t.Fatal("disabled alerts emitted")
	}
}
func TestAdAbsoluteTimeAndPersistence(t *testing.T) {
	a := testApp(t)
	start := time.Now().Add(-10 * time.Second)
	e := TwitchEvent{BroadcasterID: "123", Started: start, Duration: 60}
	a.processEvent("ad", "channel.ad_break.begin", e, false)
	if !a.ad.EndsAt.Equal(start.Add(time.Minute)) {
		t.Fatal("ad timer ignored Twitch start time")
	}
	restored, err := newApp(a.dir, a.addr)
	if err != nil {
		t.Fatal(err)
	}
	if !restored.ad.EndsAt.Equal(a.ad.EndsAt) {
		t.Fatal("ad not persisted")
	}
	end := a.ad.EndsAt
	e.Started = time.Now().Add(-time.Hour)
	a.processEvent("stale", "channel.ad_break.begin", e, false)
	if !a.ad.EndsAt.Equal(end) {
		t.Fatal("stale event reset timer")
	}
}
func TestChatRepliesCooldownAndPermissions(t *testing.T) {
	a := testApp(t)
	e := event(t, `{"broadcaster_user_id":"123","chatter_user_id":"456","chatter_user_name":"Ada","message":{"text":"!HELLO"}}`)
	a.processEvent("1", "channel.chat.message", e, false)
	a.processEvent("2", "channel.chat.message", e, false)
	if len(a.chatQueue) != 1 {
		t.Fatal("cooldown failed")
	}
	if (<-a.chatQueue).Text != "Hey Ada, welcome in!" {
		t.Fatal("incorrect reply")
	}
	a.settings.Commands[0].Access = "moderators"
	a.cooldowns = map[string]time.Time{}
	a.processEvent("3", "channel.chat.message", e, false)
	if len(a.chatQueue) != 0 {
		t.Fatal("viewer used moderator command")
	}
	e.ChatterID = "123"
	a.processEvent("4", "channel.chat.message", e, false)
	if len(a.chatQueue) != 1 {
		t.Fatal("broadcaster could not use command")
	}
	<-a.chatQueue
	a.cooldowns = map[string]time.Time{}
	e.SourceBroadcasterID = "other"
	a.processEvent("5", "channel.chat.message", e, false)
	if len(a.chatQueue) != 0 {
		t.Fatal("shared chat source triggered reply")
	}
	e.SourceBroadcasterID = ""
	e.Message = json.RawMessage(`{"text":"!alerts off"}`)
	a.processEvent("6", "channel.chat.message", e, false)
	if !a.settings.Enabled {
		t.Fatal("chat changed settings")
	}
}
func TestTemplateSinglePass(t *testing.T) {
	got := renderTemplate("{user} {bits}", map[string]string{"user": "{bits}", "bits": "100"})
	if got != "{bits} 100" {
		t.Fatal(got)
	}
}
func TestPrivateStateAndValidation(t *testing.T) {
	a := testApp(t)
	if err := a.saveLocked(); err != nil {
		t.Fatal(err)
	}
	info, _ := os.Stat(filepath.Join(a.dir, "settings.json"))
	if info.Mode().Perm() != 0600 {
		t.Fatal("state file must be private")
	}
	a.settings.Commands = append(a.settings.Commands, a.settings.Commands[0])
	if validateSettings(a.settings) == nil {
		t.Fatal("duplicate commands accepted")
	}
}

func TestBotReplyEchoDoesNotTriggerAnotherCommand(t *testing.T) {
	a := testApp(t)
	a.credentials.Bot = &Credentials{UserID: chatBotID, Login: chatBotLogin}
	e := TwitchEvent{BroadcasterID: a.channelID, ChatterID: chatBotID, ChatterName: "PhatBotSlim", Message: json.RawMessage(`{"text":"!hello"}`)}
	a.processEvent("echo", "channel.chat.message", e, false)
	if len(a.chatQueue) != 0 {
		t.Fatal("outgoing reply triggered a command")
	}
	e.ChatterID = a.channelID
	a.processEvent("manual", "channel.chat.message", e, false)
	if len(a.chatQueue) != 1 {
		t.Fatal("manual broadcaster command blocked")
	}
}

func TestPreviewAlertsHaveNoDefaultDetail(t *testing.T) {
	for _, key := range []string{"follow", "bits", "subscription", "gift", "resub", "redeem", "raid"} {
		t.Run(key, func(t *testing.T) {
			a := testApp(t)
			kind, e, err := testEvent(key)
			if err != nil {
				t.Fatal(err)
			}
			if err := a.processEvent("preview", kind, e, true); err != nil {
				t.Fatal(err)
			}
			if len(a.history) != 1 || a.history[0].Detail != "" {
				t.Fatalf("unexpected preview detail: %+v", a.history)
			}
		})
	}
}

func TestAlertDetailRequiresViewerText(t *testing.T) {
	for _, tc := range []struct{ input, message, want string }{
		{"", "", ""},
		{"   ", "  ", ""},
		{"Water please", "", "Water please"},
		{"", "Thanks for the stream!", "Thanks for the stream!"},
	} {
		a := testApp(t)
		kind, e, _ := testEvent("redeem")
		e.Input = tc.input
		e.Message, _ = json.Marshal(tc.message)
		if err := a.processEvent("detail", kind, e, true); err != nil {
			t.Fatal(err)
		}
		if len(a.history) != 1 || a.history[0].Detail != tc.want {
			t.Fatalf("wanted detail %q, got %+v", tc.want, a.history)
		}
	}
}
