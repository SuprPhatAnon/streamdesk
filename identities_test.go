package main

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func setIdentityEnv(t *testing.T, streamer, streamerID, bot, botID string) {
	t.Helper()
	t.Setenv("STREAMDESK_STREAMER_NAME", streamer)
	t.Setenv("STREAMDESK_STREAMER_ID", streamerID)
	t.Setenv("STREAMDESK_BOT_NAME", bot)
	t.Setenv("STREAMDESK_BOT_ID", botID)
}

func TestIdentityEnvironment(t *testing.T) {
	for _, tc := range []struct {
		name, streamer, streamerID, bot, botID string
		bad                                    bool
	}{
		{name: "defaults"},
		{name: "custom", streamer: " Other_Streamer ", streamerID: "123", bot: "OTHER_BOT", botID: "456"},
		{name: "missing streamer ID", streamer: "other", bad: true},
		{name: "missing bot ID", bot: "other", bad: true},
		{name: "invalid login", bot: "<script>", botID: "456", bad: true},
		{name: "invalid ID", bot: "other", botID: "-1", bad: true},
		{name: "wrong known ID", bot: chatBotLogin, botID: "456", bad: true},
		{name: "same login", streamer: "other", streamerID: "123", bot: "OTHER", botID: "456", bad: true},
		{name: "same ID", streamer: "other", streamerID: "123", bot: "bot", botID: "123", bad: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			setIdentityEnv(t, tc.streamer, tc.streamerID, tc.bot, tc.botID)
			channel, bot, err := identitiesFromEnv()
			if (err != nil) != tc.bad {
				t.Fatalf("unexpected validation result: %v", err)
			}
			if tc.bad {
				return
			}
			if tc.name == "defaults" && (channel.Login != streamerLogin || channel.ID != streamerID || bot.Login != chatBotLogin || bot.ID != chatBotID) {
				t.Fatal("defaults changed")
			}
			if tc.name == "custom" && (channel.Login != "other_streamer" || bot.Login != "other_bot" || channel.ID != "123" || bot.ID != "456") {
				t.Fatal("custom accounts not normalized")
			}
		})
	}
}

func TestAccountSwitchClearsOnlyMismatchedGrants(t *testing.T) {
	setIdentityEnv(t, "", "", "", "")
	dir := t.TempDir()
	c := Credentials{ClientID: "client", ClientSecret: "test-secret", Login: streamerLogin, UserID: streamerID, AccessToken: "old-channel", RefreshToken: "old-refresh", Bot: &Credentials{Login: chatBotLogin, UserID: chatBotID, AccessToken: "matching-bot"}}
	path := filepath.Join(dir, "credentials.json")
	if err := writeJSON(path, c); err != nil {
		t.Fatal("fixture save failed")
	}
	setIdentityEnv(t, "other_streamer", "123", "", "")
	a, err := newApp(dir, "127.0.0.1:8095")
	if err != nil {
		t.Fatal(err)
	}
	if a.credentials.AccessToken != "" || a.credentials.RefreshToken != "" || a.credentials.UserID != "" || a.credentials.ClientID != c.ClientID || a.credentials.ClientSecret != c.ClientSecret || !a.isChatBot(a.credentials.Bot) {
		t.Fatal("incorrect grant cleanup")
	}
	b, err := os.ReadFile(path)
	if err != nil || strings.Contains(string(b), "old-channel") || strings.Contains(string(b), "old-refresh") {
		t.Fatal("stale credentials remain")
	}
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatal("credentials are not private")
	}
}

func TestCustomAccountPagesAndStatus(t *testing.T) {
	setIdentityEnv(t, "other_streamer", "123", "other_bot", "456")
	a, err := newApp(t.TempDir(), "127.0.0.1:8095")
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/", "/live", "/api/status"} {
		w := httptest.NewRecorder()
		a.routes().ServeHTTP(w, httptest.NewRequest("GET", "http://127.0.0.1:8095"+path, nil))
		body := w.Body.String()
		if w.Code != 200 || !strings.Contains(body, "other_bot") || strings.Contains(body, "PhatBotSlim") || strings.Contains(body, "{{BOT_NAME}}") {
			t.Fatalf("incorrect identity on %s", path)
		}
		if path != "/live" && !strings.Contains(body, "other_streamer") {
			t.Fatalf("missing streamer on %s", path)
		}
	}
}
