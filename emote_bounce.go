package main

import (
	"errors"
	"math/rand/v2"
	"net/http"
	"regexp"
	"strings"
	"time"
)

type EmoteBounceConfig struct {
	Style    string            `json:"style,omitempty"`
	Events   map[string]string `json:"events,omitempty"`
	Burst    int               `json:"burst,omitempty"`
	Enabled  bool              `json:"enabled"`
	Size     int               `json:"size"`
	Duration int               `json:"duration"`
	Max      int               `json:"max"`
	Speed    int               `json:"speed"`
}

func bounceConfig(c *EmoteBounceConfig) EmoteBounceConfig {
	if c == nil {
		return EmoteBounceConfig{Enabled: true, Size: 64, Duration: 8, Max: 80, Speed: 900, Style: "mix", Burst: 48}
	}
	s := *c
	if s.Style == "" {
		s.Style = "mix"
	}
	if s.Burst == 0 {
		s.Burst = 48
	}
	return s
}
func validateBounce(c *EmoteBounceConfig) error {
	s := bounceConfig(c)
	if s.Size < 24 || s.Size > 128 || s.Duration < 2 || s.Duration > 20 || s.Max < 1 || s.Max > 200 || s.Speed < 40 || s.Speed > 2400 {
		return errors.New("emote bounce needs size 24–128px, lifetime 2–20s, limit 1–200, and speed 40–2400px/s")
	}
	if !validEmoteStyle(s.Style) || s.Burst < 1 || s.Burst > 200 {
		return errors.New("invalid emote style or burst count (1–200)")
	}
	for key, style := range s.Events {
		switch key {
		case "follow", "subscription", "resub", "gift", "bits", "raid", "redeem":
		default:
			return errors.New("unknown emote event")
		}
		if style != "off" && !validEmoteStyle(style) {
			return errors.New("invalid event emote style")
		}
	}
	return nil
}
func validEmoteStyle(s string) bool {
	switch s {
	case "bounce", "explosion", "rain", "fountain", "spiral", "mix":
		return true
	}
	return false
}
func eventEmoteStyle(c EmoteBounceConfig, key string) string {
	if c.Events != nil {
		if style, ok := c.Events[key]; ok {
			return style
		}
	}
	return "explosion"
}

var bounceURL = regexp.MustCompile(`^https://(static-cdn\.jtvnw\.net/emoticons/v2/[A-Za-z0-9_-]{1,64}/(static|animated)/dark/2\.0|cdn\.betterttv\.net/emote/[A-Za-z0-9_-]{1,64}/2x|cdn\.7tv\.app/emote/[A-Za-z0-9_-]{1,64}/2x\.webp)$`)

// Only resolved image URLs leave the server; no message text or viewer identity.
type EmoteBurst struct {
	Style string     `json:"style,omitempty"`
	Items [][]string `json:"items"`
	At    time.Time  `json:"at"`
}

func resolveBounce(entry ChatEntry, emotes map[string]ChatEmote) [][]string {
	items := [][]string{}
	lastAccepted := false
	add := func(url string, modifier bool) {
		if !bounceURL.MatchString(url) {
			lastAccepted = false
			return
		}
		if modifier {
			if lastAccepted && len(items) > 0 && len(items[len(items)-1]) < 4 {
				items[len(items)-1] = append(items[len(items)-1], url)
			}
			return
		}
		lastAccepted = len(items) < 8
		if lastAccepted {
			items = append(items, []string{url})
		}
	}
	parts := entry.Fragments
	if len(parts) == 0 {
		parts = []ChatFragment{{Text: entry.Text}}
	}
	for _, part := range parts {
		if part.URL != "" {
			// Count occurrences even when repeated native emotes share a fragment.
			// Empty text is used by the server-created preview.
			count := max(1, len(strings.Fields(part.Text)))
			for i := 0; i < min(count, 8); i++ {
				add(part.URL, false)
			}
			continue
		}
		for _, token := range strings.Fields(part.Text) {
			if e, ok := emotes[token]; ok {
				add(e.URL, e.ZeroWidth)
			}
		}
	}
	return items
}
func (a *App) bounceChatLocked(entry ChatEntry) {
	if !a.settings.Enabled || !bounceConfig(a.settings.EmoteBounce).Enabled {
		return
	}
	items := resolveBounce(entry, a.emotes)
	now := time.Now()
	if now.Sub(a.emoteBounceAt) >= time.Second {
		a.emoteBounceAt = now
		a.emoteBounceCount = 0
	}
	remaining := 20 - a.emoteBounceCount
	if remaining <= 0 || len(items) == 0 {
		return
	}
	if len(items) > remaining {
		items = items[:remaining]
	}
	a.emoteBounceCount += len(items)
	a.broadcastLocked("emoteBurst", EmoteBurst{Items: items, At: now, Style: bounceConfig(a.settings.EmoteBounce).Style})
}
func (a *App) previewEmoteBounce(w http.ResponseWriter, r *http.Request) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if !a.settings.Enabled || !bounceConfig(a.settings.EmoteBounce).Enabled {
		http.Error(w, "Enable alerts and bouncing emotes, then save before previewing", 409)
		return
	}
	style := r.URL.Query().Get("style")
	if style == "" {
		style = "bounce"
	}
	if !validEmoteStyle(style) {
		http.Error(w, "Unknown emote effect", 400)
		return
	}
	if !a.channelEmoteBurstLocked(style) {
		count := 1
		if style != "bounce" {
			c := bounceConfig(a.settings.EmoteBounce)
			count = min(c.Burst, c.Max)
		}
		items := make([][]string, count)
		for i := range items {
			items[i] = []string{"https://static-cdn.jtvnw.net/emoticons/v2/25/static/dark/2.0"}
		}
		a.broadcastLocked("emoteBurst", EmoteBurst{Style: style, Items: items, At: time.Now()})
	}
	respond(w, map[string]bool{"ok": true})
}

// Event bursts use only the channel catalog, never unrelated global emotes.
func (a *App) channelEmoteBurstLocked(style string) bool {
	c := bounceConfig(a.settings.EmoteBounce)
	if !a.settings.Enabled || !c.Enabled || !validEmoteStyle(style) {
		return false
	}
	pool := []string{}
	for _, e := range a.channelEmotes {
		if !e.ZeroWidth && bounceURL.MatchString(e.URL) {
			pool = append(pool, e.URL)
		}
	}
	if len(pool) == 0 {
		return false
	}
	items := make([][]string, min(c.Burst, c.Max))
	for i := range items {
		items[i] = []string{pool[rand.IntN(len(pool))]}
	}
	a.broadcastLocked("emoteBurst", EmoteBurst{Style: style, Items: items, At: time.Now()})
	return true
}
