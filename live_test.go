package main

import (
	"context"
	"encoding/json"
	"github.com/gorilla/websocket"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func fakeOBS(t *testing.T) (OBSConfig, *int) {
	t.Helper()
	var mu sync.Mutex
	current := "Gameplay"
	switches := 0
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := (&websocket.Upgrader{}).Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer c.Close()
		c.WriteJSON(map[string]any{"op": 0, "d": map[string]any{"authentication": map[string]string{"salt": "salt", "challenge": "challenge"}}})
		var identify struct {
			Op int `json:"op"`
			D  struct {
				Auth string `json:"authentication"`
			} `json:"d"`
		}
		if c.ReadJSON(&identify) != nil {
			return
		}
		if identify.Op != 1 || identify.D.Auth != obsAuth("test-obs-password", "salt", "challenge") {
			return
		}
		c.WriteJSON(map[string]any{"op": 2, "d": map[string]int{"negotiatedRpcVersion": 1}})
		for {
			var req struct {
				Op int `json:"op"`
				D  struct {
					Type string            `json:"requestType"`
					ID   string            `json:"requestId"`
					Data map[string]string `json:"requestData"`
				} `json:"d"`
			}
			if c.ReadJSON(&req) != nil {
				return
			}
			mu.Lock()
			data := map[string]any{}
			valid := true
			switch req.D.Type {
			case "GetSceneList":
				data = map[string]any{"currentProgramSceneName": current, "scenes": []map[string]string{{"sceneName": "Gameplay"}, {"sceneName": "BRB"}}}
			case "SetCurrentProgramScene":
				current = req.D.Data["sceneName"]
				switches++
			default:
				valid = false
				t.Error("unexpected OBS request")
			}
			mu.Unlock()
			c.WriteJSON(map[string]any{"op": 7, "d": map[string]any{"requestId": req.D.ID, "requestStatus": map[string]any{"result": valid, "code": 100}, "responseData": data}})
		}
	}))
	t.Cleanup(s.Close)
	return OBSConfig{URL: "ws" + strings.TrimPrefix(s.URL, "http"), Password: "test-obs-password"}, &switches
}
func fakeLiveTwitch(t *testing.T, a *App) (*int, func(bool)) {
	t.Helper()
	var mu sync.Mutex
	live := true
	starts := 0
	a.credentials.ClientID = "client"
	a.credentials.ClientSecret = "secret"
	a.credentials.AccessToken = "channel"
	a.credentials.ExpiresAt = time.Now().Add(time.Hour)
	a.appToken = Credentials{ClientID: "client", AccessToken: "app", ExpiresAt: time.Now().Add(time.Hour)}
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch r.URL.Path {
		case "/streams":
			data := []map[string]string{}
			if live {
				data = append(data, map[string]string{"id": "stream", "user_id": a.channelID})
			}
			respond(w, map[string]any{"data": data})
		case "/channels/ads":
			respond(w, map[string]any{"data": []map[string]any{{"next_ad_at": time.Now().Add(5 * time.Minute).Format(time.RFC3339), "last_ad_at": "", "duration": "60"}}})
		case "/channels/commercial":
			if r.Header.Get("Authorization") != "Bearer channel" {
				t.Error("ad must use broadcaster user token")
			}
			var body struct {
				ID     string `json:"broadcaster_id"`
				Length int    `json:"length"`
			}
			json.NewDecoder(r.Body).Decode(&body)
			if body.ID != a.channelID || body.Length != 60 {
				t.Error("wrong ad request")
			}
			starts++
			respond(w, map[string]any{"data": []map[string]int{{"length": 60, "retry_after": 480}}})
		default:
			t.Error("unexpected live API call")
			w.WriteHeader(404)
		}
	}))
	old := twitchAPI
	twitchAPI = s.URL + "/"
	t.Cleanup(func() { s.Close(); twitchAPI = old })
	return &starts, func(v bool) { mu.Lock(); live = v; mu.Unlock() }
}
func TestOBSControlsAndSecretRedaction(t *testing.T) {
	a := testApp(t)
	config, switches := fakeOBS(t)
	body, _ := json.Marshal(config)
	if w := request(a, "PUT", "/api/obs", string(body), "", ""); w.Code != 403 {
		t.Fatal("OBS mutation missing protection")
	}
	if w := request(a, "PUT", "/api/obs", string(body), "", "1"); w.Code != 200 {
		t.Fatal("OBS save failed", w.Code)
	}
	if !a.obsState.Connected || a.obsState.Current != "Gameplay" {
		t.Fatal("OBS scene discovery failed")
	}
	for _, path := range []string{"/api/state", "/api/status"} {
		if strings.Contains(request(a, "GET", path, "", "", "").Body.String(), config.Password) {
			t.Fatal("OBS password leaked")
		}
	}
	if w := request(a, "POST", "/api/obs/scene", `{"name":"unknown"}`, "", "1"); w.Code != 404 {
		t.Fatal("unknown scene accepted")
	}
	if w := request(a, "POST", "/api/obs/scene", `{"name":"BRB"}`, "", "1"); w.Code != 200 || a.obsState.Current != "BRB" {
		t.Fatal("scene switch failed")
	}
	if *switches != 1 {
		t.Fatal("unexpected scene changes")
	}
	restored, err := newApp(a.dir, a.addr)
	if err != nil || restored.obsConfig.Password != config.Password {
		t.Fatal("OBS config not persisted")
	}
	bad := config
	bad.Password = "wrong"
	if c, err := openOBS(context.Background(), bad); err == nil {
		c.Close()
		t.Fatal("bad password accepted")
	}
	info, _ := os.Stat(filepath.Join(a.dir, "obs.json"))
	if info.Mode().Perm() != 0600 {
		t.Fatal("OBS file not private")
	}
}
func TestAdControlGuardsAndPersistence(t *testing.T) {
	a := testApp(t)
	starts, setLive := fakeLiveTwitch(t, a)
	if err := a.refreshAds(context.Background()); err != nil {
		t.Fatal(err)
	}
	if !a.ads.NextAt.After(time.Now()) || a.ads.Duration != 60 {
		t.Fatal("schedule parse failed")
	}
	if w := request(a, "POST", "/api/ads/start", `{"duration":60}`, "", ""); w.Code != 403 {
		t.Fatal("ad mutation missing protection")
	}
	if w := request(a, "POST", "/api/ads/start", `{"duration":29}`, "", "1"); w.Code != 400 {
		t.Fatal("bad duration accepted")
	}
	setLive(false)
	if w := request(a, "POST", "/api/ads/start", `{"duration":60}`, "", "1"); w.Code != 409 {
		t.Fatal("offline ad accepted")
	}
	if *starts != 0 {
		t.Fatal("offline ad reached Twitch")
	}
	setLive(true)
	if w := request(a, "POST", "/api/ads/start", `{"duration":60}`, "", "1"); w.Code != 200 {
		t.Fatal("ad failed", w.Code)
	}
	if *starts != 1 || !a.ads.ActiveUntil.After(time.Now()) || !a.ads.AvailableAt.After(time.Now().Add(7*time.Minute)) {
		t.Fatal("ad timer/cooldown failed")
	}
	if w := request(a, "POST", "/api/ads/start", `{"duration":60}`, "", "1"); w.Code != 409 || *starts != 1 {
		t.Fatal("duplicate ad start")
	}
	b, err := newApp(a.dir, a.addr)
	if err != nil || !b.ads.ActiveUntil.Equal(a.ads.ActiveUntil) {
		t.Fatal("live ad timer not persisted")
	}
	before := a.ads
	kind, e, _ := testEvent("ad")
	a.processEvent("preview", kind, e, true)
	if a.ads != before {
		t.Fatal("preview changed live ad state")
	}
	e.BroadcasterID = a.channelID
	e.Started = time.Now()
	e.Duration = 45
	if err := a.processEvent("real", kind, e, false); err != nil {
		t.Fatal(err)
	}
	if !a.ads.ActiveUntil.Equal(e.Started.Add(45 * time.Second)) {
		t.Fatal("EventSub timer not authoritative")
	}
}
func TestLiveFeedsAndModeration(t *testing.T) {
	a := testApp(t)
	a.settings.Enabled = false
	e := TwitchEvent{BroadcasterID: a.channelID, ChatterID: "viewer", ChatterName: "Ada", ChatMessageID: "chat-1", Message: json.RawMessage(`{"text":"<img src=x onerror=bad()>"}`)}
	a.processEvent("chat", "channel.chat.message", e, false)
	a.processEvent("duplicate", "channel.chat.message", e, false)
	if len(a.chatFeed) != 1 {
		t.Fatal("chat dedup failed")
	}
	a.processEvent("delete", "channel.chat.message_delete", e, false)
	if len(a.chatFeed) != 0 {
		t.Fatal("chat delete failed")
	}
	e.ChatMessageID = "chat-2"
	a.processEvent("chat-2", "channel.chat.message", e, false)
	e.TargetUserID = e.ChatterID
	a.processEvent("clear-user", "channel.chat.clear_user_messages", e, false)
	if len(a.chatFeed) != 0 {
		t.Fatal("user clear failed")
	}
	e.ChatMessageID = "chat-3"
	a.processEvent("chat-3", "channel.chat.message", e, false)
	a.processEvent("clear", "channel.chat.clear", e, false)
	if len(a.chatFeed) != 0 {
		t.Fatal("clear failed")
	}
	e.RedemptionID = "reward-1"
	e.User = "Ada"
	e.Reward.Title = "Hydrate"
	e.Reward.Cost = 100
	e.RedemptionStatus = "unfulfilled"
	a.processEvent("redeem", redemptionKind, e, false)
	if len(a.redemptionFeed) != 1 {
		t.Fatal("disabled alerts hid redemption feed")
	}
	e.RedemptionStatus = "fulfilled"
	a.processEvent("update", "channel.channel_points_custom_reward_redemption.update", e, false)
	if len(a.redemptionFeed) != 1 || a.redemptionFeed[0].Status != "fulfilled" {
		t.Fatal("redemption update failed")
	}
	a.processEvent("preview-redeem", redemptionKind, e, true)
	if len(a.redemptionFeed) != 1 {
		t.Fatal("preview appeared in live feed")
	}
}
func TestLiveControlBrowser(t *testing.T) {
	if os.Getenv("STREAMDESK_BROWSER_TEST") != "1" {
		t.Skip("optional browser verification")
	}
	a := testApp(t)
	a.obsConfig, _ = fakeOBS(t)
	fakeLiveTwitch(t, a)
	if err := a.refreshOBS(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := a.refreshAds(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := a.syncCurrentStream(context.Background()); err != nil {
		t.Fatal(err)
	}
	a.emotes = map[string]ChatEmote{
		"Clap":   {Code: "Clap", URL: "https://cdn.betterttv.net/emote/test/2x", Provider: "BTTV"},
		"Seven":  {Code: "Seven", URL: "https://cdn.7tv.app/emote/test/2x.webp", Provider: "7TV"},
		"Mod":    {Code: "Mod", URL: "https://cdn.7tv.app/emote/mod/2x.webp", Provider: "7TV", ZeroWidth: true},
		"Broken": {Code: "Broken", URL: "https://cdn.7tv.app/emote/broken/2x.webp", Provider: "7TV"},
	}
	a.chatFeed = []ChatEntry{{ID: "one", User: "Ada", Text: "<img src=x onerror=alert(1)> Clap Seven Mod Broken clap prefixClap", At: time.Now()}}
	a.captureChatLocked("native", TwitchEvent{ChatMessageID: "native", ChatterID: "viewer", ChatterName: "Native", Message: json.RawMessage(`{"text":"Kappa!Clap Missing","fragments":[{"type":"emote","text":"Kappa","emote":{"id":"25","format":["static"]}},{"type":"text","text":"!"},{"type":"emote","text":"Clap","emote":{"id":"emotesv2_test","format":["static","animated"]}},{"type":"text","text":" "},{"type":"emote","text":"Missing","emote":{"id":"broken","format":["static"]}}]}`)})
	a.redemptionFeed = []RedemptionEntry{{ID: "one", User: "Ada", Reward: "Checkin", Input: "Hello!", Cost: 1, Status: "unfulfilled", At: time.Now()}}
	password := "test-only-dashboard-password"
	setDashboardPassword(a.dir, password)
	path := filepath.Join(a.dir, "browser-test-password.json")
	writeJSON(path, password)
	server := httptest.NewUnstartedServer(a.routes())
	defer server.Close()
	if err := a.setupHosting("https://" + server.Listener.Addr().String()); err != nil {
		t.Fatal(err)
	}
	server.StartTLS()
	command := exec.Command("node", "scripts/live-browser.cjs")
	command.Env = append(os.Environ(), "STREAMDESK_TEST_URL="+server.URL, "STREAMDESK_TEST_PASSWORD_FILE="+path)
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("live browser failed: %v\n%s", err, output)
	}
}

func TestUncertainAdRequestDoesNotImmediatelyRetry(t *testing.T) {
	a := testApp(t)
	a.credentials.ClientID = "client"
	a.credentials.ClientSecret = "secret"
	a.credentials.AccessToken = "channel"
	a.credentials.ExpiresAt = time.Now().Add(time.Hour)
	a.appToken = Credentials{ClientID: "client", AccessToken: "app", ExpiresAt: time.Now().Add(time.Hour)}
	starts := 0
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/streams" {
			respond(w, map[string]any{"data": []map[string]string{{"id": "stream", "user_id": a.channelID}}})
			return
		}
		starts++
		w.WriteHeader(500)
	}))
	defer s.Close()
	old := twitchAPI
	twitchAPI = s.URL + "/"
	defer func() { twitchAPI = old }()
	if w := request(a, "POST", "/api/ads/start", `{"duration":60}`, "", "1"); w.Code != 502 {
		t.Fatal("uncertain request reported success")
	}
	if !a.ads.ActiveUntil.IsZero() || !a.ads.AvailableAt.After(time.Now()) {
		t.Fatal("uncertain request falsely showed active ad or allowed retry")
	}
	if w := request(a, "POST", "/api/ads/start", `{"duration":60}`, "", "1"); w.Code != 409 || starts != 1 {
		t.Fatal("uncertain ad request repeated")
	}
}
func TestOBSRejectsPublicDialAndUnauthenticatedServer(t *testing.T) {
	if c, err := obsPrivateDial(context.Background(), "tcp", "192.0.2.1:4455"); err == nil {
		c.Close()
		t.Fatal("public OBS destination accepted")
	}
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := (&websocket.Upgrader{}).Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer c.Close()
		c.WriteJSON(map[string]any{"op": 0, "d": map[string]int{"rpcVersion": 1}})
		c.ReadMessage()
	}))
	defer s.Close()
	if c, err := openOBS(context.Background(), OBSConfig{URL: "ws" + strings.TrimPrefix(s.URL, "http"), Password: "secret"}); err == nil {
		c.Close()
		t.Fatal("OBS without authentication accepted")
	}
}

func TestRedemptionUpdateAcceptsOptionalEmptyRewardFilter(t *testing.T) {
	a := testApp(t)
	if err := a.setupWebhook("https://phatstream.phat.wtf/eventsub"); err != nil {
		t.Fatal(err)
	}
	body := `{"challenge":"verified","subscription":{"type":"channel.channel_points_custom_reward_redemption.update","condition":{"broadcaster_user_id":"123","reward_id":null},"transport":{"method":"webhook","callback":"https://phatstream.phat.wtf/eventsub"}}}`
	w := httptest.NewRecorder()
	a.webhookRoutes().ServeHTTP(w, signedWebhook(a, "webhook_callback_verification", "update", body, time.Now()))
	if w.Code != 200 || w.Body.String() != "verified" {
		t.Fatal("optional reward filter rejected")
	}
}

func TestAdScheduleTimestampRepresentations(t *testing.T) {
	for _, raw := range []string{`"2026-10-07T16:00:00Z"`, `1791388800`, `"1791388800"`, `null`, `""`} {
		var stamp adTimestamp
		if err := json.Unmarshal([]byte(raw), &stamp); err != nil {
			t.Fatal(err)
		}
		if raw != `null` && raw != `""` && adTime(string(stamp)).IsZero() {
			t.Fatal("valid timestamp rejected")
		}
	}
}
