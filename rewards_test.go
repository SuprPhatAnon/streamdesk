package main

import (
	"context"
	"encoding/json"
	"fmt"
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

type rewardFixture struct {
	mu            sync.Mutex
	rewards       map[string]TwitchReward
	managed       map[string]bool
	creates       int
	gameID        string
	channelStatus int
	lastCreate    map[string]any
}

func setupRewardFixture(t *testing.T) (*App, *rewardFixture) {
	t.Helper()
	a := testApp(t)
	a.credentials.ClientID = "client"
	a.credentials.ClientSecret = "secret"
	a.credentials.AccessToken = "owner"
	a.credentials.ExpiresAt = time.Now().Add(time.Hour)
	a.appToken = Credentials{ClientID: "client", AccessToken: "app", ExpiresAt: time.Now().Add(time.Hour)}
	reward := TwitchReward{ID: "original", Title: "0 evi 0 sanity Event Map", Cost: 3000, Prompt: "Test prompt", Color: "#AABBCC", Enabled: true, Input: true, SkipQueue: true}
	reward.MaxStream.Enabled = true
	reward.MaxStream.Max = 2
	reward.MaxUser.Enabled = true
	reward.MaxUser.Max = 1
	reward.Cooldown.Enabled = true
	reward.Cooldown.Seconds = 600
	f := &rewardFixture{rewards: map[string]TwitchReward{"original": reward}, managed: map[string]bool{}, gameID: "phas", channelStatus: 200}
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		switch r.URL.Path {
		case "/channels":
			if f.channelStatus != 200 {
				w.WriteHeader(f.channelStatus)
				return
			}
			respond(w, map[string]any{"data": []map[string]string{{"broadcaster_id": a.channelID, "game_id": f.gameID, "game_name": "Phasmophobia"}}})
			return
		case "/games", "/search/categories":
			respond(w, map[string]any{"data": []map[string]string{{"id": "phas", "name": "Phasmophobia"}}})
			return
		case "/channel_points/custom_rewards":
			if r.Header.Get("Authorization") != "Bearer owner" || r.URL.Query().Get("broadcaster_id") != a.channelID {
				t.Error("rewards must use broadcaster authorization")
			}
		default:
			t.Errorf("unexpected reward API %s", r.URL.Path)
			w.WriteHeader(404)
			return
		}
		if r.Method == "GET" {
			data := []TwitchReward{}
			for id, reward := range f.rewards {
				if r.URL.Query().Get("only_manageable_rewards") != "true" || f.managed[id] {
					data = append(data, reward)
				}
			}
			respond(w, rewardResponse{data})
			return
		}
		var body map[string]any
		json.NewDecoder(r.Body).Decode(&body)
		id := r.URL.Query().Get("id")
		var reward TwitchReward
		if r.Method == "POST" {
			f.creates++
			id = fmt.Sprint("new-", f.creates)
			f.lastCreate = body
			f.managed[id] = true
		} else {
			if !f.managed[id] {
				t.Error("attempted to update reward from another client")
				w.WriteHeader(403)
				return
			}
			reward = f.rewards[id]
		}
		b, _ := json.Marshal(reward)
		var merged map[string]any
		json.Unmarshal(b, &merged)
		for k, v := range body {
			merged[k] = v
		}
		merged["id"] = id
		b, _ = json.Marshal(merged)
		json.Unmarshal(b, &reward)
		f.rewards[id] = reward
		respond(w, rewardResponse{[]TwitchReward{reward}})
	}))
	old := twitchAPI
	twitchAPI = s.URL + "/"
	t.Cleanup(func() { s.Close(); twitchAPI = old })
	return a, f
}
func rewardRequest(a *App, method, path, body string) *httptest.ResponseRecorder {
	return request(a, method, path, body, "", "1")
}
func TestRewardOwnershipCopyAndCounts(t *testing.T) {
	a, f := setupRewardFixture(t)
	a.settings.Rewards = []RewardRule{{ID: "original", Title: "Checkin", Checkin: true, AlertRule: a.settings.Rules["redeem"]}}
	a.checkins.Viewers["original"] = map[string]ViewerCheckins{"viewer": {Name: "Viewer", Count: 7}}
	w := rewardRequest(a, "PATCH", "/api/twitch/rewards/original", `{"is_enabled":false}`)
	if w.Code != 403 {
		t.Fatal("unowned mutation allowed", w.Code)
	}
	w = rewardRequest(a, "POST", "/api/twitch/rewards/copy", `{"id":"original"}`)
	if w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	var copied TwitchReward
	json.Unmarshal(w.Body.Bytes(), &copied)
	f.mu.Lock()
	created, creates := f.lastCreate, f.creates
	f.mu.Unlock()
	if copied.Enabled || creates != 1 || created["cost"] != float64(3000) || created["global_cooldown_seconds"] != float64(600) || created["max_per_user_per_stream"] != float64(1) || created["prompt"] != "Test prompt" {
		t.Fatal("copy did not preserve settings disabled", created)
	}
	if a.checkinSnapshotLocked()[copied.ID]["viewer"].Count != 7 {
		t.Fatal("counts not linked")
	}
	w = rewardRequest(a, "POST", "/api/twitch/rewards/copy", `{"id":"original"}`)
	if w.Code != 200 || f.creates != 1 {
		t.Fatal("retry duplicated reward")
	}
	w = rewardRequest(a, "PATCH", "/api/twitch/rewards/"+copied.ID, `{"is_enabled":true}`)
	if w.Code != 409 {
		t.Fatal("replacement enabled before original was disabled")
	}
	f.mu.Lock()
	old := f.rewards["original"]
	old.Enabled = false
	f.rewards["original"] = old
	f.mu.Unlock()
	w = rewardRequest(a, "PATCH", "/api/twitch/rewards/"+copied.ID, `{"is_enabled":true}`)
	if w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	e := TwitchEvent{BroadcasterID: a.channelID, RedemptionID: "receipt", UserID: "viewer", User: "Viewer"}
	e.Reward.ID = copied.ID
	a.mu.Lock()
	_, err := a.recordCheckinLocked(e, a.settings.Rewards[1])
	a.mu.Unlock()
	if err != nil || a.checkins.Viewers["original"]["viewer"].Count != 8 {
		t.Fatal("copied check-in lost history")
	}
	restored, err := newApp(a.dir, a.addr)
	if err != nil {
		t.Fatal(err)
	}
	if restored.checkinSnapshotLocked()[copied.ID]["viewer"].Count != 8 {
		t.Fatal("migration link did not survive restart")
	}
}
func TestRewardGroupAvailabilityAndSafeFailures(t *testing.T) {
	a, f := setupRewardFixture(t)
	f.rewards["managed"] = TwitchReward{ID: "managed", Title: "Managed", Cost: 1}
	f.managed["managed"] = true
	w := rewardRequest(a, "POST", "/api/reward-groups", `{"gameId":"phas","rewardIds":["original"],"automatic":true}`)
	if w.Code != 400 {
		t.Fatal("unowned reward added to automatic group")
	}
	w = rewardRequest(a, "POST", "/api/reward-groups", `{"gameId":"phas","rewardIds":["managed"],"automatic":true}`)
	if w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	if err := a.reconcileRewardGroups(context.Background()); err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	enabled := f.rewards["managed"].Enabled
	originalEnabled := f.rewards["original"].Enabled
	f.mu.Unlock()
	if !enabled || !originalEnabled {
		t.Fatal("category did not enable only managed group")
	}
	w = rewardRequest(a, "PATCH", "/api/twitch/rewards/managed", `{"is_enabled":false}`)
	if w.Code != 409 {
		t.Fatal("manual toggle allowed while automatic")
	}
	f.mu.Lock()
	f.channelStatus = 503
	f.mu.Unlock()
	if err := a.reconcileRewardGroups(context.Background()); err == nil {
		t.Fatal("expected category lookup error")
	}
	if !f.rewards["managed"].Enabled {
		t.Fatal("failed category lookup changed reward")
	}
	// Event notifications take effect immediately, even while the API is stale.
	a.processEvent("category", "channel.update", TwitchEvent{BroadcasterID: a.channelID, CategoryID: "other", CategoryName: "Other"}, false)
	if err := a.reconcileRewardGroups(context.Background()); err != nil {
		t.Fatal(err)
	}
	if f.rewards["managed"].Enabled {
		t.Fatal("nonmatching category did not disable group")
	}
}
func TestRewardMutationValidation(t *testing.T) {
	for _, body := range []string{`{"cost":0}`, `{"title":""}`, `{"is_enabled":"true"}`, `{"cost":null}`, `{"image":"https://invalid"}`, `{"global_cooldown_seconds":604801}`} {
		var in map[string]json.RawMessage
		json.Unmarshal([]byte(body), &in)
		if _, err := validateRewardMutation(in, false); err == nil {
			t.Fatal("invalid mutation accepted", body)
		}
	}
	desired := rewardGroupDesired([]RewardGroup{{GameID: "one", Automatic: true, RewardIDs: []string{"shared", "one"}}, {GameID: "two", Automatic: true, RewardIDs: []string{"shared", "two"}}}, "two")
	if !desired["shared"] || !desired["two"] || desired["one"] {
		t.Fatal("shared group membership incorrect")
	}
}
func TestRewardManagementBrowser(t *testing.T) {
	if os.Getenv("STREAMDESK_BROWSER_TEST") != "1" {
		t.Skip("optional browser verification")
	}
	a, _ := setupRewardFixture(t)
	password := "test-only-dashboard-password"
	setDashboardPassword(a.dir, password)
	path := filepath.Join(a.dir, "browser-test-password.json")
	writeJSON(path, password)
	s := httptest.NewUnstartedServer(a.routes())
	defer s.Close()
	if err := a.setupHosting("https://" + s.Listener.Addr().String()); err != nil {
		t.Fatal(err)
	}
	s.StartTLS()
	command := exec.Command("node", "scripts/rewards-browser.cjs")
	command.Env = append(os.Environ(), "STREAMDESK_TEST_URL="+s.URL, "STREAMDESK_TEST_PASSWORD_FILE="+path)
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("reward browser failed: %v\n%s", err, strings.TrimSpace(string(output)))
	}
}

func TestRewardCreateEditAndCopyRecovery(t *testing.T) {
	a, f := setupRewardFixture(t)
	w := rewardRequest(a, "POST", "/api/twitch/rewards", `{"title":"New reward","cost":100}`)
	if w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	var created TwitchReward
	json.Unmarshal(w.Body.Bytes(), &created)
	if created.Enabled || !created.Manageable {
		t.Fatal("new reward must start disabled")
	}
	w = rewardRequest(a, "PATCH", "/api/twitch/rewards/"+created.ID, `{"cost":200,"prompt":"Updated"}`)
	if w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	if f.rewards[created.ID].Cost != 200 || f.rewards[created.ID].Prompt != "Updated" {
		t.Fatal("reward edit not applied")
	}
	w = rewardRequest(a, "POST", "/api/twitch/rewards/copy", `{"id":"original"}`)
	if w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	var copy TwitchReward
	json.Unmarshal(w.Body.Bytes(), &copy)
	plan := a.rewardCopies["original"]
	plan.TargetID = ""
	plan.Complete = false
	a.rewardCopies["original"] = plan
	if err := a.saveRewardCopiesLocked(); err != nil {
		t.Fatal(err)
	}
	before := f.creates
	w = rewardRequest(a, "POST", "/api/twitch/rewards/copy", `{"id":"original"}`)
	if w.Code != 200 || f.creates != before || a.rewardCopies["original"].TargetID != copy.ID {
		t.Fatal("lost create response was not recovered safely")
	}
	a.rewardGroups = []RewardGroup{{ID: "group", GameID: "phas", Automatic: true, RewardIDs: []string{copy.ID}}}
	if err := a.reconcileRewardGroups(context.Background()); err == nil {
		t.Fatal("expected enabled original to block automatic replacement")
	}
	if f.rewards[copy.ID].Enabled {
		t.Fatal("automation enabled duplicate")
	}
	original := f.rewards["original"]
	original.Enabled = false
	f.rewards["original"] = original
	if err := a.reconcileRewardGroups(context.Background()); err != nil {
		t.Fatal(err)
	}
	if !f.rewards[copy.ID].Enabled {
		t.Fatal("matching group did not activate replacement")
	}
}
