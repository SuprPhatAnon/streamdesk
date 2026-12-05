package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"time"
)

const adWarningText = "Ads start in about 3 minutes."

type AdWarning struct {
	ID        string       `json:"id"`
	At        time.Time    `json:"at"`
	ExpiresAt time.Time    `json:"expiresAt"`
	NextAt    time.Time    `json:"nextAt"`
	StreamID  string       `json:"-"`
	Speech    *AlertSpeech `json:"speech"`
}

func (a *App) loadAdWarnings() error {
	a.adWarningReceipts = map[string]time.Time{}
	b, err := os.ReadFile(filepath.Join(a.dir, "ad-warnings.json"))
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if json.Unmarshal(b, &a.adWarningReceipts) != nil || a.adWarningReceipts == nil {
		return errors.New("invalid ad warning receipts")
	}
	return nil
}
func (a *App) adWarningValidLocked(w *AdWarning, now time.Time) bool {
	return w != nil && now.Before(w.ExpiresAt) && a.commandCounts.Live && a.commandCounts.StreamID == w.StreamID &&
		a.streamError == "" && !a.streamChecked.IsZero() && now.Sub(a.streamChecked) < 45*time.Second &&
		a.ads.Error == "" && !a.ads.UpdatedAt.IsZero() && now.Sub(a.ads.UpdatedAt) < 45*time.Second &&
		a.ads.NextAt.Equal(w.NextAt) && !now.Before(a.ads.ActiveUntil) &&
		(!a.chatMode.Known || a.chatMode.Live)
}
func (a *App) announceUpcomingAdLocked(now time.Time) error {
	remaining := a.ads.NextAt.Sub(now)
	if remaining > 3*time.Minute || remaining < 150*time.Second || a.credentials.UserID != a.channelID {
		return nil
	}
	warning := &AdWarning{ID: randomID(), At: now, ExpiresAt: a.ads.NextAt.Add(-150 * time.Second), NextAt: a.ads.NextAt, StreamID: a.commandCounts.StreamID, Speech: &AlertSpeech{Text: adWarningText, Rate: 100, Volume: 100}}
	if !a.adWarningValidLocked(warning, now) || len(a.chatQueue) == cap(a.chatQueue) {
		return nil
	}
	// Persist the receipt before either side effect. Never replay after restart.
	key := warning.StreamID + ":" + warning.NextAt.UTC().Format(time.RFC3339)
	if _, exists := a.adWarningReceipts[key]; exists {
		return nil
	}
	next := map[string]time.Time{}
	for k, at := range a.adWarningReceipts {
		if now.Sub(at) < 24*time.Hour {
			next[k] = at
		}
	}
	next[key] = now
	if err := writeJSON(filepath.Join(a.dir, "ad-warnings.json"), next); err != nil {
		return errors.New("cannot save ad warning receipt")
	}
	a.adWarningReceipts = next
	a.adWarning = warning
	a.chatQueue <- chatReply{Text: adWarningText, UserID: a.credentials.UserID, AdWarning: warning}
	a.broadcastLocked("adWarning", warning)
	return nil
}
func (a *App) runAdWarnings(ctx context.Context) {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-ticker.C:
			a.mu.Lock()
			if err := a.announceUpcomingAdLocked(now); err != nil {
				a.status.Message = "Ad warning could not be saved; will retry."
			}
			a.mu.Unlock()
		}
	}
}
