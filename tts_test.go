package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestTTSTextSelectionAndValidation(t *testing.T) {
	for _, source := range []string{"detail", "message", "both"} {
		c := &TTSConfig{Enabled: true, Source: source, Rate: 100, Volume: 80}
		got := speechForAlert(c, "Alert", "Viewer")
		want := map[string]string{"detail": "Viewer", "message": "Alert", "both": "Alert. Viewer"}[source]
		if got == nil || got.Text != want {
			t.Fatal(source, got)
		}
	}
	c := &TTSConfig{Enabled: true, Source: "detail", Rate: 100, Volume: 100}
	if speechForAlert(c, "Alert", "  ") != nil {
		t.Fatal("empty input spoke")
	}
	if len([]rune(speechForAlert(c, "", strings.Repeat("界", 300)).Text)) != 240 {
		t.Fatal("rune limit")
	}
	c.Enabled = false
	if speechForAlert(c, "Alert", "Viewer") != nil {
		t.Fatal("disabled spoke")
	}
	for _, c := range []*TTSConfig{{Source: "url", Rate: 100, Volume: 100}, {Source: "detail", Rate: 0, Volume: 100}, {Source: "detail", Rate: 151, Volume: 100}, {Source: "detail", Rate: 100, Volume: 101}} {
		r := defaults().Rules["follow"]
		r.TTS = c
		if validateRule(r) == nil {
			t.Fatal("invalid config accepted")
		}
	}
}
func TestTTSPrivateAudioCacheExpiryAndClear(t *testing.T) {
	a := testApp(t)
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		var body struct {
			Text, Voice string
			Scale       float64 `json:"length_scale"`
		}
		if r.URL.Path != "/synthesize" || r.Method != "POST" || json.NewDecoder(r.Body).Decode(&body) != nil || body.Text != "Hello" || body.Voice != ttsVoice || body.Scale != 0.8 {
			t.Error("incorrect Piper request")
		}
		b := make([]byte, 44)
		copy(b, "RIFF")
		copy(b[8:], "WAVE")
		w.Write(b)
	}))
	defer srv.Close()
	a.ttsURL = srv.URL
	a.history = []Alert{{ID: "tts-test", At: time.Now(), Speech: &AlertSpeech{Text: "Hello", Rate: 125, Volume: 60}}}
	if err := a.setupHosting("https://phatstream.phat.wtf"); err != nil {
		t.Fatal(err)
	}
	get := func(path string, cookie bool) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", a.publicURL+path, nil)
		r.Header.Set("X-Streamdesk-Client-IP", "10.1.0.252")
		if cookie {
			r.AddCookie(&http.Cookie{Name: overlayCookie, Value: a.overlaySecret})
		}
		w := httptest.NewRecorder()
		a.routes().ServeHTTP(w, r)
		return w
	}
	if get("/tts/tts-test", false).Code != 401 {
		t.Fatal("unauthorized speech")
	}
	for i := 0; i < 2; i++ {
		w := get("/tts/tts-test", true)
		if w.Code != 200 || w.Header().Get("Content-Type") != "audio/wav" || len(w.Body.Bytes()) != 44 {
			t.Fatal("speech unavailable", w.Code)
		}
	}
	if calls.Load() != 1 {
		t.Fatal("speech cache missed")
	}
	if get("/tts/missing", true).Code != 404 {
		t.Fatal("arbitrary text synthesis allowed")
	}
	if get("/api/tts", true).Code != 401 {
		t.Fatal("overlay accessed management")
	}
	a.ttsClearedAt = time.Now()
	if get("/tts/tts-test", true).Code != 404 {
		t.Fatal("cleared alert available")
	}
	a.ttsClearedAt = time.Time{}
	a.history[0].At = time.Now().Add(-3 * time.Minute)
	if get("/tts/tts-test", true).Code != 404 {
		t.Fatal("expired speech available")
	}
	a.history[0].At = time.Now()
	a.settings.Enabled = false
	if get("/tts/tts-test", true).Code != 404 {
		t.Fatal("disabled speech available")
	}
}
func TestTTSPreviewTextAndFailure(t *testing.T) {
	a := testApp(t)
	r := a.settings.Rules["redeem"]
	r.TTS = &TTSConfig{Enabled: true, Source: "detail", Rate: 100, Volume: 100}
	a.settings.Rules["redeem"] = r
	if w := request(a, "POST", "/api/test", `{"kind":"redeem","text":"My own text"}`, "", "1"); w.Code != 200 {
		t.Fatal(w.Code)
	}
	if a.history[0].Detail != "My own text" || a.history[0].Speech.Text != "My own text" {
		t.Fatal("preview text missing")
	}
	if w := request(a, "POST", "/api/test", `{"kind":"redeem","text":"`+strings.Repeat("x", 241)+`"}`, "", "1"); w.Code != 400 {
		t.Fatal("oversized preview")
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("not audio")) }))
	defer srv.Close()
	a.ttsURL = srv.URL
	w := request(a, "GET", "/tts/"+a.history[0].ID, "", "", "")
	if w.Code != 502 {
		t.Fatal("invalid audio accepted", w.Code)
	}
	if len(a.ttsCache) != 0 {
		t.Fatal("failure cached")
	}
}
