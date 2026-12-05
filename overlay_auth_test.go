package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestOverlayAuthenticationScope(t *testing.T) {
	a := testApp(t)
	if err := a.setupHosting("https://phatstream.phat.wtf"); err != nil {
		t.Fatal(err)
	}
	handler := a.routes()
	for _, tc := range []struct {
		path, method, ip string
		token            bool
		status           int
	}{
		{"/overlay", "GET", "10.1.0.252", false, 401},
		{"/overlay", "GET", "10.1.0.252", true, 200},
		{"/static/overlay.js", "GET", "10.1.0.252", true, 200},
		{"/static/overlay.css", "GET", "10.1.0.252", true, 200},
		{"/static/garden-lab-assets/kiwi-queen-v1.png", "GET", "10.1.0.252", true, 200},
		{"/static/garden-lab-assets/carrot-v2.png", "GET", "10.1.0.252", false, 401},
		{"/static/garden-lab.js", "GET", "10.1.0.252", true, 401},
		{"/garden-lab", "GET", "10.1.0.252", true, 401},
		{"/static/checkins/punch-1.gif", "GET", "10.1.0.252", true, 200},
		{"/static/checkins/punch-2.gif", "GET", "10.1.0.252", true, 200},
		{"/static/checkins/punch-3.gif", "GET", "10.1.0.252", true, 200},
		{"/static/checkins/punch-4.gif", "GET", "10.1.0.252", true, 200},
		{"/static/checkins/punch-5.gif", "GET", "10.1.0.252", true, 200},
		{"/static/checkins/punch-6.gif", "GET", "10.1.0.252", true, 200},
		{"/static/checkins/punch-7.gif", "GET", "10.1.0.252", true, 200},
		{"/static/checkins/punch-8.gif", "GET", "10.1.0.252", true, 200},
		{"/static/checkins/punch-9.gif", "GET", "10.1.0.252", true, 200},
		{"/static/checkins/punch-10.gif", "GET", "10.1.0.252", true, 200},
		{"/static/checkins/punch-1.gif", "GET", "10.1.0.252", false, 401},
		{"/static/checkins/punch-11.gif", "GET", "10.1.0.252", true, 401},
		{"/static/checkins/", "GET", "10.1.0.252", true, 401},
		{"/static/checkins/punch-1.gif", "GET", "203.0.113.1", true, 403},
		{"/", "GET", "10.1.0.252", true, 401},
		{"/live", "GET", "10.1.0.252", true, 401},
		{"/api/state", "GET", "10.1.0.252", true, 401},
		{"/api/overlay-url", "GET", "10.1.0.252", true, 401},
		{"/ws", "GET", "10.1.0.252", true, 401},
		{"/api/clear", "POST", "10.1.0.252", true, 401},
		{"/overlay", "GET", "203.0.113.1", true, 403},
		{"/overlay", "GET", "10.80.0.85", true, 403},
	} {
		r := httptest.NewRequest(tc.method, a.publicURL+tc.path, nil)
		r.Header.Set("X-Streamdesk-Client-IP", tc.ip)
		key := "invalid"
		if tc.token {
			key = a.overlaySecret
		}
		r.AddCookie(&http.Cookie{Name: overlayCookie, Value: key})
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != tc.status {
			t.Fatalf("%s %s: %d want %d", tc.method, tc.path, w.Code, tc.status)
		}
	}
	r := httptest.NewRequest("GET", a.publicURL+"/overlay?key="+a.overlaySecret, nil)
	r.Header.Set("X-Streamdesk-Client-IP", "10.1.0.252")
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, r)
	if w.Code != 303 || w.Header().Get("Location") != "/overlay" {
		t.Fatal("credential URL not stripped")
	}
	cookies := w.Result().Cookies()
	if len(cookies) != 1 || !cookies[0].Secure || !cookies[0].HttpOnly || cookies[0].SameSite != http.SameSiteStrictMode {
		t.Fatal("insecure overlay cookie")
	}
	if strings.Contains(w.Body.String(), a.overlaySecret) {
		t.Fatal("credential echoed")
	}
	r = httptest.NewRequest("GET", a.publicURL+"/overlay/ws", nil)
	r.Header.Set("X-Streamdesk-Client-IP", "10.1.0.252")
	r.Header.Set("Origin", "https://untrusted.invalid")
	r.Header.Set("Connection", "Upgrade")
	r.Header.Set("Upgrade", "websocket")
	r.Header.Set("Sec-WebSocket-Version", "13")
	r.Header.Set("Sec-WebSocket-Key", "dGhlIHNhbXBsZSBub25jZQ==")
	r.AddCookie(cookies[0])
	w = httptest.NewRecorder()
	handler.ServeHTTP(w, r)
	if w.Code != 403 {
		t.Fatal("cross-origin overlay socket accepted")
	}
}

func TestOverlayFeedRedaction(t *testing.T) {
	a := testApp(t)
	b, _ := json.Marshal(map[string]any{"type": "snapshot", "data": a.snapshotLocked()})
	var m struct{ Data map[string]json.RawMessage }
	if err := json.Unmarshal(overlayMessage(b), &m); err != nil {
		t.Fatal(err)
	}
	if len(m.Data) != 6 || m.Data["settings"] == nil || m.Data["ad"] == nil || m.Data["serverTime"] == nil || m.Data["garden"] == nil || m.Data["numberGame"] == nil {
		t.Fatal("unexpected overlay snapshot")
	}
	for _, key := range []string{"commands", "rewards", "rules"} {
		if strings.Contains(string(m.Data["settings"]), key) {
			t.Fatal("configuration leaked")
		}
	}
	for _, kind := range []string{"chat", "control", "redemptions", "commandCounters", "checkins"} {
		b, _ := json.Marshal(map[string]any{"type": kind, "data": "private"})
		if overlayMessage(b) != nil {
			t.Fatal("private event leaked")
		}
	}
	for _, kind := range []string{"alert", "ad", "clear", "settings"} {
		b, _ := json.Marshal(map[string]any{"type": kind, "data": nil})
		if overlayMessage(b) == nil {
			t.Fatal("overlay event dropped")
		}
	}
}
