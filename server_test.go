package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func request(a *App, method, path, body, origin, header string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, "http://"+a.addr+path, strings.NewReader(body))
	if origin != "" {
		r.Header.Set("Origin", origin)
	}
	if header != "" {
		r.Header.Set("X-Streamdesk", header)
	}
	w := httptest.NewRecorder()
	a.routes().ServeHTTP(w, r)
	return w
}
func TestLocalSecurity(t *testing.T) {
	a := testApp(t)
	a.credentials.AccessToken = "sensitive-token"
	a.credentials.ClientSecret = "sensitive-secret"
	a.credentials.RefreshToken = "sensitive-refresh"
	for _, path := range []string{"/api/state", "/api/status", "/"} {
		w := request(a, "GET", path, "", "", "")
		if w.Code != 200 {
			t.Fatalf("%s: %d", path, w.Code)
		}
		for _, s := range []string{"sensitive-token", "sensitive-secret", "sensitive-refresh"} {
			if strings.Contains(w.Body.String(), s) {
				t.Fatal("secret leaked")
			}
		}
		if w.Header().Get("X-Clacks-Overhead") == "" {
			t.Fatal("missing clacks header")
		}
	}
	if w := request(a, "POST", "/api/test", `{"kind":"follow"}`, "http://evil.example", "1"); w.Code != 403 {
		t.Fatal("cross-origin mutation allowed")
	}
	if w := request(a, "POST", "/api/test", `{"kind":"follow"}`, "", ""); w.Code != 403 {
		t.Fatal("simple CSRF allowed")
	}
	r := httptest.NewRequest("GET", "http://evil.example:8095/api/status", nil)
	w := httptest.NewRecorder()
	a.routes().ServeHTTP(w, r)
	if w.Code != 403 {
		t.Fatal("DNS rebinding host allowed")
	}
	if w := request(a, "POST", "/api/test", `{"kind":"follow"}`, "http://"+a.addr, "1"); w.Code != 200 {
		t.Fatalf("valid mutation failed: %s", w.Body.String())
	}
}
func TestSettingsPersistenceAndRejectInvalid(t *testing.T) {
	a := testApp(t)
	s := defaults()
	s.Rules["follow"] = AlertRule{Enabled: true, Template: "Hi {user}", Duration: 3, Color: "#112233", MinBits: 0}
	b, _ := json.Marshal(s)
	w := request(a, "PUT", "/api/settings", string(b), "", "1")
	if w.Code != 200 {
		t.Fatal(w.Body.String())
	}
	restored, err := newApp(a.dir, a.addr)
	if err != nil || restored.settings.Rules["follow"].Template != "Hi {user}" {
		t.Fatal("settings not persisted")
	}
	s.Scale = 999
	b, _ = json.Marshal(s)
	if request(a, "PUT", "/api/settings", string(b), "", "1").Code != 400 {
		t.Fatal("invalid setting accepted")
	}
	if a.settings.Scale != 100 {
		t.Fatal("invalid setting applied")
	}
}
func TestWebSocketSnapshotAndEvent(t *testing.T) {
	a := testApp(t)
	server := httptest.NewServer(a.routes())
	defer server.Close()
	a.addr = strings.TrimPrefix(server.URL, "http://")
	h := http.Header{"Origin": []string{server.URL}}
	c, _, err := websocket.DefaultDialer.Dial("ws://"+a.addr+"/ws", h)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	c.SetReadDeadline(time.Now().Add(2 * time.Second))
	var snap struct {
		Type string `json:"type"`
		Data struct {
			Settings Settings `json:"settings"`
		} `json:"data"`
	}
	if err = c.ReadJSON(&snap); err != nil || snap.Type != "snapshot" || !snap.Data.Settings.Enabled {
		t.Fatal("missing initial snapshot", err)
	}
	a.processEvent("test", "channel.follow", TwitchEvent{User: "Viewer"}, true)
	var msg struct {
		Type string `json:"type"`
		Data Alert  `json:"data"`
	}
	if err = c.ReadJSON(&msg); err != nil || msg.Type != "alert" || msg.Data.Message != "Viewer just followed" {
		t.Fatal("missing live alert", err)
	}
	_, res, err := websocket.DefaultDialer.Dial("ws://"+a.addr+"/ws", http.Header{"Origin": []string{"http://evil.example"}})
	if err == nil {
		t.Fatal("foreign origin connected")
	}
	if res != nil {
		res.Body.Close()
	}
}
func TestOAuthStateRequired(t *testing.T) {
	a := testApp(t)
	w := request(a, "GET", "/auth/callback?code=secret&state=bad", "", "", "")
	if w.Code != 400 {
		t.Fatal("invalid OAuth state accepted")
	}
	if strings.Contains(w.Body.String(), "secret") {
		t.Fatal("OAuth code leaked")
	}
}
func TestNoCredentialEchoOnSave(t *testing.T) {
	a := testApp(t)
	w := request(a, "POST", "/api/twitch/app", `{"clientId":"client123","clientSecret":"private123"}`, "", "1")
	if w.Code != 200 || strings.Contains(w.Body.String(), "private123") {
		t.Fatal(w.Body.String())
	}
	w = request(a, "POST", "/api/twitch/app", `{"clientId":"client123","clientSecret":""}`, "", "1")
	if w.Code != 200 || a.credentials.ClientSecret != "private123" {
		t.Fatal("blank secret should preserve saved value")
	}
}
func TestOversizedOrTrailingJSONRejected(t *testing.T) {
	a := testApp(t)
	for _, body := range []string{`{"kind":"follow"} {}`, `{"kind":"follow","unknown":true}`, string(bytes.Repeat([]byte("a"), 130<<10))} {
		if request(a, "POST", "/api/test", body, "", "1").Code != 400 {
			t.Fatal("invalid body accepted")
		}
	}
}
func TestAssets(t *testing.T) {
	a := testApp(t)
	for _, p := range []string{"/", "/overlay", "/static/admin.js", "/static/overlay.js", "/static/style.css", "/static/overlay.css"} {
		w := request(a, "GET", p, "", "", "")
		b, _ := io.ReadAll(w.Result().Body)
		if w.Code != 200 || len(b) == 0 {
			t.Fatal("missing asset", p)
		}
	}
}

func TestOAuthUsesLocalhostAndSingleUseState(t *testing.T) {
	a := testApp(t)
	a.credentials.ClientID = "client"
	a.credentials.ClientSecret = "secret"
	w := request(a, "GET", "/auth/twitch", "", "", "")
	if w.Code != 302 || w.Header().Get("Location") != "http://localhost:8095/auth/twitch" {
		t.Fatal("OAuth should canonicalize host before setting cookie")
	}
	r := httptest.NewRequest("GET", "http://localhost:8095/auth/twitch", nil)
	w = httptest.NewRecorder()
	a.routes().ServeHTTP(w, r)
	if w.Code != 302 {
		t.Fatal(w.Code)
	}
	cookies := w.Result().Cookies()
	if len(cookies) != 1 || !cookies[0].HttpOnly {
		t.Fatal("missing private OAuth state cookie")
	}
	u, err := url.Parse(w.Header().Get("Location"))
	if err != nil || u.Query().Get("redirect_uri") != "http://localhost:8095/auth/callback" {
		t.Fatal("invalid callback URL")
	}
	state := u.Query().Get("state")
	if state == "" || state != cookies[0].Value {
		t.Fatal("OAuth state mismatch")
	}
	r = httptest.NewRequest("GET", "http://localhost:8095/auth/callback?error=access_denied&state="+state, nil)
	r.AddCookie(cookies[0])
	w = httptest.NewRecorder()
	a.routes().ServeHTTP(w, r)
	if w.Code != 303 {
		t.Fatal("valid decline should return to dashboard")
	}
	r = httptest.NewRequest("GET", "http://localhost:8095/auth/callback?error=access_denied&state="+state, nil)
	r.AddCookie(cookies[0])
	w = httptest.NewRecorder()
	a.routes().ServeHTTP(w, r)
	if w.Code != 400 {
		t.Fatal("OAuth state replay allowed")
	}
}
