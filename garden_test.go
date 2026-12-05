package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func gardenFixture(t *testing.T) (*App, TwitchEvent, time.Time) {
	t.Helper()
	a := testApp(t)
	now := time.Now()
	a.commandCounts.Live = true
	a.commandCounts.StreamID = "garden-stream"
	a.streamChecked = now
	return a, TwitchEvent{BroadcasterID: a.channelID, ChatterID: "100", ChatterName: "GardenFriend", ChatterLogin: "gardenfriend", ChatMessageID: "first", Message: json.RawMessage(`{"text":"hello"}`)}, now
}
func TestGardenMembershipVIPAndRestart(t *testing.T) {
	a, e, now := gardenFixture(t)
	if err := a.processEvent("hello", "channel.chat.message", e, false); err != nil {
		t.Fatal(err)
	}
	e.Badges = append(e.Badges, struct {
		SetID string `json:"set_id"`
	}{"vip"})
	if err := a.captureGardenLocked(e, now); err != nil {
		t.Fatal(err)
	}
	if len(a.garden.Members) != 1 || !a.garden.Members[e.ChatterID].VIP {
		t.Fatal("VIP or dedup missing")
	}
	a.gardenPresenceLocked(map[string]bool{e.ChatterID: true, "lurker": true}, now)
	if len(a.gardenViewLocked(now).Plants) != 1 {
		t.Fatal("included a lurker")
	}
	a.gardenPresenceLocked(map[string]bool{}, now)
	if len(a.gardenViewLocked(now).Plants) != 0 {
		t.Fatal("departed user remains")
	}
	a.gardenPresenceLocked(map[string]bool{e.ChatterID: true}, now)
	if len(a.gardenViewLocked(now).Plants) != 1 {
		t.Fatal("returning chatter missing")
	}
	b, err := newApp(a.dir, a.addr)
	if err != nil {
		t.Fatal(err)
	}
	b.credentials = a.credentials
	b.channelID = a.channelID
	b.commandCounts = a.commandCounts
	b.streamChecked = now
	if len(b.gardenViewLocked(now).Plants) != 0 {
		t.Fatal("restart showed unverified membership")
	}
	b.gardenPresenceLocked(map[string]bool{e.ChatterID: true}, now)
	if len(b.gardenViewLocked(now).Plants) != 1 {
		t.Fatal("restart lost roster")
	}
	if len(b.gardenViewLocked(now.Add(91*time.Second)).Plants) != 0 {
		t.Fatal("stale presence retained")
	}
	b.commandCounts.Live = false
	if len(b.gardenViewLocked(now).Plants) != 0 {
		t.Fatal("offline garden visible")
	}
	b.commandCounts.Live = true
	b.commandCounts.StreamID = "next-stream"
	if len(b.gardenViewLocked(now).Plants) != 0 {
		t.Fatal("old stream leaked")
	}
	e.ChatterID = "200"
	e.Badges = nil
	if err := b.captureGardenLocked(e, now); err != nil {
		t.Fatal(err)
	}
	if len(b.garden.Members) != 1 || b.garden.Members["100"].ID != "" {
		t.Fatal("new stream did not reset roster")
	}
	info, err := os.Stat(filepath.Join(a.dir, "garden.json"))
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatal("garden permissions")
	}
}
func TestGardenGuardsAndRollback(t *testing.T) {
	for _, guard := range []string{"foreign", "shared", "bot", "offline", "unknown", "error", "disabled", "preview"} {
		t.Run(guard, func(t *testing.T) {
			a, e, now := gardenFixture(t)
			switch guard {
			case "foreign":
				e.BroadcasterID = "other"
			case "shared":
				e.SourceBroadcasterID = "other"
			case "bot":
				e.ChatterID = a.botID
			case "offline":
				a.commandCounts.Live = false
			case "unknown":
				a.streamChecked = time.Time{}
			case "error":
				a.streamError = "failed"
			case "disabled":
				g := gardenConfig(nil)
				g.Enabled = false
				a.settings.Garden = &g
			}
			if guard == "preview" {
				a.processEvent("preview", "channel.chat.message", e, true)
			} else if err := a.captureGardenLocked(e, now); err != nil {
				t.Fatal(err)
			}
			if len(a.garden.Members) != 0 {
				t.Fatal("guard bypassed")
			}
		})
	}
	a, e, now := gardenFixture(t)
	path := filepath.Join(a.dir, "garden.json")
	if err := os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
	if a.captureGardenLocked(e, now) == nil {
		t.Fatal("storage failure accepted")
	}
	if len(a.garden.Members) != 0 || len(a.gardenActive) != 0 {
		t.Fatal("storage failure changed state")
	}
}
func TestGardenFollowersCacheAndVisualFeed(t *testing.T) {
	a, e, now := gardenFixture(t)
	a.captureGardenLocked(e, now)
	a.credentials.ClientID = "client"
	a.credentials.AccessToken = "test-channel"
	a.credentials.ExpiresAt = now.Add(time.Hour)
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.URL.Path != "/channels/followers" || r.URL.Query().Get("user_id") != "100" || r.URL.Query().Get("broadcaster_id") != a.channelID {
			t.Error("wrong follower lookup")
		}
		respond(w, map[string]any{"data": []map[string]string{{"user_id": "100"}}})
	}))
	defer server.Close()
	old := twitchAPI
	twitchAPI = server.URL + "/"
	defer func() { twitchAPI = old }()
	if err := a.refreshGardenFollowers(context.Background()); err != nil {
		t.Fatal(err)
	}
	if !a.garden.Members["100"].Follower || a.gardenViewLocked(now).Plants[0].Tier != "follower" {
		t.Fatal("follower tier missing")
	}
	if err := a.refreshGardenFollowers(context.Background()); err != nil {
		t.Fatal(err)
	}
	if calls != 1 {
		t.Fatal("cache unused")
	}
	b, _ := json.Marshal(map[string]any{"type": "snapshot", "data": a.snapshotLocked()})
	visible := string(overlayMessage(b))
	if !strings.Contains(visible, "character") || strings.Contains(visible, "roleChecked") || strings.Contains(visible, "lastCommand") || strings.Contains(visible, "joined") {
		t.Fatal("overlay garden leaked internal state")
	}
}
func TestGardenSettingsAndPreview(t *testing.T) {
	a, e, now := gardenFixture(t)
	a.captureGardenLocked(e, now)
	g := gardenConfig(nil)
	g.Width = 101
	a.settings.Garden = &g
	if validateSettings(a.settings) == nil {
		t.Fatal("invalid garden width")
	}
	a.settings.Garden = nil
	if w := request(a, "POST", "/api/test/garden", "{}", "", ""); w.Code != 403 {
		t.Fatal("mutation guard")
	}
	if w := request(a, "POST", "/api/test/garden", "{}", "", "1"); w.Code != 200 {
		t.Fatal(w.Code)
	}
	if len(a.garden.Members) != 1 || len(a.chatQueue) != 0 {
		t.Fatal("preview changed roster or sent chat")
	}
}
func TestGardenBrowser(t *testing.T) {
	if os.Getenv("STREAMDESK_BROWSER_TEST") != "1" {
		t.Skip("optional browser verification")
	}
	a, _, _ := gardenFixture(t)
	password := "test-only-dashboard-password"
	setDashboardPassword(a.dir, password)
	path := filepath.Join(a.dir, "browser-password.json")
	writeJSON(path, password)
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/test-garden" {
			a.mu.Lock()
			defer a.mu.Unlock()
			now := time.Now()
			a.streamChecked = now
			if command := r.URL.Query().Get("command"); command != "" {
				id := r.URL.Query().Get("id")
				m := a.garden.Members[id]
				e := TwitchEvent{BroadcasterID: a.channelID, ChatterID: id, ChatterName: m.Name, ChatterLogin: m.Login, ChatMessageID: time.Now().String()}
				e.Message, _ = json.Marshal(map[string]string{"text": command})
				a.cooldowns = map[string]time.Time{}
				if _, err := a.gardenCommandLocked(e.ChatMessageID, e, now); err != nil {
					t.Error(err)
				}
			} else if r.URL.Query().Get("action") == "ad" {
				a.ads.ActiveStarted = now
				a.ads.ActiveUntil = now.Add(3 * time.Second)
			} else if r.URL.Query().Get("action") == "new-stream" {
				a.commandCounts.StreamID = "browser-new-stream"
			} else if r.URL.Query().Get("action") == "depart" {
				a.gardenPresenceLocked(map[string]bool{}, now)
			} else {
				for i, id := range []string{"100", "200", "300", "400"} {
					e := TwitchEvent{BroadcasterID: a.channelID, ChatterID: id, ChatterName: []string{"GardenFriend", "VIPFriend", "ModFriend", "KiwiBern27"}[i], ChatterLogin: []string{"gardenfriend", "vipfriend", "modfriend", "kiwibern27"}[i]}
					if i == 1 {
						e.Badges = append(e.Badges, struct {
							SetID string `json:"set_id"`
						}{"vip"})
					}
					if i >= 2 {
						for _, badge := range []string{"subscriber", "moderator", "vip"} {
							e.Badges = append(e.Badges, struct {
								SetID string `json:"set_id"`
							}{badge})
						}
					}
					a.captureGardenLocked(e, now)
					m := a.garden.Members[id]
					m.Follower = i == 1
					a.garden.Members[id] = m
				}
				a.gardenPresenceLocked(map[string]bool{"100": true, "200": true, "300": true, "400": true}, now)
			}
			respond(w, map[string]bool{"ok": true})
			return
		}
		a.routes().ServeHTTP(w, r)
	})
	s := httptest.NewUnstartedServer(handler)
	defer s.Close()
	if err := a.setupHosting("https://" + s.Listener.Addr().String()); err != nil {
		t.Fatal(err)
	}
	s.StartTLS()
	command := exec.Command("node", "scripts/garden-browser.cjs")
	command.Env = append(os.Environ(), "STREAMDESK_TEST_URL="+s.URL, "STREAMDESK_TEST_PASSWORD_FILE="+path)
	if out, err := command.CombinedOutput(); err != nil {
		t.Fatalf("garden browser: %v\n%s", err, out)
	}
}
