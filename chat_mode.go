package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"time"
)

type ChatMode struct {
	Known     bool      `json:"known"`
	Live      bool      `json:"live"`
	OfflineAt time.Time `json:"offlineAt"`
	Applied   bool      `json:"applied"`
	Error     string    `json:"error,omitempty"`
}

func (a *App) loadChatMode() error {
	b, err := os.ReadFile(filepath.Join(a.dir, "chat-mode.json"))
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if json.Unmarshal(b, &a.chatMode) != nil {
		return errors.New("invalid chat mode state")
	}
	// Reconcile Twitch's current state before acting after a restart.
	a.chatMode.Applied = false
	return nil
}

// Called with a.mu held. Polls recover missed events; a fresh EventSub event
// takes precedence while Get Streams catches up.
func (a *App) observeChatModeLocked(live, event bool, now time.Time) error {
	if !event && !a.chatModeEventAt.IsZero() && now.Sub(a.chatModeEventAt) < 30*time.Second {
		return nil
	}
	next := a.chatMode
	changed := !next.Known || next.Live != live
	if changed {
		next.Known = true
		next.Live = live
		next.Applied = false
		next.Error = ""
		if live {
			next.OfflineAt = time.Time{}
		} else {
			next.OfflineAt = now
		}
	}
	if event && live {
		next.Applied = false
	}
	if !changed && !(event && live) {
		return nil
	}
	if err := writeJSON(filepath.Join(a.dir, "chat-mode.json"), next); err != nil {
		return errors.New("cannot save automatic chat mode")
	}
	a.resetWatchSampleLocked()
	a.chatMode = next
	a.chatModeRevision++
	a.chatModeRetryAt = time.Time{}
	if event {
		a.chatModeEventAt = now
	}
	a.broadcastLocked("chatMode", a.chatMode)
	select {
	case a.chatModeWake <- struct{}{}:
	default:
	}
	return nil
}

func (a *App) reconcileChatMode(ctx context.Context, now time.Time) error {
	a.mu.Lock()
	state, revision := a.chatMode, a.chatModeRevision
	ready := !a.streamChecked.IsZero() || !a.chatModeEventAt.IsZero()
	retry := a.chatModeRetryAt
	a.mu.Unlock()
	if !ready || !state.Known || state.Applied || now.Before(retry) {
		return nil
	}
	if !state.Live && now.Before(state.OfflineAt.Add(time.Minute)) {
		return nil
	}
	if !state.Live {
		// Never enable emote-only on an unverified offline stream.
		if err := a.syncCurrentStream(ctx); err != nil {
			return a.chatModeFailure(revision, "Cannot verify stream status; chat mode will retry")
		}
		a.mu.Lock()
		if a.commandCounts.Live {
			err := a.observeChatModeLocked(true, true, now)
			a.mu.Unlock()
			return err
		}
		a.mu.Unlock()
	}
	a.mu.Lock()
	if a.chatModeRevision != revision {
		a.mu.Unlock()
		return nil
	}
	authorized := a.credentials.UserID == a.channelID
	a.mu.Unlock()
	if !authorized {
		return a.chatModeFailure(revision, "Connect "+a.streamerName()+" to manage automatic chat mode")
	}
	enabled := !state.Live
	var out struct {
		Data []struct {
			BroadcasterID string `json:"broadcaster_id"`
			EmoteMode     bool   `json:"emote_mode"`
		}
	}
	path := "chat/settings?broadcaster_id=" + url.QueryEscape(a.channelID) + "&moderator_id=" + url.QueryEscape(a.channelID)
	if err := a.helix(ctx, "PATCH", path, map[string]bool{"emote_mode": enabled}, &out); err != nil {
		return a.chatModeFailure(revision, "Chat mode update failed; check "+a.streamerName()+"'s chat-settings permission. Retrying.")
	}
	if len(out.Data) != 1 || out.Data[0].BroadcasterID != a.channelID || out.Data[0].EmoteMode != enabled {
		return a.chatModeFailure(revision, "Twitch did not confirm chat mode; retrying")
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	// An online event arriving during an in-flight enable will wake the worker
	// again and immediately request normal chat.
	if revision != a.chatModeRevision {
		return nil
	}
	next := a.chatMode
	next.Applied = true
	next.Error = ""
	if err := writeJSON(filepath.Join(a.dir, "chat-mode.json"), next); err != nil {
		a.chatMode.Error = "Chat mode changed, but could not save confirmation"
		a.chatModeRetryAt = now.Add(10 * time.Second)
		a.broadcastLocked("chatMode", a.chatMode)
		return err
	}
	a.chatMode = next
	a.broadcastLocked("chatMode", a.chatMode)
	return nil
}
func (a *App) chatModeFailure(revision uint64, message string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if revision == a.chatModeRevision {
		a.chatMode.Error = message
		a.chatModeRetryAt = time.Now().Add(10 * time.Second)
		a.broadcastLocked("chatMode", a.chatMode)
	}
	return errors.New(message)
}
func (a *App) runChatMode(ctx context.Context) {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		case <-a.chatModeWake:
		}
		a.reconcileChatMode(ctx, time.Now())
	}
}
