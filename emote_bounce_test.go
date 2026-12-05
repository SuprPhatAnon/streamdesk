package main

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

const nativeBounceURL = "https://static-cdn.jtvnw.net/emoticons/v2/25/static/dark/2.0"

func TestBounceResolution(t *testing.T) {
	catalog := map[string]ChatEmote{
		"Kappa": {URL: "https://cdn.betterttv.net/emote/alias/2x"},
		"Dance": {URL: "https://cdn.7tv.app/emote/dance/2x.webp"},
		"Hat":   {URL: "https://cdn.7tv.app/emote/hat/2x.webp", ZeroWidth: true},
		"Bad":   {URL: "https://evil.example/image"},
	}
	items := resolveBounce(ChatEntry{Fragments: []ChatFragment{{Text: "Kappa", URL: nativeBounceURL}, {Text: " Hat Dance unknown Bad"}}}, catalog)
	if len(items) != 2 || len(items[0]) != 2 || items[0][0] != nativeBounceURL || items[1][0] != catalog["Dance"].URL {
		t.Fatalf("resolution: %v", items)
	}
	if got := resolveBounce(ChatEntry{Text: "Hat Unknown Bad"}, catalog); len(got) != 0 {
		t.Fatal(got)
	}
	if got := resolveBounce(ChatEntry{Text: strings.Repeat("Dance ", 100) + "Hat"}, catalog); len(got) != 8 || len(got[7]) != 1 {
		t.Fatal(len(got))
	}
}
func TestBounceBroadcastLimitsPrivacyAndModeration(t *testing.T) {
	a := testApp(t)
	ch := make(chan []byte, 100)
	a.clients[ch] = true
	a.emotes = map[string]ChatEmote{"Kappa": {URL: nativeBounceURL}}
	for i := 0; i < 4; i++ {
		a.captureChatLocked(string(rune('a'+i)), TwitchEvent{ChatterName: "PrivateViewer", Message: json.RawMessage(`{"text":"Kappa Kappa Kappa Kappa Kappa Kappa Kappa Kappa private text"}`)})
	}
	count := 0
	for len(ch) > 0 {
		b := <-ch
		var m struct {
			Type string
			Data EmoteBurst
		}
		json.Unmarshal(b, &m)
		if m.Type != "emoteBurst" {
			continue
		}
		count += len(m.Data.Items)
		safe := overlayMessage(b)
		if safe == nil || strings.Contains(string(safe), "PrivateViewer") || strings.Contains(string(safe), "private text") {
			t.Fatal("unsafe burst")
		}
	}
	if count != 20 {
		t.Fatal(count)
	}
	a.captureChatLocked("a", TwitchEvent{Message: json.RawMessage(`{"text":"Kappa"}`)})
	if len(ch) != 0 {
		t.Fatal("duplicate chat replayed")
	}
	a.emoteBounceAt = time.Now().Add(-time.Second)
	a.bounceChatLocked(ChatEntry{Text: "Kappa"})
	if len(ch) != 1 {
		t.Fatal("rate window did not reset")
	}
	<-ch
	a.moderateChatLocked("channel.chat.clear", TwitchEvent{})
	<-ch
	if b := overlayMessage(<-ch); !strings.Contains(string(b), "emoteClear") {
		t.Fatal("moderation failed to clear")
	}
	c := bounceConfig(nil)
	c.Enabled = false
	a.settings.EmoteBounce = &c
	a.bounceChatLocked(ChatEntry{Text: "Kappa"})
	if len(ch) != 0 {
		t.Fatal("disabled effect emitted")
	}
	c.Enabled = true
	a.settings.Enabled = false
	a.bounceChatLocked(ChatEntry{Text: "Kappa"})
	if len(ch) != 0 {
		t.Fatal("disabled alerts emitted")
	}
}
func TestBounceSettingsAndPreview(t *testing.T) {
	a := testApp(t)
	c := bounceConfig(nil)
	c.Size = 80
	c.Max = 12
	a.settings.EmoteBounce = &c
	if err := a.saveLocked(); err != nil {
		t.Fatal(err)
	}
	restored, err := newApp(a.dir, a.addr)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(*restored.settings.EmoteBounce, c) {
		t.Fatal("settings not persisted")
	}
	for _, bad := range []EmoteBounceConfig{{Size: 23, Duration: 8, Max: 24, Speed: 180}, {Size: 64, Duration: 21, Max: 24, Speed: 180}, {Size: 64, Duration: 8, Max: 201, Speed: 180}, {Size: 64, Duration: 8, Max: 24, Speed: 2401}} {
		if validateBounce(&bad) == nil {
			t.Fatal("accepted invalid bounds")
		}
	}
	if w := request(a, "POST", "/api/test/emotes", "", "", ""); w.Code != 403 {
		t.Fatal(w.Code)
	}
	if w := request(a, "POST", "/api/test/emotes", "", "", "1"); w.Code != 200 {
		t.Fatal(w.Code)
	}
	c.Enabled = false
	if w := request(a, "POST", "/api/test/emotes", "", "", "1"); w.Code != 409 {
		t.Fatal(w.Code)
	}
}
func TestEmoteBounceBrowser(t *testing.T) {
	if os.Getenv("STREAMDESK_BROWSER_TEST") != "1" {
		t.Skip("optional browser verification")
	}
	a := testApp(t)
	password := "test-only-dashboard-password"
	if err := setDashboardPassword(a.dir, password); err != nil {
		t.Fatal(err)
	}
	pass := filepath.Join(a.dir, "test-password.json")
	writeJSON(pass, password)
	server := httptest.NewUnstartedServer(a.routes())
	defer server.Close()
	if err := a.setupHosting("https://" + server.Listener.Addr().String()); err != nil {
		t.Fatal(err)
	}
	server.StartTLS()
	cmd := exec.Command("node", "scripts/emote-bounce-browser.cjs")
	cmd.Env = append(os.Environ(), "STREAMDESK_TEST_URL="+server.URL, "STREAMDESK_TEST_PASSWORD_FILE="+pass)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("bounce browser: %v\n%s", err, out)
	} else {
		t.Log(string(out))
	}
}

func TestBounceRepeatedEmotes(t *testing.T) {
	a := testApp(t)
	a.emotes = map[string]ChatEmote{"Dance": {URL: "https://cdn.7tv.app/emote/dance/2x.webp"}}
	ch := make(chan []byte, 16)
	a.clients[ch] = true
	raw := json.RawMessage(`{"text":"Kappa Kappa Kappa Dance Dance","fragments":[{"type":"emote","text":"Kappa Kappa","emote":{"id":"25","format":["static"]}},{"type":"text","text":" "},{"type":"emote","text":"Kappa","emote":{"id":"25","format":["static"]}},{"type":"text","text":" Dance Dance"}]}`)
	for _, id := range []string{"message-one", "message-two"} {
		a.captureChatLocked(id, TwitchEvent{Message: raw})
		<-ch // dashboard chat event
		var m struct{ Data EmoteBurst }
		if err := json.Unmarshal(<-ch, &m); err != nil {
			t.Fatal(err)
		}
		if len(m.Data.Items) != 5 {
			t.Fatalf("repeats collapsed: %v", m.Data.Items)
		}
		for i := 0; i < 3; i++ {
			if m.Data.Items[i][0] != nativeBounceURL {
				t.Fatal("native occurrence lost")
			}
		}
		for i := 3; i < 5; i++ {
			if m.Data.Items[i][0] != a.emotes["Dance"].URL {
				t.Fatal("provider occurrence lost")
			}
		}
	}
}

func TestEventEmoteBursts(t *testing.T) {
	a := testApp(t)
	a.channelEmotes = map[string]ChatEmote{
		"Channel":  {URL: nativeBounceURL},
		"Modifier": {URL: "https://cdn.7tv.app/emote/hat/2x.webp", ZeroWidth: true},
		"Unsafe":   {URL: "https://evil.invalid/image"},
	}
	ch := make(chan []byte, 100)
	a.clients[ch] = true
	c := bounceConfig(nil)
	c.Max = 30
	c.Burst = 48
	a.settings.EmoteBounce = &c
	if err := a.processEvent("follow-burst", "channel.follow", TwitchEvent{User: "Private"}, true); err != nil {
		t.Fatal(err)
	}
	bursts := 0
	for len(ch) > 0 {
		var m struct {
			Type string
			Data json.RawMessage
		}
		json.Unmarshal(<-ch, &m)
		if m.Type != "emoteBurst" {
			continue
		}
		bursts++
		var b EmoteBurst
		json.Unmarshal(m.Data, &b)
		if b.Style != "explosion" || len(b.Items) != 30 {
			t.Fatalf("unexpected burst: %+v", b)
		}
		for _, item := range b.Items {
			if len(item) != 1 || item[0] != nativeBounceURL {
				t.Fatal(item)
			}
		}
	}
	if bursts != 1 {
		t.Fatalf("bursts=%d", bursts)
	}
	a.processEvent("follow-burst", "channel.follow", TwitchEvent{}, true)
	if len(ch) != 0 {
		t.Fatal("duplicate event replayed")
	}
	c.Events = map[string]string{"follow": "off"}
	a.processEvent("follow-off", "channel.follow", TwitchEvent{}, true)
	for len(ch) > 0 {
		if strings.Contains(string(<-ch), "\"emoteBurst\"") {
			t.Fatal("disabled trigger fired")
		}
	}
	c.Events = map[string]string{"follow": "bogus"}
	if validateBounce(&c) == nil {
		t.Fatal("invalid effect accepted")
	}
	c.Events = nil
	c.Speed = 2400
	c.Max = 200
	if err := validateBounce(&c); err != nil {
		t.Fatal(err)
	}
	a.channelEmotes = nil
	if a.channelEmoteBurstLocked("explosion") {
		t.Fatal("empty channel catalog emitted")
	}
}
