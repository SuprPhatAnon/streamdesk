package main

import (
	"strings"
	"testing"
)

func TestWeightedMediaTickets(t *testing.T) {
	pool := []MediaChoice{{File: "default"}, {File: "weighted", Weight: 3}, {File: "last", Weight: 1}}
	for ticket, want := range []string{"default", "weighted", "weighted", "weighted", "last"} {
		got := chooseMedia(pool, "", func(total int) int {
			if total != 5 {
				t.Fatalf("total %d", total)
			}
			return ticket
		})
		if got != want {
			t.Fatalf("ticket %d: %s", ticket, got)
		}
	}
	if chooseMedia(nil, "legacy", nil) != "legacy" {
		t.Fatal("legacy lost")
	}
}

func TestCombinedMediaSelection(t *testing.T) {
	video := strings.Repeat("a", 64) + "-clip.mp4"
	audio := strings.Repeat("b", 64) + "-sound.mp3"
	otherAudio := strings.Repeat("c", 64) + "-other.wav"
	for _, tc := range []struct {
		name    string
		media   AlertMedia
		winners []string
	}{
		{"single files", AlertMedia{Video: video, Audio: audio}, []string{video, audio}},
		{"weighted pools", AlertMedia{Videos: []MediaChoice{{File: video, Weight: 3}}, Audios: []MediaChoice{{File: audio}, {File: otherAudio, Weight: 2}}}, []string{video, video, video, audio, otherAudio, otherAudio}},
		{"single video and audio pool", AlertMedia{Video: video, Audios: []MediaChoice{{File: audio, Weight: 2}}}, []string{video, audio, audio}},
		{"video pool and single audio", AlertMedia{Videos: []MediaChoice{{File: video}}, Audio: audio}, []string{video, audio}},
		{"audio only", AlertMedia{Audio: audio}, []string{audio}},
		{"video only", AlertMedia{Video: video}, []string{video}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tc.media.Combined = true
			tc.media.Volume, tc.media.Size, tc.media.Position, tc.media.Timing = 73, 25, "center", "media"
			if !validMedia(&tc.media) {
				t.Fatal("combined configuration rejected")
			}
			for ticket, want := range tc.winners {
				calls := 0
				got := resolveMediaWithDraw(&tc.media, func(total int) int {
					calls++
					if total != len(tc.winners) {
						t.Fatalf("total %d, want %d", total, len(tc.winners))
					}
					return ticket
				})
				if calls != 1 || (got.Video != "") == (got.Audio != "") || got.Video+got.Audio != want {
					t.Fatalf("ticket %d did not select exactly the expected file: %+v", ticket, got)
				}
				if got.Combined || len(got.Videos)+len(got.Audios) != 0 || got.Volume != 73 || got.Size != 25 || got.Position != "center" || got.Timing != "media" {
					t.Fatalf("incorrect resolved playback settings: %+v", got)
				}
			}
		})
	}
	if got := resolveMediaWithDraw(&AlertMedia{Combined: true}, func(int) int { t.Fatal("empty pool drew a ticket"); return 0 }); got.Video != "" || got.Audio != "" {
		t.Fatal("empty pool selected media")
	}
	separate := resolveMediaWithDraw(&AlertMedia{Video: video, Audio: audio}, nil)
	if separate.Video != video || separate.Audio != audio {
		t.Fatal("existing separate mode changed")
	}
}
func TestMediaChoiceValidation(t *testing.T) {
	audio := strings.Repeat("a", 64) + "-sound.mp3"
	video := strings.Repeat("b", 64) + "-clip.mp4"
	for _, tc := range []struct {
		name  string
		m     AlertMedia
		valid bool
	}{
		{"valid", AlertMedia{Audios: []MediaChoice{{File: audio}}, Videos: []MediaChoice{{File: video, Weight: 1000}}, Volume: 100}, true},
		{"negative", AlertMedia{Audios: []MediaChoice{{File: audio, Weight: -1}}}, false},
		{"large", AlertMedia{Audios: []MediaChoice{{File: audio, Weight: 1001}}}, false},
		{"wrong kind", AlertMedia{Videos: []MediaChoice{{File: audio}}}, false},
		{"traversal", AlertMedia{Audios: []MediaChoice{{File: "../../credentials.json"}}}, false},
		{"duplicate", AlertMedia{Audios: []MediaChoice{{File: audio}, {File: audio}}}, false},
		{"ambiguous", AlertMedia{Audio: audio, Audios: []MediaChoice{{File: audio}}}, false},
		{"empty", AlertMedia{Audios: []MediaChoice{{}}}, false},
		{"too many", AlertMedia{Audios: make([]MediaChoice, 51)}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if validMedia(&tc.m) != tc.valid {
				t.Fatal("validation mismatch")
			}
		})
	}
}
func TestRewardMediaChoicesPersistenceAndResolution(t *testing.T) {
	a := testApp(t)
	f := uploadTestMedia(t, a)
	rule := a.settings.Rules["redeem"]
	rule.Media = &AlertMedia{Combined: true, Audios: []MediaChoice{{File: f.ID, Weight: 3}}, Volume: 73, MuteVideo: true, Position: "top-left", Size: 25, Timing: "media"}
	a.settings.Rewards = []RewardRule{{ID: "weighted", Title: "Weighted", AlertRule: rule}}
	if err := a.saveLocked(); err != nil {
		t.Fatal(err)
	}
	restored, err := newApp(a.dir, a.addr)
	if err != nil {
		t.Fatal(err)
	}
	if !restored.settings.Rewards[0].Media.Combined || restored.settings.Rewards[0].Media.Audios[0].Weight != 3 {
		t.Fatal("weight not persisted")
	}
	if err := restored.checkMediaFiles(restored.settings); err != nil {
		t.Fatal(err)
	}
	if w := request(a, "DELETE", "/api/media/"+f.ID, "", "", "1"); w.Code != 409 {
		t.Fatal("choice reference not protected")
	}
	e := TwitchEvent{BroadcasterID: a.channelID, User: "Viewer"}
	e.Reward.ID = "weighted"
	if err := a.processEvent("weighted-event", "channel.channel_points_custom_reward_redemption.add", e, false); err != nil {
		t.Fatal(err)
	}
	if len(a.history) != 1 {
		t.Fatalf("history %d", len(a.history))
	}
	m := a.history[0].Media
	if m.Audio != f.ID || len(m.Audios) != 0 || m.Volume != 73 || !m.MuteVideo || m.Position != "top-left" || m.Size != 25 || m.Timing != "media" {
		t.Fatalf("unresolved alert: %+v", m)
	}
	rule.Media.Audios[0].File = strings.Repeat("c", 64) + "-missing.mp3"
	if m.Audio != f.ID {
		t.Fatal("history changed with settings")
	}
	if a.checkMediaFiles(a.settings) == nil {
		t.Fatal("missing choice accepted")
	}
}

func TestMediaLayoutValidation(t *testing.T) {
	for _, m := range []AlertMedia{{}, {Position: "center", Size: 10, Timing: "media"}, {Position: "bottom-right", Size: 50, Timing: "fixed"}} {
		if !validMedia(&m) {
			t.Fatalf("valid layout rejected: %+v", m)
		}
	}
	for _, m := range []AlertMedia{{Position: "unknown"}, {Size: -1}, {Size: 9}, {Size: 51}, {Timing: "unknown"}} {
		if validMedia(&m) {
			t.Fatalf("invalid layout accepted: %+v", m)
		}
	}
}
