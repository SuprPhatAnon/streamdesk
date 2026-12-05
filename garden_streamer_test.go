package main

import (
	"testing"
	"time"
)

func streamerGardenFixture(t *testing.T) (*App, TwitchEvent, time.Time) {
	a, e, now := gardenFixture(t)
	a.channelID = streamerID
	a.channelLogin = streamerLogin
	a.credentials.UserID = streamerID
	e.BroadcasterID = streamerID
	return a, e, now
}
func TestGardenStreamerAlwaysPresentWhileLive(t *testing.T) {
	a, e, now := streamerGardenFixture(t)
	check := func(want int) {
		t.Helper()
		view := a.gardenViewLocked(now)
		if len(view.Plants) != want {
			t.Fatalf("got %d plants, want %d", len(view.Plants), want)
		}
		if want > 0 {
			p := view.Plants[0]
			if p.ID != streamerID || !p.Pinned || p.Name != "PhatAnon" || p.Image != streamerGardenImage || p.Tier != "legend" || !view.ExpiresAt.After(now) {
				t.Fatalf("invalid streamer: %+v", p)
			}
		}
	}
	check(1) // no roster, chatter message, or presence required
	if len(a.garden.Members) != 0 {
		t.Fatal("view mutated durable roster")
	}
	a.captureGardenLocked(e, now)
	check(2)
	a.gardenPresenceLocked(map[string]bool{}, now)
	check(1)
	e.ChatterID = streamerID
	e.ChatterLogin = streamerLogin
	e.ChatterName = "PhatAnon"
	a.captureGardenLocked(e, now)
	check(1)
	gardenSend(t, a, e, "!leave", now)
	check(1)
	a.commandCounts.StreamID = "next-stream"
	check(1)
	a.commandCounts.Live = false
	check(0)
	a.commandCounts.Live = true
	a.streamChecked = now.Add(-time.Minute)
	check(0)
	a.streamChecked = now
	a.streamError = "unavailable"
	check(0)
	a.streamError = ""
	g := gardenConfig(nil)
	g.Enabled = false
	a.settings.Garden = &g
	check(0)
}
func TestGardenStreamerPairAndJailWithoutChat(t *testing.T) {
	a, e, now := streamerGardenFixture(t)
	a.captureGardenLocked(e, now)
	gardenSend(t, a, e, "!together PhatAnon", now)
	if a.garden.Members[e.ChatterID].Partner != streamerID {
		t.Fatal("cannot pair with unchatted streamer")
	}
	gardenSend(t, a, e, "!jail PhatAnon", now.Add(time.Second))
	host := a.garden.Members[streamerID]
	if !host.JailUntil.Equal(now.Add(time.Second+5*time.Minute)) || host.Partner != e.ChatterID {
		t.Fatal("streamer jail/pair failed")
	}
	view := a.gardenViewLocked(now.Add(time.Second))
	if view.Plants[0].JailUntil == nil || view.Plants[0].Partner != e.ChatterID {
		t.Fatal("streamer state omitted")
	}
	b, err := newApp(a.dir, a.addr)
	if err != nil {
		t.Fatal(err)
	}
	b.channelID = a.channelID
	b.channelLogin = a.channelLogin
	b.commandCounts = a.commandCounts
	b.streamChecked = now
	if got := b.gardenViewLocked(now); len(got.Plants) != 1 || got.Plants[0].JailUntil == nil {
		t.Fatal("streamer lost on restart")
	}
}
