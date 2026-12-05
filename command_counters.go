package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

type CommandCount struct {
	Lifetime uint64 `json:"lifetime"`
	Stream   uint64 `json:"stream"`
}
type CommandCounterState struct {
	Deaths   *DeathStatistics        `json:"deaths,omitempty"`
	Commands map[string]CommandCount `json:"commands"`
	Messages map[string]bool         `json:"messages"`
	StreamID string                  `json:"streamId"`
	Live     bool                    `json:"live"`
}

func (a *App) loadCommandCounters() error {
	a.commandCounts = CommandCounterState{Commands: map[string]CommandCount{}, Messages: map[string]bool{}}
	b, err := os.ReadFile(filepath.Join(a.dir, "command-counters.json"))
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if json.Unmarshal(b, &a.commandCounts) != nil || a.commandCounts.Commands == nil || a.commandCounts.Messages == nil {
		return errors.New("invalid command counters file")
	}
	if d := a.commandCounts.Deaths; d != nil && (d.StartedAt.IsZero() || d.Days == nil || d.Streams == nil) {
		return errors.New("invalid death statistics")
	}
	return nil
}
func (a *App) commandCounterSnapshotLocked() map[string]any {
	counts := map[string]CommandCount{}
	for name, c := range a.commandCounts.Commands {
		if !a.commandCounts.Live {
			c.Stream = 0
		}
		counts[name] = c
	}
	return map[string]any{"commands": counts, "live": a.commandCounts.Live, "known": !a.streamChecked.IsZero(), "error": a.streamError}
}
func (a *App) syncCurrentStream(ctx context.Context) (err error) {
	// Serialize lookups to avoid applying an older response after a newer one.
	a.streamMu.Lock()
	defer a.streamMu.Unlock()
	defer func() {
		if err != nil {
			a.mu.Lock()
			a.streamError = "Cannot verify the current stream; counted commands will retry."
			a.broadcastLocked("commandCounters", a.commandCounterSnapshotLocked())
			a.mu.Unlock()
		}
	}()
	var out struct {
		Data []struct {
			ID     string `json:"id"`
			UserID string `json:"user_id"`
		} `json:"data"`
	}
	if err = a.helixToken(ctx, "GET", "streams?user_id="+url.QueryEscape(a.channelID), nil, &out, a.applicationToken); err != nil {
		return err
	}
	streamID := ""
	if len(out.Data) > 0 {
		if len(out.Data) != 1 || out.Data[0].ID == "" || out.Data[0].UserID != a.channelID {
			return errors.New("unexpected Twitch stream response")
		}
		streamID = out.Data[0].ID
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	old := a.commandCounts
	next := old
	next.Live = streamID != ""
	resetDeaths := next.Deaths == nil && deathCounterEnabled(a.settings)
	if resetDeaths {
		next.Deaths = newDeathStatistics(time.Now())
	}
	if resetDeaths || (next.Live && streamID != old.StreamID) {
		if next.Live {
			next.StreamID = streamID
		}
		next.Commands = map[string]CommandCount{}
		for name, count := range old.Commands {
			if next.Live && streamID != old.StreamID {
				count.Stream = 0
			}
			if resetDeaths && name == "!dead" {
				count = CommandCount{}
			}
			next.Commands[name] = count
		}
	}
	newDeathStream := next.Live && next.Deaths != nil && deathCounterEnabled(a.settings)
	if newDeathStream {
		_, exists := next.Deaths.Streams[streamID]
		newDeathStream = !exists
		if newDeathStream {
			next.Deaths = cloneDeathStatistics(next.Deaths)
			next.Deaths.Streams[streamID] = 0
		}
	}
	if resetDeaths || newDeathStream || next.Live != old.Live || next.StreamID != old.StreamID {
		if err = writeJSON(filepath.Join(a.dir, "command-counters.json"), next); err != nil {
			return errors.New("cannot save command stream counters")
		}
		a.commandCounts = next
	}
	if err = a.observeChatModeLocked(next.Live, false, time.Now()); err != nil {
		return err
	}
	a.streamChecked = time.Now()
	a.streamError = ""
	a.broadcastLocked("garden", a.gardenViewLocked(time.Now()))
	a.broadcastLocked("commandCounters", a.commandCounterSnapshotLocked())
	return nil
}
func (a *App) runStreamTracking(ctx context.Context) {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	for {
		a.mu.Lock()
		configured := a.credentials.ClientID != "" && a.credentials.ClientSecret != ""
		a.mu.Unlock()
		if configured {
			if err := a.syncCurrentStream(ctx); err == nil {
				sampleCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
				a.sampleWatchTime(sampleCtx)
				cancel()
			} else {
				a.mu.Lock()
				a.resetWatchSampleLocked()
				a.watchError = "Watch-time tracking paused: cannot verify stream status."
				a.mu.Unlock()
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// These are the same permission, source, and cooldown checks used before queuing.
func (a *App) matchingChatCommandLocked(e TwitchEvent) (Command, bool) {
	if e.BroadcasterID == "" || e.BroadcasterID != a.credentials.UserID || (e.SourceBroadcasterID != "" && e.SourceBroadcasterID != e.BroadcasterID) || (a.isChatBot(a.credentials.Bot) && e.ChatterID == a.credentials.Bot.UserID) {
		return Command{}, false
	}
	fields := strings.Fields(messageText(e.Message))
	if len(fields) == 0 {
		return Command{}, false
	}
	name := strings.ToLower(fields[0])
	if strings.HasPrefix(name, "upsidedowni") {
		name = "!" + strings.TrimPrefix(name, "upsidedowni")
	}
	if numberGameCommand(name) || gardenCommand(name) {
		return Command{}, false
	}
	moderator := e.ChatterID == e.BroadcasterID
	for _, badge := range e.Badges {
		if badge.SetID == "moderator" || badge.SetID == "broadcaster" {
			moderator = true
		}
	}
	if name == "!watchtime" || name == "!deathstats" {
		if !time.Now().Before(a.cooldowns[name]) {
			return Command{Name: name, Enabled: true, Cooldown: 5, Access: "everyone"}, true
		}
		return Command{}, false
	}
	if name == "!so" {
		if moderator && !time.Now().Before(a.cooldowns[name]) {
			return Command{Name: "!so", Enabled: true, Cooldown: 5, Access: "moderators"}, true
		}
		return Command{}, false
	}
	if name == "!commands" && !time.Now().Before(a.cooldowns[name]) {
		return Command{Name: "!commands", Enabled: true, Cooldown: 15, Access: "everyone"}, true
	}
	for _, c := range a.settings.Commands {
		if c.Name == name && c.Enabled && (c.Access != "moderators" || moderator) && !time.Now().Before(a.cooldowns[name]) {
			return c, true
		}
	}
	return Command{}, false
}
func (a *App) queueCommandLocked(id string, e TwitchEvent, c Command) error {
	if c.Name == "!deathstats" {
		a.queueDeathStatisticsLocked(time.Now())
		return nil
	}
	if c.Name == "!watchtime" {
		a.queueWatchTimeLocked(e)
		return nil
	}
	if c.Name == "!so" {
		return a.queueShoutoutLocked(id, e)
	}
	if c.Name == "!commands" {
		a.queueCommandListLocked()
		return nil
	}
	if len(a.chatQueue) == cap(a.chatQueue) {
		return nil
	}
	values := map[string]string{"user": e.ChatterName, "channel": a.credentials.Login}
	if c.Counters {
		if a.streamChecked.IsZero() || a.streamError != "" {
			return errors.New("current stream is not verified")
		}
		messageID := e.ChatMessageID
		if messageID == "" {
			messageID = id
		}
		if messageID == "" {
			return errors.New("counted command needs a message ID")
		}
		receipt := e.BroadcasterID + ":" + messageID
		if a.commandCounts.Messages[receipt] {
			return nil
		}
		old, exists := a.commandCounts.Commands[c.Name]
		next := old
		if next.Lifetime == ^uint64(0) || (a.commandCounts.Live && next.Stream == ^uint64(0)) {
			return errors.New("command counter is full")
		}
		next.Lifetime++
		streamCount := uint64(0)
		if a.commandCounts.Live {
			next.Stream++
			streamCount = next.Stream
		}
		a.commandCounts.Commands[c.Name] = next
		a.commandCounts.Messages[receipt] = true
		oldDeaths := a.commandCounts.Deaths
		if c.Name == "!dead" && oldDeaths != nil {
			stats := cloneDeathStatistics(oldDeaths)
			stats.Days[time.Now().In(deathStatsLocation).Format("2006-01-02")]++
			if a.commandCounts.Live {
				stats.Streams[a.commandCounts.StreamID]++
			}
			a.commandCounts.Deaths = stats
		}
		if err := writeJSON(filepath.Join(a.dir, "command-counters.json"), a.commandCounts); err != nil {
			a.commandCounts.Deaths = oldDeaths
			if exists {
				a.commandCounts.Commands[c.Name] = old
			} else {
				delete(a.commandCounts.Commands, c.Name)
			}
			delete(a.commandCounts.Messages, receipt)
			return errors.New("cannot save command counters")
		}
		values["lifetime"] = strconv.FormatUint(next.Lifetime, 10)
		values["stream"] = strconv.FormatUint(streamCount, 10)
		a.broadcastLocked("commandCounters", a.commandCounterSnapshotLocked())
	}
	// All producers hold a.mu, so the capacity checked above remains available.
	a.chatQueue <- chatReply{Text: renderTemplate(c.Reply, values), UserID: a.credentials.UserID}
	a.commandAlertLocked(id, c, e.ChatterName, values, false)
	a.cooldowns[c.Name] = time.Now().Add(time.Duration(c.Cooldown) * time.Second)
	return nil
}

func (a *App) commandAlertLocked(id string, c Command, user string, values map[string]string, test bool) {
	if !a.settings.Enabled || c.Alert == nil || !c.Alert.Enabled || !c.Enabled {
		return
	}
	r := c.Alert
	if id == "" {
		id = randomID()
	}
	message := renderTemplate(r.Template, values)
	a.publishAlertLocked(Alert{ID: id, Kind: "command", User: user, Message: message, Color: r.Color, Duration: r.Duration, At: time.Now(), Test: test, Media: resolveMedia(r.Media), Speech: speechForAlert(r.TTS, message, ""), HideNotification: r.HideNotification})
}
