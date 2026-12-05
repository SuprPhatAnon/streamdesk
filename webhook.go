package main

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path/filepath"
	"reflect"
	"strings"
	"time"
)

type apiError int

func (e apiError) Error() string { return fmt.Sprintf("Twitch API returned %d", int(e)) }

func (a *App) applicationToken(ctx context.Context, force bool) (Credentials, error) {
	a.authMu.Lock()
	defer a.authMu.Unlock()
	a.mu.Lock()
	c, cached := a.credentials, a.appToken
	a.mu.Unlock()
	if c.ClientID == "" || c.ClientSecret == "" {
		return Credentials{}, errors.New("Configure the Twitch application first")
	}
	if !force && cached.ClientID == c.ClientID && time.Until(cached.ExpiresAt) > time.Minute {
		return cached, nil
	}
	t, err := tokenExchange(ctx, url.Values{"client_id": {c.ClientID}, "client_secret": {c.ClientSecret}, "grant_type": {"client_credentials"}})
	if err != nil {
		return Credentials{}, err
	}
	t.ClientID = c.ClientID
	a.mu.Lock()
	a.appToken = t
	a.mu.Unlock()
	return t, nil
}

type webhookSubscription struct {
	CreatedAt time.Time         `json:"created_at"`
	ID        string            `json:"id"`
	Type      string            `json:"type"`
	Version   string            `json:"version"`
	Status    string            `json:"status"`
	Condition map[string]string `json:"condition"`
	Transport struct {
		Method   string `json:"method"`
		Callback string `json:"callback"`
	} `json:"transport"`
}

// Twitch may return an omitted optional reward filter as empty or null.
// Both mean all rewards; a nonempty filter must remain a distinct subscription.
func matchingCondition(kind string, actual, expected map[string]string) bool {
	for key, value := range expected {
		got, present := actual[key]
		if !present || got != value {
			return false
		}
	}
	for key, value := range actual {
		if _, present := expected[key]; present {
			continue
		}
		if kind == "channel.raid" && key == "from_broadcaster_user_id" && value == "" {
			continue
		}
		if (kind == "channel.channel_points_custom_reward_redemption.add" || kind == "channel.channel_points_custom_reward_redemption.update") && key == "reward_id" && value == "" {
			continue
		}
		return false
	}
	return true
}

func (a *App) webhookRoutes() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Clacks-Overhead", "GNU Terry Pratchett")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "no-store")
		endpoint, _ := url.Parse(a.webhookURL)
		if endpoint == nil || r.Host != endpoint.Host {
			http.Error(w, "Invalid host", 403)
			return
		}
		if r.URL.Path != "/eventsub" {
			http.NotFound(w, r)
			return
		}
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", "POST")
			w.WriteHeader(405)
			return
		}
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
		if err != nil {
			http.Error(w, "Invalid body", 400)
			return
		}
		id := r.Header.Get("Twitch-Eventsub-Message-Id")
		timestamp := r.Header.Get("Twitch-Eventsub-Message-Timestamp")
		sent, err := time.Parse(time.RFC3339Nano, timestamp)
		if err != nil || id == "" || len(id) > 512 || time.Since(sent) > 10*time.Minute || time.Until(sent) > time.Minute {
			http.Error(w, "Invalid message", 403)
			return
		}
		mac := hmac.New(sha256.New, []byte(a.webhookSecret))
		mac.Write([]byte(id + timestamp))
		mac.Write(body)
		signature := "sha256=" + hex.EncodeToString(mac.Sum(nil))
		if a.webhookSecret == "" || !hmac.Equal([]byte(signature), []byte(r.Header.Get("Twitch-Eventsub-Message-Signature"))) {
			http.Error(w, "Invalid signature", 403)
			return
		}
		var message struct {
			Challenge    string              `json:"challenge"`
			Subscription webhookSubscription `json:"subscription"`
			Event        TwitchEvent         `json:"event"`
		}
		if json.Unmarshal(body, &message) != nil {
			http.Error(w, "Invalid body", 400)
			return
		}
		sub := message.Subscription
		expected, supported := a.webhookConditions()[sub.Type]
		if !supported || !matchingCondition(sub.Type, sub.Condition, expected) || sub.Transport.Method != "webhook" || sub.Transport.Callback != a.webhookURL {
			http.Error(w, "Unexpected subscription", 403)
			return
		}
		switch r.Header.Get("Twitch-Eventsub-Message-Type") {
		case "webhook_callback_verification":
			if message.Challenge == "" {
				http.Error(w, "Missing challenge", 400)
				return
			}
			w.Header().Set("Content-Type", "text/plain")
			io.WriteString(w, message.Challenge)
		case "notification":
			if (sub.Type == "channel.raid" && message.Event.ToBroadcasterID != a.channelID) || (sub.Type != "channel.raid" && message.Event.BroadcasterID != a.channelID) {
				http.Error(w, "Unexpected channel", 403)
				return
			}
			a.mu.Lock()
			authorized := a.credentials.UserID == a.channelID && a.credentials.AccessToken != ""
			a.mu.Unlock()
			if authorized {
				if err := a.processEvent(id, sub.Type, message.Event, false); err != nil {
					http.Error(w, "Cannot save event; retry delivery", http.StatusServiceUnavailable)
					return
				}
			}
			w.WriteHeader(204)
		case "revocation":
			a.mu.Lock()
			a.status.Subscriptions[sub.Type] = "revoked: " + sub.Status
			a.status.Connected = false
			a.status.Message = "A Twitch permission was revoked; reconnect the affected account"
			a.mu.Unlock()
			w.WriteHeader(204)
		default:
			http.Error(w, "Unknown message type", 400)
		}
	})
}

func (a *App) webhookConditions() map[string]map[string]string {
	result := map[string]map[string]string{}
	for _, kind := range []string{"channel.chat.notification", "channel.raid", "channel.follow", "channel.cheer", "channel.subscribe", "channel.subscription.gift", "channel.subscription.message", "channel.channel_points_custom_reward_redemption.add", "channel.ad_break.begin", "channel.chat.message", "channel.chat.message_delete", "channel.chat.clear", "channel.chat.clear_user_messages", "channel.channel_points_custom_reward_redemption.update", "stream.online", "stream.offline", "channel.update", "channel.prediction.begin", "channel.prediction.progress", "channel.prediction.lock", "channel.prediction.end"} {
		condition := map[string]string{"broadcaster_user_id": a.channelID}
		if kind == "channel.raid" {
			condition = map[string]string{"to_broadcaster_user_id": a.channelID}
		}
		if kind == "channel.follow" {
			condition["moderator_user_id"] = a.channelID
		}
		if strings.HasPrefix(kind, "channel.chat.") {
			condition["user_id"] = a.channelID
		}
		result[kind] = condition
	}
	return result
}

// Reconcile only subscriptions owned by this callback and channel. Preserve all
// subscriptions used by other applications/channels, and follow pagination.
func (a *App) reconcileWebhooks(ctx context.Context) error {
	var existing []webhookSubscription
	cursor := ""
	for {
		var page struct {
			Data       []webhookSubscription `json:"data"`
			Pagination struct {
				Cursor string `json:"cursor"`
			} `json:"pagination"`
		}
		if err := a.helixToken(ctx, "GET", "eventsub/subscriptions?first=100&after="+url.QueryEscape(cursor), nil, &page, a.applicationToken); err != nil {
			return err
		}
		existing = append(existing, page.Data...)
		if page.Pagination.Cursor == "" {
			break
		}
		if page.Pagination.Cursor == cursor {
			return errors.New("Invalid Twitch pagination")
		}
		cursor = page.Pagination.Cursor
	}
	// Migrate only this deployment's former bot-owned chat subscription.
	// Other channels, callbacks, and subscription types are left untouched.
	for _, sub := range existing {
		legacy := map[string]string{"broadcaster_user_id": a.channelID, "user_id": a.botID}
		if sub.Type == "channel.chat.message" && sub.Version == "1" && reflect.DeepEqual(sub.Condition, legacy) && sub.Transport.Method == "webhook" && sub.Transport.Callback == a.webhookURL {
			if err := a.helixToken(ctx, "DELETE", "eventsub/subscriptions?id="+url.QueryEscape(sub.ID), nil, nil, a.applicationToken); err != nil {
				return err
			}
		}
	}
	statuses := map[string]string{}
	for kind, condition := range a.webhookConditions() {
		version := "1"
		if kind == "channel.update" {
			version = "2"
		}
		if kind == "channel.follow" {
			version = "2"
		}
		for _, sub := range existing {
			if sub.Type != kind || sub.Version != version || !matchingCondition(sub.Type, sub.Condition, condition) || sub.Transport.Method != "webhook" || sub.Transport.Callback != a.webhookURL {
				continue
			}
			staleVerification := sub.Status == "webhook_callback_verification_pending" && !sub.CreatedAt.IsZero() && time.Since(sub.CreatedAt) > 2*time.Minute
			if sub.Status == "enabled" || sub.Status == "webhook_callback_verification_pending" && !staleVerification {
				statuses[kind] = sub.Status
				break
			}
			if err := a.helixToken(ctx, "DELETE", "eventsub/subscriptions?id="+url.QueryEscape(sub.ID), nil, nil, a.applicationToken); err != nil {
				return err
			}
		}
		if statuses[kind] != "" {
			continue
		}
		body := map[string]any{"type": kind, "version": version, "condition": condition, "transport": map[string]string{"method": "webhook", "callback": a.webhookURL, "secret": a.webhookSecret}}
		var response struct {
			Data []webhookSubscription `json:"data"`
		}
		err := a.helixToken(ctx, "POST", "eventsub/subscriptions", body, &response, a.applicationToken)
		statuses[kind] = "webhook_callback_verification_pending"
		if err != nil {
			statuses[kind] = err.Error()
		} else if len(response.Data) > 0 {
			statuses[kind] = response.Data[0].Status
		}
	}
	ready := true
	for _, status := range statuses {
		if status != "enabled" {
			ready = false
		}
	}
	a.mu.Lock()
	a.status.Subscriptions = statuses
	a.status.Connected = ready
	a.status.Message = "Waiting for webhook verification; check event subscription status"
	if ready {
		a.status.Message = "Receiving events as " + a.streamerName()
	}
	a.mu.Unlock()
	return nil
}

func (a *App) validateAccounts(ctx context.Context) error {
	c, err := a.token(ctx, false)
	if err != nil {
		return errors.New("Authorize " + a.streamerName())
	}
	validated, err := validateToken(ctx, c)
	if err != nil {
		c, err = a.token(ctx, true)
		if err == nil {
			validated, err = validateToken(ctx, c)
		}
	}
	if err != nil {
		return err
	}
	if validated.UserID != a.channelID || !strings.EqualFold(validated.Login, a.channelLogin) {
		return errors.New("Twitch authorization belongs to the wrong account")
	}
	for _, scope := range scopes {
		found := false
		for _, granted := range validated.Scopes {
			if scope == granted {
				found = true
			}
		}
		if !found {
			return errors.New("Reconnect " + a.streamerName() + " to grant the required Twitch permissions, including sending chat messages")
		}
	}
	return nil
}

func (a *App) runWebhooks(ctx context.Context) {
	var checked time.Time
	for {
		a.mu.Lock()
		ready := a.credentials.AccessToken != ""
		a.mu.Unlock()
		if !ready {
			a.setStatus(false, "Authorize "+a.streamerName()+" to start webhook subscriptions and chat replies")
		} else {
			var err error
			if time.Since(checked) >= time.Hour {
				err = a.validateAccounts(ctx)
				if err == nil {
					checked = time.Now()
				}
			}
			if err == nil {
				err = a.reconcileWebhooks(ctx)
			}
			if err != nil {
				a.setStatus(false, err.Error())
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-a.restart:
			checked = time.Time{}
		case <-time.After(time.Minute):
		}
	}
}

func (a *App) setupWebhook(endpoint string) error {
	u, err := url.Parse(endpoint)
	if err != nil || u.Scheme != "https" || u.Host == "" || (u.Port() != "" && u.Port() != "443") || u.User != nil || u.Path != "/eventsub" || u.RawQuery != "" || u.Fragment != "" {
		return errors.New("webhook URL must be https://hostname/eventsub on port 443")
	}
	a.webhookURL = endpoint
	secret, err := loadPrivateSecret(filepath.Join(a.dir, "webhook-secret.json"))
	if err != nil {
		return err
	}
	a.webhookSecret = secret
	return nil
}
