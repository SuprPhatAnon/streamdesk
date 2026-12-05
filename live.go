package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"time"
)

type ChatFragment struct {
	Text string `json:"text"`
	URL  string `json:"url,omitempty"`
}
type ChatEntry struct {
	Fragments []ChatFragment `json:"fragments,omitempty"`
	ID        string         `json:"id"`
	UserID    string         `json:"userId"`
	User      string         `json:"user"`
	Text      string         `json:"text"`
	At        time.Time      `json:"at"`
}
type RedemptionEntry struct {
	ID     string    `json:"id"`
	User   string    `json:"user"`
	Reward string    `json:"reward"`
	Input  string    `json:"input"`
	Status string    `json:"status"`
	Cost   int       `json:"cost"`
	At     time.Time `json:"at"`
}
type AdsState struct {
	NextAt        time.Time `json:"nextAt"`
	Duration      int       `json:"duration"`
	ActiveUntil   time.Time `json:"activeUntil"`
	ActiveStarted time.Time `json:"activeStarted"`
	AvailableAt   time.Time `json:"availableAt"`
	UpdatedAt     time.Time `json:"updatedAt"`
	Error         string    `json:"error"`
}

func (a *App) controlSnapshotLocked() map[string]any {
	return map[string]any{"prediction": a.predictions, "chatMode": a.chatMode, "emotes": a.emotes, "obs": a.obsState, "obsConfig": map[string]any{"url": a.obsConfig.URL, "hasPassword": a.obsConfig.Password != ""}, "ads": a.ads, "chat": a.chatFeed, "redemptions": a.redemptionFeed}
}
func (a *App) loadAds() error {
	b, err := os.ReadFile(filepath.Join(a.dir, "live-ads.json"))
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if json.Unmarshal(b, &a.ads) != nil {
		return errors.New("invalid live ad state")
	}
	return nil
}

// Twitch has returned both RFC3339 strings and Unix timestamps across API versions.
type adTimestamp string

func (t *adTimestamp) UnmarshalJSON(b []byte) error {
	if string(b) == "null" {
		*t = ""
		return nil
	}
	var text string
	if len(b) > 0 && b[0] == '"' {
		if err := json.Unmarshal(b, &text); err != nil {
			return err
		}
	} else {
		var n json.Number
		if err := json.Unmarshal(b, &n); err != nil {
			return err
		}
		text = string(n)
	}
	*t = adTimestamp(text)
	return nil
}
func adTime(raw string) time.Time {
	if raw == "" || raw == "0" {
		return time.Time{}
	}
	if t, err := time.Parse(time.RFC3339, raw); err == nil {
		return t
	}
	if n, err := strconv.ParseInt(raw, 10, 64); err == nil && n > 0 {
		return time.Unix(n, 0)
	}
	return time.Time{}
}
func (a *App) refreshAds(ctx context.Context) error {
	a.adsMu.Lock()
	defer a.adsMu.Unlock()
	var response struct {
		Data []struct {
			Next     adTimestamp `json:"next_ad_at"`
			Last     adTimestamp `json:"last_ad_at"`
			Duration json.Number `json:"duration"`
		} `json:"data"`
	}
	err := a.helix(ctx, "GET", "channels/ads?broadcaster_id="+url.QueryEscape(a.channelID), nil, &response)
	a.mu.Lock()
	defer a.mu.Unlock()
	if err != nil || len(response.Data) != 1 {
		a.ads.Error = "Ad schedule unavailable; check channel eligibility and Twitch authorization"
		if err != nil {
			a.ads.Error = "Ad schedule unavailable: " + err.Error()
		}
		a.broadcastLocked("ads", a.ads)
		if err != nil {
			return err
		}
		return errors.New("ad schedule unavailable")
	}
	data := response.Data[0]
	duration, _ := strconv.Atoi(string(data.Duration))
	a.ads.NextAt = adTime(string(data.Next))
	a.ads.Duration = duration
	a.ads.UpdatedAt = time.Now()
	a.ads.Error = ""
	if last := adTime(string(data.Last)); !last.IsZero() && last.Add(8*time.Minute).After(a.ads.AvailableAt) {
		a.ads.AvailableAt = last.Add(8 * time.Minute)
	}
	if err := writeJSON(filepath.Join(a.dir, "live-ads.json"), a.ads); err != nil {
		a.ads.Error = "Ad schedule loaded, but could not be saved"
	}
	a.broadcastLocked("ads", a.ads)
	return nil
}
func (a *App) startAd(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Duration int `json:"duration"`
	}
	if !decode(w, r, &in) {
		return
	}
	if in.Duration < 30 || in.Duration > 180 || in.Duration%30 != 0 {
		http.Error(w, "Choose 30, 60, 90, 120, 150, or 180 seconds", 400)
		return
	}
	a.adsMu.Lock()
	defer a.adsMu.Unlock()
	if err := a.syncCurrentStream(r.Context()); err != nil {
		http.Error(w, "Cannot verify whether the channel is live", 502)
		return
	}
	a.mu.Lock()
	live := a.commandCounts.Live
	authorized := a.credentials.UserID == a.channelID
	blocked := time.Now().Before(a.ads.AvailableAt) || time.Now().Before(a.ads.ActiveUntil)
	a.mu.Unlock()
	if !authorized {
		http.Error(w, "Connect "+a.streamerName()+" to run ads", 409)
		return
	}
	if !live {
		http.Error(w, "The channel must be live to run an ad", 409)
		return
	}
	if blocked {
		http.Error(w, "Wait for the current ad cooldown to finish", 409)
		return
	}
	started := time.Now()
	var out struct {
		Data []struct {
			Length     int `json:"length"`
			RetryAfter int `json:"retry_after"`
		} `json:"data"`
	}
	err := a.helix(r.Context(), "POST", "channels/commercial", map[string]any{"broadcaster_id": a.channelID, "length": in.Duration}, &out)
	if err == nil && (len(out.Data) != 1 || out.Data[0].Length < 1 || out.Data[0].Length > 180) {
		err = errors.New("invalid ad response")
	}
	if err != nil {
		var status apiError
		uncertain := !errors.As(err, &status) || int(status) >= 500
		a.mu.Lock()
		a.ads.Error = "Twitch did not confirm the ad request. Check the ad schedule before retrying."
		if uncertain {
			a.ads.AvailableAt = started.Add(8 * time.Minute)
			writeJSON(filepath.Join(a.dir, "live-ads.json"), a.ads)
		}
		a.broadcastLocked("ads", a.ads)
		a.mu.Unlock()
		http.Error(w, "Twitch did not confirm the ad request. Check the ad schedule before retrying. "+err.Error(), 502)
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	cooldown := 480
	length := in.Duration
	if len(out.Data) > 0 {
		if out.Data[0].RetryAfter > 0 {
			cooldown = out.Data[0].RetryAfter
		}
		if out.Data[0].Length > 0 {
			length = out.Data[0].Length
		}
	}
	a.ads.AvailableAt = started.Add(time.Duration(cooldown) * time.Second)
	// An EventSub ad-start notification is authoritative if it arrived during this request.
	if a.ads.ActiveStarted.Before(started) {
		a.ads.ActiveStarted = started
		a.ads.ActiveUntil = started.Add(time.Duration(length) * time.Second)
	}
	a.ads.Error = ""
	a.ads.UpdatedAt = time.Now()
	if writeJSON(filepath.Join(a.dir, "live-ads.json"), a.ads) != nil {
		a.ads.Error = "Ad started, but its timer could not be saved"
	}
	a.broadcastLocked("ads", a.ads)
	respond(w, a.ads)
}
func (a *App) runAds(ctx context.Context) {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	for {
		a.mu.Lock()
		ready := a.credentials.AccessToken != ""
		a.mu.Unlock()
		if ready {
			a.refreshAds(ctx)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
func (a *App) captureChatLocked(id string, e TwitchEvent) {
	if e.ChatMessageID != "" {
		id = e.ChatMessageID
	}
	for _, entry := range a.chatFeed {
		if entry.ID == id {
			return
		}
	}
	entry := ChatEntry{Fragments: twitchChatFragments(e.Message), ID: id, UserID: e.ChatterID, User: e.ChatterName, Text: messageText(e.Message), At: time.Now()}
	a.chatFeed = append(a.chatFeed, entry)
	if len(a.chatFeed) > 200 {
		a.chatFeed = a.chatFeed[len(a.chatFeed)-200:]
	}
	a.broadcastLocked("chat", entry)
	a.bounceChatLocked(entry)
}
func (a *App) moderateChatLocked(kind string, e TwitchEvent) {
	kept := []ChatEntry{}
	for _, entry := range a.chatFeed {
		remove := kind == "channel.chat.clear" || (kind == "channel.chat.message_delete" && entry.ID == e.ChatMessageID) || (kind == "channel.chat.clear_user_messages" && entry.UserID == e.TargetUserID)
		if !remove {
			kept = append(kept, entry)
		}
	}
	a.chatFeed = kept
	a.broadcastLocked("chatHistory", kept)
	a.broadcastLocked("emoteClear", nil)
}
func (a *App) captureRedemptionLocked(e TwitchEvent) {
	if e.RedemptionID == "" {
		return
	}
	entry := RedemptionEntry{ID: e.RedemptionID, User: e.User, Reward: e.Reward.Title, Input: e.Input, Status: e.RedemptionStatus, Cost: e.Reward.Cost, At: time.Now()}
	if entry.Status == "" {
		entry.Status = "unfulfilled"
	}
	for i, old := range a.redemptionFeed {
		if old.ID == entry.ID {
			entry.At = old.At
			a.redemptionFeed[i] = entry
			a.broadcastLocked("redemptions", a.redemptionFeed)
			return
		}
	}
	a.redemptionFeed = append(a.redemptionFeed, entry)
	if len(a.redemptionFeed) > 100 {
		a.redemptionFeed = a.redemptionFeed[len(a.redemptionFeed)-100:]
	}
	a.broadcastLocked("redemptions", a.redemptionFeed)
}
