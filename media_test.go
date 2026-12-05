package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func uploadTestMedia(t *testing.T, a *App) MediaFile {
	t.Helper()
	r := httptest.NewRequest("POST", "http://localhost:8095/api/media?name=sample.mp3", strings.NewReader("ID3"+strings.Repeat("x", 1024)))
	r.Header.Set("X-Streamdesk", "1")
	w := httptest.NewRecorder()
	a.routes().ServeHTTP(w, r)
	if w.Code != 200 {
		t.Fatalf("upload: %d %s", w.Code, w.Body.String())
	}
	var f MediaFile
	json.Unmarshal(w.Body.Bytes(), &f)
	return f
}
func TestMediaStorageAccessAndReferences(t *testing.T) {
	a := testApp(t)
	f := uploadTestMedia(t, a)
	info, err := os.Stat(filepath.Join(a.dir, "media", f.ID))
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatal("private media permissions")
	}
	r := httptest.NewRequest("GET", "http://localhost:8095/media/"+f.ID, nil)
	r.Header.Set("Range", "bytes=0-2")
	w := httptest.NewRecorder()
	a.routes().ServeHTTP(w, r)
	if w.Code != 206 || w.Body.String() != "ID3" || w.Header().Get("Content-Type") != "audio/mpeg" {
		t.Fatal("range playback failed")
	}
	rule := a.settings.Rules["follow"]
	rule.Media = &AlertMedia{Audio: f.ID, Volume: 80}
	a.settings.Rules["follow"] = rule
	w = request(a, "DELETE", "/api/media/"+f.ID, "", "", "1")
	if w.Code != 409 {
		t.Fatal("deleted referenced media")
	}
	if err := a.saveLocked(); err != nil {
		t.Fatal(err)
	}
	restored, err := newApp(a.dir, a.addr)
	if err != nil || restored.checkMediaFiles(restored.settings) != nil || restored.settings.Rules["follow"].Media.Audio != f.ID {
		t.Fatal("media failed restart")
	}
	rule.Media = nil
	a.settings.Rules["follow"] = rule
	w = request(a, "DELETE", "/api/media/"+f.ID, "", "", "1")
	if w.Code != 200 {
		t.Fatal("unused delete failed")
	}
	if err := restored.checkMediaFiles(restored.settings); err == nil {
		t.Fatal("missing reference accepted")
	}
	for _, name := range []string{"bad.html", "bad.mp3", "bad.webm"} {
		r := httptest.NewRequest("POST", "http://localhost:8095/api/media?name="+name, strings.NewReader("<html>invalid</html>"))
		r.Header.Set("X-Streamdesk", "1")
		w := httptest.NewRecorder()
		a.routes().ServeHTTP(w, r)
		if w.Code != 400 {
			t.Fatal("invalid upload accepted")
		}
	}
	if request(a, "POST", "/api/media?name=x.mp3", "ID3xx", "", "").Code != 403 {
		t.Fatal("mutation header bypass")
	}
	f = uploadTestMedia(t, a)
	if err := a.setupHosting("https://phatstream.phat.wtf"); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		method, path string
		cookie       bool
		want         int
	}{{"GET", "/media/" + f.ID, false, 401}, {"GET", "/media/" + f.ID, true, 200}, {"GET", "/api/media", true, 401}, {"DELETE", "/api/media/" + f.ID, true, 401}, {"POST", "/api/media?name=x.mp3", true, 401}, {"GET", "/media/credentials.json", true, 401}} {
		r := httptest.NewRequest(tc.method, a.publicURL+tc.path, nil)
		r.Header.Set("X-Streamdesk-Client-IP", "10.1.0.252")
		if tc.cookie {
			r.AddCookie(&http.Cookie{Name: overlayCookie, Value: a.overlaySecret})
		}
		w := httptest.NewRecorder()
		a.routes().ServeHTTP(w, r)
		if w.Code != tc.want {
			t.Fatalf("%s %s got %d", tc.method, tc.path, w.Code)
		}
	}
}

type mediaZeros struct{}

func (mediaZeros) Read(p []byte) (int, error) { clear(p); return len(p), nil }
func TestMediaLimitsAndCleanup(t *testing.T) {
	a := testApp(t)
	r := httptest.NewRequest("POST", "http://localhost:8095/api/media?name=big.mp3", io.MultiReader(bytes.NewReader([]byte("ID3")), io.LimitReader(mediaZeros{}, maxMediaSize)))
	r.Header.Set("X-Streamdesk", "1")
	w := httptest.NewRecorder()
	a.routes().ServeHTTP(w, r)
	if w.Code != 413 {
		t.Fatal("oversized upload accepted")
	}
	entries, _ := os.ReadDir(filepath.Join(a.dir, "media"))
	if len(entries) != 0 {
		t.Fatal("partial upload retained")
	}
	id := strings.Repeat("a", 64) + "-full.mp3"
	f, err := os.Create(filepath.Join(a.dir, "media", id))
	if err != nil {
		t.Fatal(err)
	}
	f.Truncate(maxMediaLibrary)
	f.Close()
	r = httptest.NewRequest("POST", "http://localhost:8095/api/media?name=x.mp3", strings.NewReader("ID3xxx"))
	r.Header.Set("X-Streamdesk", "1")
	w = httptest.NewRecorder()
	a.routes().ServeHTTP(w, r)
	if w.Code != 409 {
		t.Fatal("quota bypass")
	}
}
func TestBitsMediaSelectionAndRewardMedia(t *testing.T) {
	a := testApp(t)
	f := uploadTestMedia(t, a)
	makeRule := func(name string) AlertRule {
		r := a.settings.Rules["bits"]
		r.Template = name
		r.MinBits = 0
		r.Media = &AlertMedia{Audio: f.ID, Volume: 50}
		return r
	}
	a.settings.BitRules = []BitRule{{Amount: 100, Match: "minimum", AlertRule: makeRule("100+")}, {Amount: 500, Match: "minimum", AlertRule: makeRule("500+")}, {Amount: 777, Match: "exact", AlertRule: makeRule("exact")}}
	for _, tc := range []struct {
		amount int
		want   string
	}{{50, "Sample cheered 50 bits"}, {100, "100+"}, {700, "500+"}, {777, "exact"}, {778, "500+"}} {
		a.processEvent("", "channel.cheer", TwitchEvent{BroadcasterID: a.channelID, User: "Sample", Bits: tc.amount}, false)
		last := a.history[len(a.history)-1]
		if last.Message != tc.want {
			t.Fatalf("%d: %s", tc.amount, last.Message)
		}
		if tc.amount >= 100 && last.Media.Audio != f.ID {
			t.Fatal("media lost")
		}
	}
	base := a.settings.Rules["bits"]
	base.Enabled = false
	a.settings.Rules["bits"] = base
	n := len(a.history)
	a.processEvent("", "channel.cheer", TwitchEvent{BroadcasterID: a.channelID, Bits: 777}, false)
	if len(a.history) != n {
		t.Fatal("master bits disabled ignored")
	}
	a.settings.Rewards = []RewardRule{{ID: "reward", AlertRule: makeRule("reward media")}}
	e := TwitchEvent{BroadcasterID: a.channelID}
	e.Reward.ID = "reward"
	a.processEvent("", "channel.channel_points_custom_reward_redemption.add", e, false)
	if a.history[len(a.history)-1].Media.Audio != f.ID {
		t.Fatal("reward media lost")
	}
	a.settings.BitRules = append(a.settings.BitRules, a.settings.BitRules[0])
	if validateSettings(a.settings) == nil {
		t.Fatal("duplicate matcher accepted")
	}
	bad := makeRule("bad")
	bad.Media = &AlertMedia{Audio: "../../credentials.json", Volume: 100}
	if validateRule(bad) == nil {
		t.Fatal("traversal accepted")
	}
}
func TestAlertMediaBrowser(t *testing.T) {
	if os.Getenv("STREAMDESK_BROWSER_TEST") != "1" {
		t.Skip("optional browser verification")
	}
	a := testApp(t)
	password := "test-only-dashboard-password"
	setDashboardPassword(a.dir, password)
	pass := filepath.Join(a.dir, "test-password.json")
	writeJSON(pass, password)
	fixtures := t.TempDir()
	for _, args := range [][]string{{"-f", "lavfi", "-i", "color=c=blue:s=320x180:d=3", "-c:v", "libvpx-vp9", "-an", filepath.Join(fixtures, "clip.webm")}, {"-f", "lavfi", "-i", "sine=frequency=440:duration=6", "-c:a", "pcm_s16le", filepath.Join(fixtures, "sound.wav")}, {"-f", "lavfi", "-i", "sine=frequency=440:duration=6", "-c:a", "libmp3lame", "-id3v2_version", "0", "-write_id3v1", "0", filepath.Join(fixtures, "untagged.mp3")}} {
		cmd := exec.Command("ffmpeg", append([]string{"-loglevel", "error"}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("media fixture: %v %s", err, out)
		}
	}
	ttsServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/synthesize" || r.Method != "POST" {
			t.Error("unexpected TTS request")
		}
		w.Header().Set("Content-Type", "audio/wav")
		b, err := os.ReadFile(filepath.Join(fixtures, "sound.wav"))
		if err != nil {
			t.Error(err)
			w.WriteHeader(500)
			return
		}
		w.Write(b)
	}))
	defer ttsServer.Close()
	a.ttsURL = ttsServer.URL
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/test-ad-warning" {
			a.mu.Lock()
			defer a.mu.Unlock()
			now := time.Now()
			a.commandCounts.Live = true
			a.commandCounts.StreamID = "browser-warning"
			a.streamChecked = now
			a.ads.UpdatedAt = now
			a.ads.NextAt = now.Add(3 * time.Minute)
			if err := a.announceUpcomingAdLocked(now); err != nil {
				http.Error(w, "warning failed", 500)
				return
			}
			respond(w, map[string]bool{"ok": true})
			return
		}
		a.routes().ServeHTTP(w, r)
	}))
	defer server.Close()
	if err := a.setupHosting("https://" + server.Listener.Addr().String()); err != nil {
		t.Fatal(err)
	}
	server.StartTLS()
	cmd := exec.Command("node", "scripts/media-browser.cjs")
	cmd.Env = append(os.Environ(), "STREAMDESK_TEST_URL="+server.URL, "STREAMDESK_TEST_PASSWORD_FILE="+pass, "STREAMDESK_MEDIA_FIXTURES="+fixtures)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("media browser: %v\n%s", err, out)
	}
}

func TestMediaOnEveryAlertAndInvalidReferences(t *testing.T) {
	a := testApp(t)
	file := uploadTestMedia(t, a)
	for key, r := range a.settings.Rules {
		r.Media = &AlertMedia{Audio: file.ID, Volume: 100}
		r.HideNotification = true
		a.settings.Rules[key] = r
		kind, e, err := testEvent(key)
		if err != nil {
			t.Fatal(err)
		}
		if err := a.processEvent(key, kind, e, true); err != nil {
			t.Fatal(err)
		}
		if last := a.history[len(a.history)-1]; last.Kind != key || last.Media == nil || last.Media.Audio != file.ID || !last.HideNotification {
			t.Fatalf("%s media missing", key)
		}
	}
	r := a.settings.Rules["follow"]
	r.Media = &AlertMedia{Audio: strings.Repeat("b", 64) + "-missing.mp3", Volume: 100}
	a.settings.Rules["follow"] = r
	body, _ := json.Marshal(a.settings)
	if w := request(a, "PUT", "/api/settings", string(body), "", "1"); w.Code != 400 {
		t.Fatal("missing media reference saved")
	}
	target := filepath.Join(a.dir, "media", strings.Repeat("c", 64)+"-secret.mp3")
	if err := os.Symlink(filepath.Join(a.dir, "settings.json"), target); err != nil {
		t.Fatal(err)
	}
	if w := request(a, "GET", "/media/"+filepath.Base(target), "", "", ""); w.Code != 404 {
		t.Fatal("symlink served")
	}
}

func TestUntaggedMP3Upload(t *testing.T) {
	for _, tc := range []struct {
		name   string
		header []byte
		ext    string
		want   int
	}{
		{"mpeg1", []byte{0xff, 0xfb, 0x90, 0x64}, ".mp3", 200},
		{"mpeg2", []byte{0xff, 0xf3, 0x80, 0x00}, ".mp3", 200},
		{"mpeg25", []byte{0xff, 0xe3, 0x80, 0x00}, ".mp3", 200},
		{"crc", []byte{0xff, 0xfa, 0x90, 0x64}, ".mp3", 200},
		{"wrong-extension", []byte{0xff, 0xfb, 0x90, 0x64}, ".wav", 400},
		{"aac", []byte{0xff, 0xf1, 0x50, 0x80}, ".mp3", 400},
		{"reserved-version", []byte{0xff, 0xeb, 0x90, 0x64}, ".mp3", 400},
		{"layer2", []byte{0xff, 0xfd, 0x90, 0x64}, ".mp3", 400},
		{"invalid-bitrate", []byte{0xff, 0xfb, 0xf0, 0x64}, ".mp3", 400},
		{"free-bitrate", []byte{0xff, 0xfb, 0x00, 0x64}, ".mp3", 400},
		{"invalid-sample-rate", []byte{0xff, 0xfb, 0x9c, 0x64}, ".mp3", 400},
		{"invalid-emphasis", []byte{0xff, 0xfb, 0x90, 0x66}, ".mp3", 400},
		{"missing-sync", []byte{0xfe, 0xfb, 0x90, 0x64}, ".mp3", 400},
		{"truncated", []byte{0xff, 0xfb, 0x90}, ".mp3", 400},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := testApp(t)
			body := tc.header
			if len(body) == 4 {
				body = append(append([]byte{}, body...), make([]byte, 1024)...)
			}
			r := httptest.NewRequest("POST", "http://localhost:8095/api/media?name=untagged"+tc.ext, bytes.NewReader(body))
			r.Header.Set("X-Streamdesk", "1")
			r.Header.Set("Content-Type", "application/octet-stream")
			w := httptest.NewRecorder()
			a.routes().ServeHTTP(w, r)
			if w.Code != tc.want {
				t.Fatalf("got %d: %s", w.Code, w.Body.String())
			}
			if tc.want == 200 {
				var f MediaFile
				if err := json.Unmarshal(w.Body.Bytes(), &f); err != nil {
					t.Fatal(err)
				}
				got, err := os.ReadFile(filepath.Join(a.dir, "media", f.ID))
				if err != nil || !bytes.Equal(got, body) {
					t.Fatal("upload bytes changed")
				}
			}
		})
	}
}
