package main

import (
	"encoding/json"
	"testing"
	"time"
)

func TestGardenBotLegendPresenceAndIdentity(t *testing.T) {
	a, e, now := streamerGardenFixture(t)
	a.botID = chatBotID
	bot := e
	bot.ChatterID = chatBotID
	bot.ChatterLogin = chatBotLogin
	bot.ChatterName = "PhatBotSlim"
	bot.ChatMessageID = "bot-hello"
	if err := a.processEvent("bot-hello", "channel.chat.message", bot, false); err != nil {
		t.Fatal(err)
	}
	p := plantByID(a.gardenViewLocked(now), chatBotID)
	if p.ID != chatBotID || p.Name != "PhatBotSlim" || p.Tier != "legend" || p.Image != botGardenImage {
		t.Fatalf("wrong bot legend: %+v", p)
	}
	if len(a.chatQueue) != 0 {
		t.Fatal("bot greeting generated a reply")
	}
	spoof := e
	spoof.ChatterID = "spoof"
	spoof.ChatterName = "PhatBotSlim"
	spoof.ChatterLogin = "not_the_bot"
	a.captureGardenLocked(spoof, now)
	if p := plantByID(a.gardenViewLocked(now), "spoof"); p.Tier == "legend" || p.Image == botGardenImage {
		t.Fatal("display name impersonation got robot")
	}
	a.gardenPresenceLocked(map[string]bool{}, now)
	if plantByID(a.gardenViewLocked(now), chatBotID).ID != "" {
		t.Fatal("departed bot remains")
	}
	a.gardenPresenceLocked(map[string]bool{chatBotID: true}, now)
	if plantByID(a.gardenViewLocked(now), chatBotID).Image != botGardenImage {
		t.Fatal("bot did not return")
	}
	a.gardenPresenceLocked(map[string]bool{}, now)
	bot.SourceBroadcasterID = "foreign"
	a.captureGardenLocked(bot, now)
	if plantByID(a.gardenViewLocked(now), chatBotID).ID != "" {
		t.Fatal("shared channel bot bypassed isolation")
	}
}
func TestGardenBotCommandsStayDisabled(t *testing.T) {
	a, e, now := streamerGardenFixture(t)
	a.botID = chatBotID
	a.captureGardenLocked(e, now)
	bot := e
	bot.ChatterID = chatBotID
	bot.ChatterLogin = chatBotLogin
	bot.ChatterName = "PhatBotSlim"
	a.captureGardenLocked(bot, now)
	before := a.garden.Members[chatBotID]
	for _, text := range []string{"!jail", "!jail GardenFriend", "!change pumpkin", "!leave", "!dance"} {
		bot.Message, _ = json.Marshal(map[string]string{"text": text})
		bot.ChatMessageID = text
		if handled, err := a.gardenCommandLocked(text, bot, now); !handled || err != nil {
			t.Fatal(handled, err)
		}
	}
	if a.garden.Members[chatBotID] != before || !a.garden.Members[e.ChatterID].JailUntil.IsZero() || len(a.chatQueue) != 0 {
		t.Fatal("bot ran a command or triggered a reply")
	}
	gardenSend(t, a, e, "!together phatbotslim", now)
	gardenSend(t, a, e, "!change carrot", now)
	if a.garden.Members[chatBotID].Character != "" {
		t.Fatal("paired change replaced robot artwork")
	}
	gardenSend(t, a, e, "!jail PhatBotSlim", now)
	if !a.garden.Members[chatBotID].JailUntil.Equal(now.Add(5 * time.Minute)) {
		t.Fatal("viewer cannot jail bot")
	}
}
