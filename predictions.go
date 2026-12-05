package main

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"
)

type PredictionOutcome struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	Color  string `json:"color"`
	Users  int64  `json:"users"`
	Points int64  `json:"channel_points"`
}
type Prediction struct {
	ID            string              `json:"id"`
	BroadcasterID string              `json:"broadcaster_id"`
	Title         string              `json:"title"`
	Status        string              `json:"status"`
	Winner        string              `json:"winning_outcome_id"`
	Outcomes      []PredictionOutcome `json:"outcomes"`
	Window        int                 `json:"prediction_window"`
	CreatedAt     time.Time           `json:"created_at"`
	LockedAt      time.Time           `json:"locked_at"`
	EndedAt       time.Time           `json:"ended_at"`
}
type PredictionState struct {
	Current   *Prediction `json:"current"`
	UpdatedAt time.Time   `json:"updatedAt"`
	Error     string      `json:"error,omitempty"`
}
type predictionResponse struct {
	Data []Prediction `json:"data"`
}

func predictionActive(p *Prediction) bool {
	return p != nil && (p.Status == "ACTIVE" || p.Status == "LOCKED")
}
func predictionRank(status string) int {
	switch status {
	case "ACTIVE":
		return 1
	case "LOCKED":
		return 2
	case "RESOLVED", "CANCELED":
		return 3
	}
	return 0
}
func validPrediction(p Prediction, channelID string) bool {
	if p.ID == "" || p.BroadcasterID != channelID || p.CreatedAt.IsZero() || predictionRank(p.Status) == 0 || len(p.Outcomes) < 2 || len(p.Outcomes) > 10 {
		return false
	}
	seen := map[string]bool{}
	for _, o := range p.Outcomes {
		if o.ID == "" || seen[o.ID] || o.Points < 0 || o.Users < 0 {
			return false
		}
		seen[o.ID] = true
	}
	return p.Status != "RESOLVED" || seen[p.Winner]
}
func (a *App) setPredictionLocked(p *Prediction) {
	old := a.predictions.Current
	// A stale API replica must not reopen an already locked or ended prediction.
	if old != nil && p != nil {
		if p.CreatedAt.Before(old.CreatedAt) || (old.ID == p.ID && predictionRank(p.Status) < predictionRank(old.Status)) {
			return
		}
	}
	a.predictions = PredictionState{Current: p, UpdatedAt: time.Now()}
	a.broadcastLocked("prediction", p)
	a.broadcastLocked("predictionStatus", a.predictions)
}
func (a *App) predictionFailure(message string) error {
	a.mu.Lock()
	a.predictions.Error = message
	a.broadcastLocked("predictionStatus", a.predictions)
	a.mu.Unlock()
	return errors.New(message)
}

// predictionMu serializes reads and mutations so late reads cannot overwrite a
// successful update. Twitch remains the source of truth across app restarts.
func (a *App) refreshPredictionsLocked(ctx context.Context) error {
	a.mu.Lock()
	authorized := a.credentials.UserID == a.channelID
	a.mu.Unlock()
	if !authorized {
		return a.predictionFailure("Connect " + a.streamerName() + " to manage predictions")
	}
	var out predictionResponse
	if err := a.helix(ctx, "GET", "predictions?broadcaster_id="+url.QueryEscape(a.channelID)+"&first=1", nil, &out); err != nil {
		return a.predictionFailure("Predictions unavailable; check " + a.streamerName() + "'s prediction permission")
	}
	var current *Prediction
	if len(out.Data) > 1 {
		return a.predictionFailure("Twitch returned an unexpected prediction list")
	}
	if len(out.Data) == 1 {
		if !validPrediction(out.Data[0], a.channelID) {
			return a.predictionFailure("Twitch returned an invalid prediction")
		}
		current = &out.Data[0]
	}
	a.mu.Lock()
	a.setPredictionLocked(current)
	a.mu.Unlock()
	return nil
}
func (a *App) refreshPredictions(ctx context.Context) error {
	a.predictionMu.Lock()
	defer a.predictionMu.Unlock()
	return a.refreshPredictionsLocked(ctx)
}
func (a *App) getPredictions(w http.ResponseWriter, r *http.Request) {
	if err := a.refreshPredictions(r.Context()); err != nil {
		http.Error(w, err.Error(), 502)
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	respond(w, a.predictions)
}
func (a *App) createPrediction(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Title    string   `json:"title"`
		Outcomes []string `json:"outcomes"`
		Seconds  int      `json:"seconds"`
	}
	if !decode(w, r, &in) {
		return
	}
	in.Title = strings.TrimSpace(in.Title)
	if in.Title == "" || utf8.RuneCountInString(in.Title) > 45 || len(in.Outcomes) < 2 || len(in.Outcomes) > 10 || in.Seconds < 30 || in.Seconds > 1800 {
		http.Error(w, "Use a title up to 45 characters, 2–10 outcomes, and a 30–1800 second prediction window", 400)
		return
	}
	choices := []map[string]string{}
	seen := map[string]bool{}
	for _, title := range in.Outcomes {
		title = strings.TrimSpace(title)
		key := strings.ToLower(title)
		if title == "" || utf8.RuneCountInString(title) > 25 || seen[key] {
			http.Error(w, "Use distinct outcome titles of 1–25 characters", 400)
			return
		}
		seen[key] = true
		choices = append(choices, map[string]string{"title": title})
	}
	a.predictionMu.Lock()
	defer a.predictionMu.Unlock()
	if err := a.refreshPredictionsLocked(r.Context()); err != nil {
		http.Error(w, err.Error(), 502)
		return
	}
	a.mu.Lock()
	active := predictionActive(a.predictions.Current)
	a.mu.Unlock()
	if active {
		http.Error(w, "Resolve or cancel the current prediction before creating another", 409)
		return
	}
	body := map[string]any{"broadcaster_id": a.channelID, "title": in.Title, "outcomes": choices, "prediction_window": in.Seconds}
	a.sendPredictionMutation(w, r, "POST", body, "", "ACTIVE")
}
func (a *App) updatePrediction(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Status string `json:"status"`
		Winner string `json:"winningOutcomeId"`
	}
	if !decode(w, r, &in) {
		return
	}
	if in.Status != "LOCKED" && in.Status != "RESOLVED" && in.Status != "CANCELED" {
		http.Error(w, "Choose lock, resolve, or cancel", 400)
		return
	}
	a.predictionMu.Lock()
	defer a.predictionMu.Unlock()
	if err := a.refreshPredictionsLocked(r.Context()); err != nil {
		http.Error(w, err.Error(), 502)
		return
	}
	a.mu.Lock()
	p := a.predictions.Current
	a.mu.Unlock()
	if !predictionActive(p) || p.ID != r.PathValue("id") {
		http.Error(w, "This prediction is no longer active; refresh before acting", 409)
		return
	}
	if in.Status == "LOCKED" && p.Status != "ACTIVE" {
		http.Error(w, "Prediction is already locked", 409)
		return
	}
	body := map[string]any{"broadcaster_id": a.channelID, "id": p.ID, "status": in.Status}
	if in.Status == "RESOLVED" {
		found := false
		for _, o := range p.Outcomes {
			if o.ID == in.Winner {
				found = true
			}
		}
		if !found {
			http.Error(w, "Choose a winning outcome from this prediction", 400)
			return
		}
		body["winning_outcome_id"] = in.Winner
	} else if in.Winner != "" {
		http.Error(w, "A winner is only valid when resolving", 400)
		return
	}
	a.sendPredictionMutation(w, r, "PATCH", body, p.ID, in.Status)
}
func (a *App) sendPredictionMutation(w http.ResponseWriter, r *http.Request, method string, body any, id, status string) {
	var out predictionResponse
	err := a.helix(r.Context(), method, "predictions", body, &out)
	if err != nil || len(out.Data) != 1 || !validPrediction(out.Data[0], a.channelID) || (id != "" && out.Data[0].ID != id) || out.Data[0].Status != status {
		// Never retry a create, resolution or refund automatically.
		a.refreshPredictionsLocked(r.Context())
		message := "Twitch did not confirm the prediction change. Check its current status before retrying."
		a.predictionFailure(message)
		http.Error(w, message, 502)
		return
	}
	a.mu.Lock()
	a.setPredictionLocked(&out.Data[0])
	respond(w, a.predictions)
	a.mu.Unlock()
}
func (a *App) runPredictions(ctx context.Context) {
	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()
	for {
		a.mu.Lock()
		configured := a.credentials.AccessToken != "" && a.credentials.UserID == a.channelID
		a.mu.Unlock()
		if configured {
			a.refreshPredictions(ctx)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		case <-a.predictionWake:
			// Batch bursts of participation events into one authoritative API read.
			timer := time.NewTimer(500 * time.Millisecond)
			select {
			case <-ctx.Done():
				timer.Stop()
				return
			case <-timer.C:
			}
		}
	}
}
