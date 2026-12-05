package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func chatModeFixture(t *testing.T) (*App, func(bool, int), func() []bool) {
	t.Helper()
	a := testApp(t)
	a.credentials.ClientID = "client"
	a.credentials.ClientSecret = "secret"
	a.credentials.AccessToken = "broadcaster"
	a.credentials.ExpiresAt = time.Now().Add(time.Hour)
	a.appToken = Credentials{ClientID: "client", AccessToken: "app", ExpiresAt: time.Now().Add(time.Hour)}
	var mu sync.Mutex
	live := false
	status := 200
	var updates []bool
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if r.URL.Path == "/streams" {
			if status != 200 {
				w.WriteHeader(status)
				return
			}
			data := []map[string]string{}
			if live {
				data = append(data, map[string]string{"id": "stream", "user_id": a.channelID})
			}
			respond(w, map[string]any{"data": data})
			return
		}
		if r.URL.Path != "/chat/settings" || r.Method != "PATCH" || r.Header.Get("Authorization") != "Bearer broadcaster" || r.URL.Query().Get("moderator_id") != a.channelID || r.URL.Query().Get("broadcaster_id") != a.channelID {
			t.Error("incorrect chat-settings request")
		}
		var body map[string]bool
		json.NewDecoder(r.Body).Decode(&body)
		if len(body) != 1 {
			t.Error("must preserve unrelated chat settings")
		}
		enabled, ok := body["emote_mode"]
		if !ok {
			t.Error("missing mode")
		}
		updates = append(updates, enabled)
		respond(w, map[string]any{"data": []map[string]any{{"broadcaster_id": a.channelID, "emote_mode": enabled}}})
	}))
	old := twitchAPI
	twitchAPI = s.URL + "/"
	t.Cleanup(func() { s.Close(); twitchAPI = old })
	return a, func(v bool, code int) { mu.Lock(); live = v; status = code; mu.Unlock() }, func() []bool { mu.Lock(); defer mu.Unlock(); return append([]bool{}, updates...) }
}
func TestChatModeDelayAndRestartCancellation(t *testing.T) {
	a, set, updates := chatModeFixture(t)
	ctx := context.Background()
	if err := a.syncCurrentStream(ctx); err != nil {
		t.Fatal(err)
	}
	at := a.chatMode.OfflineAt
	if err := a.reconcileChatMode(ctx, at.Add(59*time.Second)); err != nil {
		t.Fatal(err)
	}
	if len(updates()) != 0 {
		t.Fatal("emote-only applied before one minute")
	}
	if err := a.reconcileChatMode(ctx, at.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if got := updates(); len(got) != 1 || !got[0] {
		t.Fatal("offline emote mode not enabled")
	}
	if err := a.processEvent("start", "stream.online", TwitchEvent{BroadcasterID: a.channelID}, false); err != nil {
		t.Fatal(err)
	}
	if err := a.reconcileChatMode(ctx, time.Now()); err != nil {
		t.Fatal(err)
	}
	if got := updates(); len(got) != 2 || got[1] {
		t.Fatal("normal chat not restored immediately")
	}
	if err := a.processEvent("end", "stream.offline", TwitchEvent{BroadcasterID: a.channelID}, false); err != nil {
		t.Fatal(err)
	}
	deadline := a.chatMode.OfflineAt
	a.processEvent("duplicate-end", "stream.offline", TwitchEvent{BroadcasterID: a.channelID}, false)
	if !a.chatMode.OfflineAt.Equal(deadline) {
		t.Fatal("duplicate offline event moved deadline")
	}
	set(true, 200)
	a.processEvent("restart", "stream.online", TwitchEvent{BroadcasterID: a.channelID}, false)
	if err := a.reconcileChatMode(ctx, deadline.Add(2*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if got := updates(); len(got) != 3 || got[2] {
		t.Fatal("restart did not cancel pending emote-only")
	}
}
func TestChatModePersistentDeadlineAndOfflineVerification(t *testing.T) {
	a, set, updates := chatModeFixture(t)
	ctx := context.Background()
	a.syncCurrentStream(ctx)
	deadline := a.chatMode.OfflineAt
	restored, err := newApp(a.dir, a.addr)
	if err != nil {
		t.Fatal(err)
	}
	if !restored.chatMode.OfflineAt.Equal(deadline) {
		t.Fatal("deadline lost on restart")
	}
	if err := restored.reconcileChatMode(ctx, deadline.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if len(updates()) != 0 {
		t.Fatal("acted before startup stream verification")
	}
	set(false, 503)
	if err := a.reconcileChatMode(ctx, deadline.Add(time.Minute)); err == nil {
		t.Fatal("expected stream lookup failure")
	}
	if len(updates()) != 0 {
		t.Fatal("enabled emote mode while stream status unknown")
	}
	a.chatModeRetryAt = time.Time{}
	set(true, 200)
	if err := a.reconcileChatMode(ctx, deadline.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if len(updates()) != 0 {
		t.Fatal("enabled emote mode on a live stream")
	}
	if err := a.reconcileChatMode(ctx, time.Now()); err != nil {
		t.Fatal(err)
	}
	if got := updates(); len(got) != 1 || got[0] {
		t.Fatal("missed online event not recovered")
	}
}
func TestChatModeIgnoresForeignAndPreviewEvents(t *testing.T) {
	a := testApp(t)
	for _, tc := range []struct {
		id   string
		test bool
	}{{"other", false}, {a.channelID, true}} {
		if err := a.processEvent("", "stream.offline", TwitchEvent{BroadcasterID: tc.id}, tc.test); err != nil {
			t.Fatal(err)
		}
		if a.chatMode.Known {
			t.Fatal("foreign/test event altered automatic chat mode")
		}
	}
}
func TestChatModeFreshOnlineOverridesStalePoll(t *testing.T) {
	a, set, updates := chatModeFixture(t)
	ctx := context.Background()
	set(false, 200)
	a.processEvent("online", "stream.online", TwitchEvent{BroadcasterID: a.channelID}, false)
	if err := a.syncCurrentStream(ctx); err != nil {
		t.Fatal(err)
	}
	if !a.chatMode.Live {
		t.Fatal("lagging Get Streams overrode online notification")
	}
	if err := a.reconcileChatMode(ctx, time.Now()); err != nil {
		t.Fatal(err)
	}
	if got := updates(); len(got) != 1 || got[0] {
		t.Fatal("expected normal chat")
	}
	// A failed durable transition must not replace the current state.
	a.dir = filepath.Join(t.TempDir(), "missing", "directory")
	if err := a.processEvent("offline", "stream.offline", TwitchEvent{BroadcasterID: a.channelID}, false); err == nil {
		t.Fatal("expected persistence failure")
	}
	if !a.chatMode.Live {
		t.Fatal("failed save replaced state")
	}
	if _, seen := a.seen["offline"]; seen {
		t.Fatal("failed event cannot retry")
	}
}

type gatedChatModeTransport struct {
	base    http.RoundTripper
	entered chan struct{}
	release chan struct{}
	once    sync.Once
}

func (g *gatedChatModeTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.Method == "PATCH" {
		g.once.Do(func() { close(g.entered); <-g.release })
	}
	return g.base.RoundTrip(r)
}
func TestChatModeOnlineDuringEnableRestoresNormal(t *testing.T) {
	a, _, updates := chatModeFixture(t)
	ctx := context.Background()
	a.syncCurrentStream(ctx)
	old := httpClient
	gate := &gatedChatModeTransport{base: http.DefaultTransport, entered: make(chan struct{}), release: make(chan struct{})}
	httpClient = &http.Client{Transport: gate, Timeout: time.Second * 5}
	defer func() { httpClient = old }()
	done := make(chan error, 1)
	go func() { done <- a.reconcileChatMode(ctx, a.chatMode.OfflineAt.Add(time.Minute)) }()
	select {
	case <-gate.entered:
	case <-time.After(3 * time.Second):
		t.Fatal("enable was not requested")
	}
	if err := a.processEvent("online-during-enable", "stream.online", TwitchEvent{BroadcasterID: a.channelID}, false); err != nil {
		t.Fatal(err)
	}
	close(gate.release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if a.chatMode.Applied {
		t.Fatal("stale enable was recorded as the new online state")
	}
	if err := a.reconcileChatMode(ctx, time.Now()); err != nil {
		t.Fatal(err)
	}
	got := updates()
	if len(got) != 2 || !got[0] || got[1] {
		t.Fatal("normal chat not restored after in-flight enable")
	}
}
