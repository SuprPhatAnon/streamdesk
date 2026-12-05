package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
)

const defaultCheckinReply = "{user}, check-in #{checkins}! Welcome in!"

type ViewerCheckins struct {
	Name  string `json:"name"`
	Count uint64 `json:"count"`
}
type CheckinState struct {
	Viewers     map[string]map[string]ViewerCheckins `json:"viewers"`
	Redemptions map[string]bool                      `json:"redemptions"`
}

func (a *App) loadCheckins() error {
	a.checkins = CheckinState{Viewers: map[string]map[string]ViewerCheckins{}, Redemptions: map[string]bool{}}
	b, err := os.ReadFile(filepath.Join(a.dir, "checkins.json"))
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if json.Unmarshal(b, &a.checkins) != nil || a.checkins.Viewers == nil || a.checkins.Redemptions == nil {
		return errors.New("invalid check-in counters file")
	}
	return nil
}

// Commit the count and redemption receipt together before announcing anything.
// Receipts persist across restarts, including deliveries with different message IDs.
func (a *App) recordCheckinLocked(e TwitchEvent, rule RewardRule) (bool, error) {
	if e.RedemptionID == "" || e.UserID == "" {
		return false, errors.New("check-in redemption is missing its identity")
	}
	if e.RedemptionStatus == "canceled" {
		return false, nil
	}
	receipt := e.BroadcasterID + ":" + e.Reward.ID + ":" + e.RedemptionID
	if a.checkins.Redemptions[receipt] {
		return false, nil
	}
	counterID := a.rewardCounterIDLocked(e.Reward.ID)
	viewers, exists := a.checkins.Viewers[counterID]
	if viewers == nil {
		viewers = map[string]ViewerCheckins{}
		a.checkins.Viewers[counterID] = viewers
	}
	old, hadViewer := viewers[e.UserID]
	if old.Count == ^uint64(0) {
		return false, errors.New("check-in count is full")
	}
	next := ViewerCheckins{Name: e.User, Count: old.Count + 1}
	if next.Name == "" {
		next.Name = e.UserLogin
	}
	if next.Name == "" {
		next.Name = e.UserID
	}
	viewers[e.UserID] = next
	a.checkins.Redemptions[receipt] = true
	if err := writeJSON(filepath.Join(a.dir, "checkins.json"), a.checkins); err != nil {
		delete(a.checkins.Redemptions, receipt)
		if hadViewer {
			viewers[e.UserID] = old
		} else {
			delete(viewers, e.UserID)
		}
		if !exists {
			delete(a.checkins.Viewers, counterID)
		}
		return false, errors.New("cannot persist check-in count")
	}
	a.broadcastLocked("checkins", a.checkinSnapshotLocked())
	template := rule.CheckinReply
	if template == "" {
		template = defaultCheckinReply
	}
	reply := renderTemplate(template, map[string]string{"user": next.Name, "checkins": strconv.FormatUint(next.Count, 10), "reward": e.Reward.Title})
	select {
	case a.chatQueue <- chatReply{Text: reply, UserID: a.credentials.UserID}:
	default:
		a.status.Message = "Check-in saved, but the chat reply queue is full"
	}
	return true, nil
}
