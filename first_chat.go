package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

type FirstChatRule struct {
	Login          string    `json:"login"`
	Enabled        bool      `json:"enabled"`
	MessageEnabled bool      `json:"messageEnabled"`
	Message        string    `json:"message"`
	Alert          AlertRule `json:"alert"`
}

type FirstChatState struct {
	Streams  map[string]map[string]bool `json:"streams"`
	Messages map[string]bool            `json:"messages"`
}

var firstChatLoginRE = regexp.MustCompile(`^[a-zA-Z0-9_]{1,25}$`)

func validateFirstChats(rules []FirstChatRule) error {
	if len(rules) > 100 {
		return errors.New("maximum 100 first-chat users")
	}
	seen := map[string]bool{}
	for _, r := range rules {
		login := strings.ToLower(r.Login)
		if !firstChatLoginRE.MatchString(login) || seen[login] {
			return errors.New("first-chat users need unique Twitch usernames, without @")
		}
		seen[login] = true
		if len(r.Message) > 400 || (r.MessageEnabled && strings.TrimSpace(r.Message) == "") {
			return errors.New("first-chat messages must be 1–400 characters when enabled")
		}
		if err := validateRule(r.Alert); err != nil {
			return err
		}
	}
	return nil
}

func (a *App) loadFirstChats() error {
	a.firstChats = FirstChatState{Streams: map[string]map[string]bool{}, Messages: map[string]bool{}}
	b, err := os.ReadFile(filepath.Join(a.dir, "first-chats.json"))
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if json.Unmarshal(b, &a.firstChats) != nil || a.firstChats.Streams == nil || a.firstChats.Messages == nil {
		return errors.New("invalid first-chat history")
	}
	for _, users := range a.firstChats.Streams {
		if users == nil {
			return errors.New("invalid first-chat stream history")
		}
	}
	return nil
}

func (a *App) matchingFirstChatLocked(e TwitchEvent) (FirstChatRule, bool) {
	if e.BroadcasterID == "" || e.BroadcasterID != a.credentials.UserID || e.ChatterID == "" || e.ChatterID == a.botID || (e.SourceBroadcasterID != "" && e.SourceBroadcasterID != e.BroadcasterID) {
		return FirstChatRule{}, false
	}
	for _, r := range a.settings.FirstChats {
		if r.Enabled && strings.EqualFold(r.Login, e.ChatterLogin) {
			return r, true
		}
	}
	return FirstChatRule{}, false
}

func (a *App) greetFirstChatLocked(id string, e TwitchEvent) error {
	r, ok := a.matchingFirstChatLocked(e)
	if !ok || !a.commandCounts.Live {
		return nil
	}
	if a.streamChecked.IsZero() || a.streamError != "" || a.commandCounts.StreamID == "" {
		return errors.New("cannot verify stream for first-chat greeting")
	}
	stream := a.commandCounts.StreamID
	messageID := e.ChatMessageID
	if messageID == "" {
		messageID = id
	}
	if messageID == "" {
		return errors.New("first-chat greeting requires a message ID")
	}
	receipt := e.BroadcasterID + ":" + messageID
	if a.firstChats.Streams[stream][e.ChatterID] || a.firstChats.Messages[receipt] {
		return nil
	}
	if r.MessageEnabled && len(a.chatQueue) == cap(a.chatQueue) {
		return errors.New("first-chat reply queue is full")
	}
	users, exists := a.firstChats.Streams[stream]
	if !exists {
		users = map[string]bool{}
		a.firstChats.Streams[stream] = users
	}
	users[e.ChatterID] = true
	a.firstChats.Messages[receipt] = true
	if err := writeJSON(filepath.Join(a.dir, "first-chats.json"), a.firstChats); err != nil {
		delete(users, e.ChatterID)
		delete(a.firstChats.Messages, receipt)
		if !exists {
			delete(a.firstChats.Streams, stream)
		}
		return errors.New("cannot save first-chat greeting")
	}
	user := e.ChatterName
	if user == "" {
		user = e.ChatterLogin
	}
	values := map[string]string{"user": user, "channel": a.credentials.Login}
	if r.MessageEnabled {
		a.chatQueue <- chatReply{Text: renderTemplate(r.Message, values), UserID: a.credentials.UserID}
	}
	a.firstChatAlertLocked(r, user, false)
	return nil
}

func (a *App) firstChatAlertLocked(r FirstChatRule, user string, test bool) {
	if !r.Enabled || !r.Alert.Enabled || !a.settings.Enabled {
		return
	}
	alert := r.Alert
	message := renderTemplate(alert.Template, map[string]string{"user": user, "channel": a.credentials.Login})
	// A fresh ID keeps a command alert from the same chat message independently visible.
	a.publishAlertLocked(Alert{ID: randomID(), Kind: "firstchat", User: user, Message: message, Color: alert.Color, Duration: alert.Duration, At: time.Now(), Test: test, Media: resolveMedia(alert.Media), Speech: speechForAlert(alert.TTS, message, ""), HideNotification: alert.HideNotification})
}
