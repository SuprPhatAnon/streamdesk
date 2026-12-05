package main

import (
	"crypto/subtle"
	"encoding/json"
	"net/http"
	"strings"
)

const overlayCookie = "__Secure-streamdesk-overlay"

// This credential can only load the overlay and its reduced, read-only feed.
// Network and Host validation run before this check.
func (a *App) authenticateOverlay(w http.ResponseWriter, r *http.Request) bool {
	if r.Method != "GET" || a.overlaySecret == "" {
		return false
	}
	switch r.URL.Path {
	case "/static/number-game.js", "/static/number-game.css", "/overlay", "/overlay/ws", "/static/overlay.js", "/static/garden.js", "/static/garden-common.js", "/static/emote-bounce.js", "/static/overlay.css", "/static/prediction-display.js", "/static/icon.svg":
	case "/static/garden-lab-assets/phatbotslim-robot-v1.png", "/static/garden-lab-assets/phatanon-king-v1.png", "/static/garden-lab-assets/strawberry-v2.png", "/static/garden-lab-assets/tomato-v2.png", "/static/garden-lab-assets/carrot-v2.png", "/static/garden-lab-assets/eggplant-v2.png", "/static/garden-lab-assets/pumpkin-v2.png", "/static/garden-lab-assets/cucumber-v2.png", "/static/garden-lab-assets/kiwi-queen-v1.png", "/static/garden-lab-assets/wings-v1.png", "/static/garden-lab-assets/mallet-v1.png":
	case "/static/checkins/punch-1.gif", "/static/checkins/punch-2.gif", "/static/checkins/punch-3.gif", "/static/checkins/punch-4.gif", "/static/checkins/punch-5.gif", "/static/checkins/punch-6.gif", "/static/checkins/punch-7.gif", "/static/checkins/punch-8.gif", "/static/checkins/punch-9.gif", "/static/checkins/punch-10.gif":
	default:
		media := strings.HasPrefix(r.URL.Path, "/media/") && mediaFileRE.MatchString(strings.TrimPrefix(r.URL.Path, "/media/"))
		speech := strings.HasPrefix(r.URL.Path, "/tts/") && ttsIDRE.MatchString(strings.TrimPrefix(r.URL.Path, "/tts/"))
		legendImage := strings.HasPrefix(r.URL.Path, "/garden-images/") && legendImageRE.MatchString(strings.TrimPrefix(r.URL.Path, "/garden-images/"))
		if !media && !speech && !legendImage {
			return false
		}
	}
	key := ""
	if cookie, err := r.Cookie(overlayCookie); err == nil {
		key = cookie.Value
	}
	if r.URL.Path == "/overlay" && r.URL.Query().Has("key") {
		key = r.URL.Query().Get("key")
	}
	if subtle.ConstantTimeCompare([]byte(key), []byte(a.overlaySecret)) != 1 {
		return false
	}
	if r.URL.Path == "/overlay" {
		http.SetCookie(w, &http.Cookie{Name: overlayCookie, Value: key, Path: "/", Secure: true, HttpOnly: true, SameSite: http.SameSiteStrictMode, MaxAge: 365 * 24 * 60 * 60})
	}
	return true
}

func overlaySettings(raw json.RawMessage) map[string]any {
	var s Settings
	json.Unmarshal(raw, &s)
	return map[string]any{"garden": gardenConfig(s.Garden), "emoteBounce": bounceConfig(s.EmoteBounce), "enabled": s.Enabled, "position": s.Position, "scale": s.Scale, "sound": s.Sound, "volume": s.Volume, "adsEnabled": s.AdsEnabled, "adLabel": s.AdLabel, "adPosition": s.AdPosition}
}

// Never expose chat, control state, credentials, counters or configuration
// through an overlay bearer credential.
func overlayMessage(b []byte) []byte {
	var m struct {
		Type string          `json:"type"`
		Data json.RawMessage `json:"data"`
	}
	if json.Unmarshal(b, &m) != nil {
		return nil
	}
	var data any
	switch m.Type {
	case "snapshot":
		var s map[string]json.RawMessage
		if json.Unmarshal(m.Data, &s) != nil {
			return nil
		}
		data = map[string]any{"numberGame": s["numberGame"], "settings": overlaySettings(s["settings"]), "ad": s["ad"], "serverTime": s["serverTime"], "prediction": overlayPrediction(s["prediction"]), "garden": s["garden"]}
	case "prediction":
		data = overlayPrediction(m.Data)
	case "settings":
		data = overlaySettings(m.Data)
	case "numberGame", "alert", "ad", "clear", "adWarning", "emoteBurst", "emoteClear", "garden", "gardenPreview":
		data = m.Data
	default:
		return nil
	}
	result, _ := json.Marshal(map[string]any{"type": m.Type, "data": data})
	return result
}

func overlayPrediction(raw json.RawMessage) *Prediction {
	var p *Prediction
	if json.Unmarshal(raw, &p) != nil {
		return nil
	}
	return p
}
