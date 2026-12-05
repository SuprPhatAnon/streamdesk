package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func shoutoutEvent(text string, moderator bool) TwitchEvent {
	e := TwitchEvent{BroadcasterID: "123", ChatterID: "viewer", ChatMessageID: "message"}
	if moderator {
		e.ChatterID = "123"
	}
	e.Message, _ = json.Marshal(map[string]string{"text": text})
	return e
}
func TestShoutoutCommandGuards(t *testing.T) {
	for _, tc := range []struct {
		name, text string
		mod        bool
		want       int
	}{{"plain", "!so Target", true, 1}, {"mention", "!SO @Target", true, 1}, {"viewer", "!so target", false, 0}, {"missing", "!so", true, 0}, {"URL", "!so https://twitch.tv/target", true, 0}, {"extra", "!so target extra", true, 0}, {"double at", "!so @@target", true, 0}} {
		t.Run(tc.name, func(t *testing.T) {
			a := testApp(t)
			e := shoutoutEvent(tc.text, tc.mod)
			if err := a.processEvent("one", "channel.chat.message", e, false); err != nil {
				t.Fatal(err)
			}
			if len(a.shoutoutQueue) != tc.want {
				t.Fatal("incorrect queue")
			}
			if tc.want == 1 {
				q := <-a.shoutoutQueue
				if q.Login != "target" {
					t.Fatal("incorrect username")
				}
				delete(a.cooldowns, "!so")
				a.processEvent("different-envelope", "channel.chat.message", e, false)
				if len(a.shoutoutQueue) != 0 {
					t.Fatal("message duplicated")
				}
				restored, err := newApp(a.dir, a.addr)
				if err != nil || len(restored.shoutouts.Messages) != 1 {
					t.Fatal("receipt not persisted")
				}
			}
		})
	}
	for _, kind := range []string{"shared", "foreign", "preview", "bot"} {
		a := testApp(t)
		e := shoutoutEvent("!so target", true)
		switch kind {
		case "shared":
			e.SourceBroadcasterID = "other"
		case "foreign":
			e.BroadcasterID = "other"
		case "bot":
			a.credentials.Bot = &Credentials{UserID: chatBotID, Login: chatBotLogin}
			e.ChatterID = chatBotID
		}
		a.processEvent("one", "channel.chat.message", e, kind == "preview")
		if len(a.shoutoutQueue) != 0 {
			t.Fatal("guard bypass: " + kind)
		}
	}
	a := testApp(t)
	a.settings.Commands = append(a.settings.Commands, Command{Name: "!so", Reply: "override", Enabled: true, Cooldown: 5, Access: "everyone"})
	if validateSettings(a.settings) == nil {
		t.Fatal("builtin overridden")
	}
}
func TestShoutoutBotRequestAndFailures(t *testing.T) {
	for _, status := range []int{204, 400, 403, 429, 502} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			a := testApp(t)
			a.credentials.ClientID = "client"
			a.credentials.AccessToken = "owner"
			a.credentials.Bot = &Credentials{UserID: chatBotID, Login: chatBotLogin, AccessToken: "bot", ExpiresAt: time.Now().Add(time.Hour)}
			posts := 0
			grants := botOAuthScopes
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/validate" {
					respond(w, map[string]any{"client_id": "client", "user_id": chatBotID, "login": chatBotLogin, "scopes": grants, "expires_in": 3600})
					return
				}
				if r.Header.Get("Authorization") != "Bearer bot" {
					t.Error("wrong token for shoutout")
				}
				switch r.URL.Path {
				case "/users":
					id := "456"
					login := r.URL.Query().Get("login")
					if login == "phatanon" {
						id = a.channelID
					}
					respond(w, map[string]any{"data": []map[string]string{{"id": id, "login": login}}})
				case "/chat/shoutouts":
					posts++
					q := r.URL.Query()
					if r.Method != "POST" || q.Get("moderator_id") != chatBotID || q.Get("from_broadcaster_id") != a.channelID || q.Get("to_broadcaster_id") != "456" {
						t.Error("wrong shoutout identity")
					}
					w.WriteHeader(status)
				default:
					t.Error("unexpected endpoint")
				}
			}))
			defer s.Close()
			oldAPI, oldValidate := twitchAPI, validateURL
			twitchAPI = s.URL + "/"
			validateURL = s.URL + "/validate"
			defer func() { twitchAPI = oldAPI; validateURL = oldValidate }()
			q := ShoutoutRequest{Login: "target", ChannelID: a.channelID, At: time.Now()}
			message := a.performShoutout(context.Background(), q)
			if posts != 1 || (status == 204 && message != "") || (status != 204 && message == "") {
				t.Fatalf("result: posts=%d message=%q", posts, message)
			}
			if status == 204 || status == 502 || status == 429 {
				if !strings.Contains(a.performShoutout(context.Background(), q), "cooldown") || posts != 1 {
					t.Fatal("cooldown or uncertain retry bypass")
				}
				restored, err := newApp(a.dir, a.addr)
				if err != nil || !restored.shoutouts.NextAt.After(time.Now()) {
					t.Fatal("cooldown not persisted")
				}
			}
			before := posts
			q.Login = "phatanon"
			if !strings.Contains(a.performShoutout(context.Background(), q), "own channel") || posts != before {
				t.Fatal("self shoutout attempted")
			}
			grants = chatBotScopes
			q.Login = "target"
			if !strings.Contains(a.performShoutout(context.Background(), q), "Reconnect") || posts != before {
				t.Fatal("missing grant sent shoutout")
			}
		})
	}
}
