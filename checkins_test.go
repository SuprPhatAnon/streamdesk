package main

import (
	"encoding/json"
	"fmt"
	"image/gif"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

const redemptionKind = "channel.channel_points_custom_reward_redemption.add"

func checkinFixture(t *testing.T) (*App, TwitchEvent) {
	a := testApp(t)
	a.settings.Rewards = []RewardRule{{ID: "checkin", Title: "Check in", Checkin: true, AlertRule: a.settings.Rules["redeem"]}}
	e := TwitchEvent{BroadcasterID: a.channelID, RedemptionID: "redemption-1", UserID: "viewer-1", User: "Ada", RedemptionStatus: "unfulfilled"}
	e.Reward.ID, e.Reward.Title = "checkin", "Check in"
	return a, e
}
func TestCheckinsPersistPerViewerAndDeduplicateRedemptions(t *testing.T) {
	a, e := checkinFixture(t)
	if err := a.processEvent("message-1", redemptionKind, e, false); err != nil {
		t.Fatal(err)
	}
	if got := (<-a.chatQueue).Text; got != "Ada, check-in #1! Welcome in!" {
		t.Fatal(got)
	}
	if err := a.processEvent("different-message", redemptionKind, e, false); err != nil {
		t.Fatal(err)
	}
	if len(a.chatQueue) != 0 {
		t.Fatal("duplicate reply")
	}
	if err := a.saveLocked(); err != nil {
		t.Fatal(err)
	}
	b, err := newApp(a.dir, a.addr)
	if err != nil {
		t.Fatal(err)
	}
	b.channelID = a.channelID
	b.credentials = a.credentials
	if err := b.processEvent("after-restart", redemptionKind, e, false); err != nil {
		t.Fatal(err)
	}
	if len(b.chatQueue) != 0 {
		t.Fatal("duplicate after restart")
	}
	e.RedemptionID = "redemption-2"
	e.User = "AdaRenamed"
	if err := b.processEvent("second", redemptionKind, e, false); err != nil {
		t.Fatal(err)
	}
	if got := (<-b.chatQueue).Text; got != "AdaRenamed, check-in #2! Welcome in!" {
		t.Fatal(got)
	}
	e.RedemptionID, e.UserID, e.User = "redemption-3", "viewer-2", "Grace"
	if err := b.processEvent("third", redemptionKind, e, false); err != nil {
		t.Fatal(err)
	}
	if got := (<-b.chatQueue).Text; got != "Grace, check-in #1! Welcome in!" {
		t.Fatal(got)
	}
	if b.checkins.Viewers["checkin"]["viewer-1"].Count != 2 || b.checkins.Viewers["checkin"]["viewer-2"].Count != 1 {
		t.Fatal("counts mixed between viewers")
	}
	info, err := os.Stat(filepath.Join(a.dir, "checkins.json"))
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatal("counter file must be private")
	}
}
func TestCheckinActionIndependentOfAlertsAndPreviews(t *testing.T) {
	for _, name := range []string{"normal", "alerts off", "reward alert off", "preview", "other reward", "wrong channel", "action off", "canceled"} {
		t.Run(name, func(t *testing.T) {
			a, e := checkinFixture(t)
			want := true
			switch name {
			case "alerts off":
				a.settings.Enabled = false
			case "reward alert off":
				a.settings.Rewards[0].Enabled = false
			case "preview":
				want = false
			case "other reward":
				e.Reward.ID = "other"
				want = false
			case "wrong channel":
				e.BroadcasterID = "other"
				want = false
			case "action off":
				a.settings.Rewards[0].Checkin = false
				want = false
			case "canceled":
				e.RedemptionStatus = "canceled"
				want = false
			}
			if err := a.processEvent("one", redemptionKind, e, name == "preview"); err != nil {
				t.Fatal(err)
			}
			if (len(a.chatQueue) == 1) != want || (a.checkins.Viewers["checkin"]["viewer-1"].Count == 1) != want {
				t.Fatal("incorrect action outcome")
			}
			if name == "normal" && (len(a.history) != 1 || a.history[0].Message != "Ada redeemed Check in") {
				t.Fatal("counter changed overlay message")
			}
		})
	}
}
func TestCheckinWebhookRetriesAfterStorageFailure(t *testing.T) {
	a, e := checkinFixture(t)
	a.credentials.AccessToken = "test"
	if err := a.setupWebhook("https://phatstream.phat.wtf/eventsub"); err != nil {
		t.Fatal(err)
	}
	blocker := filepath.Join(a.dir, "checkins.json")
	if err := os.Mkdir(blocker, 0700); err != nil {
		t.Fatal(err)
	}
	body, _ := json.Marshal(map[string]any{"subscription": map[string]any{"type": redemptionKind, "condition": map[string]string{"broadcaster_user_id": a.channelID}, "transport": map[string]string{"method": "webhook", "callback": a.webhookURL}}, "event": e})
	deliver := func() int {
		w := httptest.NewRecorder()
		a.webhookRoutes().ServeHTTP(w, signedWebhook(a, "notification", "same-message", string(body), time.Now()))
		return w.Code
	}
	if got := deliver(); got != 503 {
		t.Fatal("must retry storage failure", got)
	}
	if len(a.checkins.Viewers) != 0 || len(a.checkins.Redemptions) != 0 || len(a.chatQueue) != 0 {
		t.Fatal("storage failure changed state")
	}
	if err := os.Remove(blocker); err != nil {
		t.Fatal(err)
	}
	if got := deliver(); got != 204 {
		t.Fatal(got)
	}
	if got := deliver(); got != 204 {
		t.Fatal(got)
	}
	if a.checkins.Viewers["checkin"]["viewer-1"].Count != 1 || len(a.chatQueue) != 1 {
		t.Fatal("retry counted incorrectly")
	}
}
func TestCheckinConcurrentDuplicatesAndQueueFull(t *testing.T) {
	a, e := checkinFixture(t)
	for i := 0; i < cap(a.chatQueue); i++ {
		a.chatQueue <- chatReply{}
	}
	var wg sync.WaitGroup
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := a.processEvent(randomID(), redemptionKind, e, false); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if a.checkins.Viewers["checkin"]["viewer-1"].Count != 1 {
		t.Fatal("concurrent count duplicated")
	}
	if !strings.Contains(a.status.Message, "queue is full") {
		t.Fatal("missing chat failure status")
	}
	b, err := newApp(a.dir, a.addr)
	if err != nil || b.checkins.Viewers["checkin"]["viewer-1"].Count != 1 {
		t.Fatal("full queue lost saved count")
	}
}
func TestCheckinRejectsMissingIdentityAndCorruptFile(t *testing.T) {
	for _, field := range []string{"user", "redemption"} {
		a, e := checkinFixture(t)
		if field == "user" {
			e.UserID = ""
		} else {
			e.RedemptionID = ""
		}
		if err := a.processEvent("bad", redemptionKind, e, false); err == nil {
			t.Fatal("missing identity accepted")
		}
		if len(a.checkins.Redemptions) != 0 || len(a.chatQueue) != 0 {
			t.Fatal("invalid event mutated counter")
		}
	}
	a, _ := checkinFixture(t)
	if err := os.WriteFile(filepath.Join(a.dir, "checkins.json"), []byte("broken"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := newApp(a.dir, a.addr); err == nil {
		t.Fatal("corrupt counter silently reset")
	}
}

func TestCheckinPunchCardsCycleAndPreview(t *testing.T) {
	for _, count := range []uint64{1, 9, 10, 11, 20, 21, ^uint64(0)} {
		a, e := checkinFixture(t)
		a.checkins.Viewers[e.Reward.ID] = map[string]ViewerCheckins{e.UserID: {Name: e.User, Count: count - 1}}
		if err := a.processEvent("punch", redemptionKind, e, false); err != nil {
			t.Fatal(err)
		}
		if len(a.history) != 1 {
			t.Fatal("expected one alert")
		}
		if got, want := a.history[0].CheckinPunch, int((count-1)%10)+1; got != want {
			t.Fatalf("count %d: got %d want %d", count, got, want)
		}
		if err := a.processEvent("duplicate", redemptionKind, e, false); err != nil {
			t.Fatal(err)
		}
		if len(a.history) != 1 {
			t.Fatal("duplicate punch")
		}
	}
	a, e := checkinFixture(t)
	if err := a.processEvent("preview", redemptionKind, e, true); err != nil {
		t.Fatal(err)
	}
	if a.history[0].CheckinPunch != 1 || len(a.checkins.Viewers) != 0 || len(a.chatQueue) != 0 {
		t.Fatal("preview must punch once without counting or chatting")
	}
	a.settings.Rewards[0].Checkin = false
	if err := a.processEvent("ordinary", redemptionKind, e, true); err != nil {
		t.Fatal(err)
	}
	if a.history[1].CheckinPunch != 0 {
		t.Fatal("ordinary rewards must not show a punch card")
	}
}

func TestEmbeddedCheckinGIFs(t *testing.T) {
	for punch := 1; punch <= 10; punch++ {
		f, err := assets.Open(fmt.Sprintf("web/checkins/punch-%d.gif", punch))
		if err != nil {
			t.Fatal(err)
		}
		animation, err := gif.DecodeAll(f)
		f.Close()
		if err != nil {
			t.Fatal(err)
		}
		if animation.Config.Width != 600 || animation.Config.Height != 410 || len(animation.Image) < 10 || animation.LoopCount != -1 {
			t.Fatalf("punch %d: expected a 600x410 animation that plays once; got %dx%d, %d frames, loop %d", punch, animation.Config.Width, animation.Config.Height, len(animation.Image), animation.LoopCount)
		}
	}
}
