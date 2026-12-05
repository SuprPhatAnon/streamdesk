package main

import (
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"strings"
	"time"
)

func gardenCommand(name string) bool {
	switch name {
	case "!dance", "!leave", "!rejoin", "!change", "!hug", "!together", "!jail", "!adjail":
		return true
	}
	return false
}
func separateGarden(members map[string]GardenMember, id string) {
	m := members[id]
	if other, ok := members[m.Partner]; ok && other.Partner == id {
		other.Partner = ""
		other.Action = GardenAction{}
		members[other.ID] = other
	}
	m.Partner = ""
	m.Action = GardenAction{}
	members[id] = m
}

// These explicitly requested commands change garden membership/artwork only, never settings.
func (a *App) gardenCommandLocked(eventID string, e TwitchEvent, now time.Time) (bool, error) {
	fields := strings.Fields(messageText(e.Message))
	if len(fields) == 0 || !gardenCommand(strings.ToLower(fields[0])) {
		return false, nil
	}
	if !a.gardenChatEligible(e) || !a.commandCounts.Live || a.streamError != "" || a.streamChecked.IsZero() || now.Sub(a.streamChecked) > 45*time.Second || a.garden.StreamID != a.commandCounts.StreamID || a.garden.ChannelID != a.channelID {
		return true, nil
	}
	effectiveMembers := a.gardenMembersWithRoyalPairLocked(now)
	m, ok := effectiveMembers[e.ChatterID]
	if !ok {
		return true, nil
	}
	receipt := e.ChatMessageID
	if receipt == "" {
		receipt = eventID
	}
	if receipt != "" && receipt == m.LastCommand {
		return true, nil
	}
	command := strings.ToLower(fields[0])
	// Only confirmed live ads count; overlay ad previews never jail viewers.
	if command == "!adjail" && (a.ads.ActiveStarted.IsZero() || a.ads.ActiveStarted.After(now) || !a.ads.ActiveUntil.After(now)) {
		return true, nil
	}
	cooldown := "garden:" + e.ChatterID
	if command != "!jail" && command != "!adjail" && !(command == "!change" && len(fields) == 1) && now.Before(a.cooldowns[cooldown]) {
		return true, nil
	}
	reject := func(message string) (bool, error) {
		if command != "!jail" && command != "!adjail" {
			a.cooldowns[cooldown] = now.Add(2 * time.Second)
		}
		select {
		case a.chatQueue <- chatReply{Text: m.Name + ": " + message, UserID: a.credentials.UserID}:
		default:
		}
		return true, nil
	}
	arg := strings.TrimPrefix(strings.TrimSpace(strings.Join(fields[1:], " ")), "@")
	if (command == "!dance" || command == "!leave" || command == "!rejoin" || command == "!adjail") && arg != "" {
		return reject(command + " takes no arguments.")
	}
	if command == "!change" && len(fields) == 1 {
		return reject("Use !change <type>, for example !change carrot. Types: strawberry, tomato, carrot, eggplant, pumpkin, cucumber. Use !change random to return to automatic selection.")
	}
	if m.Left && command != "!rejoin" && command != "!jail" && command != "!adjail" {
		return reject("Use !rejoin to return to the garden.")
	}
	if command == "!rejoin" && !m.Left {
		return reject("You are already in the garden.")
	}
	next := a.garden
	next.Members = effectiveMembers
	var reply string
	switch command {
	case "!jail", "!adjail":
		target := m
		if arg != "" {
			matches := 0
			for _, other := range next.Members {
				if !other.Left && (a.gardenActive[other.ID].After(now) || a.isGardenStreamer(other.ID)) && (strings.EqualFold(other.Login, arg) || strings.EqualFold(other.Name, arg)) {
					target = other
					matches++
				}
			}
			if matches != 1 {
				return reject("Choose a present garden member: !jail <name>, or !jail for yourself.")
			}
		}
		if target.Left || (!a.gardenActive[target.ID].After(now) && !a.isGardenStreamer(target.ID)) {
			return reject("That member must rejoin the garden first.")
		}
		extended := target.JailUntil.After(now)
		start := now
		if extended {
			start = target.JailUntil
		}
		if command == "!adjail" {
			if !a.ads.ActiveUntil.After(target.JailUntil) {
				return true, nil
			}
			target.JailUntil = a.ads.ActiveUntil
		} else {
			target.JailUntil = start.Add(5 * time.Minute)
		}
		target.Action = GardenAction{}
		next.Members[target.ID] = target
		for id, other := range next.Members {
			if other.Action.Target == target.ID || id == target.Partner {
				other.Action = GardenAction{}
				next.Members[id] = other
			}
		}
		if command == "!adjail" {
			break
		}
		config := gardenConfig(a.settings.Garden)
		message := config.JailMessage
		if extended {
			message = config.JailExtendedMessage
		}
		seconds := int(target.JailUntil.Sub(now).Seconds() + .999)
		reply = strings.NewReplacer("{user}", target.Name, "{remaining}", fmt.Sprintf("%d:%02d", seconds/60, seconds%60)).Replace(message)
	case "!leave":
		if a.isGardenStreamer(m.ID) {
			return reject("PhatAnon always stays in the garden while live.")
		}
		separateGarden(next.Members, m.ID)
		m = next.Members[m.ID]
		m.Left = true
		next.Members[m.ID] = m
		for id, other := range next.Members {
			if other.Action.Target == m.ID {
				other.Action = GardenAction{}
				next.Members[id] = other
			}
		}
	case "!rejoin":
		m.Left = false
		next.Members[m.ID] = m
	case "!change":
		kind := strings.ToLower(arg)
		if kind != "random" && !gardenTypeValid(kind) {
			return reject("Use !change strawberry, tomato, carrot, eggplant, pumpkin, cucumber, or random.")
		}
		next.Choices = maps.Clone(next.Choices)
		if next.Choices == nil {
			next.Choices = map[string]GardenChoice{}
		}
		if kind == "random" {
			kind = ""
		}
		for _, id := range []string{m.ID, m.Partner} {
			if member, ok := next.Members[id]; ok && gardenSameZone(m, member, now) && a.gardenTier(member) != "legend" {
				if kind == "" {
					delete(next.Choices, id)
				} else {
					next.Choices[id] = GardenChoice{Login: member.Login, Character: kind}
				}
				member.Character = kind
				next.Members[id] = member
			}
		}
	case "!together", "!hug":
		var target GardenMember
		if arg != "" {
			matches := 0
			for _, other := range next.Members {
				if !other.Left && (a.gardenActive[other.ID].After(now) || a.isGardenStreamer(other.ID)) && (strings.EqualFold(other.Login, arg) || strings.EqualFold(other.Name, arg)) {
					target = other
					matches++
				}
			}
			if matches != 1 || target.ID == m.ID {
				return reject("Choose another present garden member by their Twitch name.")
			}
		} else if command == "!hug" || m.Partner == "" {
			return reject("Use " + command + " <name>.")
		}
		if target.ID != "" && !gardenSameZone(m, target, now) {
			return reject("You cannot cross the jail fence. Wait until you are in the same area.")
		}
		if command == "!together" {
			if kiwi := a.gardenRoyalPartnerLocked(now); kiwi != "" && (m.ID == streamerID || m.ID == kiwi || target.ID == streamerID || target.ID == kiwi) {
				return reject("PhatAnon and KiwiBern27 automatically stay together while both are present.")
			}
			if m.JailUntil.After(now) || next.Members[m.Partner].JailUntil.After(now) || target.JailUntil.After(now) {
				return reject("Your pairing is saved during jail. Wait until both sentences end to change partners.")
			}
			if target.Partner != "" && target.Partner != m.ID {
				return reject("That member is paired. They can use !together to separate first.")
			}
			previous := m.Partner
			separateGarden(next.Members, m.ID)
			m = next.Members[m.ID]
			if target.ID != "" && target.ID != previous {
				m.Partner = target.ID
				target.Partner = m.ID
				action := GardenAction{Name: "together", Target: target.ID, Started: now, Ends: now.Add(15 * time.Second)}
				m.Action = action
				target.Action = action
				next.Members[target.ID] = target
				next.Members[m.ID] = m
			}
		} else {
			action := GardenAction{Name: "hug", Target: target.ID, Started: now, Ends: now.Add(15 * time.Second)}
			for _, id := range []string{m.ID, m.Partner} {
				if member, ok := next.Members[id]; ok && gardenSameZone(m, member, now) {
					member.Action = action
					next.Members[id] = member
				}
			}
		}
	case "!dance":
		action := GardenAction{Name: "dance", Started: now, Ends: now.Add(4 * time.Second)}
		for _, id := range []string{m.ID, m.Partner} {
			if member, ok := next.Members[id]; ok && gardenSameZone(m, member, now) {
				member.Action = action
				next.Members[id] = member
			}
		}
	}
	m = next.Members[m.ID]
	m.LastCommand = receipt
	next.Members[m.ID] = m
	if err := writeJSON(filepath.Join(a.dir, "garden.json"), next); err != nil {
		return true, errors.New("cannot save garden command")
	}
	a.garden = next
	if command != "!jail" && command != "!adjail" {
		a.cooldowns[cooldown] = now.Add(2 * time.Second)
	}
	if reply != "" {
		select {
		case a.chatQueue <- chatReply{Text: reply, UserID: a.credentials.UserID}:
		default:
		}
	}
	a.broadcastLocked("garden", a.gardenViewLocked(now))
	return true, nil
}

// A pair keeps its relationship, but shares movement/actions only on the same side of the fence.
func gardenSameZone(a, b GardenMember, now time.Time) bool {
	return a.JailUntil.After(now) == b.JailUntil.After(now)
}
