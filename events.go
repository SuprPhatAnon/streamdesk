package main

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

type TwitchEvent struct {
	NoticeType          string              `json:"notice_type"`
	Sub                 *SubscriptionNotice `json:"sub"`
	Resub               *SubscriptionNotice `json:"resub"`
	Prime               *bool               `json:"-"`
	FromBroadcasterID   string              `json:"from_broadcaster_user_id"`
	FromBroadcasterName string              `json:"from_broadcaster_user_name"`
	ToBroadcasterID     string              `json:"to_broadcaster_user_id"`
	Viewers             int                 `json:"viewers"`
	CategoryID          string              `json:"category_id"`
	CategoryName        string              `json:"category_name"`
	TargetUserID        string              `json:"target_user_id"`
	ChatMessageID       string              `json:"message_id"`
	RedemptionID        string              `json:"id"`
	UserID              string              `json:"user_id"`
	UserLogin           string              `json:"user_login"`
	RedemptionStatus    string              `json:"status"`
	BroadcasterID       string              `json:"broadcaster_user_id"`
	User                string              `json:"user_name"`
	Anonymous           bool                `json:"is_anonymous"`
	Gift                bool                `json:"is_gift"`
	Bits                int                 `json:"bits"`
	Tier                string              `json:"tier"`
	Total               int                 `json:"total"`
	Months              int                 `json:"cumulative_months"`
	Input               string              `json:"user_input"`
	Reward              struct {
		ID    string `json:"id"`
		Title string `json:"title"`
		Cost  int    `json:"cost"`
	} `json:"reward"`
	Started             time.Time       `json:"started_at"`
	Duration            int             `json:"duration_seconds"`
	ChatterID           string          `json:"chatter_user_id"`
	ChatterName         string          `json:"chatter_user_name"`
	ChatterLogin        string          `json:"chatter_user_login"`
	SourceBroadcasterID string          `json:"source_broadcaster_user_id"`
	Message             json.RawMessage `json:"message"`
	Badges              []struct {
		SetID string `json:"set_id"`
	} `json:"badges"`
}
type chatReply struct {
	AdWarning *AdWarning
	Text      string
	UserID    string
}

func messageText(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var m struct {
		Text string `json:"text"`
	}
	json.Unmarshal(raw, &m)
	return m.Text
}
func renderTemplate(t string, v map[string]string) string {
	// One pass: placeholders inside user-supplied text are never expanded again.
	return regexpPlaceholder.ReplaceAllStringFunc(t, func(k string) string {
		if s, ok := v[k[1:len(k)-1]]; ok {
			return s
		}
		return k
	})
}
func (a *App) processEvent(id, kind string, e TwitchEvent, test bool) (err error) {
	if kind == "channel.chat.message" && !test {
		a.mu.Lock()
		c, ok := a.matchingChatCommandLocked(e)
		_, greet := a.matchingFirstChatLocked(e)
		gardenSync := a.gardenChatEligible(e) && a.credentials.ClientID != "" && (a.streamChecked.IsZero() || time.Since(a.streamChecked) > 30*time.Second || !a.commandCounts.Live)
		fields := strings.Fields(messageText(e.Message))
		gameModerator := e.ChatterID == a.channelID
		for _, badge := range e.Badges {
			if badge.SetID == "moderator" {
				gameModerator = true
			}
		}
		gameSync := gameModerator && len(fields) > 0 && strings.EqualFold(fields[0], "!startgame") && e.BroadcasterID == a.channelID && e.ChatterID != a.botID && a.credentials.ClientID != "" && (e.SourceBroadcasterID == "" || e.SourceBroadcasterID == a.channelID)
		a.mu.Unlock()
		if (ok && c.Counters) || greet || gardenSync || gameSync {
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			err = a.syncCurrentStream(ctx)
			cancel()
			if err != nil && ((ok && c.Counters) || greet || gameSync) {
				return err
			}
			err = nil
		}
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	defer func() {
		if err != nil {
			delete(a.seen, id)
		}
	}()
	now := time.Now()
	for k, t := range a.seen {
		if now.Sub(t) > 15*time.Minute {
			delete(a.seen, k)
		}
	}
	if id != "" {
		if _, ok := a.seen[id]; ok {
			return nil
		}
		a.seen[id] = now
	}
	if kind == "channel.raid" {
		if !test && (e.ToBroadcasterID != a.credentials.UserID || e.FromBroadcasterID == "" || e.FromBroadcasterID == e.ToBroadcasterID || e.Viewers < 0) {
			return nil
		}
		e.BroadcasterID, e.User, e.Total = e.ToBroadcasterID, e.FromBroadcasterName, e.Viewers
	}
	if !test && (e.BroadcasterID == "" || e.BroadcasterID != a.credentials.UserID) {
		return nil
	}
	// Chat notifications are the sole source for new-sub/resub alerts: their
	// Prime flag distinguishes Prime from paid Tier 1 without double alerting.
	if !test && (kind == "channel.subscribe" || kind == "channel.subscription.message") {
		return nil
	}
	if kind == "channel.chat.notification" {
		if e.SourceBroadcasterID != "" && e.SourceBroadcasterID != e.BroadcasterID {
			return nil
		}
		var notice *SubscriptionNotice
		switch e.NoticeType {
		case "sub":
			notice = e.Sub
			kind = "channel.subscribe"
		case "resub":
			notice = e.Resub
			kind = "channel.subscription.message"
		default:
			return nil
		}
		if notice == nil || (notice.Tier != "1000" && notice.Tier != "2000" && notice.Tier != "3000") || (notice.Prime != nil && *notice.Prime && notice.Tier != "1000") {
			return nil
		}
		e.User, e.UserID, e.Tier, e.Prime, e.Gift, e.Months = e.ChatterName, e.ChatterID, notice.Tier, notice.Prime, notice.Gift, notice.Months
	}
	if strings.HasPrefix(kind, "channel.prediction.") {
		if !test {
			select {
			case a.predictionWake <- struct{}{}:
			default:
			}
		}
		return nil
	}
	if kind == "channel.update" {
		if !test {
			a.rewardCategory = RewardGroupStatus{GameID: e.CategoryID, GameName: e.CategoryName}
			a.rewardCategoryAt = now
			a.wakeRewardGroupsLocked()
		}
		return nil
	}
	if kind == "stream.online" || kind == "stream.offline" {
		if test {
			return nil
		}
		a.gardenActive = map[string]time.Time{}
		a.streamChecked = time.Time{}
		a.broadcastLocked("garden", GardenView{Plants: []GardenPlant{}, ExpiresAt: now})
		return a.observeChatModeLocked(kind == "stream.online", true, now)
	}
	if !test && (kind == "channel.chat.clear" || kind == "channel.chat.message_delete" || kind == "channel.chat.clear_user_messages") {
		a.moderateChatLocked(kind, e)
		return nil
	}
	if !test && kind == "channel.channel_points_custom_reward_redemption.update" {
		a.captureRedemptionLocked(e)
		return nil
	}
	if kind == "channel.chat.message" {
		if test {
			return nil
		}
		a.captureChatLocked(id, e)
		if err := a.captureGardenLocked(e, now); err != nil {
			return err
		}
		if handled, err := a.numberGameChatLocked(id, e, now); handled {
			return err
		}
		if handled, err := a.gardenCommandLocked(id, e, now); handled {
			return err
		}
		if err := a.greetFirstChatLocked(id, e); err != nil {
			return err
		}
		if c, ok := a.matchingChatCommandLocked(e); ok {
			return a.queueCommandLocked(id, e, c)
		}
		return nil
	}

	if !test {
		if err := a.gardenRoleEventLocked(kind, e, now); err != nil {
			return err
		}
	}

	if kind == "channel.ad_break.begin" {
		if e.Duration < 1 || e.Duration > 3600 || e.Started.IsZero() {
			return nil
		}
		end := e.Started.Add(time.Duration(e.Duration) * time.Second)
		if !end.After(now) || (!test && a.ad.EndsAt.After(end) && !a.ad.Test) {
			return nil
		}
		if !test {
			oldAds := a.ads
			a.ads.ActiveStarted = e.Started
			a.ads.ActiveUntil = end
			a.ads.AvailableAt = e.Started.Add(8 * time.Minute)
			a.ads.UpdatedAt = now
			if err := writeJSON(filepath.Join(a.dir, "live-ads.json"), a.ads); err != nil {
				a.ads = oldAds
				return err
			}
			a.broadcastLocked("ads", a.ads)
		}
		old := a.ad
		a.ad = Ad{end, e.Duration, test}
		if a.saveLocked() != nil {
			a.ad = old
			return nil
		}
		a.broadcastLocked("ad", a.ad)
		return nil
	}
	types := map[string]string{"channel.raid": "raid", "channel.follow": "follow", "channel.cheer": "bits", "channel.subscribe": "subscription", "channel.subscription.gift": "gift", "channel.subscription.message": "resub", "channel.channel_points_custom_reward_redemption.add": "redeem"}
	key, ok := types[kind]
	if !ok {
		return nil
	}
	// Gift batches have their own alert; skip individual gift subscription events.
	if key == "subscription" && e.Gift {
		return nil
	}
	r := a.settings.Rules[key]
	if key == "subscription" || key == "resub" {
		r = selectSubscriptionRule(a.settings, key, e)
	}
	if key == "bits" {
		r = selectBitsRule(a.settings, e.Bits)
	}
	checkinPunch := 0
	if key == "redeem" {
		for _, reward := range a.settings.Rewards {
			if reward.ID == e.Reward.ID {
				r = reward.AlertRule
				if reward.Checkin && !test {
					counted, saveErr := a.recordCheckinLocked(e, reward)
					if saveErr != nil {
						return saveErr
					}
					if !counted {
						return nil
					}
				}
				if reward.Checkin {
					checkinPunch = 1 // Previews start a card without changing saved counts.
					if !test {
						count := a.checkins.Viewers[a.rewardCounterIDLocked(e.Reward.ID)][e.UserID].Count
						checkinPunch = int((count-1)%10) + 1
					}
				}
				break
			}
		}
	}
	if key == "redeem" && !test {
		a.captureRedemptionLocked(e)
	}
	if !a.settings.Enabled || !r.Enabled || (key == "bits" && e.Bits < r.MinBits) {
		return nil
	}
	user := e.User
	if e.Anonymous || user == "" {
		user = "Anonymous"
	}
	tier := map[string]string{"1000": "Tier 1", "2000": "Tier 2", "3000": "Tier 3"}[e.Tier]
	if e.Prime != nil && *e.Prime {
		tier = "Prime"
	} else if (key == "subscription" || key == "resub") && e.Tier == "1000" && e.Prime == nil && !e.Gift {
		tier = "Tier 1 / Prime"
	}
	if tier == "" {
		tier = "Tier 1"
	}
	v := map[string]string{"user": user, "bits": strconv.Itoa(e.Bits), "tier": tier, "count": strconv.Itoa(e.Total), "months": strconv.Itoa(e.Months), "reward": e.Reward.Title}
	detail := strings.TrimSpace(e.Input)
	if detail == "" {
		detail = strings.TrimSpace(messageText(e.Message))
	}
	if len([]rune(detail)) > 240 {
		detail = string([]rune(detail)[:240])
	}
	alert := Alert{Speech: speechForAlert(r.TTS, renderTemplate(r.Template, v), detail), ID: id, Kind: key, User: user, Message: renderTemplate(r.Template, v), Detail: detail, Color: r.Color, Duration: r.Duration, At: now, Test: test, Media: resolveMedia(r.Media)}
	alert.CheckinPunch = checkinPunch
	alert.HideNotification = r.HideNotification
	a.publishAlertLocked(alert)
	a.channelEmoteBurstLocked(eventEmoteStyle(bounceConfig(a.settings.EmoteBounce), key))
	return nil
}

func (a *App) publishAlertLocked(alert Alert) {
	a.history = append(a.history, alert)
	if len(a.history) > 50 {
		a.history = a.history[len(a.history)-50:]
	}
	a.broadcastLocked("alert", alert)
}
func testEvent(kind string) (string, TwitchEvent, error) {
	e := TwitchEvent{User: "SampleViewer", Bits: 250, Tier: "1000", Total: 5, Months: 12, Started: time.Now(), Duration: 30, FromBroadcasterName: "SampleStreamer", Viewers: 42}
	prime := false
	e.Prime = &prime
	e.Reward.ID = "preview-reward"
	e.Reward.Title = "Hydrate"
	m := map[string]string{"raid": "channel.raid", "follow": "channel.follow", "bits": "channel.cheer", "subscription": "channel.subscribe", "gift": "channel.subscription.gift", "resub": "channel.subscription.message", "redeem": "channel.channel_points_custom_reward_redemption.add", "ad": "channel.ad_break.begin"}
	t, ok := m[kind]
	if !ok {
		return "", e, fmt.Errorf("unknown preview type")
	}
	return t, e, nil
}
