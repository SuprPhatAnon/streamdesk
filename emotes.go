package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

type ChatEmote struct {
	Code      string `json:"code"`
	URL       string `json:"url"`
	Provider  string `json:"provider"`
	ZeroWidth bool   `json:"zeroWidth,omitempty"`
}
type emoteSource struct{ provider, scope, endpoint string }

var emoteID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)
var emotePath = regexp.MustCompile(`^/emote/[A-Za-z0-9_-]{1,64}$`)
var emoteCode = regexp.MustCompile(`^[^\s<>]{1,100}$`)
var emoteHTTP = &http.Client{Timeout: 12 * time.Second, CheckRedirect: func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse }}

func emoteJSON(ctx context.Context, client *http.Client, endpoint string, out any) (bool, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", endpoint, nil)
	if err != nil {
		return false, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return false, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == 404 {
		return false, nil
	}
	if resp.StatusCode != 200 {
		return false, errors.New("emote provider unavailable")
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, (4<<20)+1))
	if err != nil {
		return false, err
	}
	if len(b) > 4<<20 {
		return false, errors.New("emote response too large")
	}
	err = json.Unmarshal(b, out)
	return err == nil, err
}

func loadEmoteSource(ctx context.Context, client *http.Client, source emoteSource) ([]ChatEmote, error) {
	result := []ChatEmote{}
	if source.provider == "BTTV" {
		type item struct {
			ID, Code string
			Modifier bool
		}
		var items []item
		var found bool
		var err error
		if source.scope == "global" {
			found, err = emoteJSON(ctx, client, source.endpoint, &items)
		} else {
			var user struct{ ChannelEmotes, SharedEmotes []item }
			found, err = emoteJSON(ctx, client, source.endpoint, &user)
			items = append(user.ChannelEmotes, user.SharedEmotes...)
		}
		if err != nil {
			return nil, err
		}
		if !found && source.scope == "global" {
			return nil, errors.New("global emotes unavailable")
		}
		for _, e := range items {
			if emoteID.MatchString(e.ID) && emoteCode.MatchString(e.Code) {
				result = append(result, ChatEmote{e.Code, "https://cdn.betterttv.net/emote/" + e.ID + "/2x", "BTTV", e.Modifier})
			}
		}
		return result, nil
	}
	type item struct {
		Name string
		Data struct {
			Flags int
			Host  struct {
				URL   string
				Files []struct{ Name string }
			}
		}
	}
	var set struct{ Emotes []item }
	endpoint := source.endpoint
	if source.scope == "channel" {
		var user struct {
			EmoteSetID string `json:"emote_set_id"`
		}
		found, err := emoteJSON(ctx, client, endpoint, &user)
		if err != nil {
			return nil, err
		}
		if !found || user.EmoteSetID == "" {
			return result, nil
		}
		if !emoteID.MatchString(user.EmoteSetID) {
			return nil, errors.New("invalid emote set")
		}
		u, _ := url.Parse(endpoint)
		endpoint = u.Scheme + "://" + u.Host + "/v3/emote-sets/" + user.EmoteSetID
	}
	found, err := emoteJSON(ctx, client, endpoint, &set)
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, errors.New("emote set unavailable")
	}
	for _, e := range set.Emotes {
		host := e.Data.Host.URL
		if len(host) > 2 && host[:2] == "//" {
			host = "https:" + host
		}
		u, err := url.Parse(host)
		if err != nil || u.Scheme != "https" || u.Host != "cdn.7tv.app" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || !emoteCode.MatchString(e.Name) {
			continue
		}
		if !emotePath.MatchString(u.Path) {
			continue
		}
		for _, file := range e.Data.Host.Files {
			if file.Name == "2x.webp" {
				result = append(result, ChatEmote{e.Name, host + "/2x.webp", "7TV", e.Data.Flags&256 != 0})
				break
			}
		}
	}
	return result, nil
}

func mergeEmotes(sets [][]ChatEmote) map[string]ChatEmote {
	result := map[string]ChatEmote{}
	// Globals first, then channel aliases. 7TV wins within the same scope.
	for _, set := range sets {
		for _, emote := range set {
			result[emote.Code] = emote
		}
	}
	return result
}
func (a *App) runEmotes(ctx context.Context) {
	sources := []emoteSource{
		{"BTTV", "global", "https://api.betterttv.net/3/cached/emotes/global"},
		{"7TV", "global", "https://7tv.io/v3/emote-sets/global"},
		{"BTTV", "channel", "https://api.betterttv.net/3/cached/users/twitch/" + url.PathEscape(a.channelID)},
		{"7TV", "channel", "https://7tv.io/v3/users/twitch/" + url.PathEscape(a.channelID)},
	}
	sets := make([][]ChatEmote, len(sources))
	var native []ChatEmote
	for {
		for i, source := range sources {
			if ctx.Err() != nil {
				return
			}
			// Retain the last successful set during provider outages.
			if set, err := loadEmoteSource(ctx, emoteHTTP, source); err == nil {
				sets[i] = set
			}
		}
		if set, err := a.loadNativeChannelEmotes(ctx); err == nil {
			native = set
		}
		a.mu.Lock()
		a.channelEmotes = mergeEmotes([][]ChatEmote{sets[2], sets[3], native})
		a.emotes = mergeEmotes(append(append([][]ChatEmote{}, sets...), native))
		a.broadcastLocked("emotes", a.emotes)
		a.mu.Unlock()
		timer := time.NewTimer(15 * time.Minute)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
	}
}

// Preserve Twitch's fragment boundaries: native emotes can be adjacent to
// punctuation or other emotes, and must take precedence over provider aliases.
func twitchChatFragments(raw json.RawMessage) []ChatFragment {
	var message struct {
		Text      string `json:"text"`
		Fragments []struct {
			Type  string `json:"type"`
			Text  string `json:"text"`
			Emote *struct {
				ID     string   `json:"id"`
				Format []string `json:"format"`
			} `json:"emote"`
		} `json:"fragments"`
	}
	if json.Unmarshal(raw, &message) != nil || len(message.Fragments) == 0 || len(message.Fragments) > 1000 {
		return nil
	}
	result := make([]ChatFragment, 0, len(message.Fragments))
	var text strings.Builder
	for _, f := range message.Fragments {
		part := ChatFragment{Text: f.Text}
		text.WriteString(f.Text)
		if f.Type == "emote" && f.Emote != nil && emoteID.MatchString(f.Emote.ID) {
			format := "static"
			for _, v := range f.Emote.Format {
				if v == "animated" {
					format = "animated"
					break
				}
			}
			part.URL = "https://static-cdn.jtvnw.net/emoticons/v2/" + f.Emote.ID + "/" + format + "/dark/2.0"
		}
		result = append(result, part)
	}
	if text.String() != message.Text {
		return nil
	}
	return result
}

func (a *App) loadNativeChannelEmotes(ctx context.Context) ([]ChatEmote, error) {
	var out struct {
		Data []struct {
			ID, Name string
			Format   []string
		}
	}
	if err := a.helix(ctx, "GET", "chat/emotes?broadcaster_id="+url.QueryEscape(a.channelID), nil, &out); err != nil {
		return nil, err
	}
	result := []ChatEmote{}
	for _, e := range out.Data {
		if !emoteID.MatchString(e.ID) || !emoteCode.MatchString(e.Name) {
			continue
		}
		format := "static"
		for _, f := range e.Format {
			if f == "animated" {
				format = f
				break
			}
		}
		result = append(result, ChatEmote{Code: e.Name, URL: "https://static-cdn.jtvnw.net/emoticons/v2/" + e.ID + "/" + format + "/dark/2.0", Provider: "Twitch"})
	}
	return result, nil
}
