package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"time"
)

type WatchTimeState struct {
	Seconds map[string]uint64 `json:"seconds"`
}

func (a *App) loadWatchTime() error {
	a.watchTime.Seconds = map[string]uint64{}
	b, err := os.ReadFile(filepath.Join(a.dir, "watchtime.json"))
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if json.Unmarshal(b, &a.watchTime) != nil || a.watchTime.Seconds == nil {
		return errors.New("invalid watch time file")
	}
	return nil
}
func (a *App) resetWatchSampleLocked() {
	a.watchSampleAt = time.Time{}
	a.watchPresent = nil
	a.watchStreamID = ""
}

// Only the interval between two complete, successful samples of the same
// live broadcast is credited. No restart, failed request, or offline catch-up.
func (a *App) recordWatchSampleLocked(stream string, present map[string]bool, now time.Time) error {
	if stream == "" {
		a.resetWatchSampleLocked()
		return nil
	}
	elapsed := now.Sub(a.watchSampleAt)
	if stream == a.watchStreamID && !a.watchSampleAt.IsZero() && elapsed > 0 && elapsed <= 90*time.Second {
		next := WatchTimeState{Seconds: make(map[string]uint64, len(a.watchTime.Seconds))}
		for id, seconds := range a.watchTime.Seconds {
			next.Seconds[id] = seconds
		}
		delta := uint64(elapsed.Round(time.Second) / time.Second)
		changed := false
		for id := range present {
			if id == "" || id == a.botID || !a.watchPresent[id] {
				continue
			}
			if ^uint64(0)-next.Seconds[id] < delta {
				return errors.New("watch time counter is full")
			}
			next.Seconds[id] += delta
			changed = true
		}
		if changed {
			if err := writeJSON(filepath.Join(a.dir, "watchtime.json"), next); err != nil {
				a.resetWatchSampleLocked()
				return errors.New("cannot save watch time")
			}
			a.watchTime = next
		}
	}
	a.watchSampleAt, a.watchStreamID, a.watchPresent = now, stream, present
	return nil
}
func (a *App) sampleWatchTime(ctx context.Context) (err error) {
	defer func() {
		if err != nil {
			a.mu.Lock()
			a.resetWatchSampleLocked()
			a.watchError = "Watch-time tracking paused: cannot read Twitch chatters or save totals."
			a.mu.Unlock()
		}
	}()
	a.mu.Lock()
	stream, checked, revision := a.commandCounts.StreamID, a.streamChecked, a.chatModeRevision
	live := a.commandCounts.Live && a.streamError == "" && !checked.IsZero() && time.Since(checked) < 45*time.Second
	if a.chatMode.Known && !a.chatMode.Live {
		live = false
	}
	if !live {
		a.resetWatchSampleLocked()
		a.watchError = ""
		a.mu.Unlock()
		return nil
	}
	channel := a.channelID
	a.mu.Unlock()
	present := map[string]bool{}
	cursors := map[string]bool{}
	after := ""
	for pages := 0; ; pages++ {
		if pages >= 100 {
			return errors.New("chatters pagination limit")
		}
		q := url.Values{"broadcaster_id": {channel}, "moderator_id": {channel}, "first": {"1000"}}
		if after != "" {
			q.Set("after", after)
		}
		var out struct {
			Data []struct {
				ID string `json:"user_id"`
			} `json:"data"`
			Pagination struct {
				Cursor string `json:"cursor"`
			} `json:"pagination"`
		}
		if err := a.helix(ctx, "GET", "chat/chatters?"+q.Encode(), nil, &out); err != nil {
			return err
		}
		if out.Data == nil {
			return errors.New("missing chatters data")
		}
		for _, viewer := range out.Data {
			if viewer.ID == "" {
				return errors.New("missing chatter ID")
			}
			present[viewer.ID] = true
		}
		after = out.Pagination.Cursor
		if after == "" {
			break
		}
		if cursors[after] {
			return errors.New("repeated chatters cursor")
		}
		cursors[after] = true
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.commandCounts.StreamID != stream || !a.commandCounts.Live || a.streamError != "" ||
		a.chatModeRevision != revision || time.Since(checked) >= 45*time.Second {
		a.resetWatchSampleLocked()
		return nil
	}
	if err := a.recordWatchSampleLocked(stream, present, time.Now()); err != nil {
		return err
	}
	a.watchError = ""
	a.gardenPresenceLocked(present, time.Now())
	return nil
}
func (a *App) queueWatchTimeLocked(e TwitchEvent) {
	if e.ChatterID == "" || len(a.chatQueue) == cap(a.chatQueue) {
		return
	}
	minutes := a.watchTime.Seconds[e.ChatterID] / 60
	text := fmt.Sprintf("%s has %dh %dm of tracked watch time (live chat presence).", e.ChatterName, minutes/60, minutes%60)
	if minutes == 0 {
		text = fmt.Sprintf("%s has less than 1 minute of tracked watch time so far (live chat presence).", e.ChatterName)
	}
	a.chatQueue <- chatReply{Text: text, UserID: a.credentials.UserID}
	a.cooldowns["!watchtime"] = time.Now().Add(5 * time.Second)
}
