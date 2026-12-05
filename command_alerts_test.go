package main

import (
	"encoding/json"
	"testing"
	"time"
)

func TestCommandAlertsShareAcceptanceAndCounters(t *testing.T) {
	a, e, _ := counterFixture(t)
	r := a.settings.Rules["follow"]
	r.Template = "{user}: {lifetime}/{stream}"
	r.HideNotification = true
	r.Media = &AlertMedia{Audio: uploadTestMedia(t, a).ID, Volume: 70}
	a.settings.Commands[0].Alert = &r
	e.Message = json.RawMessage(`{"text":"upsidedownidead"}`)
	if err := a.processEvent("alias", "channel.chat.message", e, false); err != nil {
		t.Fatal(err)
	}
	if len(a.history) != 1 || a.history[0].Message != "Ada: 1/1" || !a.history[0].HideNotification || a.history[0].Media.Audio != r.Media.Audio {
		t.Fatal("command alert missing media, visibility, or counts")
	}
	e.ChatMessageID = "next"
	if err := a.processEvent("cooldown", "channel.chat.message", e, false); err != nil {
		t.Fatal(err)
	}
	if len(a.history) != 1 {
		t.Fatal("cooldown bypassed")
	}
	a.cooldowns = map[string]time.Time{}
	a.settings.Enabled = false
	if err := a.processEvent("disabled-overlay", "channel.chat.message", e, false); err != nil {
		t.Fatal(err)
	}
	if len(a.history) != 1 || len(a.chatQueue) != 2 {
		t.Fatal("master toggle must suppress only overlay")
	}
}

func TestCommandAlertGuards(t *testing.T) {
	for _, guard := range []string{"disabled", "restricted", "shared", "bot", "preview", "queue"} {
		t.Run(guard, func(t *testing.T) {
			a := testApp(t)
			r := a.settings.Rules["follow"]
			a.settings.Commands[0].Alert = &r
			e := shoutoutEvent("!hello", false)
			switch guard {
			case "disabled":
				a.settings.Commands[0].Enabled = false
			case "restricted":
				a.settings.Commands[0].Access = "moderators"
			case "shared":
				e.SourceBroadcasterID = "other"
			case "bot":
				a.credentials.Bot = &Credentials{UserID: chatBotID, Login: chatBotLogin}
				e.ChatterID = chatBotID
			case "queue":
				for len(a.chatQueue) < cap(a.chatQueue) {
					a.chatQueue <- chatReply{}
				}
			}
			if err := a.processEvent(guard, "channel.chat.message", e, guard == "preview"); err != nil {
				t.Fatal(err)
			}
			if len(a.history) != 0 {
				t.Fatal("rejected use produced an alert")
			}
		})
	}
}

func TestCommandAlertPreviewPersistenceAndMediaValidation(t *testing.T) {
	a := testApp(t)
	r := a.settings.Rules["follow"]
	r.HideNotification = true
	f := uploadTestMedia(t, a)
	r.Media = &AlertMedia{Audio: f.ID, Volume: 100}
	a.settings.Commands[0].Alert = &r
	if err := validateSettings(a.settings); err != nil {
		t.Fatal(err)
	}
	if w := request(a, "POST", "/api/test", `{"kind":"command","command":"!hello"}`, "", "1"); w.Code != 200 {
		t.Fatal(w.Code)
	}
	if len(a.history) != 1 || !a.history[0].Test || len(a.chatQueue) != 0 || len(a.cooldowns) != 0 || len(a.commandCounts.Commands) != 0 {
		t.Fatal("preview changed command state")
	}
	if w := request(a, "DELETE", "/api/media/"+f.ID, "", "", "1"); w.Code != 409 {
		t.Fatal("deleted command media")
	}
	if err := a.saveLocked(); err != nil {
		t.Fatal(err)
	}
	b, err := newApp(a.dir, a.addr)
	if err != nil {
		t.Fatal(err)
	}
	if b.settings.Commands[0].Alert == nil || !b.settings.Commands[0].Alert.HideNotification || b.checkMediaFiles(b.settings) != nil {
		t.Fatal("command alert did not persist")
	}
	r.Media.Audio = "missing.mp3"
	if validateSettings(a.settings) == nil {
		t.Fatal("invalid command media accepted")
	}
	r.Media.Audio = f.ID
	r.Duration = 0
	if validateSettings(a.settings) == nil {
		t.Fatal("invalid command duration accepted")
	}
}
