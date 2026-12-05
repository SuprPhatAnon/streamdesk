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

func TestSubscriptionsUseWebSocketAndRequiredConditions(t *testing.T) {
	a := testApp(t)
	a.credentials.AccessToken = "test-token"
	a.credentials.ClientID = "client"
	a.credentials.ExpiresAt = time.Now().Add(time.Hour)
	got := map[string]map[string]any{}
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/eventsub/subscriptions" || r.Method != "POST" {
			t.Errorf("unexpected API request")
		}
		if r.Header.Get("Authorization") != "Bearer test-token" {
			t.Error("missing auth")
		}
		var b map[string]any
		json.NewDecoder(r.Body).Decode(&b)
		got[b["type"].(string)] = b
		w.WriteHeader(202)
	}))
	defer s.Close()
	old := twitchAPI
	twitchAPI = s.URL + "/"
	defer func() { twitchAPI = old }()
	a.subscribe(context.Background(), "session-123")
	if len(got) != 21 {
		t.Fatalf("subscriptions: %d", len(got))
	}
	for k, b := range got {
		transport := b["transport"].(map[string]any)
		if transport["method"] != "websocket" || transport["session_id"] != "session-123" {
			t.Fatal("wrong transport", k)
		}
	}
	raid := got["channel.raid"]["condition"].(map[string]any)
	if len(raid) != 1 || raid["to_broadcaster_user_id"] != "123" {
		t.Fatal("incorrect incoming raid condition")
	}
	follow := got["channel.follow"]
	if follow["version"] != "2" || follow["condition"].(map[string]any)["moderator_user_id"] != "123" {
		t.Fatal("incorrect follow v2 condition")
	}
	if got["channel.chat.message"]["condition"].(map[string]any)["user_id"] != "123" {
		t.Fatal("incorrect chat user")
	}
}
func TestTokenRefreshAnd401Retry(t *testing.T) {
	a := testApp(t)
	a.credentials = Credentials{ClientID: "client", ClientSecret: "secret", UserID: "123", AccessToken: "old", RefreshToken: "refresh", ExpiresAt: time.Now().Add(time.Hour)}
	calls, refreshes := 0, 0
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/token" {
			refreshes++
			r.ParseForm()
			if r.Form.Get("refresh_token") != "refresh" {
				t.Error("refresh token absent")
			}
			respond(w, map[string]any{"access_token": "new", "refresh_token": "rotated", "expires_in": 3600})
			return
		}
		calls++
		if r.Header.Get("Authorization") == "Bearer old" {
			w.WriteHeader(401)
			return
		}
		respond(w, map[string]bool{"ok": true})
	}))
	defer s.Close()
	oldAPI, oldToken := twitchAPI, tokenURL
	twitchAPI = s.URL + "/"
	tokenURL = s.URL + "/token"
	defer func() { twitchAPI = oldAPI; tokenURL = oldToken }()
	var out map[string]bool
	if err := a.helix(context.Background(), "GET", "example", nil, &out); err != nil {
		t.Fatal(err)
	}
	if calls != 2 || refreshes != 1 || !out["ok"] || a.credentials.RefreshToken != "rotated" {
		t.Fatal("refresh/retry failed")
	}
}
func TestErrorsDoNotExposeTwitchResponse(t *testing.T) {
	a := testApp(t)
	a.credentials.AccessToken = "private"
	a.credentials.ExpiresAt = time.Now().Add(time.Hour)
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(403)
		w.Write([]byte("private token response"))
	}))
	defer s.Close()
	old := twitchAPI
	twitchAPI = s.URL + "/"
	defer func() { twitchAPI = old }()
	err := a.helix(context.Background(), "GET", "example", nil, nil)
	if err == nil || strings.Contains(err.Error(), "private") {
		t.Fatal("sensitive error", err)
	}
}
func TestReconnectURLValidation(t *testing.T) {
	for _, u := range []string{"ws://eventsub.wss.twitch.tv/ws", "wss://evil.example/ws", "wss://eventsub.wss.twitch.tv.evil.example/ws", "wss://user:pass@eventsub.wss.twitch.tv/ws", "wss://eventsub.wss.twitch.tv:8443/ws"} {
		if validReconnect(u) {
			t.Fatal("unsafe reconnect", u)
		}
	}
	if !validReconnect("wss://eventsub.wss.twitch.tv/ws?reconnect=opaque") {
		t.Fatal("valid reconnect rejected")
	}
}

func TestBotValidationRejectsWrongIdentityAndMissingScopes(t *testing.T) {
	for _, tc := range []struct {
		name, userID, login string
		scopes              []string
		want                bool
	}{
		{"valid", chatBotID, chatBotLogin, chatBotScopes, true},
		{"previous bot", "previous-bot-id", chatBotLogin, chatBotScopes, false},
		{"changed ID", "other-id", chatBotLogin, chatBotScopes, false},
		{"wrong login", chatBotID, "other-user", chatBotScopes, false},
		{"missing bot grant", chatBotID, chatBotLogin, []string{"user:write:chat"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := testApp(t)
			a.credentials.ClientID = "client"
			a.credentials.Bot = &Credentials{UserID: chatBotID, Login: chatBotLogin, AccessToken: "bot", ExpiresAt: time.Now().Add(time.Hour)}
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				respond(w, map[string]any{"client_id": "client", "user_id": tc.userID, "login": tc.login, "scopes": tc.scopes, "expires_in": 3600})
			}))
			defer s.Close()
			old := validateURL
			validateURL = s.URL
			defer func() { validateURL = old }()
			_, err := a.validateChatAuthorization(context.Background())
			if (err == nil) != tc.want || a.botReady != tc.want {
				t.Fatal("incorrect bot validation outcome")
			}
		})
	}
}

func TestBotRefreshPreservesBroadcasterAndSurvivesRestart(t *testing.T) {
	t.Setenv("STREAMDESK_STREAMER_NAME", "streamer")
	t.Setenv("STREAMDESK_STREAMER_ID", "123")
	a := testApp(t)
	a.credentials = Credentials{ClientID: "client", ClientSecret: "secret", UserID: a.channelID, Login: a.channelLogin, AccessToken: "broadcaster", Bot: &Credentials{UserID: chatBotID, Login: chatBotLogin, AccessToken: "old-bot", RefreshToken: "refresh-bot"}}
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.ParseForm()
		if r.Form.Get("refresh_token") != "refresh-bot" {
			t.Error("wrong account refreshed")
		}
		respond(w, map[string]any{"access_token": "new-bot", "refresh_token": "rotated-bot", "expires_in": 3600, "scope": chatBotScopes})
	}))
	defer s.Close()
	old := tokenURL
	tokenURL = s.URL
	defer func() { tokenURL = old }()
	if _, err := a.roleToken(context.Background(), false, true); err != nil {
		t.Fatal("bot refresh failed")
	}
	restored, err := newApp(a.dir, a.addr)
	if err != nil {
		t.Fatal("restart failed")
	}
	if restored.credentials.AccessToken != "broadcaster" || restored.credentials.Bot == nil || restored.credentials.Bot.AccessToken != "new-bot" || restored.credentials.Bot.RefreshToken != "rotated-bot" {
		t.Fatal("refresh corrupted account credentials")
	}
}

func TestBotSwitchRemovesPreviousIdentityOnly(t *testing.T) {
	t.Setenv("STREAMDESK_STREAMER_NAME", "streamer")
	t.Setenv("STREAMDESK_STREAMER_ID", "123")
	a := testApp(t)
	a.credentials.AccessToken = "broadcaster"
	a.credentials.Bot = &Credentials{UserID: "previous-id", Login: "phatbotslims", AccessToken: "previous-bot"}
	if err := writeJSON(a.dir+"/credentials.json", a.credentials); err != nil {
		t.Fatal(err)
	}
	restored, err := newApp(a.dir, a.addr)
	if err != nil {
		t.Fatal(err)
	}
	if restored.credentials.Bot != nil || restored.credentials.AccessToken != "broadcaster" {
		t.Fatal("bot switch did not preserve broadcaster")
	}
}

func TestBotModeratorGrantsDoNotBreakExistingChat(t *testing.T) {
	for _, granted := range [][]string{chatBotScopes, botOAuthScopes} {
		a := testApp(t)
		a.credentials.ClientID = "client"
		a.credentials.Bot = &Credentials{UserID: chatBotID, Login: chatBotLogin, AccessToken: "bot", ExpiresAt: time.Now().Add(time.Hour)}
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			respond(w, map[string]any{"client_id": "client", "user_id": chatBotID, "login": chatBotLogin, "scopes": granted, "expires_in": 3600})
		}))
		old := validateURL
		validateURL = s.URL
		_, err := a.validateChatAuthorization(context.Background())
		validateURL = old
		s.Close()
		if err != nil || !a.botReady {
			t.Fatal("existing chat grant disabled")
		}
		want := len(granted) == len(botOAuthScopes)
		if a.botModeratorReady != want {
			t.Fatal("moderator readiness incorrect")
		}
		if !want && !strings.Contains(a.botMessage, "Reconnect") {
			t.Fatal("missing reauthorization notice")
		}
	}
}
