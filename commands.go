package main

import (
	"sort"
	"time"
)

// Build the list from current settings on each use; never run listed commands.
func (a *App) commandListLocked() []string {
	names := []string{"!startgame number <range> (mods)", "!resetgame number (mods)", "!commands", "!deathstats", "!so (mods)", "!watchtime"}
	if gardenConfig(a.settings.Garden).Enabled {
		names = append(names, "!dance", "!leave", "!rejoin", "!change <type>", "!hug <name>", "!together [name]", "!jail [name]", "!adjail")
	}
	for _, c := range a.settings.Commands {
		if numberGameCommand(c.Name) || gardenCommand(c.Name) || !c.Enabled || (c.Name == "!commands" || c.Name == "!so" || c.Name == "!watchtime" || c.Name == "!deathstats") {
			continue
		}
		name := c.Name
		if c.Access == "moderators" {
			name += " (mods)"
		}
		names = append(names, name)
	}
	sort.Strings(names)
	const prefix = "Commands: "
	messages := []string{}
	line := prefix
	for _, name := range names {
		separator := ""
		if line != prefix {
			separator = ", "
		}
		if len(line)+len(separator)+len(name) > 400 {
			messages = append(messages, line)
			line = prefix
			separator = ""
		}
		line += separator + name
	}
	messages = append(messages, line)
	return messages
}
func (a *App) queueCommandListLocked() {
	messages := a.commandListLocked()
	// Queue the entire list or none of it. All producers hold a.mu.
	if cap(a.chatQueue)-len(a.chatQueue) < len(messages) {
		return
	}
	for _, message := range messages {
		a.chatQueue <- chatReply{Text: message, UserID: a.credentials.UserID}
	}
	a.cooldowns["!commands"] = time.Now().Add(15 * time.Second)
}
