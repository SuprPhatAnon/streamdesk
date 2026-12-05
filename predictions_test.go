package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

type predictionFixture struct {
	mu                 sync.Mutex
	current            *Prediction
	creates, patches   int
	failReads          bool
	loseCreateResponse bool
}

func setupPredictionFixture(t *testing.T) (*App, *predictionFixture) {
	t.Helper()
	a := testApp(t)
	a.credentials.ClientID = "client"
	a.credentials.AccessToken = "owner"
	a.credentials.ExpiresAt = time.Now().Add(time.Hour)
	f := &predictionFixture{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		if r.URL.Path != "/predictions" || r.Header.Get("Authorization") != "Bearer owner" {
			t.Error("prediction requires broadcaster token")
			w.WriteHeader(400)
			return
		}
		if r.Method == "GET" {
			if f.failReads {
				w.WriteHeader(503)
				return
			}
			if r.URL.Query().Get("broadcaster_id") != a.channelID {
				t.Error("wrong broadcaster query")
			}
		} else {
			var body struct {
				ID          string `json:"id"`
				Broadcaster string `json:"broadcaster_id"`
				Title       string `json:"title"`
				Status      string `json:"status"`
				Winner      string `json:"winning_outcome_id"`
				Window      int    `json:"prediction_window"`
				Outcomes    []struct {
					Title string `json:"title"`
				} `json:"outcomes"`
			}
			json.NewDecoder(r.Body).Decode(&body)
			if body.Broadcaster != a.channelID {
				t.Error("wrong broadcaster mutation")
			}
			if r.Method == "POST" {
				f.creates++
				f.current = &Prediction{ID: "prediction", BroadcasterID: a.channelID, Title: body.Title, Status: "ACTIVE", Window: body.Window, CreatedAt: time.Now(), Outcomes: []PredictionOutcome{{ID: "yes", Title: body.Outcomes[0].Title, Points: 75, Users: 1}, {ID: "no", Title: body.Outcomes[1].Title, Points: 25, Users: 1}}}
				if f.loseCreateResponse {
					w.WriteHeader(502)
					return
				}
			} else {
				f.patches++
				if f.current == nil || body.ID != f.current.ID {
					t.Error("incorrect prediction id")
				}
				f.current.Status = body.Status
				f.current.Winner = body.Winner
				if body.Status == "LOCKED" {
					f.current.LockedAt = time.Now()
				} else {
					f.current.EndedAt = time.Now()
				}
			}
		}
		data := []Prediction{}
		if f.current != nil {
			data = append(data, *f.current)
		}
		respond(w, predictionResponse{data})
	}))
	old := twitchAPI
	twitchAPI = server.URL + "/"
	t.Cleanup(func() { server.Close(); twitchAPI = old })
	return a, f
}
func TestPredictionLifecycleAndGuards(t *testing.T) {
	a, f := setupPredictionFixture(t)
	call := func(method, path, body string) *httptest.ResponseRecorder {
		return request(a, method, path, body, "", "1")
	}
	body := `{"title":"Will we survive?","outcomes":["Yes","No"],"seconds":120}`
	w := call("POST", "/api/predictions", body)
	if w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	if f.creates != 1 || a.predictions.Current.Outcomes[0].Points != 75 {
		t.Fatal("prediction not loaded")
	}
	if w = call("POST", "/api/predictions", body); w.Code != 409 {
		t.Fatal("duplicate creation allowed")
	}
	if w = call("PATCH", "/api/predictions/other", `{"status":"CANCELED"}`); w.Code != 409 {
		t.Fatal("stale id accepted")
	}
	if w = call("PATCH", "/api/predictions/prediction", `{"status":"RESOLVED","winningOutcomeId":"wrong"}`); w.Code != 400 {
		t.Fatal("invalid winner accepted")
	}
	if w = call("PATCH", "/api/predictions/prediction", `{"status":"LOCKED"}`); w.Code != 200 {
		t.Fatal(w.Body.String())
	}
	if w = call("PATCH", "/api/predictions/prediction", `{"status":"RESOLVED","winningOutcomeId":"yes"}`); w.Code != 200 {
		t.Fatal(w.Body.String())
	}
	if w = call("PATCH", "/api/predictions/prediction", `{"status":"CANCELED"}`); w.Code != 409 {
		t.Fatal("ended prediction mutated")
	}
	if f.patches != 2 {
		t.Fatal("guarded requests reached Twitch")
	}
	// Restore an externally created prediction through GET, then cancel it.
	f.mu.Lock()
	f.current.ID = "external"
	f.current.CreatedAt = time.Now()
	f.current.Status = "ACTIVE"
	f.mu.Unlock()
	if w = call("PATCH", "/api/predictions/external", `{"status":"CANCELED"}`); w.Code != 200 {
		t.Fatal(w.Body.String())
	}
	if a.predictions.Current.Status != "CANCELED" {
		t.Fatal("cancel not reflected")
	}
}
func TestPredictionUnknownCreateAndReadFailure(t *testing.T) {
	a, f := setupPredictionFixture(t)
	f.loseCreateResponse = true
	body := `{"title":"Unknown response","outcomes":["Yes","No"],"seconds":30}`
	w := request(a, "POST", "/api/predictions", body, "", "1")
	if w.Code != 502 || f.creates != 1 || a.predictions.Current == nil {
		t.Fatal("uncertain create was not reconciled safely")
	}
	w = request(a, "POST", "/api/predictions", body, "", "1")
	if w.Code != 409 || f.creates != 1 {
		t.Fatal("uncertain create duplicated")
	}
	f.failReads = true
	w = request(a, "PATCH", "/api/predictions/prediction", `{"status":"CANCELED"}`, "", "1")
	if w.Code != 502 || f.patches != 0 {
		t.Fatal("mutation allowed without fresh verification")
	}
}
func TestPredictionValidationAndPrivacy(t *testing.T) {
	a, _ := setupPredictionFixture(t)
	for _, body := range []string{
		`{"title":"","outcomes":["Yes","No"],"seconds":30}`,
		`{"title":"Q","outcomes":["Yes"],"seconds":30}`,
		`{"title":"Q","outcomes":["Yes","yes"],"seconds":30}`,
		`{"title":"Q","outcomes":["Yes","No"],"seconds":29}`,
		`{"title":"Q","outcomes":["Yes","No"],"seconds":1801}`,
	} {
		if w := request(a, "POST", "/api/predictions", body, "", "1"); w.Code != 400 {
			t.Fatal("invalid prediction accepted", body, w.Code)
		}
	}
	raw := []byte(`{"type":"prediction","data":{"id":"p","title":"Q","outcomes":[{"id":"a","title":"Yes","channel_points":75,"top_predictors":[{"user_name":"PRIVATE"}]}],"internalSecret":"PRIVATE"}}`)
	safe := string(overlayMessage(raw))
	if strings.Contains(safe, "PRIVATE") || !strings.Contains(safe, "channel_points") {
		t.Fatal("overlay prediction not safely projected")
	}
	// Unknown/foreign/preview events cannot trigger API work.
	for _, e := range []struct {
		channel string
		test    bool
	}{{"other", false}, {a.channelID, true}} {
		a.processEvent("", "channel.prediction.progress", TwitchEvent{BroadcasterID: e.channel}, e.test)
		select {
		case <-a.predictionWake:
			t.Fatal("foreign/preview prediction event accepted")
		default:
		}
	}
	a.processEvent("real", "channel.prediction.progress", TwitchEvent{BroadcasterID: a.channelID}, false)
	select {
	case <-a.predictionWake:
	default:
		t.Fatal("prediction progress did not wake refresh")
	}
}
func TestPredictionDoesNotRegressStatus(t *testing.T) {
	a := testApp(t)
	p := Prediction{ID: "p", CreatedAt: time.Now(), Status: "LOCKED"}
	a.setPredictionLocked(&p)
	older := p
	older.Status = "ACTIVE"
	a.setPredictionLocked(&older)
	if a.predictions.Current.Status != "LOCKED" {
		t.Fatal("stale API reopened prediction")
	}
}
func TestPredictionBrowser(t *testing.T) {
	if os.Getenv("STREAMDESK_BROWSER_TEST") != "1" {
		t.Skip("optional browser verification")
	}
	a, _ := setupPredictionFixture(t)
	if err := a.refreshPredictions(context.Background()); err != nil {
		t.Fatal(err)
	}
	password := "test-only-dashboard-password"
	setDashboardPassword(a.dir, password)
	path := filepath.Join(a.dir, "browser-test-password.json")
	writeJSON(path, password)
	server := httptest.NewUnstartedServer(a.routes())
	defer server.Close()
	if err := a.setupHosting("https://" + server.Listener.Addr().String()); err != nil {
		t.Fatal(err)
	}
	server.StartTLS()
	command := exec.Command("node", "scripts/predictions-browser.cjs")
	command.Env = append(os.Environ(), "STREAMDESK_TEST_URL="+server.URL, "STREAMDESK_TEST_PASSWORD_FILE="+path)
	out, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("prediction browser failed: %v\n%s", err, out)
	}
}
