package main

import (
	"testing"
	"time"
)

func royalPairFixture(t *testing.T) (*App, TwitchEvent, TwitchEvent, time.Time) {
	a, e, now := streamerGardenFixture(t)
	a.captureGardenLocked(e, now)
	kiwi := e
	kiwi.ChatterID = "queen"
	kiwi.ChatterLogin = "kiwibern27"
	kiwi.ChatterName = "KiwiBern27"
	a.captureGardenLocked(kiwi, now)
	return a, e, kiwi, now
}
func plantByID(view GardenView, id string) GardenPlant {
	for _, p := range view.Plants {
		if p.ID == id {
			return p
		}
	}
	return GardenPlant{}
}
func TestGardenRoyalAutomaticPair(t *testing.T) {
	a, e, kiwi, now := royalPairFixture(t)
	assertPair := func(at time.Time, want bool) {
		t.Helper()
		view := a.gardenViewLocked(at)
		h, q := plantByID(view, streamerID), plantByID(view, kiwi.ChatterID)
		if (h.Partner == q.ID && q.ID != "" && q.Partner == h.ID) != want {
			t.Fatalf("pair=%+v / %+v", h, q)
		}
	}
	assertPair(now, true)
	gardenSend(t, a, e, "!together kiwibern27", now)
	if a.garden.Members[e.ChatterID].Partner != "" {
		t.Fatal("third party stole automatic partner")
	}
	gardenSend(t, a, kiwi, "!together", now)
	assertPair(now, true)
	gardenSend(t, a, kiwi, "!dance", now)
	view := a.gardenViewLocked(now)
	if plantByID(view, streamerID).Action == nil || plantByID(view, streamerID).Action.Name != "dance" {
		t.Fatal("automatic pair did not share action")
	}
	gardenSend(t, a, e, "!jail kiwibern27", now.Add(time.Second))
	assertPair(now.Add(time.Second), true)
	if gardenSameZone(a.garden.Members[streamerID], a.garden.Members[kiwi.ChatterID], now.Add(time.Second)) {
		t.Fatal("jail did not separate movement")
	}
	gardenSend(t, a, e, "!jail phatanon", now.Add(time.Second))
	if !gardenSameZone(a.garden.Members[streamerID], a.garden.Members[kiwi.ChatterID], now.Add(time.Second)) {
		t.Fatal("both jailed should reunite")
	}
	gardenSend(t, a, kiwi, "!leave", now.Add(2*time.Second))
	assertPair(now.Add(2*time.Second), false)
	gardenSend(t, a, kiwi, "!rejoin", now.Add(3*time.Second))
	assertPair(now.Add(3*time.Second), true)
	a.gardenPresenceLocked(map[string]bool{e.ChatterID: true}, now)
	assertPair(now, false)
	a.gardenPresenceLocked(map[string]bool{e.ChatterID: true, kiwi.ChatterID: true}, now)
	assertPair(now, true)
	b, err := newApp(a.dir, a.addr)
	if err != nil {
		t.Fatal(err)
	}
	b.channelID = a.channelID
	b.channelLogin = a.channelLogin
	b.commandCounts = a.commandCounts
	b.streamChecked = now
	if plantByID(b.gardenViewLocked(now), streamerID).Partner != "" {
		t.Fatal("restart restored pair before presence verification")
	}
	b.gardenPresenceLocked(map[string]bool{kiwi.ChatterID: true}, now)
	if plantByID(b.gardenViewLocked(now), streamerID).Partner != kiwi.ChatterID {
		t.Fatal("pair did not return after restart/presence")
	}
}
func TestGardenRoyalPairIdentityAndPreviousPartners(t *testing.T) {
	a, e, now := streamerGardenFixture(t)
	a.captureGardenLocked(e, now)
	gardenSend(t, a, e, "!together phatanon", now)
	spoof := e
	spoof.ChatterID = "spoof"
	spoof.ChatterName = "KiwiBern27"
	spoof.ChatterLogin = "notkiwi"
	a.captureGardenLocked(spoof, now)
	if plantByID(a.gardenViewLocked(now), streamerID).Partner != e.ChatterID {
		t.Fatal("display name spoof stole partner")
	}
	queen := spoof
	queen.ChatterID = "queen"
	queen.ChatterLogin = "KIWIBERN27"
	a.captureGardenLocked(queen, now)
	view := a.gardenViewLocked(now)
	if plantByID(view, streamerID).Partner != "queen" || plantByID(view, e.ChatterID).Partner != "" {
		t.Fatal("automatic pair did not take priority or left dangling partner")
	}
	if plantByID(a.gardenViewLocked(now.Add(91*time.Second)), "queen").ID != "" {
		t.Fatal("expired presence retained")
	}
}
