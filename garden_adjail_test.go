package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestGardenAdJailDeadlineAndPairs(t *testing.T) {
	a, e, other, now := gardenCommandFixture(t)
	gardenSend(t, a, e, "!together other", now)
	a.ads.ActiveStarted = now.Add(-time.Minute)
	a.ads.ActiveUntil = now.Add(90 * time.Second)
	a.cooldowns["garden:"+e.ChatterID] = now.Add(time.Minute)
	e.Message = json.RawMessage(`{"text":"!adjail"}`)
	e.ChatMessageID = "ad-jail"
	if _, err := a.gardenCommandLocked("ad-jail", e, now); err != nil {
		t.Fatal(err)
	}
	m := a.garden.Members[e.ChatterID]
	if !m.JailUntil.Equal(a.ads.ActiveUntil) || m.Partner != other.ChatterID || !a.garden.Members[other.ChatterID].JailUntil.IsZero() {
		t.Fatal("ad jail deadline, target, or saved pair incorrect")
	}
	if len(a.chatQueue) != 0 {
		t.Fatal("ad jail sent a chat reply")
	}
	gardenSend(t, a, e, "!adjail", now.Add(time.Second))
	if !a.garden.Members[e.ChatterID].JailUntil.Equal(m.JailUntil) {
		t.Fatal("ad jail stacked time")
	}
	b, err := newApp(a.dir, a.addr)
	if err != nil || !b.garden.Members[e.ChatterID].JailUntil.Equal(m.JailUntil) {
		t.Fatal("deadline lost on restart")
	}
	if !gardenSameZone(a.garden.Members[e.ChatterID], a.garden.Members[other.ChatterID], a.ads.ActiveUntil) {
		t.Fatal("pair did not release at ad end")
	}
	gardenSend(t, a, e, "!jail", now.Add(2*time.Second))
	until := a.garden.Members[e.ChatterID].JailUntil
	gardenSend(t, a, e, "!adjail", now.Add(3*time.Second))
	if !a.garden.Members[e.ChatterID].JailUntil.Equal(until) {
		t.Fatal("ad jail shortened longer sentence")
	}
}
func TestGardenAdJailIgnoresInactiveAds(t *testing.T) {
	for _, kind := range []string{"none", "ended", "future", "preview"} {
		t.Run(kind, func(t *testing.T) {
			a, e, _, now := gardenCommandFixture(t)
			switch kind {
			case "ended":
				a.ads.ActiveStarted = now.Add(-time.Minute)
				a.ads.ActiveUntil = now
			case "future":
				a.ads.ActiveStarted = now.Add(time.Minute)
				a.ads.ActiveUntil = now.Add(2 * time.Minute)
			case "preview":
				a.ad = Ad{EndsAt: now.Add(time.Minute), Duration: 60, Test: true}
			}
			before := a.garden.Members[e.ChatterID]
			gardenSend(t, a, e, "!adjail", now)
			if a.garden.Members[e.ChatterID] != before || len(a.chatQueue) != 0 || len(a.cooldowns) != 0 {
				t.Fatal("inactive ad command was not ignored")
			}
		})
	}
}
func TestGardenAdJailValidationAndRollback(t *testing.T) {
	a, e, other, now := gardenCommandFixture(t)
	a.ads.ActiveStarted = now.Add(-time.Second)
	a.ads.ActiveUntil = now.Add(time.Minute)
	gardenSend(t, a, e, "!adjail other", now)
	if !a.garden.Members[e.ChatterID].JailUntil.IsZero() || !a.garden.Members[other.ChatterID].JailUntil.IsZero() {
		t.Fatal("ad jail accepted a target")
	}
	before := a.garden.Members[e.ChatterID]
	p := filepath.Join(a.dir, "garden.json")
	os.Remove(p)
	os.Mkdir(p, 0700)
	e.Message = json.RawMessage(`{"text":"!adjail"}`)
	e.ChatMessageID = "failed"
	a.cooldowns = map[string]time.Time{}
	if _, err := a.gardenCommandLocked("failed", e, now); err == nil {
		t.Fatal("write failure accepted")
	}
	if a.garden.Members[e.ChatterID] != before {
		t.Fatal("failed persistence changed member")
	}
}
