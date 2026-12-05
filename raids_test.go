package main

import (
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestIncomingRaidWebhookAndFilters(t *testing.T) {
	a := testApp(t)
	a.credentials.AccessToken = "test"
	if err := a.setupWebhook("https://phatstream.phat.wtf/eventsub"); err != nil {
		t.Fatal(err)
	}
	body := `{"subscription":{"type":"channel.raid","condition":{"to_broadcaster_user_id":"123","from_broadcaster_user_id":""},"transport":{"method":"webhook","callback":"https://phatstream.phat.wtf/eventsub"}},"event":{"from_broadcaster_user_id":"456","from_broadcaster_user_name":"Raider","to_broadcaster_user_id":"123","viewers":42}}`
	for i := 0; i < 2; i++ {
		w := httptest.NewRecorder()
		a.webhookRoutes().ServeHTTP(w, signedWebhook(a, "notification", "raid", body, time.Now()))
		if w.Code != 204 {
			t.Fatalf("raid webhook: %d", w.Code)
		}
	}
	if len(a.history) != 1 || a.history[0].Kind != "raid" || a.history[0].Message != "Raider raided with 42 viewers" {
		t.Fatalf("raid alert: %+v", a.history)
	}
	wrong := strings.Replace(body, `"to_broadcaster_user_id":"123","viewers"`, `"to_broadcaster_user_id":"999","viewers"`, 1)
	w := httptest.NewRecorder()
	a.webhookRoutes().ServeHTTP(w, signedWebhook(a, "notification", "foreign", wrong, time.Now()))
	if w.Code != 403 {
		t.Fatal("foreign recipient accepted")
	}
	for _, e := range []TwitchEvent{{FromBroadcasterID: "123", ToBroadcasterID: "999", Viewers: 42}, {BroadcasterID: "123", FromBroadcasterID: "456", ToBroadcasterID: "999", Viewers: 42}, {FromBroadcasterID: "456", ToBroadcasterID: "123", Viewers: -1}} {
		a.processEvent("", "channel.raid", e, false)
	}
	if len(a.history) != 1 {
		t.Fatal("foreign/outgoing/invalid raid created alert")
	}
	rule := a.settings.Rules["raid"]
	rule.Enabled = false
	a.settings.Rules["raid"] = rule
	a.processEvent("disabled", "channel.raid", TwitchEvent{FromBroadcasterID: "456", ToBroadcasterID: "123", Viewers: 3}, false)
	if len(a.history) != 1 {
		t.Fatal("disabled raid created alert")
	}
}
func TestRaidRuleMigrationPreservesSettings(t *testing.T) {
	a := testApp(t)
	s := a.settings
	delete(s.Rules, "raid")
	s.Volume = 17
	if err := writeJSON(filepath.Join(a.dir, "settings.json"), DiskState{Settings: s}); err != nil {
		t.Fatal(err)
	}
	loaded, err := newApp(a.dir, a.addr)
	if err != nil {
		t.Fatal(err)
	}
	if !loaded.settings.Rules["raid"].Enabled || loaded.settings.Volume != 17 {
		t.Fatal("migration failed")
	}
	r := loaded.settings.Rules["raid"]
	r.Enabled = false
	loaded.settings.Rules["raid"] = r
	if err := loaded.saveLocked(); err != nil {
		t.Fatal(err)
	}
	again, err := newApp(a.dir, a.addr)
	if err != nil || again.settings.Rules["raid"].Enabled {
		t.Fatal("disabled rule not preserved")
	}
}
