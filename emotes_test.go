package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestEmoteProviders(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/bttv":
			w.Write([]byte(`{"channelEmotes":[{"id":"owned","code":"Own"}],"sharedEmotes":[{"id":"shared","code":"Shared","modifier":true},{"id":"../bad","code":"Nope"}]}`))
		case "/user":
			w.Write([]byte(`{"emote_set_id":"channel-set","emote_set":{"name":"Partial, no emotes"}}`))
		case "/v3/emote-sets/channel-set":
			w.Write([]byte(`{"emotes":[{"name":"Alias","data":{"name":"Original","flags":256,"host":{"url":"//cdn.7tv.app/emote/abc","files":[{"name":"2x.webp"}]}}},{"name":"Bad","data":{"host":{"url":"https://evil.invalid/emote/abc","files":[{"name":"2x.webp"}]}}}]}`))
		case "/broken":
			w.Write([]byte("not json"))
		case "/outage":
			w.WriteHeader(503)
		default:
			w.WriteHeader(404)
		}
	}))
	defer server.Close()
	ctx := context.Background()
	b, err := loadEmoteSource(ctx, server.Client(), emoteSource{"BTTV", "channel", server.URL + "/bttv"})
	if err != nil || len(b) != 2 || b[1].Code != "Shared" || !b[1].ZeroWidth {
		t.Fatalf("BTTV shared/owned parsing: %v %v", b, err)
	}
	s, err := loadEmoteSource(ctx, server.Client(), emoteSource{"7TV", "channel", server.URL + "/user"})
	if err != nil || len(s) != 1 || s[0].Code != "Alias" || !s[0].ZeroWidth || s[0].URL != "https://cdn.7tv.app/emote/abc/2x.webp" {
		t.Fatalf("7TV set followup/alias/security: %v %v", s, err)
	}
	for _, provider := range []string{"BTTV", "7TV"} {
		got, err := loadEmoteSource(ctx, server.Client(), emoteSource{provider, "channel", server.URL + "/missing"})
		if err != nil || len(got) != 0 {
			t.Fatal("missing provider account should be empty")
		}
		for _, path := range []string{"/broken", "/outage", "/missing"} {
			if _, err := loadEmoteSource(ctx, server.Client(), emoteSource{provider, "global", server.URL + path}); err == nil {
				t.Fatal("failed global request should retain cache")
			}
		}
	}
}
func TestEmotePrecedence(t *testing.T) {
	sets := [][]ChatEmote{
		{{Code: "same", URL: "bttv-global"}, {Code: "channel", URL: "global"}},
		{{Code: "same", URL: "7tv-global"}},
		{{Code: "channel", URL: "bttv-channel"}},
		{{Code: "same", URL: "7tv-channel"}},
	}
	got := mergeEmotes(sets)
	if got["same"].URL != "7tv-channel" || got["channel"].URL != "bttv-channel" {
		t.Fatal("wrong emote precedence")
	}
}

func TestNativeTwitchFragments(t *testing.T) {
	raw := []byte(`{"text":"Kappa!Clap","fragments":[{"type":"emote","text":"Kappa","emote":{"id":"25","format":["static"]}},{"type":"text","text":"!"},{"type":"emote","text":"Clap","emote":{"id":"emotesv2_test","format":["static","animated"]}}]}`)
	parts := twitchChatFragments(raw)
	if len(parts) != 3 || parts[0].URL != "https://static-cdn.jtvnw.net/emoticons/v2/25/static/dark/2.0" || parts[2].URL != "https://static-cdn.jtvnw.net/emoticons/v2/emotesv2_test/animated/dark/2.0" {
		t.Fatal(parts)
	}
	a := testApp(t)
	a.captureChatLocked("native", TwitchEvent{ChatterID: "viewer", Message: raw})
	if len(a.chatFeed) != 1 || len(a.chatFeed[0].Fragments) != 3 {
		t.Fatal("fragments lost")
	}
	if twitchChatFragments([]byte(`{"text":"different","fragments":[{"text":"Kappa"}]}`)) != nil {
		t.Fatal("mismatched text")
	}
	bad := twitchChatFragments([]byte(`{"text":"Kappa","fragments":[{"type":"emote","text":"Kappa","emote":{"id":"../../bad"}}]}`))
	if len(bad) != 1 || bad[0].URL != "" {
		t.Fatal("unsafe URL")
	}
}

func TestNativeChannelEmoteCatalog(t *testing.T) {
	a := testApp(t)
	a.credentials.AccessToken = "test-token"
	a.credentials.ClientID = "client"
	a.credentials.ExpiresAt = time.Now().Add(time.Hour)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/chat/emotes" || r.URL.Query().Get("broadcaster_id") != a.channelID {
			t.Error("wrong channel request")
		}
		w.Write([]byte(`{"data":[{"id":"one","name":"ChannelOne","format":["static"]},{"id":"two","name":"ChannelTwo","format":["static","animated"]},{"id":"../bad","name":"Unsafe"}]}`))
	}))
	defer server.Close()
	old := twitchAPI
	twitchAPI = server.URL + "/"
	defer func() { twitchAPI = old }()
	got, err := a.loadNativeChannelEmotes(context.Background())
	if err != nil || len(got) != 2 {
		t.Fatalf("catalog: %v %v", got, err)
	}
	if got[0].URL != "https://static-cdn.jtvnw.net/emoticons/v2/one/static/dark/2.0" || got[1].URL != "https://static-cdn.jtvnw.net/emoticons/v2/two/animated/dark/2.0" {
		t.Fatal(got)
	}
}
