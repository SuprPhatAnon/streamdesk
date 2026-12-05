package main

import (
	"encoding/json"
	"html"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/gorilla/websocket"
)

func respond(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(v)
}
func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 128<<10)
	d := json.NewDecoder(r.Body)
	d.DisallowUnknownFields()
	if err := d.Decode(v); err != nil {
		http.Error(w, "Invalid request body", 400)
		return false
	}
	if err := d.Decode(new(any)); err != io.EOF {
		http.Error(w, "Invalid request body", 400)
		return false
	}
	return true
}
func (a *App) validHost(host string) bool {
	if a.publicURL != "" {
		u, _ := url.Parse(a.publicURL)
		if host == u.Host {
			return true
		}
	}
	h, p, e := net.SplitHostPort(host)
	_, port, _ := net.SplitHostPort(a.addr)
	return e == nil && p == port && (h == "localhost" || net.ParseIP(h) != nil && net.ParseIP(h).IsLoopback())
}
func (a *App) sameOrigin(r *http.Request) bool {
	u, e := url.Parse(r.Header.Get("Origin"))
	return e == nil && (u.Scheme == "http" && a.publicURL == "" || a.publicURL != "" && u.Scheme+"://"+u.Host == a.publicURL) && u.Host == r.Host && a.validHost(u.Host)
}
func (a *App) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/garden/legends", a.listGardenLegends)
	mux.HandleFunc("PUT /api/garden/legends/{login}", a.saveGardenLegend)
	mux.HandleFunc("DELETE /api/garden/legends/{login}", a.deleteGardenLegend)
	mux.HandleFunc("GET /garden-images/{file}", a.serveGardenImage)
	mux.HandleFunc("GET /api/media", a.listMedia)
	mux.HandleFunc("POST /api/media", a.uploadMedia)
	mux.HandleFunc("DELETE /api/media/{file}", a.deleteMedia)
	mux.HandleFunc("GET /media/{file}", a.serveMedia)
	files, _ := fs.Sub(assets, "web")
	mux.Handle("GET /static/", http.StripPrefix("/static/", http.FileServer(http.FS(files))))
	page := func(name string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			b, _ := fs.ReadFile(files, name)
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Write([]byte(strings.NewReplacer("{{BOT_NAME}}", html.EscapeString(a.botName()), "{{STREAMER_NAME}}", html.EscapeString(a.streamerName()), "{{STREAMER_LOGIN}}", html.EscapeString(a.channelLogin)).Replace(string(b))))
		}
	}
	mux.HandleFunc("GET /{$}", page("index.html"))
	mux.HandleFunc("POST /api/test/emotes", a.previewEmoteBounce)
	mux.HandleFunc("GET /overlay", page("overlay.html"))
	mux.HandleFunc("GET /overlay/ws", a.serveWS)
	mux.HandleFunc("GET /tts/{id}", a.serveTTS)
	mux.HandleFunc("GET /api/overlay-url", func(w http.ResponseWriter, r *http.Request) {
		link := "/overlay"
		if a.publicURL != "" {
			link = a.publicURL + link + "?key=" + url.QueryEscape(a.overlaySecret)
		}
		respond(w, map[string]string{"url": link})
	})
	mux.HandleFunc("GET /live", page("live.html"))
	mux.HandleFunc("GET /game-lab", page("game-lab.html"))
	mux.HandleFunc("GET /garden-lab", page("garden-lab.html"))
	mux.HandleFunc("PUT /api/obs", a.saveOBS)
	mux.HandleFunc("POST /api/obs/scene", a.switchOBSScene)
	mux.HandleFunc("POST /api/ads/start", a.startAd)
	mux.HandleFunc("GET /api/state", func(w http.ResponseWriter, r *http.Request) {
		a.mu.Lock()
		defer a.mu.Unlock()
		respond(w, a.snapshotLocked())
	})
	mux.HandleFunc("GET /api/status", func(w http.ResponseWriter, r *http.Request) {
		a.mu.Lock()
		defer a.mu.Unlock()
		respond(w, map[string]any{"status": a.status, "login": a.credentials.Login, "clientId": a.credentials.ClientID, "hasSecret": a.credentials.ClientSecret != "", "authorized": a.credentials.AccessToken != "", "scopes": a.credentials.Scopes, "redirectUri": a.redirectURI(), "botAuthorized": a.botReady, "botModeratorAuthorized": a.botModeratorReady, "botEnabled": true, "chatSender": a.botLogin, "streamerName": a.streamerName(), "botName": a.botName(), "channelLogin": a.channelLogin, "botMessage": a.botMessage, "channelId": a.channelID, "botId": func() string {
			if a.isChatBot(a.credentials.Bot) {
				return a.credentials.Bot.UserID
			}
			return ""
		}(), "webhookUrl": a.webhookURL})
	})
	mux.HandleFunc("PUT /api/settings", func(w http.ResponseWriter, r *http.Request) {
		var s Settings
		if !decode(w, r, &s) {
			return
		}
		if err := validateSettings(s); err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		a.mediaMu.Lock()
		defer a.mediaMu.Unlock()
		if err := a.checkMediaFiles(s); err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		a.mu.Lock()
		defer a.mu.Unlock()
		old := a.settings
		a.settings = s
		if a.saveLocked() != nil {
			a.settings = old
			http.Error(w, "Cannot save settings", 500)
			return
		}
		a.broadcastLocked("settings", s)
		respond(w, s)
	})
	mux.HandleFunc("GET /api/watchtime", func(w http.ResponseWriter, r *http.Request) {
		a.mu.Lock()
		defer a.mu.Unlock()
		respond(w, map[string]any{"trackedViewers": len(a.watchTime.Seconds), "lastSample": a.watchSampleAt, "error": a.watchError, "tracking": !a.watchSampleAt.IsZero()})
	})
	mux.HandleFunc("POST /api/test", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Kind     string `json:"kind"`
			Text     string `json:"text"`
			Bits     *int   `json:"bits"`
			RewardID string `json:"rewardId"`
			Tier     string `json:"tier"`
			Command  string `json:"command"`
			Login    string `json:"login"`
		}
		if !decode(w, r, &in) {
			return
		}
		if in.Kind == "firstchat" {
			a.mu.Lock()
			defer a.mu.Unlock()
			for _, g := range a.settings.FirstChats {
				if strings.EqualFold(g.Login, in.Login) {
					a.firstChatAlertLocked(g, g.Login, true)
					respond(w, map[string]bool{"ok": true})
					return
				}
			}
			http.Error(w, "Unknown first-chat user", 400)
			return
		}
		if in.Kind == "command" {
			a.mu.Lock()
			defer a.mu.Unlock()
			for _, c := range a.settings.Commands {
				if c.Name == in.Command {
					a.commandAlertLocked(randomID(), c, "SampleViewer", map[string]string{"user": "SampleViewer", "channel": a.credentials.Login, "lifetime": "0", "stream": "0"}, true)
					respond(w, map[string]bool{"ok": true})
					return
				}
			}
			http.Error(w, "Unknown command", 400)
			return
		}
		kind, e, err := testEvent(in.Kind)
		if err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		if len([]rune(in.Text)) > 240 {
			http.Error(w, "Preview text must be at most 240 characters", 400)
			return
		}
		e.Input = in.Text
		if in.Tier != "" {
			if (in.Kind != "subscription" && in.Kind != "resub") || !validSubscriptionRuleKey(in.Kind+":"+in.Tier) {
				http.Error(w, "Invalid preview subscription tier", 400)
				return
			}
			prime := in.Tier == "prime"
			e.Prime = &prime
			e.Tier = in.Tier
			if prime {
				e.Tier = "1000"
			}
		}
		if in.Bits != nil {
			if *in.Bits < 1 || *in.Bits > 1000000 {
				http.Error(w, "Invalid bits amount", 400)
				return
			}
			e.Bits = *in.Bits
		}
		if in.RewardID != "" {
			a.mu.Lock()
			for _, reward := range a.settings.Rewards {
				if reward.ID == in.RewardID {
					e.Reward.ID = reward.ID
					e.Reward.Title = reward.Title
				}
			}
			a.mu.Unlock()
		}
		a.processEvent(randomID(), kind, e, true)
		respond(w, map[string]bool{"ok": true})
	})
	mux.HandleFunc("POST /api/test/garden", a.previewGarden)
	mux.HandleFunc("POST /api/clear", func(w http.ResponseWriter, r *http.Request) {
		a.mu.Lock()
		defer a.mu.Unlock()
		old := a.ad
		a.ad = Ad{}
		if a.saveLocked() != nil {
			a.ad = old
			http.Error(w, "Cannot clear state", 500)
			return
		}
		a.ttsClearedAt = time.Now()
		a.broadcastLocked("clear", nil)
		respond(w, map[string]bool{"ok": true})
	})
	mux.HandleFunc("POST /api/twitch/app", a.saveTwitchApp)
	mux.HandleFunc("POST /api/twitch/disconnect", a.disconnectTwitch)
	mux.HandleFunc("GET /api/twitch/rewards", a.listRewards)
	mux.HandleFunc("POST /api/twitch/rewards", a.mutateReward)
	mux.HandleFunc("PATCH /api/twitch/rewards/{id}", a.mutateReward)
	mux.HandleFunc("POST /api/twitch/rewards/copy", a.copyReward)
	mux.HandleFunc("GET /api/predictions", a.getPredictions)
	mux.HandleFunc("POST /api/predictions", a.createPrediction)
	mux.HandleFunc("PATCH /api/predictions/{id}", a.updatePrediction)
	mux.HandleFunc("GET /api/twitch/categories", a.searchCategories)
	mux.HandleFunc("GET /api/reward-groups", a.getRewardGroups)
	mux.HandleFunc("POST /api/reward-groups", a.saveRewardGroup)
	mux.HandleFunc("DELETE /api/reward-groups/{id}", a.deleteRewardGroup)
	mux.HandleFunc("GET /auth/twitch", a.beginOAuth)
	mux.HandleFunc("GET /auth/callback", a.finishOAuth)
	mux.HandleFunc("GET /ws", a.serveWS)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Clacks-Overhead", "GNU Terry Pratchett")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Cache-Control", "no-store")
		socketOrigin := "ws://" + a.addr + " ws://localhost:" + strings.Split(a.addr, ":")[len(strings.Split(a.addr, ":"))-1]
		if a.publicURL != "" {
			socketOrigin = "wss://" + strings.TrimPrefix(a.publicURL, "https://")
		}
		imageSources := ""
		if r.URL.Path == "/live" || r.URL.Path == "/overlay" {
			imageSources = " https://cdn.betterttv.net https://cdn.7tv.app https://static-cdn.jtvnw.net"
		}
		w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; connect-src 'self' "+socketOrigin+"; img-src 'self' data:"+imageSources+"; frame-ancestors 'self'; base-uri 'none'; form-action 'self'")
		if !a.validHost(r.Host) {
			http.Error(w, "Invalid host", 403)
			return
		}
		if !a.authenticate(w, r) {
			return
		}
		if r.Method == "GET" && r.URL.Path == "/overlay" && r.URL.Query().Has("key") {
			http.Redirect(w, r, "/overlay", http.StatusSeeOther)
			return
		}
		if r.Method != "GET" && r.Method != "HEAD" {
			if r.Header.Get("X-Streamdesk") != "1" || r.Header.Get("Origin") != "" && !a.sameOrigin(r) {
				http.Error(w, "Same-origin request required", 403)
				return
			}
		}
		mux.ServeHTTP(w, r)
	})
}
func (a *App) serveWS(w http.ResponseWriter, r *http.Request) {
	u := websocket.Upgrader{CheckOrigin: a.sameOrigin}
	c, err := u.Upgrade(w, r, http.Header{"X-Clacks-Overhead": []string{"GNU Terry Pratchett"}})
	if err != nil {
		return
	}
	defer c.Close()
	c.SetReadLimit(1024)
	ch := make(chan []byte, 64)
	a.mu.Lock()
	a.clients[ch] = true
	b, _ := json.Marshal(map[string]any{"type": "snapshot", "data": a.snapshotLocked()})
	ch <- b
	a.mu.Unlock()
	defer func() { a.mu.Lock(); delete(a.clients, ch); a.mu.Unlock() }()
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			if _, _, e := c.ReadMessage(); e != nil {
				return
			}
		}
	}()
	ticker := time.NewTicker(25 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-done:
			return
		case b, ok := <-ch:
			if !ok {
				return
			}
			if r.URL.Path == "/overlay/ws" {
				b = overlayMessage(b)
				if b == nil {
					continue
				}
			}
			c.SetWriteDeadline(time.Now().Add(5 * time.Second))
			if c.WriteMessage(websocket.TextMessage, b) != nil {
				return
			}
		case <-ticker.C:
			c.SetWriteDeadline(time.Now().Add(5 * time.Second))
			if c.WriteMessage(websocket.PingMessage, nil) != nil {
				return
			}
		}
	}
}
