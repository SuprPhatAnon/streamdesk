package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"
)

const ttsVoice = "en_US-amy-medium"

var ttsIDRE = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)

type TTSConfig struct {
	Enabled bool   `json:"enabled"`
	Source  string `json:"source"`
	Rate    int    `json:"rate"`
	Volume  int    `json:"volume"`
}
type AlertSpeech struct {
	Text   string `json:"text"`
	Rate   int    `json:"rate"`
	Volume int    `json:"volume"`
}
type ttsCacheEntry struct {
	Audio []byte
	At    time.Time
}

func validTTS(c *TTSConfig) bool {
	return c == nil || ((c.Source == "detail" || c.Source == "message" || c.Source == "both") && c.Rate >= 75 && c.Rate <= 150 && c.Volume >= 0 && c.Volume <= 100)
}
func speechForAlert(c *TTSConfig, message, detail string) *AlertSpeech {
	if c == nil || !c.Enabled {
		return nil
	}
	text := detail
	if c.Source == "message" {
		text = message
	}
	if c.Source == "both" {
		text = message + ". " + detail
	}
	text = strings.TrimSpace(text)
	if text == "" {
		return nil
	}
	runes := []rune(text)
	if len(runes) > 240 {
		text = string(runes[:240])
	}
	return &AlertSpeech{Text: text, Rate: c.Rate, Volume: c.Volume}
}
func (a *App) serveTTS(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !ttsIDRE.MatchString(id) {
		http.NotFound(w, r)
		return
	}
	a.mu.Lock()
	var speech *AlertSpeech
	if a.settings.Enabled {
		if w := a.adWarning; w != nil && w.ID == id && w.At.After(a.ttsClearedAt) && a.adWarningValidLocked(w, time.Now()) {
			copy := *w.Speech
			speech = &copy
		}
		for _, alert := range a.history {
			if alert.ID == id && alert.Speech != nil && time.Since(alert.At) < 2*time.Minute && alert.At.After(a.ttsClearedAt) {
				copy := *alert.Speech
				speech = &copy
				break
			}
		}
	}
	a.mu.Unlock()
	if speech == nil {
		http.NotFound(w, r)
		return
	}
	if a.ttsURL == "" {
		http.Error(w, "TTS is not configured", 503)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	a.ttsMu.Lock()
	defer a.ttsMu.Unlock()
	if err := ctx.Err(); err != nil {
		http.Error(w, "TTS request expired", 503)
		return
	}
	if a.ttsCache == nil {
		a.ttsCache = map[string]ttsCacheEntry{}
	}
	for key, entry := range a.ttsCache {
		if time.Since(entry.At) > 2*time.Minute {
			delete(a.ttsCache, key)
		}
	}
	audio := a.ttsCache[id].Audio
	if audio == nil {
		var err error
		audio, err = a.synthesize(ctx, *speech)
		if err != nil {
			http.Error(w, "Speech generation failed; the alert will continue without speech", 502)
			return
		}
		if len(a.ttsCache) >= 8 {
			oldest := ""
			var at time.Time
			for key, entry := range a.ttsCache {
				if oldest == "" || entry.At.Before(at) {
					oldest, at = key, entry.At
				}
			}
			delete(a.ttsCache, oldest)
		}
		a.ttsCache[id] = ttsCacheEntry{Audio: audio, At: time.Now()}
	}
	w.Header().Set("Content-Type", "audio/wav")
	http.ServeContent(w, r, "speech.wav", time.Time{}, bytes.NewReader(audio))
}
func (a *App) synthesize(ctx context.Context, speech AlertSpeech) ([]byte, error) {
	body, _ := json.Marshal(map[string]any{"text": speech.Text, "voice": ttsVoice, "length_scale": 100.0 / float64(speech.Rate)})
	req, err := http.NewRequestWithContext(ctx, "POST", a.ttsURL+"/synthesize", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return nil, errors.New("TTS failed")
	}
	const maxAudio = 4 << 20
	audio, err := io.ReadAll(io.LimitReader(res.Body, maxAudio+1))
	if err != nil {
		return nil, err
	}
	if len(audio) > maxAudio || len(audio) < 44 || string(audio[:4]) != "RIFF" || string(audio[8:12]) != "WAVE" {
		return nil, errors.New("invalid TTS audio")
	}
	return audio, nil
}
