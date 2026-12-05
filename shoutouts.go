package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

type ShoutoutRequest struct {
	Login, ChannelID string
	At               time.Time
}
type ShoutoutState struct {
	NextAt   time.Time            `json:"nextAt"`
	Targets  map[string]time.Time `json:"targets"`
	Messages map[string]time.Time `json:"messages"`
}

var shoutoutLoginRE = regexp.MustCompile(`^[a-z0-9_]{1,25}$`)

func (a *App) loadShoutouts() error {
	a.shoutouts = ShoutoutState{Targets: map[string]time.Time{}, Messages: map[string]time.Time{}}
	b, err := os.ReadFile(filepath.Join(a.dir, "shoutouts.json"))
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if json.Unmarshal(b, &a.shoutouts) != nil {
		return errors.New("invalid shoutout state")
	}
	if a.shoutouts.Targets == nil {
		a.shoutouts.Targets = map[string]time.Time{}
	}
	if a.shoutouts.Messages == nil {
		a.shoutouts.Messages = map[string]time.Time{}
	}
	return nil
}
func (a *App) shoutoutReplyLocked(text string) {
	select {
	case a.chatQueue <- chatReply{Text: text, UserID: a.credentials.UserID}:
	default:
	}
}
func (a *App) queueShoutoutLocked(id string, e TwitchEvent) error {
	fields := strings.Fields(messageText(e.Message))
	a.cooldowns["!so"] = time.Now().Add(5 * time.Second)
	if len(fields) != 2 {
		a.shoutoutReplyLocked("Usage: !so username or !so @username (moderators only).")
		return nil
	}
	login := strings.ToLower(strings.TrimPrefix(fields[1], "@"))
	if !shoutoutLoginRE.MatchString(login) {
		a.shoutoutReplyLocked("Use a Twitch username: !so username or !so @username.")
		return nil
	}
	if len(a.shoutoutQueue) == cap(a.shoutoutQueue) {
		a.shoutoutReplyLocked("Shoutout queue is busy; try again shortly.")
		return nil
	}
	messageID := e.ChatMessageID
	if messageID == "" {
		messageID = id
	}
	if messageID == "" {
		return nil
	}
	receipt := e.BroadcasterID + ":" + messageID
	if _, ok := a.shoutouts.Messages[receipt]; ok {
		return nil
	}
	now := time.Now()
	for key, at := range a.shoutouts.Messages {
		if now.Sub(at) > 24*time.Hour {
			delete(a.shoutouts.Messages, key)
		}
	}
	a.shoutouts.Messages[receipt] = now
	if err := writeJSON(filepath.Join(a.dir, "shoutouts.json"), a.shoutouts); err != nil {
		delete(a.shoutouts.Messages, receipt)
		delete(a.cooldowns, "!so")
		return errors.New("cannot save shoutout receipt")
	}
	a.shoutoutQueue <- ShoutoutRequest{login, e.BroadcasterID, now}
	return nil
}
func (a *App) performShoutout(ctx context.Context, q ShoutoutRequest) string {
	if time.Since(q.At) > 30*time.Second {
		return "Shoutout request expired; please try again."
	}
	a.mu.Lock()
	valid := a.credentials.UserID == q.ChannelID && q.ChannelID == a.channelID && a.credentials.AccessToken != ""
	a.mu.Unlock()
	if !valid {
		return "Shoutout canceled: channel authorization changed."
	}
	bot, err := a.validateChatAuthorization(ctx)
	if err != nil || !hasScopes(bot, []string{"moderator:manage:shoutouts"}) {
		return "Reconnect " + a.botName() + " in Streamdesk to grant shoutout permissions."
	}
	token := func(ctx context.Context, force bool) (Credentials, error) { return a.roleToken(ctx, force, true) }
	var users struct {
		Data []struct {
			ID    string `json:"id"`
			Login string `json:"login"`
		} `json:"data"`
	}
	if err := a.helixToken(ctx, "GET", "users?login="+url.QueryEscape(q.Login), nil, &users, token); err != nil {
		return "Could not look up that Twitch user; try again later."
	}
	if len(users.Data) != 1 || !strings.EqualFold(users.Data[0].Login, q.Login) || users.Data[0].ID == "" {
		return "Twitch user @" + q.Login + " was not found."
	}
	target := users.Data[0].ID
	if target == q.ChannelID {
		return "Twitch does not allow a shoutout to your own channel."
	}
	a.mu.Lock()
	now := time.Now()
	next := a.shoutouts.NextAt
	if a.shoutouts.Targets[target].After(next) {
		next = a.shoutouts.Targets[target]
	}
	if next.After(now) {
		a.mu.Unlock()
		return fmt.Sprintf("Shoutout cooldown: try @%s again in %d seconds.", q.Login, int(time.Until(next).Seconds())+1)
	}
	// Reserve before the external mutation. Never retry an uncertain delivery.
	oldNext, oldTarget := a.shoutouts.NextAt, a.shoutouts.Targets[target]
	a.shoutouts.NextAt = now.Add(2 * time.Minute)
	a.shoutouts.Targets[target] = now.Add(time.Hour)
	if err := writeJSON(filepath.Join(a.dir, "shoutouts.json"), a.shoutouts); err != nil {
		a.shoutouts.NextAt = oldNext
		a.shoutouts.Targets[target] = oldTarget
		a.mu.Unlock()
		return "Could not save shoutout cooldown; nothing was sent."
	}
	a.mu.Unlock()
	path := "chat/shoutouts?" + url.Values{"from_broadcaster_id": {q.ChannelID}, "to_broadcaster_id": {target}, "moderator_id": {bot.UserID}}.Encode()
	err = a.helixToken(ctx, "POST", path, nil, nil, token)
	if err == nil {
		return ""
	} // Twitch displays its own native shoutout.
	var status apiError
	if errors.As(err, &status) {
		// A definite rejection did not send a shoutout. Keep a brief global guard
		// for Twitch rate limits; release this local target reservation.
		if status == 400 || status == 401 || status == 403 || status == 429 {
			a.mu.Lock()
			a.shoutouts.NextAt = oldNext
			a.shoutouts.Targets[target] = oldTarget
			if status == 429 {
				a.shoutouts.NextAt = time.Now().Add(2 * time.Minute)
			}
			writeJSON(filepath.Join(a.dir, "shoutouts.json"), a.shoutouts)
			a.mu.Unlock()
			switch status {
			case 400:
				return "Twitch rejected the shoutout. The channel must be live with viewers and the target must be eligible."
			case 401, 403:
				return a.botName() + " needs moderator status in this channel and moderator:manage:shoutouts permission."
			case 429:
				return "Twitch's shoutout cooldown is active: at least 2 minutes between shoutouts and 60 minutes for the same user."
			}
		}
	}
	return "Twitch did not confirm the shoutout. It will not be retried automatically; check chat before trying again."
}
func (a *App) runShoutouts(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case q := <-a.shoutoutQueue:
			c, cancel := context.WithTimeout(ctx, 20*time.Second)
			message := a.performShoutout(c, q)
			cancel()
			if message != "" {
				a.mu.Lock()
				if a.credentials.UserID == q.ChannelID {
					a.shoutoutReplyLocked(message)
				}
				a.mu.Unlock()
			}
		}
	}
}
