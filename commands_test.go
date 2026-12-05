package main

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestEasterEggCommandPrefix(t *testing.T) {
	for _, name := range []string{"!hello", "!commands", "!watchtime", "!so", "!deathstats"} {
		t.Run(name, func(t *testing.T) {
			a := testApp(t)
			e := shoutoutEvent("UPSidedowni"+strings.ToUpper(strings.TrimPrefix(name, "!"))+" @target", true)
			if err := a.processEvent("alias", "channel.chat.message", e, false); err != nil {
				t.Fatal(err)
			}
			if len(a.chatQueue)+len(a.shoutoutQueue) != 1 {
				t.Fatal("alias did not queue command")
			}
			e.Message, _ = json.Marshal(map[string]string{"text": name + " @target"})
			if _, ok := a.matchingChatCommandLocked(e); ok {
				t.Fatal("normal prefix bypassed shared cooldown")
			}
		})
	}
	for _, text := range []string{"upsidedowniso target", "upsidedownihidden", "upsidedownimodonly", "hello upsidedownihello", "upsidedowni", "upsidedowni!hello"} {
		a := testApp(t)
		a.settings.Commands = append(a.settings.Commands, Command{Name: "!hidden", Enabled: false}, Command{Name: "!modonly", Enabled: true, Access: "moderators"})
		if _, ok := a.matchingChatCommandLocked(shoutoutEvent(text, false)); ok {
			t.Fatalf("unexpected match for %q", text)
		}
	}
}

func TestEasterEggSharesCommandCounters(t *testing.T) {
	a, e, _ := counterFixture(t)
	for i, text := range []string{"upsidedownidead", "!dead"} {
		e.Message, _ = json.Marshal(map[string]string{"text": text})
		e.ChatMessageID = fmt.Sprint(i)
		a.cooldowns = map[string]time.Time{}
		if err := a.processEvent(fmt.Sprint(i), "channel.chat.message", e, false); err != nil {
			t.Fatal(err)
		}
		if len(a.chatQueue) != 1 {
			t.Fatal("command did not queue")
		}
		if got := (<-a.chatQueue).Text; got != fmt.Sprintf("%d this stream; %d lifetime", i+1, i+1) {
			t.Fatal(got)
		}
	}
	if len(a.commandCounts.Commands) != 1 || a.commandCounts.Commands["!dead"].Lifetime != 2 {
		t.Fatal("prefixes did not share the canonical counter")
	}
}

func TestCommandsListsEnabledCommandsAndUpdatesWithSettings(t *testing.T) {
	a := testApp(t)
	a.settings.Commands = append(a.settings.Commands, Command{Name: "!dead", Enabled: true, Counters: true, Access: "everyone"}, Command{Name: "!modonly", Enabled: true, Access: "moderators"}, Command{Name: "!hidden", Enabled: false})
	e := TwitchEvent{BroadcasterID: a.channelID, ChatterID: "viewer", Message: json.RawMessage(`{"text":"!COMMANDS"}`)}
	if err := a.processEvent("first", "channel.chat.message", e, false); err != nil {
		t.Fatal(err)
	}
	if got := (<-a.chatQueue).Text; got != "Commands: !adjail, !change <type>, !commands, !dance, !dead, !deathstats, !hello, !hug <name>, !jail [name], !leave, !modonly (mods), !rejoin, !resetgame number (mods), !so (mods), !startgame number <range> (mods), !together [name], !watchtime" {
		t.Fatal(got)
	}
	if len(a.commandCounts.Commands) != 0 {
		t.Fatal("listing changed counters")
	}
	if err := a.processEvent("cooldown", "channel.chat.message", e, false); err != nil {
		t.Fatal(err)
	}
	if len(a.chatQueue) != 0 {
		t.Fatal("list cooldown bypassed")
	}
	a.settings.Commands = nil
	a.cooldowns = map[string]time.Time{}
	if err := a.processEvent("updated", "channel.chat.message", e, false); err != nil {
		t.Fatal(err)
	}
	if got := (<-a.chatQueue).Text; got != "Commands: !adjail, !change <type>, !commands, !dance, !deathstats, !hug <name>, !jail [name], !leave, !rejoin, !resetgame number (mods), !so (mods), !startgame number <range> (mods), !together [name], !watchtime" {
		t.Fatal(got)
	}
}
func TestCommandsSplitsLongListsWithoutLosingNames(t *testing.T) {
	a := testApp(t)
	a.settings.Commands = nil
	for i := 0; i < 100; i++ {
		a.settings.Commands = append(a.settings.Commands, Command{Name: fmt.Sprintf("!command_%022d", i), Enabled: true, Access: "moderators"})
	}
	messages := a.commandListLocked()
	if len(messages) < 2 {
		t.Fatal("long list not split")
	}
	all := strings.Join(messages, " ")
	for _, message := range messages {
		if len(message) > 400 || !strings.HasPrefix(message, "Commands: ") {
			t.Fatal("invalid list part")
		}
	}
	for _, c := range a.settings.Commands {
		if strings.Count(all, c.Name) != 1 {
			t.Fatal("command missing or duplicated")
		}
	}
	for i := 0; i < cap(a.chatQueue)-len(messages)+1; i++ {
		a.chatQueue <- chatReply{}
	}
	queued := len(a.chatQueue)
	a.queueCommandListLocked()
	if len(a.chatQueue) != queued || !a.cooldowns["!commands"].IsZero() {
		t.Fatal("partially queued list")
	}
	for len(a.chatQueue) > 0 {
		<-a.chatQueue
	}
	a.queueCommandListLocked()
	if len(a.chatQueue) != len(messages) || !a.cooldowns["!commands"].After(time.Now()) {
		t.Fatal("list did not queue")
	}
}
func TestCommandsUsesExistingChatGuards(t *testing.T) {
	for _, name := range []string{"preview", "other channel", "shared chat", "bot"} {
		t.Run(name, func(t *testing.T) {
			a := testApp(t)
			e := TwitchEvent{BroadcasterID: a.channelID, ChatterID: "viewer", Message: json.RawMessage(`{"text":"!commands"}`)}
			switch name {
			case "other channel":
				e.BroadcasterID = "other"
			case "shared chat":
				e.SourceBroadcasterID = "other"
			case "bot":
				a.credentials.Bot = &Credentials{UserID: chatBotID, Login: chatBotLogin}
				e.ChatterID = chatBotID
			}
			if err := a.processEvent("guard", "channel.chat.message", e, name == "preview"); err != nil {
				t.Fatal(err)
			}
			if len(a.chatQueue) != 0 {
				t.Fatal("guard bypassed")
			}
		})
	}
	a := testApp(t)
	a.settings.Commands[0].Name = "!commands"
	if err := validateSettings(a.settings); err == nil {
		t.Fatal("reserved command override accepted")
	}
}
