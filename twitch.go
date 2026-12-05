package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"time"

	"github.com/gorilla/websocket"
)

var httpClient = &http.Client{Timeout: 12 * time.Second}
var twitchAPI = "https://api.twitch.tv/helix/"
var tokenURL = "https://id.twitch.tv/oauth2/token"
var validateURL = "https://id.twitch.tv/oauth2/validate"

const eventSocket = "wss://eventsub.wss.twitch.tv/ws?keepalive_timeout_seconds=30"

// The configured streamer owns channel reception and management.
// The separate chat bot is pinned by login and ID.
var scopes = []string{
	"channel:read:redemptions", "channel:read:subscriptions", "moderator:read:followers",
	"bits:read", "channel:read:ads", "user:read:chat", "user:write:chat", "channel:bot", "user:bot",
	"channel:manage:redemptions", "channel:manage:ads", "channel:edit:commercial",
	"channel:manage:broadcast", "channel:manage:polls", "channel:manage:predictions",
	"channel:manage:raids", "channel:manage:schedule", "channel:manage:moderators",
	"channel:manage:vips", "channel:manage:clips", "clips:edit", "channel:manage:videos",
	"channel:manage:extensions", "channel:manage:guest_star",
	"channel:read:charity", "channel:read:editors", "channel:read:goals", "channel:read:hype_train",
	"user:read:broadcast", "channel:moderate", "moderation:read",
	"moderator:manage:automod", "moderator:manage:automod_settings",
	"moderator:manage:banned_users", "moderator:manage:blocked_terms",
	"moderator:manage:chat_messages", "moderator:manage:chat_settings",
	"moderator:read:chatters", "moderator:manage:shield_mode",
	"moderator:manage:shoutouts", "moderator:read:suspicious_users",
	"moderator:manage:suspicious_users", "moderator:manage:unban_requests",
	"moderator:manage:warnings",
}

var chatBotScopes = []string{"user:read:chat", "user:write:chat", "user:bot"}

var botModeratorScopes = []string{
	"moderation:read", "moderator:read:followers", "moderator:read:chatters", "moderator:read:moderators", "moderator:read:vips",
	"moderator:manage:announcements", "moderator:manage:automod", "moderator:manage:automod_settings",
	"moderator:manage:banned_users", "moderator:manage:blocked_terms", "moderator:manage:chat_messages", "moderator:manage:chat_settings",
	"moderator:manage:shield_mode", "moderator:manage:shoutouts", "moderator:read:suspicious_users", "moderator:manage:suspicious_users",
	"moderator:manage:unban_requests", "moderator:manage:warnings",
}
var botOAuthScopes = append(append([]string{}, chatBotScopes...), botModeratorScopes...)

func (a *App) isChatBot(c *Credentials) bool {
	return c != nil && c.UserID == a.botID && c.UserID != a.channelID && strings.EqualFold(c.Login, a.botLogin)
}
func hasScopes(c Credentials, required []string) bool {
	for _, want := range required {
		found := false
		for _, got := range c.Scopes {
			if got == want {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

func randomID() string {
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		panic("secure random unavailable")
	}
	return hex.EncodeToString(b)
}

func (a *App) redirectURI() string {
	if a.publicURL != "" {
		return a.publicURL + "/auth/callback"
	}
	_, port, _ := net.SplitHostPort(a.addr)
	return "http://localhost:" + port + "/auth/callback"
}
func (a *App) signalRestart() {
	select {
	case a.restart <- struct{}{}:
	default:
	}
}
func (a *App) saveTwitchApp(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ClientID     string `json:"clientId"`
		ClientSecret string `json:"clientSecret"`
	}
	if !decode(w, r, &in) {
		return
	}
	in.ClientID = strings.TrimSpace(in.ClientID)
	in.ClientSecret = strings.TrimSpace(in.ClientSecret)
	if len(in.ClientID) < 5 || len(in.ClientID) > 200 || len(in.ClientSecret) > 200 {
		http.Error(w, "Enter a valid Twitch application client ID", 400)
		return
	}
	a.authMu.Lock()
	defer a.authMu.Unlock()
	a.mu.Lock()
	defer a.mu.Unlock()
	c := a.credentials
	if c.ClientID != in.ClientID {
		c = Credentials{ClientID: in.ClientID}
	}
	if in.ClientSecret != "" {
		c.ClientSecret = in.ClientSecret
	}
	if c.ClientSecret == "" {
		http.Error(w, "A client secret is required", 400)
		return
	}
	if err := writeJSON(filepath.Join(a.dir, "credentials.json"), c); err != nil {
		http.Error(w, "Cannot save credentials", 500)
		return
	}
	a.credentials = c
	a.appToken = Credentials{}
	a.botReady = false
	a.botModeratorReady = false
	a.botMessage = "Connect " + a.botName() + " to enable chat replies."
	a.signalRestart()
	respond(w, map[string]bool{"ok": true})
}
func (a *App) disconnectTwitch(w http.ResponseWriter, r *http.Request) {
	a.authMu.Lock()
	defer a.authMu.Unlock()
	a.mu.Lock()
	defer a.mu.Unlock()
	c := Credentials{ClientID: a.credentials.ClientID, ClientSecret: a.credentials.ClientSecret}
	if writeJSON(filepath.Join(a.dir, "credentials.json"), c) != nil {
		http.Error(w, "Cannot save credentials", 500)
		return
	}
	a.credentials = c
	a.botReady = false
	a.botModeratorReady = false
	a.botMessage = "Connect " + a.botName() + " to enable chat replies."
	a.status = Status{Message: "Disconnected", Subscriptions: map[string]string{}}
	a.signalRestart()
	respond(w, map[string]bool{"ok": true})
}
func (a *App) beginOAuth(w http.ResponseWriter, r *http.Request) {
	bot := r.URL.Query().Get("role") == "bot"
	oauthURL, _ := url.Parse(a.redirectURI())
	if r.Host != oauthURL.Host {
		http.Redirect(w, r, oauthURL.Scheme+"://"+oauthURL.Host+r.URL.RequestURI(), http.StatusFound)
		return
	}
	a.mu.Lock()
	c := a.credentials
	if c.ClientID == "" || c.ClientSecret == "" {
		a.mu.Unlock()
		http.Redirect(w, r, "/?error=app-required", 303)
		return
	}
	for s, t := range a.oauth {
		if time.Now().After(t) {
			delete(a.oauth, s)
			delete(a.oauthBot, s)
		}
	}
	state := randomID()
	a.oauth[state] = time.Now().Add(10 * time.Minute)
	a.oauthBot[state] = bot
	requested := scopes
	if bot {
		requested = botOAuthScopes
	}
	a.mu.Unlock()
	http.SetCookie(w, &http.Cookie{Name: "streamdesk_oauth", Value: state, Path: "/auth", HttpOnly: true, SameSite: http.SameSiteLaxMode, Secure: a.publicURL != "", MaxAge: 600})
	q := url.Values{"client_id": {c.ClientID}, "redirect_uri": {a.redirectURI()}, "response_type": {"code"}, "scope": {strings.Join(requested, " ")}, "state": {state}, "force_verify": {"true"}}
	http.Redirect(w, r, "https://id.twitch.tv/oauth2/authorize?"+q.Encode(), 302)
}
func tokenExchange(ctx context.Context, form url.Values) (Credentials, error) {
	req, _ := http.NewRequestWithContext(ctx, "POST", tokenURL, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	res, err := httpClient.Do(req)
	if err != nil {
		return Credentials{}, errors.New("Twitch token service unavailable")
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return Credentials{}, fmt.Errorf("Twitch authorization failed (%d)", res.StatusCode)
	}
	var t struct {
		Access  string   `json:"access_token"`
		Refresh string   `json:"refresh_token"`
		Expires int      `json:"expires_in"`
		Scope   []string `json:"scope"`
	}
	if json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&t) != nil || t.Access == "" {
		return Credentials{}, errors.New("invalid Twitch token response")
	}
	return Credentials{AccessToken: t.Access, RefreshToken: t.Refresh, ExpiresAt: time.Now().Add(time.Duration(t.Expires) * time.Second), Scopes: t.Scope}, nil
}
func validateToken(ctx context.Context, c Credentials) (Credentials, error) {
	req, _ := http.NewRequestWithContext(ctx, "GET", validateURL, nil)
	req.Header.Set("Authorization", "OAuth "+c.AccessToken)
	res, err := httpClient.Do(req)
	if err != nil {
		return c, errors.New("Twitch token validation unavailable")
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return c, fmt.Errorf("Twitch token validation failed (%d)", res.StatusCode)
	}
	var v struct {
		ClientID string   `json:"client_id"`
		UserID   string   `json:"user_id"`
		Login    string   `json:"login"`
		Scopes   []string `json:"scopes"`
		Expires  int      `json:"expires_in"`
	}
	if json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&v) != nil || v.UserID == "" || v.ClientID != c.ClientID {
		return c, errors.New("Twitch account does not match this application")
	}
	c.UserID = v.UserID
	c.Login = v.Login
	c.Scopes = v.Scopes
	c.ExpiresAt = time.Now().Add(time.Duration(v.Expires) * time.Second)
	return c, nil
}
func (a *App) finishOAuth(w http.ResponseWriter, r *http.Request) {
	state := r.URL.Query().Get("state")
	cookie, err := r.Cookie("streamdesk_oauth")
	a.mu.Lock()
	expiry, ok := a.oauth[state]
	bot := a.oauthBot[state]
	delete(a.oauthBot, state)
	delete(a.oauth, state)
	a.mu.Unlock()
	if err != nil || state == "" || cookie.Value != state || !ok || time.Now().After(expiry) {
		http.Error(w, "Authorization expired. Connect Twitch again.", 400)
		return
	}
	http.SetCookie(w, &http.Cookie{Name: "streamdesk_oauth", Path: "/auth", MaxAge: -1, Secure: a.publicURL != "", HttpOnly: true, SameSite: http.SameSiteLaxMode})
	if r.URL.Query().Get("error") != "" {
		http.Redirect(w, r, "/?error=authorization-declined", 303)
		return
	}
	a.authMu.Lock()
	defer a.authMu.Unlock()
	a.mu.Lock()
	old := a.credentials
	a.mu.Unlock()
	c, err := tokenExchange(r.Context(), url.Values{"client_id": {old.ClientID}, "client_secret": {old.ClientSecret}, "code": {r.URL.Query().Get("code")}, "grant_type": {"authorization_code"}, "redirect_uri": {a.redirectURI()}})
	if err != nil {
		http.Redirect(w, r, "/?error=authorization-failed", 303)
		return
	}
	c.ClientID = old.ClientID
	c.ClientSecret = old.ClientSecret
	c, err = validateToken(r.Context(), c)
	if err != nil {
		http.Redirect(w, r, "/?error=validation-failed", 303)
		return
	}
	if bot {
		if !a.isChatBot(&c) || (old.Bot != nil && a.isChatBot(old.Bot) && old.Bot.UserID != c.UserID) {
			http.Redirect(w, r, "/?error=wrong-bot-account", 303)
			return
		}
		if !hasScopes(c, botOAuthScopes) {
			http.Redirect(w, r, "/?error=bot-permissions", 303)
			return
		}
		botCredentials := c
		old.Bot = &botCredentials
		c = old
	} else {
		if c.UserID != a.channelID || !strings.EqualFold(c.Login, a.channelLogin) {
			http.Redirect(w, r, "/?error=wrong-account", 303)
			return
		}
		c.Bot = old.Bot
	}
	if writeJSON(filepath.Join(a.dir, "credentials.json"), c) != nil {
		http.Error(w, "Cannot save authorization", 500)
		return
	}
	a.mu.Lock()
	a.credentials = c
	if bot {
		a.botReady = true
		a.botModeratorReady = true
		a.botMessage = "Chat replies are sent as " + a.botName() + "."
	}
	a.mu.Unlock()
	a.signalRestart()
	http.Redirect(w, r, "/?connected=1", 303)
}
func (a *App) token(ctx context.Context, force bool) (Credentials, error) {
	return a.roleToken(ctx, force, false)
}
func (a *App) roleToken(ctx context.Context, force, bot bool) (Credentials, error) {
	a.authMu.Lock()
	defer a.authMu.Unlock()
	a.mu.Lock()
	bundle := a.credentials
	c := bundle
	if bot {
		if !a.isChatBot(bundle.Bot) {
			a.mu.Unlock()
			return Credentials{}, errors.New("Connect " + a.botName() + " to enable chat replies")
		}
		c = *bundle.Bot
		c.ClientID, c.ClientSecret = bundle.ClientID, bundle.ClientSecret
	}
	a.mu.Unlock()
	if c.AccessToken == "" {
		return c, errors.New("Connect Twitch first")
	}
	if !force && time.Until(c.ExpiresAt) > time.Minute {
		return c, nil
	}
	t, err := tokenExchange(ctx, url.Values{"client_id": {c.ClientID}, "client_secret": {c.ClientSecret}, "grant_type": {"refresh_token"}, "refresh_token": {c.RefreshToken}})
	if err != nil {
		return c, err
	}
	c.AccessToken = t.AccessToken
	if t.RefreshToken != "" {
		c.RefreshToken = t.RefreshToken
	}
	c.ExpiresAt = t.ExpiresAt
	c.Scopes = t.Scopes
	if bot {
		bundle.Bot = &c
	} else {
		bundle = c
	}
	if err = writeJSON(filepath.Join(a.dir, "credentials.json"), bundle); err != nil {
		return c, errors.New("Cannot persist refreshed authorization")
	}
	a.mu.Lock()
	a.credentials = bundle
	a.mu.Unlock()
	return c, nil
}
func (a *App) helix(ctx context.Context, method, path string, body any, out any) error {
	return a.helixToken(ctx, method, path, body, out, a.token)
}
func (a *App) helixToken(ctx context.Context, method, path string, body any, out any, token func(context.Context, bool) (Credentials, error)) error {
	var b []byte
	if body != nil {
		b, _ = json.Marshal(body)
	}
	for attempt := 0; attempt < 2; attempt++ {
		c, err := token(ctx, attempt == 1)
		if err != nil {
			return err
		}
		req, err := http.NewRequestWithContext(ctx, method, twitchAPI+path, bytes.NewReader(b))
		if err != nil {
			return errors.New("invalid Twitch request")
		}
		req.Header.Set("Authorization", "Bearer "+c.AccessToken)
		req.Header.Set("Client-Id", c.ClientID)
		req.Header.Set("Content-Type", "application/json")
		res, err := httpClient.Do(req)
		if err != nil {
			return errors.New("Twitch API unavailable")
		}
		if res.StatusCode == 401 && attempt == 0 {
			res.Body.Close()
			continue
		}
		if res.StatusCode < 200 || res.StatusCode >= 300 {
			res.Body.Close()
			return apiError(res.StatusCode)
		}
		if out != nil {
			err = json.NewDecoder(io.LimitReader(res.Body, 2<<20)).Decode(out)
		}
		res.Body.Close()
		return err
	}
	return errors.New("Twitch authorization expired")
}

type socketMessage struct {
	Metadata struct {
		ID   string `json:"message_id"`
		Type string `json:"message_type"`
	} `json:"metadata"`
	Payload struct {
		Session struct {
			ID        string `json:"id"`
			Keepalive int    `json:"keepalive_timeout_seconds"`
			Reconnect string `json:"reconnect_url"`
		} `json:"session"`
		Subscription struct {
			Type   string `json:"type"`
			Status string `json:"status"`
		} `json:"subscription"`
		Event TwitchEvent `json:"event"`
	} `json:"payload"`
}

func (a *App) subscribe(ctx context.Context, session string) {
	a.mu.Lock()
	id := a.credentials.UserID
	a.status.Subscriptions = map[string]string{}
	a.mu.Unlock()
	types := []string{"channel.chat.notification", "channel.raid", "channel.follow", "channel.cheer", "channel.subscribe", "channel.subscription.gift", "channel.subscription.message", "channel.channel_points_custom_reward_redemption.add", "channel.ad_break.begin", "channel.chat.message", "channel.chat.message_delete", "channel.chat.clear", "channel.chat.clear_user_messages", "channel.channel_points_custom_reward_redemption.update", "stream.online", "stream.offline", "channel.update", "channel.prediction.begin", "channel.prediction.progress", "channel.prediction.lock", "channel.prediction.end"}
	for _, kind := range types {
		if ctx.Err() != nil {
			return
		}
		version := "1"
		if kind == "channel.update" {
			version = "2"
		}
		condition := map[string]string{"broadcaster_user_id": id}
		if kind == "channel.raid" {
			condition = map[string]string{"to_broadcaster_user_id": id}
		}
		if kind == "channel.follow" {
			version = "2"
			condition["moderator_user_id"] = id
		}
		if strings.HasPrefix(kind, "channel.chat.") {
			condition["user_id"] = id
		}
		body := map[string]any{"type": kind, "version": version, "condition": condition, "transport": map[string]string{"method": "websocket", "session_id": session}}
		err := a.helix(ctx, "POST", "eventsub/subscriptions", body, nil)
		status := "enabled"
		if err != nil {
			status = err.Error()
		}
		a.mu.Lock()
		a.status.Subscriptions[kind] = status
		a.mu.Unlock()
	}
}
func validReconnect(raw string) bool {
	u, e := url.Parse(raw)
	return e == nil && u.Scheme == "wss" && u.Hostname() == "eventsub.wss.twitch.tv" && u.User == nil && (u.Port() == "" || u.Port() == "443")
}
func openTwitchSocket(ctx context.Context, endpoint string) (*websocket.Conn, socketMessage, error) {
	var m socketMessage
	c, _, err := websocket.DefaultDialer.DialContext(ctx, endpoint, nil)
	if err != nil {
		return nil, m, errors.New("Cannot connect to Twitch EventSub")
	}
	c.SetReadLimit(2 << 20)
	c.SetReadDeadline(time.Now().Add(15 * time.Second))
	if err = c.ReadJSON(&m); err != nil || m.Metadata.Type != "session_welcome" || m.Payload.Session.ID == "" {
		c.Close()
		return nil, m, errors.New("Twitch did not send a valid welcome")
	}
	return c, m, nil
}
func (a *App) session(ctx context.Context) error {
	c, err := a.token(ctx, false)
	if err != nil {
		return err
	}
	validated, err := validateToken(ctx, c)
	if err != nil {
		c, err = a.token(ctx, true)
		if err != nil {
			return err
		}
		validated, err = validateToken(ctx, c)
		if err != nil {
			return err
		}
	}
	if validated.UserID != a.channelID || !strings.EqualFold(validated.Login, a.channelLogin) {
		return errors.New("Authorize " + a.channelLogin + " as the broadcaster")
	}
	a.mu.Lock()
	a.credentials.UserID = validated.UserID
	a.credentials.Login = validated.Login
	a.credentials.Scopes = validated.Scopes
	a.mu.Unlock()
	conn, welcome, err := openTwitchSocket(ctx, eventSocket)
	if err != nil {
		return err
	}
	defer func() { conn.Close() }()
	sessionCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	// Close blocked readers on cancellation; replacement connections get their own watcher.
	watch := func(c *websocket.Conn, done chan struct{}) {
		go func() {
			select {
			case <-sessionCtx.Done():
				c.Close()
			case <-done:
			}
		}()
	}
	done := make(chan struct{})
	watch(conn, done)
	defer func() { close(done) }()
	a.setStatus(true, "Connected to Twitch")
	go a.subscribe(sessionCtx, welcome.Payload.Session.ID)
	keepalive := welcome.Payload.Session.Keepalive
	if keepalive <= 0 {
		keepalive = 30
	}
	for {
		conn.SetReadDeadline(time.Now().Add(time.Duration(keepalive+5) * time.Second))
		var m socketMessage
		if conn.ReadJSON(&m) != nil {
			return errors.New("Twitch connection lost; reconnecting")
		}
		switch m.Metadata.Type {
		case "notification":
			if err := a.processEvent(m.Metadata.ID, m.Payload.Subscription.Type, m.Payload.Event, false); err != nil {
				return err
			}
		case "session_reconnect":
			if !validReconnect(m.Payload.Session.Reconnect) {
				return errors.New("Invalid Twitch reconnect address")
			}
			next, w, err := openTwitchSocket(sessionCtx, m.Payload.Session.Reconnect)
			if err != nil {
				return err
			}
			// Twitch transfers subscriptions; retain the old connection until the new welcome.
			conn.Close()
			close(done)
			conn = next
			done = make(chan struct{})
			watch(conn, done)
			if w.Payload.Session.Keepalive > 0 {
				keepalive = w.Payload.Session.Keepalive
			}
		case "revocation":
			a.mu.Lock()
			a.status.Subscriptions[m.Payload.Subscription.Type] = "revoked: " + m.Payload.Subscription.Status
			a.status.Message = "A Twitch permission was revoked; reconnect your account"
			a.mu.Unlock()
		}
	}
}
func (a *App) runTwitch(ctx context.Context) {
	go a.runStreamTracking(ctx)
	go a.runChatAuthorization(ctx)
	go a.chatWorker(ctx)
	if a.webhookURL != "" {
		a.runWebhooks(ctx)
		return
	}
	for {
		a.mu.Lock()
		authorized := a.credentials.AccessToken != ""
		a.mu.Unlock()
		if !authorized {
			select {
			case <-ctx.Done():
				return
			case <-a.restart:
				continue
			}
		}
		sessionCtx, cancel := context.WithCancel(ctx)
		result := make(chan error, 1)
		go func() { result <- a.session(sessionCtx) }()
		hourly := time.NewTicker(time.Hour)
		running := true
		for running {
			select {
			case <-ctx.Done():
				cancel()
				hourly.Stop()
				<-result
				return
			case <-a.restart:
				cancel()
				<-result
				running = false
			case <-hourly.C:
				c, err := a.token(sessionCtx, false)
				if err == nil {
					_, err = validateToken(sessionCtx, c)
				}
				if err != nil {
					a.setStatus(false, "Twitch authorization needs attention")
					cancel()
					<-result
					running = false
				}
			case err := <-result:
				if err != nil {
					a.setStatus(false, err.Error())
				}
				running = false
			}
		}
		cancel()
		hourly.Stop()
		select {
		case <-ctx.Done():
			return
		case <-a.restart:
		case <-time.After(3 * time.Second):
		}
	}
}
func (a *App) chatWorker(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case reply := <-a.chatQueue:
			a.mu.Lock()
			c := a.credentials
			staleWarning := reply.AdWarning != nil && !a.adWarningValidLocked(reply.AdWarning, time.Now())
			a.mu.Unlock()
			if staleWarning {
				continue
			}
			if c.UserID != reply.UserID || c.UserID != a.channelID || c.AccessToken == "" {
				continue
			}
			bot, err := a.validateChatAuthorization(ctx)
			if err != nil {
				continue
			}

			a.mu.Lock()
			staleWarning = reply.AdWarning != nil && !a.adWarningValidLocked(reply.AdWarning, time.Now())
			a.mu.Unlock()
			if staleWarning {
				continue
			}

			var out struct {
				Data []struct {
					Sent bool `json:"is_sent"`
				} `json:"data"`
			}
			err = a.helixToken(ctx, "POST", "chat/messages", map[string]any{"broadcaster_id": c.UserID, "sender_id": bot.UserID, "message": reply.Text, "for_source_only": true}, &out, a.applicationToken)
			if err != nil || len(out.Data) == 0 || !out.Data[0].Sent {
				a.mu.Lock()
				a.status.Message = "A chat reply could not be sent; check Twitch permissions and rate limits"
				a.mu.Unlock()
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(2 * time.Second):
			}
		}
	}
}

// Validate independently so a missing chat account does not interrupt channel events.
func (a *App) validateChatAuthorization(ctx context.Context) (Credentials, error) {
	c, err := a.roleToken(ctx, false, true)
	if err == nil {
		c, err = validateToken(ctx, c)
		if err != nil {
			c, err = a.roleToken(ctx, true, true)
			if err == nil {
				c, err = validateToken(ctx, c)
			}
		}
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if err == nil && (!a.isChatBot(&c) || a.credentials.Bot == nil || c.UserID != a.credentials.Bot.UserID || c.AccessToken != a.credentials.Bot.AccessToken || !hasScopes(c, chatBotScopes)) {
		err = errors.New("Reconnect " + a.botName() + " to grant chat permissions")
	}
	a.botReady = err == nil
	a.botModeratorReady = err == nil && hasScopes(c, botModeratorScopes)
	a.botMessage = "Chat replies are sent as " + a.botName() + "."
	if err == nil && !a.botModeratorReady {
		a.botMessage += " Reconnect " + a.botName() + " to grant moderator permissions."
	}
	if err != nil {
		a.botMessage = "Connect " + a.botName() + " to enable chat replies."
	}
	return c, err
}
func (a *App) runChatAuthorization(ctx context.Context) {
	ticker := time.NewTicker(time.Hour)
	defer ticker.Stop()
	for {
		a.validateChatAuthorization(ctx)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
