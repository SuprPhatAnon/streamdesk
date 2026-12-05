package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf8"
)

type TwitchReward struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	Cost      int    `json:"cost"`
	Prompt    string `json:"prompt"`
	Color     string `json:"background_color"`
	Enabled   bool   `json:"is_enabled"`
	Paused    bool   `json:"is_paused"`
	Input     bool   `json:"is_user_input_required"`
	SkipQueue bool   `json:"should_redemptions_skip_request_queue"`
	MaxStream struct {
		Enabled bool `json:"is_enabled"`
		Max     int  `json:"max_per_stream"`
	} `json:"max_per_stream_setting"`
	MaxUser struct {
		Enabled bool `json:"is_enabled"`
		Max     int  `json:"max_per_user_per_stream"`
	} `json:"max_per_user_per_stream_setting"`
	Cooldown struct {
		Enabled bool `json:"is_enabled"`
		Seconds int  `json:"global_cooldown_seconds"`
	} `json:"global_cooldown_setting"`
	Image         json.RawMessage `json:"image,omitempty"`
	Manageable    bool            `json:"manageable"`
	CopiedFrom    string          `json:"copiedFrom,omitempty"`
	Automatic     bool            `json:"automatic"`
	ReplacementID string          `json:"replacementId,omitempty"`
}
type rewardResponse struct {
	Data []TwitchReward `json:"data"`
}
type RewardCopy struct {
	Title     string      `json:"title"`
	TargetID  string      `json:"targetId"`
	CounterID string      `json:"counterId"`
	Rule      *RewardRule `json:"rule,omitempty"`
	Complete  bool        `json:"complete"`
}

func (a *App) rewardPath() string {
	return "channel_points/custom_rewards?broadcaster_id=" + url.QueryEscape(a.channelID)
}
func (a *App) getRewards(ctx context.Context, manageable bool) ([]TwitchReward, error) {
	a.mu.Lock()
	authorized := a.credentials.UserID == a.channelID
	a.mu.Unlock()
	if !authorized {
		return nil, errors.New("Connect " + a.streamerName() + " to manage rewards")
	}
	path := a.rewardPath()
	if manageable {
		path += "&only_manageable_rewards=true"
	}
	var out rewardResponse
	if err := a.helix(ctx, "GET", path, nil, &out); err != nil {
		return nil, err
	}
	return out.Data, nil
}
func (a *App) listRewards(w http.ResponseWriter, r *http.Request) {
	all, err := a.getRewards(r.Context(), false)
	if err != nil {
		http.Error(w, err.Error(), 502)
		return
	}
	managed, err := a.getRewards(r.Context(), true)
	if err != nil {
		http.Error(w, "Cannot verify which rewards Streamdesk can manage", 502)
		return
	}
	ids := map[string]bool{}
	for _, v := range managed {
		ids[v.ID] = true
	}
	a.mu.Lock()
	for i := range all {
		all[i].Manageable = ids[all[i].ID]
		all[i].Automatic = a.groupedRewardLocked(all[i].ID)
		for source, copy := range a.rewardCopies {
			if copy.TargetID == all[i].ID {
				all[i].CopiedFrom = source
			}
			if source == all[i].ID {
				all[i].ReplacementID = copy.TargetID
			}
		}
	}
	a.mu.Unlock()
	respond(w, rewardResponse{all})
}
func validateRewardMutation(body map[string]json.RawMessage, create bool) (map[string]any, error) {
	out := map[string]any{}
	for key, raw := range body {
		if string(raw) == "null" {
			return nil, errors.New("Reward fields cannot be null")
		}
		switch key {
		case "title", "prompt", "background_color":
			var value string
			if json.Unmarshal(raw, &value) != nil {
				return nil, errors.New("Invalid reward text")
			}
			if key == "title" && (strings.TrimSpace(value) == "" || utf8.RuneCountInString(value) > 45) {
				return nil, errors.New("Reward title must be 1–45 characters")
			}
			if key == "prompt" && utf8.RuneCountInString(value) > 200 {
				return nil, errors.New("Reward prompt must be at most 200 characters")
			}
			if key == "background_color" && !regexp.MustCompile(`^#[a-fA-F0-9]{6}$`).MatchString(value) {
				return nil, errors.New("Invalid reward color")
			}
			out[key] = value
		case "cost", "max_per_stream", "max_per_user_per_stream", "global_cooldown_seconds":
			var value int
			if json.Unmarshal(raw, &value) != nil || value < 1 || value > 2147483647 {
				return nil, errors.New("Reward cost and limits must be positive integers")
			}
			if key == "global_cooldown_seconds" && value > 604800 {
				return nil, errors.New("Cooldown cannot exceed one week")
			}
			out[key] = value
		case "is_enabled", "is_paused", "is_user_input_required", "should_redemptions_skip_request_queue", "is_max_per_stream_enabled", "is_max_per_user_per_stream_enabled", "is_global_cooldown_enabled":
			var value bool
			if json.Unmarshal(raw, &value) != nil {
				return nil, errors.New("Invalid reward switch")
			}
			if create && key == "is_paused" {
				return nil, errors.New("Create a disabled reward, then pause it if needed")
			}
			out[key] = value
		default:
			return nil, errors.New("Unknown reward field")
		}
	}
	if len(out) == 0 {
		return nil, errors.New("No reward changes supplied")
	}
	if create {
		if out["title"] == nil || out["cost"] == nil {
			return nil, errors.New("Title and cost are required")
		}
		if _, ok := out["is_enabled"]; !ok {
			out["is_enabled"] = false
		}
	}
	return out, nil
}
func (a *App) mutateReward(w http.ResponseWriter, r *http.Request) {
	var raw map[string]json.RawMessage
	if !decode(w, r, &raw) {
		return
	}
	create := r.Method == "POST"
	body, err := validateRewardMutation(raw, create)
	if err != nil {
		http.Error(w, err.Error(), 400)
		return
	}
	a.rewardMu.Lock()
	defer a.rewardMu.Unlock()
	managed, err := a.getRewards(r.Context(), true)
	if err != nil {
		http.Error(w, err.Error(), 502)
		return
	}
	path := a.rewardPath()
	if !create {
		id := r.PathValue("id")
		found := false
		for _, reward := range managed {
			if reward.ID == id {
				found = true
			}
		}
		if !found {
			http.Error(w, "This reward was created outside Streamdesk; recreate it here to manage it", 403)
			return
		}
		if _, changes := body["is_enabled"]; changes {
			all, e := a.getRewards(r.Context(), false)
			if e != nil {
				http.Error(w, "Cannot verify reward availability", 502)
				return
			}
			a.mu.Lock()
			automatic := a.groupedRewardLocked(id)
			ready := a.rewardCopyReadyLocked(id, all)
			a.mu.Unlock()
			if automatic {
				http.Error(w, "Availability is controlled by a game group; turn off its automation for manual control", 409)
				return
			}
			if body["is_enabled"] == true && !ready {
				http.Error(w, "Disable the original reward in Twitch before enabling its replacement", 409)
				return
			}
		}
		path += "&id=" + url.QueryEscape(id)
	}
	var out rewardResponse
	if err := a.helix(r.Context(), r.Method, path, body, &out); err != nil {
		http.Error(w, "Twitch could not confirm the change. Reload rewards before retrying. "+err.Error(), 502)
		return
	}
	if len(out.Data) != 1 || out.Data[0].ID == "" {
		http.Error(w, "Twitch returned an unexpected reward response; reload rewards before retrying", 502)
		return
	}
	out.Data[0].Manageable = true
	respond(w, out.Data[0])
}

func copyRewardBody(reward TwitchReward, title string) map[string]any {
	body := map[string]any{"title": title, "cost": reward.Cost, "prompt": reward.Prompt, "is_enabled": false, "is_user_input_required": reward.Input, "should_redemptions_skip_request_queue": reward.SkipQueue, "is_max_per_stream_enabled": reward.MaxStream.Enabled, "is_max_per_user_per_stream_enabled": reward.MaxUser.Enabled, "is_global_cooldown_enabled": reward.Cooldown.Enabled}
	if reward.Color != "" {
		body["background_color"] = reward.Color
	}
	if reward.MaxStream.Enabled {
		body["max_per_stream"] = reward.MaxStream.Max
	}
	if reward.MaxUser.Enabled {
		body["max_per_user_per_stream"] = reward.MaxUser.Max
	}
	if reward.Cooldown.Enabled {
		body["global_cooldown_seconds"] = reward.Cooldown.Seconds
	}
	return body
}
func (a *App) saveRewardCopiesLocked() error {
	return writeJSON(filepath.Join(a.dir, "reward-copies.json"), a.rewardCopies)
}
func (a *App) finishRewardCopyLocked(source string) error {
	copy := a.rewardCopies[source]
	if copy.Complete || copy.TargetID == "" {
		return nil
	}
	if copy.Rule != nil {
		found := false
		for _, rule := range a.settings.Rewards {
			if rule.ID == copy.TargetID {
				found = true
			}
		}
		if !found {
			old := a.settings.Rewards
			rule := *copy.Rule
			rule.ID = copy.TargetID
			rule.Title = copy.Title
			a.settings.Rewards = append(append([]RewardRule{}, old...), rule)
			if err := a.saveLocked(); err != nil {
				a.settings.Rewards = old
				return err
			}
		}
	}
	copy.Complete = true
	a.rewardCopies[source] = copy
	if err := a.saveRewardCopiesLocked(); err != nil {
		copy.Complete = false
		a.rewardCopies[source] = copy
		return err
	}
	a.broadcastLocked("settings", a.settings)
	a.broadcastLocked("checkins", a.checkinSnapshotLocked())
	return nil
}
func (a *App) loadRewardCopies() error {
	a.rewardCopies = map[string]RewardCopy{}
	b, err := os.ReadFile(filepath.Join(a.dir, "reward-copies.json"))
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if json.Unmarshal(b, &a.rewardCopies) != nil || a.rewardCopies == nil {
		return errors.New("invalid reward copies file")
	}
	for source := range a.rewardCopies {
		if err := a.finishRewardCopyLocked(source); err != nil {
			return err
		}
	}
	return nil
}
func (a *App) rewardCounterIDLocked(id string) string {
	for _, copy := range a.rewardCopies {
		if copy.TargetID == id && copy.CounterID != "" {
			return copy.CounterID
		}
	}
	return id
}
func (a *App) checkinSnapshotLocked() map[string]map[string]ViewerCheckins {
	result := map[string]map[string]ViewerCheckins{}
	for id, counts := range a.checkins.Viewers {
		result[id] = counts
	}
	for _, copy := range a.rewardCopies {
		if copy.TargetID != "" {
			result[copy.TargetID] = a.checkins.Viewers[copy.CounterID]
		}
	}
	return result
}
func (a *App) copyReward(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ID string `json:"id"`
	}
	if !decode(w, r, &in) {
		return
	}
	a.rewardMu.Lock()
	defer a.rewardMu.Unlock()
	all, err := a.getRewards(r.Context(), false)
	if err != nil {
		http.Error(w, err.Error(), 502)
		return
	}
	managed, err := a.getRewards(r.Context(), true)
	if err != nil {
		http.Error(w, err.Error(), 502)
		return
	}
	var source *TwitchReward
	for i := range all {
		if all[i].ID == in.ID {
			source = &all[i]
		}
	}
	if source == nil {
		http.Error(w, "Source reward not found", 404)
		return
	}
	for _, reward := range managed {
		if reward.ID == in.ID {
			http.Error(w, "Streamdesk already manages this reward", 409)
			return
		}
	}
	a.mu.Lock()
	copy, exists := a.rewardCopies[in.ID]
	if !exists {
		title := []rune(source.Title)
		if len(title) > 32 {
			title = title[:32]
		}
		name := string(title) + " (Streamdesk)"
		for _, reward := range all {
			if strings.EqualFold(reward.Title, name) {
				a.mu.Unlock()
				http.Error(w, "A reward already uses the replacement title; rename it in Twitch before copying", 409)
				return
			}
		}
		copy = RewardCopy{Title: name, CounterID: a.rewardCounterIDLocked(in.ID)}
		for _, rule := range a.settings.Rewards {
			if rule.ID == in.ID {
				v := rule
				copy.Rule = &v
				break
			}
		}
		a.rewardCopies[in.ID] = copy
		if err := a.saveRewardCopiesLocked(); err != nil {
			delete(a.rewardCopies, in.ID)
			a.mu.Unlock()
			http.Error(w, "Cannot save reward copy plan", 500)
			return
		}
	}
	a.mu.Unlock()
	// Recover a successful create whose HTTP response or local save was lost.
	var target *TwitchReward
	for i := range managed {
		if (copy.TargetID != "" && managed[i].ID == copy.TargetID) || (copy.TargetID == "" && managed[i].Title == copy.Title) {
			target = &managed[i]
			break
		}
	}
	if target == nil && copy.TargetID != "" {
		http.Error(w, "The replacement reward no longer exists; no new reward was created", 409)
		return
	}
	if target == nil {
		var out rewardResponse
		if err := a.helix(r.Context(), "POST", a.rewardPath(), copyRewardBody(*source, copy.Title), &out); err != nil {
			http.Error(w, "Copy not confirmed. Reload and retry this copy to recover safely. "+err.Error(), 502)
			return
		}
		if len(out.Data) != 1 || out.Data[0].ID == "" {
			http.Error(w, "Copy response incomplete; retry this copy to recover", 502)
			return
		}
		target = &out.Data[0]
	}
	a.mu.Lock()
	copy.TargetID = target.ID
	a.rewardCopies[in.ID] = copy
	if err := a.saveRewardCopiesLocked(); err != nil {
		a.mu.Unlock()
		http.Error(w, "Replacement created disabled; retry this copy to finish saving its link", 500)
		return
	}
	if err := a.finishRewardCopyLocked(in.ID); err != nil {
		a.mu.Unlock()
		http.Error(w, "Replacement created disabled; retry this copy to finish its local settings", 500)
		return
	}
	a.mu.Unlock()
	target.Manageable = true
	target.CopiedFrom = in.ID
	respond(w, target)
}
