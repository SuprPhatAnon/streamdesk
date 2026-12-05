package main

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func signedWebhook(a *App, kind, id, body string, sent time.Time) *http.Request {
	r := httptest.NewRequest("POST", a.webhookURL, strings.NewReader(body))
	timestamp := sent.UTC().Format(time.RFC3339Nano)
	mac := hmac.New(sha256.New, []byte(a.webhookSecret))
	mac.Write([]byte(id + timestamp + body))
	r.Header.Set("Twitch-Eventsub-Message-Id", id)
	r.Header.Set("Twitch-Eventsub-Message-Timestamp", timestamp)
	r.Header.Set("Twitch-Eventsub-Message-Signature", "sha256="+hex.EncodeToString(mac.Sum(nil)))
	r.Header.Set("Twitch-Eventsub-Message-Type", kind)
	return r
}
func TestSignedWebhook(t *testing.T) {
	a := testApp(t)
	a.credentials.AccessToken = "private"
	if err := a.setupWebhook("https://phatstream.phat.wtf/eventsub"); err != nil {
		t.Fatal(err)
	}
	body := `{"challenge":"verify-me","subscription":{"type":"channel.follow","condition":{"broadcaster_user_id":"123","moderator_user_id":"123"},"transport":{"method":"webhook","callback":"https://phatstream.phat.wtf/eventsub"}},"event":{"broadcaster_user_id":"123","user_name":"Ada"}}`
	for _, kind := range []string{"webhook_callback_verification", "notification", "notification"} {
		r := signedWebhook(a, kind, "unique", body, time.Now())
		w := httptest.NewRecorder()
		a.webhookRoutes().ServeHTTP(w, r)
		if kind == "webhook_callback_verification" && (w.Code != 200 || w.Body.String() != "verify-me" || w.Header().Get("Content-Type") != "text/plain") {
			t.Fatal("challenge failed")
		}
		if kind == "notification" && w.Code != 204 {
			t.Fatal("notification failed", w.Code)
		}
		if w.Header().Get("X-Clacks-Overhead") != "GNU Terry Pratchett" {
			t.Fatal("missing clacks")
		}
	}
	if len(a.history) != 1 {
		t.Fatal("duplicate notification processed")
	}
	cases := []struct {
		name   string
		change func(*http.Request)
	}{
		{"signature", func(r *http.Request) { r.Header.Set("Twitch-Eventsub-Message-Signature", "sha256=invalid") }},
		{"host", func(r *http.Request) { r.Host = "evil.example" }},
		{"timestamp", func(r *http.Request) { r.Header.Set("Twitch-Eventsub-Message-Timestamp", "bad") }},
		{"body tampered", func(r *http.Request) { r.Body = http.NoBody }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := signedWebhook(a, "notification", "reject", body, time.Now())
			tc.change(r)
			w := httptest.NewRecorder()
			a.webhookRoutes().ServeHTTP(w, r)
			if w.Code != 403 {
				t.Fatal(w.Code)
			}
		})
	}
	for _, sent := range []time.Time{time.Now().Add(-11 * time.Minute), time.Now().Add(2 * time.Minute)} {
		w := httptest.NewRecorder()
		a.webhookRoutes().ServeHTTP(w, signedWebhook(a, "notification", "old", body, sent))
		if w.Code != 403 {
			t.Fatal("invalid timestamp accepted")
		}
	}
	wrong := strings.ReplaceAll(body, `"123"`, `"other"`)
	w := httptest.NewRecorder()
	a.webhookRoutes().ServeHTTP(w, signedWebhook(a, "notification", "wrong", wrong, time.Now()))
	if w.Code != 403 {
		t.Fatal("wrong channel accepted")
	}
	w = httptest.NewRecorder()
	a.webhookRoutes().ServeHTTP(w, signedWebhook(a, "revocation", "revoke", body, time.Now()))
	if w.Code != 204 || a.status.Connected || !strings.HasPrefix(a.status.Subscriptions["channel.follow"], "revoked:") {
		t.Fatal("revocation ignored")
	}
	restored := testApp(t)
	restored.dir = a.dir
	if err := restored.setupWebhook(a.webhookURL); err != nil || restored.webhookSecret != a.webhookSecret {
		t.Fatal("webhook secret not persistent")
	}
	info, _ := os.Stat(filepath.Join(a.dir, "webhook-secret.json"))
	if info.Mode().Perm() != 0600 {
		t.Fatal("insecure secret permissions")
	}
}

func TestPrivateHosting(t *testing.T) {
	a := testApp(t)
	if err := setDashboardPassword(a.dir, "test-only-dashboard-password"); err != nil {
		t.Fatal(err)
	}
	if err := a.setupHosting("https://phatstream.phat.wtf"); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		ip       string
		password bool
		code     int
	}{
		{"10.69.4.20", true, 200}, {"10.69.4.20", false, 401}, {"203.0.113.1", true, 403},
		{"10.42.0.3", true, 403}, {"10.43.0.1", true, 403}, {"10.80.0.85", true, 403},
		{"garbage", true, 403}, {"10.1.2.3, 203.0.113.1", true, 403}, {"", true, 403},
	} {
		r := httptest.NewRequest("GET", a.publicURL+"/api/status", nil)
		r.Header.Set("X-Streamdesk-Client-IP", tc.ip)
		if tc.password {
			r.SetBasicAuth("bryan", "test-only-dashboard-password")
		}
		w := httptest.NewRecorder()
		a.routes().ServeHTTP(w, r)
		if w.Code != tc.code {
			t.Fatalf("ip %q: got %d want %d", tc.ip, w.Code, tc.code)
		}
		if strings.Contains(w.Body.String(), "test-only-dashboard-password") {
			t.Fatal("password leaked")
		}
	}
	r := httptest.NewRequest("POST", a.publicURL+"/api/clear", strings.NewReader("{}"))
	r.Header.Set("X-Streamdesk-Client-IP", "10.69.4.20")
	r.SetBasicAuth("bryan", "test-only-dashboard-password")
	r.Header.Set("Origin", a.publicURL)
	r.Header.Set("X-Streamdesk", "1")
	w := httptest.NewRecorder()
	a.routes().ServeHTTP(w, r)
	if w.Code != 200 {
		t.Fatal("valid HTTPS mutation rejected", w.Code)
	}
	r.Header.Set("Origin", "https://evil.example")
	w = httptest.NewRecorder()
	a.routes().ServeHTTP(w, r)
	if w.Code != 403 {
		t.Fatal("foreign origin accepted")
	}
	r.Header.Set("Origin", a.publicURL)
	r.Header.Del("X-Streamdesk")
	w = httptest.NewRecorder()
	a.routes().ServeHTTP(w, r)
	if w.Code != 403 {
		t.Fatal("mutation header bypassed")
	}
}

func TestWebhookReconciliationUsesAppTokenAndPreservesOtherSubscriptions(t *testing.T) {
	a := testApp(t)
	a.webhookURL = "https://phatstream.phat.wtf/eventsub"
	a.webhookSecret = "webhook-test-secret"
	a.credentials.ClientID = "client"
	a.credentials.ClientSecret = "secret"
	posted := map[string]webhookSubscription{}
	deleted := []string{}
	grants := 0
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/token" {
			grants++
			r.ParseForm()
			if r.Form.Get("grant_type") != "client_credentials" {
				t.Error("wrong token grant")
			}
			respond(w, map[string]any{"access_token": "app-token", "expires_in": 3600})
			return
		}
		if r.Header.Get("Authorization") != "Bearer app-token" {
			t.Error("not an app token")
		}
		switch r.Method {
		case "GET":
			if r.URL.Query().Get("after") == "" {
				respond(w, map[string]any{"data": []any{map[string]any{"id": "unrelated", "type": "channel.cheer", "version": "1", "status": "notification_failures_exceeded", "condition": map[string]string{"broadcaster_user_id": "other"}, "transport": map[string]string{"method": "webhook", "callback": a.webhookURL}}}, "pagination": map[string]string{"cursor": "page2"}})
			} else {
				respond(w, map[string]any{"data": []any{
					map[string]any{"id": "legacy-chat", "type": "channel.chat.message", "version": "1", "status": "enabled", "condition": map[string]string{"broadcaster_user_id": a.channelID, "user_id": a.botID}, "transport": map[string]string{"method": "webhook", "callback": a.webhookURL}},
					map[string]any{"id": "other-chat", "type": "channel.chat.message", "version": "1", "status": "enabled", "condition": map[string]string{"broadcaster_user_id": a.channelID, "user_id": a.botID}, "transport": map[string]string{"method": "webhook", "callback": "https://other.example/eventsub"}},
					map[string]any{"id": "enabled", "type": "channel.follow", "version": "2", "status": "enabled", "condition": a.webhookConditions()["channel.follow"], "transport": map[string]string{"method": "webhook", "callback": a.webhookURL}},
					map[string]any{"id": "expired", "type": "channel.cheer", "version": "1", "status": "notification_failures_exceeded", "condition": a.webhookConditions()["channel.cheer"], "transport": map[string]string{"method": "webhook", "callback": a.webhookURL}},
				}})
			}
		case "DELETE":
			deleted = append(deleted, r.URL.Query().Get("id"))
			w.WriteHeader(204)
		case "POST":
			var b struct {
				webhookSubscription
				Transport map[string]string `json:"transport"`
			}
			if json.NewDecoder(r.Body).Decode(&b) != nil {
				t.Error("bad subscription")
			}
			if b.Transport["method"] != "webhook" || b.Transport["secret"] != a.webhookSecret || b.Transport["callback"] != a.webhookURL {
				t.Error("wrong webhook transport")
			}
			posted[b.Type] = b.webhookSubscription
			respond(w, map[string]any{"data": []map[string]string{{"status": "webhook_callback_verification_pending"}}})
		}
	}))
	defer s.Close()
	oldAPI, oldToken := twitchAPI, tokenURL
	twitchAPI, tokenURL = s.URL+"/", s.URL+"/token"
	defer func() { twitchAPI, tokenURL = oldAPI, oldToken }()
	if err := a.reconcileWebhooks(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(posted) != 20 || len(deleted) != 2 || !slices.Contains(deleted, "expired") || !slices.Contains(deleted, "legacy-chat") || grants != 1 {
		t.Fatal("reconciliation did not preserve existing subscriptions")
	}
	if posted["channel.chat.message"].Condition["user_id"] != a.channelID {
		t.Fatal("chat reading must use the broadcaster")
	}
	if a.status.Connected {
		t.Fatal("pending verification reported connected")
	}
}

func TestOAuthRolesAreBoundToStateAndExpectedIDs(t *testing.T) {
	for _, custom := range []bool{false, true} {
		t.Run(map[bool]string{false: "defaults", true: "custom"}[custom], func(t *testing.T) {
			setIdentityEnv(t, "", "", "", "")
			if custom {
				setIdentityEnv(t, "other_streamer", "123", "other_bot", "456")
			}
			a, err := newApp(t.TempDir(), "127.0.0.1:8095")
			if err != nil {
				t.Fatal(err)
			}
			a.credentials.ClientID = "client"
			a.credentials.ClientSecret = "secret"
			userID, login := "wrong", "test"
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/token" {
					respond(w, map[string]any{"access_token": "private", "refresh_token": "refresh", "expires_in": 3600})
					return
				}
				respond(w, map[string]any{"client_id": "client", "user_id": userID, "login": login, "scopes": append(append([]string{}, scopes...), botOAuthScopes...), "expires_in": 3600})
			}))
			defer s.Close()
			oldT, oldV := tokenURL, validateURL
			tokenURL, validateURL = s.URL+"/token", s.URL+"/validate"
			defer func() { tokenURL, validateURL = oldT, oldV }()
			authorize := func(role string) *httptest.ResponseRecorder {
				r := httptest.NewRequest("GET", "http://localhost:8095/auth/twitch?role="+role, nil)
				w := httptest.NewRecorder()
				a.routes().ServeHTTP(w, r)
				target, _ := url.Parse(w.Header().Get("Location"))
				granted := strings.Fields(target.Query().Get("scope"))
				requiredScopes := scopes
				if role == "bot" {
					requiredScopes = botOAuthScopes
					if len(granted) != len(botOAuthScopes) {
						t.Fatal("excess bot scopes")
					}
				}
				for _, required := range requiredScopes {
					if !slices.Contains(granted, required) {
						t.Fatal("missing broadcaster permission")
					}
				}
				if slices.Contains(granted, "channel:read:stream_key") {
					t.Fatal("stream keys must never be requested")
				}

				// The callback role query cannot override the role stored in OAuth state.
				r = httptest.NewRequest("GET", "http://localhost:8095/auth/callback?role=channel&code=private&state="+target.Query().Get("state"), nil)
				r.AddCookie(w.Result().Cookies()[0])
				w = httptest.NewRecorder()
				a.routes().ServeHTTP(w, r)
				return w
			}
			w := authorize("bot")
			if w.Header().Get("Location") != "/?error=wrong-bot-account" {
				t.Fatal("wrong bot accepted")
			}
			w = authorize("channel")
			if w.Header().Get("Location") != "/?error=wrong-account" {
				t.Fatal("wrong broadcaster accepted")
			}
			userID, login = a.channelID, "wrong_login"
			w = authorize("channel")
			if w.Header().Get("Location") != "/?error=wrong-account" {
				t.Fatal("wrong channel login accepted")
			}
			userID, login = a.botID, "wrong_login"
			w = authorize("bot")
			if w.Header().Get("Location") != "/?error=wrong-bot-account" {
				t.Fatal("wrong bot login accepted")
			}
			userID, login = a.channelID, a.channelLogin
			w = authorize("channel")
			if w.Header().Get("Location") != "/?connected=1" || a.credentials.UserID != a.channelID || a.credentials.Bot != nil {
				t.Fatal("PhatAnon authorization failed")
			}
			userID, login = "previous-bot-id", a.botLogin
			w = authorize("bot")
			if w.Header().Get("Location") != "/?error=wrong-bot-account" {
				t.Fatal("previous bot ID accepted")
			}
			userID = a.botID
			w = authorize("bot")
			if w.Header().Get("Location") != "/?connected=1" || a.credentials.Bot == nil || a.credentials.Bot.UserID != userID || a.credentials.UserID != a.channelID {
				t.Fatal("bot authorization lost channel")
			}
			userID, login = a.channelID, a.channelLogin
			w = authorize("channel")
			if w.Header().Get("Location") != "/?connected=1" || a.credentials.Bot == nil || a.credentials.Bot.UserID != a.botID {
				t.Fatal("channel reconnect lost bot")
			}
			userID, login = "replacement-id", a.botLogin
			w = authorize("bot")
			if w.Header().Get("Location") != "/?error=wrong-bot-account" {
				t.Fatal("pinned bot ID replaced")
			}

		})
	}
}

func TestChatWorkerSendsAsPhatBotSlim(t *testing.T) {
	for _, custom := range []bool{false, true} {
		t.Run(map[bool]string{false: "defaults", true: "custom"}[custom], func(t *testing.T) {
			setIdentityEnv(t, "", "", "", "")
			if custom {
				setIdentityEnv(t, "other_streamer", "123", "other_bot", "456")
			}
			a, err := newApp(t.TempDir(), "127.0.0.1:8095")
			if err != nil {
				t.Fatal(err)
			}
			a.credentials = Credentials{ClientID: "client", ClientSecret: "secret", UserID: a.channelID, Login: a.channelLogin, AccessToken: "broadcaster", Bot: &Credentials{ClientID: "client", UserID: a.botID, Login: a.botLogin, AccessToken: "bot", Scopes: chatBotScopes, ExpiresAt: time.Now().Add(time.Hour)}}
			a.appToken = Credentials{ClientID: "client", AccessToken: "app", ExpiresAt: time.Now().Add(time.Hour)}
			received := make(chan map[string]any, 1)
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/validate" {
					if r.Header.Get("Authorization") != "OAuth bot" {
						t.Error("wrong validation token")
					}
					respond(w, map[string]any{"client_id": "client", "user_id": a.botID, "login": a.botLogin, "scopes": chatBotScopes, "expires_in": 3600})
					return
				}
				var body map[string]any
				json.NewDecoder(r.Body).Decode(&body)
				if r.Header.Get("Authorization") != "Bearer app" {
					t.Error("wrong send token")
				}
				received <- body
				respond(w, map[string]any{"data": []map[string]bool{{"is_sent": true}}})
			}))
			defer s.Close()
			oldAPI, oldValidate := twitchAPI, validateURL
			validateURL = s.URL + "/validate"
			twitchAPI = s.URL + "/"
			defer func() { twitchAPI = oldAPI; validateURL = oldValidate }()
			ctx, cancel := context.WithCancel(context.Background())
			done := make(chan struct{})
			go func() { a.chatWorker(ctx); close(done) }()
			a.chatQueue <- chatReply{Text: "Hi", UserID: a.channelID}
			select {
			case body := <-received:
				if body["broadcaster_id"] != a.channelID || body["sender_id"] != a.botID || body["for_source_only"] != true {
					t.Error("incorrect sender/channel")
				}
			case <-time.After(time.Second):
				t.Error("reply not sent")
			}
			cancel()
			<-done

		})
	}
}

func TestDisabledBotCredentialsRemovedAndNeverValidated(t *testing.T) {
	t.Setenv("STREAMDESK_STREAMER_NAME", "streamer")
	t.Setenv("STREAMDESK_STREAMER_ID", "123")
	a := testApp(t)
	a.credentials = Credentials{ClientID: "client", ClientSecret: "app-secret", UserID: a.channelID, Login: a.channelLogin, AccessToken: "channel-token", RefreshToken: "channel-refresh", ExpiresAt: time.Now().Add(time.Hour), Bot: &Credentials{UserID: a.botID, AccessToken: "disabled-bot-token", RefreshToken: "disabled-bot-refresh"}}
	if err := writeJSON(filepath.Join(a.dir, "credentials.json"), a.credentials); err != nil {
		t.Fatal("fixture save failed")
	}
	restored, err := newApp(a.dir, a.addr)
	if err != nil {
		t.Fatal("startup migration failed")
	}
	restored.channelID = a.channelID
	if restored.credentials.Bot != nil || restored.credentials.AccessToken != "channel-token" || restored.credentials.ClientSecret != "app-secret" {
		t.Fatal("credentials not safely migrated")
	}
	data, err := os.ReadFile(filepath.Join(a.dir, "credentials.json"))
	if err != nil || strings.Contains(string(data), "disabled-bot-") {
		t.Fatal("bot credentials remain on disk")
	}
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.Header.Get("Authorization") != "OAuth channel-token" {
			t.Error("used disabled account")
		}
		respond(w, map[string]any{"client_id": "client", "user_id": a.channelID, "login": a.channelLogin, "scopes": scopes, "expires_in": 3600})
	}))
	defer server.Close()
	old := validateURL
	validateURL = server.URL
	defer func() { validateURL = old }()
	if err := restored.validateAccounts(context.Background()); err != nil {
		t.Fatal("broadcaster-only validation failed")
	}
	if _, err := restored.roleToken(context.Background(), true, true); err == nil {
		t.Fatal("bot token access allowed")
	}
	if calls != 1 {
		t.Fatal("unexpected account validation")
	}
}

func TestChannelPointsOptionalRewardCondition(t *testing.T) {
	const kind = "channel.channel_points_custom_reward_redemption.add"
	for _, tc := range []struct {
		name, filter string
		want         int
	}{
		{"omitted", "", 200}, {"empty", `,"reward_id":""`, 200},
		{"null", `,"reward_id":null`, 200}, {"specific", `,"reward_id":"specific"`, 403},
		{"unknown", `,"unknown":""`, 403},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := testApp(t)
			a.credentials.AccessToken = "authorized"
			a.webhookURL = "https://phatstream.phat.wtf/eventsub"
			a.webhookSecret = "test-secret"
			body := `{"challenge":"verified","subscription":{"type":"` + kind + `","condition":{"broadcaster_user_id":"123"` + tc.filter + `},"transport":{"method":"webhook","callback":"` + a.webhookURL + `"}},"event":{"broadcaster_user_id":"123","user_name":"Viewer","reward":{"id":"reward","title":"Hydrate"}}}`
			w := httptest.NewRecorder()
			a.webhookRoutes().ServeHTTP(w, signedWebhook(a, "webhook_callback_verification", "challenge", body, time.Now()))
			if w.Code != tc.want {
				t.Fatalf("verification: got %d want %d", w.Code, tc.want)
			}
			if tc.want != 200 {
				return
			}
			if w.Body.String() != "verified" {
				t.Fatal("challenge not echoed")
			}
			w = httptest.NewRecorder()
			a.webhookRoutes().ServeHTTP(w, signedWebhook(a, "notification", "redemption", body, time.Now()))
			if w.Code != 204 || len(a.history) != 1 || a.history[0].Kind != "redeem" {
				t.Fatal("redemption not processed")
			}
		})
	}
}

func TestReconciliationRecognizesUnfilteredChannelPointsSubscription(t *testing.T) {
	for _, status := range []string{"enabled", "webhook_callback_verification_pending"} {
		t.Run(status, func(t *testing.T) {
			a := testApp(t)
			a.webhookURL = "https://phatstream.phat.wtf/eventsub"
			a.credentials.ClientID = "client"
			a.credentials.ClientSecret = "secret"
			a.appToken = Credentials{ClientID: "client", AccessToken: "test-app", ExpiresAt: time.Now().Add(time.Hour)}
			mutations := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != "GET" {
					mutations++
					w.WriteHeader(409)
					return
				}
				var subscriptions []webhookSubscription
				for kind, condition := range a.webhookConditions() {
					sub := webhookSubscription{Type: kind, Version: "1", Status: "enabled", Condition: condition}
					if kind == "channel.update" {
						sub.Version = "2"
					}
					sub.Transport.Method = "webhook"
					sub.Transport.Callback = a.webhookURL
					if kind == "channel.follow" {
						sub.Version = "2"
					}
					if kind == "channel.channel_points_custom_reward_redemption.add" {
						sub.Condition["reward_id"] = ""
						sub.Status = status
					}
					subscriptions = append(subscriptions, sub)
				}
				respond(w, map[string]any{"data": subscriptions})
			}))
			defer server.Close()
			old := twitchAPI
			twitchAPI = server.URL + "/"
			defer func() { twitchAPI = old }()
			if err := a.reconcileWebhooks(context.Background()); err != nil {
				t.Fatal(err)
			}
			if mutations != 0 {
				t.Fatal("attempted to recreate existing subscription, causing 409")
			}
			if a.status.Subscriptions["channel.channel_points_custom_reward_redemption.add"] != status {
				t.Fatal("existing subscription status not retained")
			}
		})
	}
}

func TestReconciliationReplacesOnlyStaleOwnedVerification(t *testing.T) {
	a := testApp(t)
	a.webhookURL = "https://phatstream.phat.wtf/eventsub"
	a.credentials.ClientID = "client"
	a.credentials.ClientSecret = "secret"
	a.appToken = Credentials{ClientID: "client", AccessToken: "test-app", ExpiresAt: time.Now().Add(time.Hour)}
	deleted := []string{}
	created := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case "GET":
			var subs []webhookSubscription
			for kind, condition := range a.webhookConditions() {
				sub := webhookSubscription{ID: kind, Type: kind, Version: "1", Status: "enabled", Condition: condition}
				if kind == "channel.update" {
					sub.Version = "2"
				}
				sub.Transport.Method = "webhook"
				sub.Transport.Callback = a.webhookURL
				if kind == "channel.follow" {
					sub.Version = "2"
					sub.Status = "webhook_callback_verification_pending"
					sub.CreatedAt = time.Now()
				}
				if kind == "channel.channel_points_custom_reward_redemption.add" {
					sub.Condition["reward_id"] = ""
					sub.Status = "webhook_callback_verification_pending"
					sub.CreatedAt = time.Now().Add(-5 * time.Minute)
				}
				subs = append(subs, sub)
				if kind == "channel.channel_points_custom_reward_redemption.add" {
					sub.ID = "other-callback"
					sub.Transport.Callback = "https://other.example/eventsub"
					subs = append(subs, sub)
				}
			}
			respond(w, map[string]any{"data": subs})
		case "DELETE":
			deleted = append(deleted, r.URL.Query().Get("id"))
			w.WriteHeader(204)
		case "POST":
			created++
			respond(w, map[string]any{"data": []map[string]string{{"status": "webhook_callback_verification_pending"}}})
		}
	}))
	defer server.Close()
	old := twitchAPI
	twitchAPI = server.URL + "/"
	defer func() { twitchAPI = old }()
	if err := a.reconcileWebhooks(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(deleted) != 1 || deleted[0] != "channel.channel_points_custom_reward_redemption.add" || created != 1 {
		t.Fatal("did not isolate stale owned verification")
	}
}
