package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func gardenCommandFixture(t *testing.T) (*App, TwitchEvent, TwitchEvent, time.Time) {
	a, e, now := gardenFixture(t)
	a.captureGardenLocked(e, now)
	other := e
	other.ChatterID = "200"
	other.ChatterName = "Other"
	other.ChatterLogin = "other"
	a.captureGardenLocked(other, now)
	return a, e, other, now
}
func gardenSend(t *testing.T, a *App, e TwitchEvent, text string, now time.Time) {
	t.Helper()
	e.Message, _ = json.Marshal(map[string]string{"text": text})
	e.ChatMessageID = now.String() + text
	a.cooldowns = map[string]time.Time{}
	handled, err := a.gardenCommandLocked(e.ChatMessageID, e, now)
	if !handled || err != nil {
		t.Fatalf("%s: %v %v", text, handled, err)
	}
}
func TestGardenCommandsPersistenceAndPairs(t *testing.T) {
	a, e, other, now := gardenCommandFixture(t)
	gardenSend(t, a, e, "!together @other", now)
	if a.garden.Members["100"].Partner != "200" || a.garden.Members["200"].Partner != "100" {
		t.Fatal("pair not reciprocal")
	}
	gardenSend(t, a, other, "!dance", now.Add(time.Second))
	for _, id := range []string{"100", "200"} {
		if m := a.garden.Members[id]; m.Partner == "" || m.Action.Name != "dance" {
			t.Fatal("pair lost or action not shared")
		}
	}
	gardenSend(t, a, e, "!change pumpkin", now.Add(2*time.Second))
	for _, m := range a.garden.Members {
		if m.Character != "pumpkin" || m.Partner == "" {
			t.Fatal("shared change")
		}
	}
	gardenSend(t, a, e, "!hug other", now.Add(3*time.Second))
	if a.garden.Members["200"].Action.Name != "hug" {
		t.Fatal("hug not shared")
	}
	b, err := newApp(a.dir, a.addr)
	if err != nil {
		t.Fatal(err)
	}
	if b.garden.Members["100"].Partner != "200" {
		t.Fatal("pair lost on restart")
	}
	gardenSend(t, a, e, "!leave", now.Add(4*time.Second))
	if !a.garden.Members["100"].Left || a.garden.Members["200"].Partner != "" {
		t.Fatal("leave not separated")
	}
	a.captureGardenLocked(e, now.Add(5*time.Second))
	a.gardenPresenceLocked(map[string]bool{"100": true, "200": true}, now)
	if len(a.gardenViewLocked(now).Plants) != 1 {
		t.Fatal("normal chat/presence undid leave")
	}
	gardenSend(t, a, e, "!rejoin", now.Add(6*time.Second))
	if len(a.gardenViewLocked(now).Plants) != 2 || a.garden.Members["100"].Character != "pumpkin" || a.garden.Members["100"].Partner != "" {
		t.Fatal("rejoin lost appearance or restored pair")
	}
	gardenSend(t, a, e, "!together other", now.Add(7*time.Second))
	gardenSend(t, a, other, "!together", now.Add(8*time.Second))
	if a.garden.Members["100"].Partner != "" {
		t.Fatal("bare together did not separate")
	}
}
func TestGardenCommandsValidationDedupAndRollback(t *testing.T) {
	a, e, other, now := gardenCommandFixture(t)
	for _, text := range []string{"!change invalid", "!hug gardenfriend", "!hug missing", "!leave other", "!together"} {
		gardenSend(t, a, e, text, now)
	}
	if a.garden.Members["100"].Left || a.garden.Members["100"].Partner != "" || a.garden.Members["100"].Character != "" {
		t.Fatal("invalid commands changed state")
	}
	gardenSend(t, a, e, "!together Other", now)
	third := other
	third.ChatterID = "300"
	third.ChatterLogin = "third"
	third.ChatterName = "Third"
	a.captureGardenLocked(third, now)
	gardenSend(t, a, third, "!together Other", now)
	if a.garden.Members["100"].Partner != "200" {
		t.Fatal("third party stole partner")
	}
	gardenSend(t, a, e, "!together Third", now.Add(time.Second))
	if a.garden.Members["200"].Partner != "" || a.garden.Members["100"].Partner != "300" {
		t.Fatal("partner switch failed")
	}
	gardenSend(t, a, e, "!together Third", now.Add(time.Second))
	if a.garden.Members["100"].Partner != "300" {
		t.Fatal("duplicate command replayed")
	}
	before := a.garden.Members["100"]
	path := filepath.Join(a.dir, "garden.json")
	os.Remove(path)
	os.Mkdir(path, 0700)
	e.Message = json.RawMessage(`{"text":"!leave"}`)
	e.ChatMessageID = "failed"
	a.cooldowns = map[string]time.Time{}
	if _, err := a.gardenCommandLocked("failed", e, now); err == nil {
		t.Fatal("storage failure accepted")
	}
	if a.garden.Members["100"] != before {
		t.Fatal("failed write mutated state")
	}
}
func TestGardenCommandsGuardsAndRoles(t *testing.T) {
	for _, guard := range []string{"foreign", "shared", "bot", "offline", "stale", "disabled"} {
		t.Run(guard, func(t *testing.T) {
			a, e, _, now := gardenCommandFixture(t)
			switch guard {
			case "foreign":
				e.BroadcasterID = "other"
			case "shared":
				e.SourceBroadcasterID = "other"
			case "bot":
				e.ChatterID = a.botID
			case "offline":
				a.commandCounts.Live = false
			case "stale":
				a.streamChecked = now.Add(-time.Minute)
			case "disabled":
				g := gardenConfig(nil)
				g.Enabled = false
				a.settings.Garden = &g
			}
			gardenSend(t, a, e, "!leave", now)
			if a.garden.Members["100"].Left {
				t.Fatal("guard bypass")
			}
		})
	}
	a, e, _, now := gardenCommandFixture(t)
	e.ChatterLogin = "kiwibern27"
	e.ChatterName = "KiwiBern27"
	e.Badges = append(e.Badges, struct {
		SetID string `json:"set_id"`
	}{"moderator"}, struct {
		SetID string `json:"set_id"`
	}{"subscriber"}, struct {
		SetID string `json:"set_id"`
	}{"vip"})
	a.captureGardenLocked(e, now)
	m := a.garden.Members["100"]
	if a.gardenTier(m) != "legend" || !m.Moderator || !m.Subscriber || !m.VIP {
		t.Fatal("legend/roles")
	}
	gardenSend(t, a, e, "!change carrot", now)
	if a.garden.Members["100"].Character == "carrot" || a.gardenTier(a.garden.Members["100"]) != "legend" {
		t.Fatal("legend changed")
	}
	m.Login = "someone"
	if gardenTier(m) != "sub" {
		t.Fatal("subscriber precedence")
	}
	m.Subscriber = false
	m.Follower = true
	if gardenTier(m) != "follower" {
		t.Fatal("follower precedence")
	}
	m.Login = ""
	m.Name = "KiwiBern27"
	if a.gardenTier(m) == "legend" {
		t.Fatal("display name spoof")
	}
	for _, name := range []string{"!dance", "!leave", "!rejoin", "!change", "!hug", "!together"} {
		a.settings.Commands = []Command{{Name: name}}
		if validateSettings(a.settings) == nil {
			t.Fatal("reserved command editable")
		}
	}
	if !strings.Contains(strings.Join(a.commandListLocked(), " "), "!rejoin") {
		t.Fatal("command list missing garden")
	}
}
func TestGardenCommandsEventDedup(t *testing.T) {
	a, e, _, now := gardenCommandFixture(t)
	e.Message = json.RawMessage(`{"text":"!leave"}`)
	e.ChatMessageID = "leave"
	if err := a.processEvent("leave", "channel.chat.message", e, false); err != nil {
		t.Fatal(err)
	}
	if !a.garden.Members["100"].Left {
		t.Fatal("event not routed")
	}
	gardenSend(t, a, e, "!rejoin", now.Add(time.Second))
	a.cooldowns = map[string]time.Time{}
	if err := a.processEvent("leave", "channel.chat.message", e, false); err != nil {
		t.Fatal(err)
	}
	if a.garden.Members["100"].Left {
		t.Fatal("duplicate replay")
	}
}

func TestGardenLegacySettingsMigration(t *testing.T) {
	a := testApp(t)
	g := gardenConfig(nil)
	g.Scale = 0
	g.Size = 64
	g.Names = false
	g.Width = 75
	g.Position = "bottom-left"
	a.settings.Garden = &g
	if err := a.saveLocked(); err != nil {
		t.Fatal(err)
	}
	b, err := newApp(a.dir, a.addr)
	if err != nil {
		t.Fatal(err)
	}
	if b.settings.Garden.Scale != 100 || !b.settings.Garden.Names || b.settings.Garden.Width != 75 || b.settings.Garden.Position != "bottom-left" {
		t.Fatal("legacy garden migration failed")
	}
	b.settings.Garden.Names = false
	b.saveLocked()
	c, err := newApp(a.dir, a.addr)
	if err != nil || c.settings.Garden.Names {
		t.Fatal("new name setting overwritten")
	}
}

func TestGardenRoleEventsAndDisabledList(t *testing.T) {
	a, e, _, now := gardenCommandFixture(t)
	follow := TwitchEvent{BroadcasterID: a.channelID, UserID: e.ChatterID}
	if err := a.gardenRoleEventLocked("channel.follow", follow, now); err != nil {
		t.Fatal(err)
	}
	if gardenTier(a.garden.Members[e.ChatterID]) != "follower" {
		t.Fatal("follow event not reflected")
	}
	if err := a.gardenRoleEventLocked("channel.subscribe", follow, now); err != nil {
		t.Fatal(err)
	}
	if gardenTier(a.garden.Members[e.ChatterID]) != "sub" {
		t.Fatal("subscription event not reflected")
	}
	follow.UserID = "lurker"
	a.gardenRoleEventLocked("channel.follow", follow, now)
	if len(a.garden.Members) != 2 {
		t.Fatal("follow added a lurker")
	}
	g := gardenConfig(nil)
	g.Enabled = false
	a.settings.Garden = &g
	if strings.Contains(strings.Join(a.commandListLocked(), " "), "!rejoin") {
		t.Fatal("disabled garden still advertised")
	}
}

func TestGardenChangeUsageDuringCooldownAndAfterLeaving(t *testing.T) {
	for _, left := range []bool{false, true} {
		a, e, _, now := gardenCommandFixture(t)
		m := a.garden.Members[e.ChatterID]
		m.Left = left
		m.Character = "pumpkin"
		a.garden.Members[e.ChatterID] = m
		a.cooldowns["garden:"+e.ChatterID] = now.Add(time.Second)
		e.Message = json.RawMessage(`{"text":" !ChAnGe  "}`)
		handled, err := a.gardenCommandLocked("usage", e, now)
		if !handled || err != nil {
			t.Fatalf("usage: %v %v", handled, err)
		}
		select {
		case reply := <-a.chatQueue:
			for _, want := range []string{m.Name + ":", "!change <type>", "!change carrot", "strawberry, tomato, carrot, eggplant, pumpkin, cucumber", "!change random"} {
				if !strings.Contains(reply.Text, want) {
					t.Fatalf("missing %q in usage %q", want, reply.Text)
				}
			}
		default:
			t.Fatal("missing usage reply")
		}
		if a.garden.Members[e.ChatterID] != m {
			t.Fatal("usage changed member")
		}
	}
}
