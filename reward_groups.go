package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type RewardGroup struct {
	ID        string   `json:"id"`
	GameID    string   `json:"gameId"`
	GameName  string   `json:"gameName"`
	RewardIDs []string `json:"rewardIds"`
	Automatic bool     `json:"automatic"`
}
type RewardGroupStatus struct {
	GameID    string    `json:"gameId"`
	GameName  string    `json:"gameName"`
	UpdatedAt time.Time `json:"updatedAt"`
	Error     string    `json:"error,omitempty"`
}

func (a *App) loadRewardGroups() error {
	a.rewardGroups = []RewardGroup{}
	b, err := os.ReadFile(filepath.Join(a.dir, "reward-groups.json"))
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if json.Unmarshal(b, &a.rewardGroups) != nil {
		return errors.New("invalid reward groups file")
	}
	return nil
}
func (a *App) wakeRewardGroupsLocked() {
	select {
	case a.rewardGroupWake <- struct{}{}:
	default:
	}
}
func (a *App) groupedRewardLocked(id string) bool {
	for _, group := range a.rewardGroups {
		if group.Automatic {
			for _, member := range group.RewardIDs {
				if member == id {
					return true
				}
			}
		}
	}
	return false
}
func (a *App) rewardCopyReadyLocked(id string, all []TwitchReward) bool {
	for source, copy := range a.rewardCopies {
		if copy.TargetID != id {
			continue
		}
		if !copy.Complete {
			return false
		}
		for _, reward := range all {
			if reward.ID == source && reward.Enabled {
				return false
			}
		}
	}
	return true
}
func (a *App) searchCategories(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.URL.Query().Get("query"))
	if q == "" || len(q) > 100 {
		http.Error(w, "Enter a game/category name", 400)
		return
	}
	var out struct {
		Data []struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"data"`
	}
	if err := a.helixToken(r.Context(), "GET", "search/categories?first=20&query="+url.QueryEscape(q), nil, &out, a.applicationToken); err != nil {
		http.Error(w, err.Error(), 502)
		return
	}
	respond(w, out)
}
func (a *App) getRewardGroups(w http.ResponseWriter, r *http.Request) {
	a.mu.Lock()
	defer a.mu.Unlock()
	respond(w, map[string]any{"groups": a.rewardGroups, "status": a.rewardGroupStatus})
}
func (a *App) saveRewardGroup(w http.ResponseWriter, r *http.Request) {
	var group RewardGroup
	if !decode(w, r, &group) {
		return
	}
	if group.GameID == "" || len(group.GameID) > 64 || len(group.RewardIDs) > 50 {
		http.Error(w, "Choose a category and up to 50 rewards", 400)
		return
	}
	a.rewardMu.Lock()
	defer a.rewardMu.Unlock()
	// Resolve the name from Twitch rather than trusting the supplied label.
	var games struct {
		Data []struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"data"`
	}
	if err := a.helixToken(r.Context(), "GET", "games?id="+url.QueryEscape(group.GameID), nil, &games, a.applicationToken); err != nil || len(games.Data) != 1 || games.Data[0].ID != group.GameID {
		http.Error(w, "Cannot verify the Twitch category", 400)
		return
	}
	group.GameName = games.Data[0].Name
	managed, err := a.getRewards(r.Context(), true)
	if err != nil {
		http.Error(w, err.Error(), 502)
		return
	}
	ids := map[string]bool{}
	for _, reward := range managed {
		ids[reward.ID] = true
	}
	seen := map[string]bool{}
	for _, id := range group.RewardIDs {
		if !ids[id] || seen[id] {
			http.Error(w, "Groups require unique rewards managed by Streamdesk", 400)
			return
		}
		seen[id] = true
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	next := append([]RewardGroup{}, a.rewardGroups...)
	if group.ID == "" {
		group.ID = randomID()
		if len(next) >= 50 {
			http.Error(w, "Maximum 50 groups", 400)
			return
		}
		next = append(next, group)
	} else {
		found := false
		for i, g := range next {
			if g.ID == group.ID {
				next[i] = group
				found = true
			}
		}
		if !found {
			http.Error(w, "Group not found", 404)
			return
		}
	}
	if err := writeJSON(filepath.Join(a.dir, "reward-groups.json"), next); err != nil {
		http.Error(w, "Cannot save reward groups", 500)
		return
	}
	a.rewardGroups = next
	a.wakeRewardGroupsLocked()
	respond(w, group)
}
func (a *App) deleteRewardGroup(w http.ResponseWriter, r *http.Request) {
	a.rewardMu.Lock()
	defer a.rewardMu.Unlock()
	a.mu.Lock()
	defer a.mu.Unlock()
	next := []RewardGroup{}
	found := false
	for _, g := range a.rewardGroups {
		if g.ID == r.PathValue("id") {
			found = true
		} else {
			next = append(next, g)
		}
	}
	if !found {
		http.Error(w, "Group not found", 404)
		return
	}
	if err := writeJSON(filepath.Join(a.dir, "reward-groups.json"), next); err != nil {
		http.Error(w, "Cannot save reward groups", 500)
		return
	}
	a.rewardGroups = next
	a.wakeRewardGroupsLocked()
	respond(w, map[string]bool{"ok": true})
}
func rewardGroupDesired(groups []RewardGroup, gameID string) map[string]bool {
	desired := map[string]bool{}
	for _, g := range groups {
		if !g.Automatic {
			continue
		}
		for _, id := range g.RewardIDs {
			desired[id] = desired[id] || g.GameID == gameID
		}
	}
	return desired
}
func (a *App) reconcileRewardGroups(ctx context.Context) (err error) {
	a.rewardMu.Lock()
	defer a.rewardMu.Unlock()
	a.mu.Lock()
	groups := append([]RewardGroup{}, a.rewardGroups...)
	eventAt := a.rewardCategoryAt
	category := a.rewardCategory
	a.mu.Unlock()
	if len(groups) == 0 {
		return nil
	}
	defer func() {
		a.mu.Lock()
		defer a.mu.Unlock()
		a.rewardGroupStatus.UpdatedAt = time.Now()
		a.rewardGroupStatus.Error = ""
		if err != nil {
			a.rewardGroupStatus.Error = err.Error()
		}
		a.broadcastLocked("rewardGroups", a.rewardGroupStatus)
	}()
	if eventAt.IsZero() || time.Since(eventAt) > 30*time.Second {
		var out struct {
			Data []struct {
				ID       string `json:"broadcaster_id"`
				GameID   string `json:"game_id"`
				GameName string `json:"game_name"`
			} `json:"data"`
		}
		if err = a.helixToken(ctx, "GET", "channels?broadcaster_id="+url.QueryEscape(a.channelID), nil, &out, a.applicationToken); err != nil {
			return errors.New("Cannot verify Twitch category; reward availability left unchanged")
		}
		if len(out.Data) != 1 || out.Data[0].ID != a.channelID {
			return errors.New("Unexpected channel response; reward availability left unchanged")
		}
		category = RewardGroupStatus{GameID: out.Data[0].GameID, GameName: out.Data[0].GameName}
	}
	managed, err := a.getRewards(ctx, true)
	if err != nil {
		return errors.New("Cannot verify manageable rewards; retrying")
	}
	all, err := a.getRewards(ctx, false)
	if err != nil {
		return errors.New("Cannot verify original reward availability; retrying")
	}
	desired := rewardGroupDesired(groups, category.GameID)
	a.mu.Lock()
	a.rewardGroupStatus.GameID = category.GameID
	a.rewardGroupStatus.GameName = category.GameName
	a.mu.Unlock()
	missing := map[string]bool{}
	for id := range desired {
		missing[id] = true
	}
	// Disable nonmatching groups before enabling the matching group.
	for _, enable := range []bool{false, true} {
		for _, reward := range managed {
			want, grouped := desired[reward.ID]
			if !grouped {
				continue
			}
			delete(missing, reward.ID)
			if want != enable {
				continue
			}
			a.mu.Lock()
			// A category notification supersedes an in-flight refresh.
			stale := a.rewardCategoryAt.After(eventAt)
			ready := a.rewardCopyReadyLocked(reward.ID, all)
			a.mu.Unlock()
			if stale {
				return nil
			}
			if want && !ready {
				err = errors.New("Disable the original reward in Twitch before its replacement can be enabled")
				continue
			}
			if reward.Enabled == want {
				continue
			}
			var out rewardResponse
			if e := a.helix(ctx, "PATCH", a.rewardPath()+"&id="+url.QueryEscape(reward.ID), map[string]bool{"is_enabled": want}, &out); e != nil {
				return errors.New("Twitch reward availability update failed; retrying")
			}
			if len(out.Data) != 1 || out.Data[0].ID != reward.ID || out.Data[0].Enabled != want {
				return errors.New("Twitch did not confirm reward availability; retrying")
			}
		}
	}
	if len(missing) > 0 {
		return errors.New("A grouped reward is no longer manageable; edit its group")
	}
	return err
}
func (a *App) runRewardGroups(ctx context.Context) {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	for {
		a.reconcileRewardGroups(ctx)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		case <-a.rewardGroupWake:
		}
	}
}
