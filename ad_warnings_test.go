package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func readyAdWarning(t *testing.T) (*App, time.Time) {
	a := testApp(t)
	now := time.Now()
	a.commandCounts.Live = true
	a.commandCounts.StreamID = "stream"
	a.streamChecked = now
	a.ads.UpdatedAt = now
	a.ads.NextAt = now.Add(3 * time.Minute)
	return a, now
}
func TestAdWarningTimingAndPersistence(t *testing.T) {
	a, now := readyAdWarning(t)
	a.ads.NextAt = now.Add(181 * time.Second)
	if err := a.announceUpcomingAdLocked(now); err != nil {
		t.Fatal(err)
	}
	if len(a.chatQueue) != 0 {
		t.Fatal("early warning")
	}
	a.ads.NextAt = now.Add(180 * time.Second)
	if err := a.announceUpcomingAdLocked(now); err != nil {
		t.Fatal(err)
	}
	if len(a.chatQueue) != 1 || a.adWarning == nil || a.adWarning.Speech.Text != adWarningText || len(a.history) != 0 {
		t.Fatal("warning missing or visible alert created")
	}
	reply := <-a.chatQueue
	if reply.Text != adWarningText || reply.AdWarning == nil || !a.adWarningValidLocked(reply.AdWarning, now) {
		t.Fatal("invalid chat warning")
	}
	if err := a.announceUpcomingAdLocked(now.Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	if len(a.chatQueue) != 0 {
		t.Fatal("duplicate warning")
	}
	info, err := os.Stat(filepath.Join(a.dir, "ad-warnings.json"))
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatal("private receipts")
	}
	b, err := newApp(a.dir, a.addr)
	if err != nil {
		t.Fatal(err)
	}
	b.channelID = a.channelID
	b.credentials = a.credentials
	b.commandCounts = a.commandCounts
	b.streamChecked = now
	b.ads = a.ads
	if err := b.announceUpcomingAdLocked(now); err != nil {
		t.Fatal(err)
	}
	if len(b.chatQueue) != 0 {
		t.Fatal("restart repeated warning")
	}
	a.ads.NextAt = now.Add(175 * time.Second)
	if a.adWarningValidLocked(reply.AdWarning, now) {
		t.Fatal("rescheduled warning valid")
	}
	if err := a.announceUpcomingAdLocked(now); err != nil {
		t.Fatal(err)
	}
	if len(a.chatQueue) != 1 {
		t.Fatal("rescheduled warning missing")
	}
}
func TestAdWarningGuards(t *testing.T) {
	for _, kind := range []string{"offline", "stale-stream", "stale-ads", "stream-error", "ads-error", "active", "late", "full", "save-failure"} {
		t.Run(kind, func(t *testing.T) {
			a, now := readyAdWarning(t)
			switch kind {
			case "offline":
				a.commandCounts.Live = false
			case "stale-stream":
				a.streamChecked = now.Add(-time.Minute)
			case "stale-ads":
				a.ads.UpdatedAt = now.Add(-time.Minute)
			case "stream-error":
				a.streamError = "unavailable"
			case "ads-error":
				a.ads.Error = "unavailable"
			case "active":
				a.ads.ActiveUntil = now.Add(time.Minute)
			case "late":
				a.ads.NextAt = now.Add(149 * time.Second)
			case "full":
				for len(a.chatQueue) < cap(a.chatQueue) {
					a.chatQueue <- chatReply{}
				}
			case "save-failure":
				a.dir = filepath.Join(a.dir, "missing")
			}
			queued := len(a.chatQueue)
			err := a.announceUpcomingAdLocked(now)
			if (err != nil) != (kind == "save-failure") {
				t.Fatal(err)
			}
			if len(a.chatQueue) != queued || a.adWarning != nil || len(a.adWarningReceipts) != 0 {
				t.Fatal("guard bypass")
			}
		})
	}
}
