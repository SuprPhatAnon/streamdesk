package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestGardenJailSentencesAndMessages(t *testing.T) {
	a, e, other, now := gardenCommandFixture(t)
	g := gardenConfig(nil)
	g.JailMessage = "Booked {user}: {remaining}"
	g.JailExtendedMessage = "Extended {user}: {remaining}"
	a.settings.Garden = &g
	gardenSend(t, a, e, "!together other", now)
	// Jail ignores the normal garden cooldown and permits another target as well as self.
	send := func(id, text string) {
		t.Helper()
		e.ChatMessageID = id
		e.Message, _ = json.Marshal(map[string]string{"text": text})
		if _, err := a.gardenCommandLocked(id, e, now); err != nil {
			t.Fatal(err)
		}
	}
	send("jail-one", "!jail @Other")
	if got := a.garden.Members[other.ChatterID].JailUntil; !got.Equal(now.Add(5 * time.Minute)) {
		t.Fatal(got)
	}
	if got := (<-a.chatQueue).Text; got != "Booked Other: 5:00" {
		t.Fatal(got)
	}
	send("jail-two", "!jail other")
	if got := a.garden.Members[other.ChatterID].JailUntil; !got.Equal(now.Add(10 * time.Minute)) {
		t.Fatal(got)
	}
	if got := (<-a.chatQueue).Text; got != "Extended Other: 10:00" {
		t.Fatal(got)
	}
	send("jail-two", "!jail other")
	if len(a.chatQueue) != 0 || !a.garden.Members[other.ChatterID].JailUntil.Equal(now.Add(10*time.Minute)) {
		t.Fatal("duplicate extended sentence")
	}
	send("self", "!jail")
	if !a.garden.Members[e.ChatterID].JailUntil.Equal(now.Add(5 * time.Minute)) {
		t.Fatal("self jail failed")
	}
	<-a.chatQueue
	for _, m := range a.garden.Members {
		if m.Partner == "" {
			t.Fatal("pair lost")
		}
	}
	if !gardenSameZone(a.garden.Members[e.ChatterID], a.garden.Members[other.ChatterID], now) {
		t.Fatal("both jailed must pair")
	}
	if gardenSameZone(a.garden.Members[e.ChatterID], a.garden.Members[other.ChatterID], now.Add(6*time.Minute)) {
		t.Fatal("one released must separate")
	}
	if !gardenSameZone(a.garden.Members[e.ChatterID], a.garden.Members[other.ChatterID], now.Add(11*time.Minute)) {
		t.Fatal("released pair must reunite")
	}
	b, err := newApp(a.dir, a.addr)
	if err != nil {
		t.Fatal(err)
	}
	if !b.garden.Members[e.ChatterID].JailUntil.Equal(a.garden.Members[e.ChatterID].JailUntil) || b.garden.Members[e.ChatterID].Partner != other.ChatterID {
		t.Fatal("sentence/pair lost on restart")
	}
	a.gardenActive[e.ChatterID] = now.Add(time.Hour)
	a.gardenActive[other.ChatterID] = now.Add(time.Hour)
	for _, p := range a.gardenViewLocked(now).Plants {
		if p.JailUntil == nil || p.Partner == "" {
			t.Fatal("view missing sentence or saved pair")
		}
	}
	for _, p := range a.gardenViewLocked(now.Add(11 * time.Minute)).Plants {
		if p.JailUntil != nil || p.Partner == "" {
			t.Fatal("release lost pair or kept sentence")
		}
	}
}

func TestGardenJailFenceAndRollback(t *testing.T) {
	a, e, other, now := gardenCommandFixture(t)
	gardenSend(t, a, e, "!together other", now)
	gardenSend(t, a, e, "!jail other", now)
	gardenSend(t, a, e, "!dance", now.Add(time.Second))
	if a.garden.Members[other.ChatterID].Action.Name != "" {
		t.Fatal("action crossed fence")
	}
	gardenSend(t, a, e, "!hug other", now.Add(2*time.Second))
	if a.garden.Members[e.ChatterID].Action.Name == "hug" {
		t.Fatal("hug crossed fence")
	}
	gardenSend(t, a, e, "!together", now.Add(3*time.Second))
	if a.garden.Members[e.ChatterID].Partner != other.ChatterID {
		t.Fatal("jail pairing lost")
	}
	gardenSend(t, a, other, "!leave", now.Add(4*time.Second))
	gardenSend(t, a, other, "!rejoin", now.Add(5*time.Second))
	if !a.garden.Members[other.ChatterID].JailUntil.Equal(now.Add(5 * time.Minute)) {
		t.Fatal("leave bypassed sentence")
	}
	before := a.garden.Members[other.ChatterID]
	path := filepath.Join(a.dir, "garden.json")
	os.Remove(path)
	os.Mkdir(path, 0700)
	for len(a.chatQueue) > 0 {
		<-a.chatQueue
	}
	e.ChatMessageID = "failed-jail"
	e.Message = json.RawMessage(`{"text":"!jail other"}`)
	if _, err := a.gardenCommandLocked("failed-jail", e, now); err == nil {
		t.Fatal("write failure accepted")
	}
	if a.garden.Members[other.ChatterID] != before || len(a.chatQueue) != 0 {
		t.Fatal("failed write changed sentence or announced jail")
	}
}
func TestGardenJailConfig(t *testing.T) {
	g := gardenConfig(&GardenConfig{})
	if g.JailMessage == "" || g.JailExtendedMessage == "" {
		t.Fatal("missing migration defaults")
	}
	g = gardenConfig(nil)
	g.JailMessage = strings.Repeat("x", 301)
	if validateGarden(&g) == nil {
		t.Fatal("long message accepted")
	}
	g = gardenConfig(nil)
	g.JailExtendedMessage = "one\ntwo"
	if validateGarden(&g) == nil {
		t.Fatal("multiline accepted")
	}
	a := testApp(t)
	a.settings.Commands = []Command{{Name: "!jail"}}
	if validateSettings(a.settings) == nil {
		t.Fatal("custom jail accepted")
	}
}
