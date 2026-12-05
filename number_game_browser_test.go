package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestNumberGameBrowser(t *testing.T) {
	if os.Getenv("STREAMDESK_BROWSER_TEST") != "1" {
		t.Skip("optional browser verification")
	}
	a, _ := gameFixture(t)
	a.commandCounts.Live = true
	a.commandCounts.StreamID = "browser-stream"
	a.streamChecked = time.Now()
	password := "test-only-dashboard-password"
	if err := setDashboardPassword(a.dir, password); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(a.dir, "browser-password.json")
	if err := writeJSON(path, password); err != nil {
		t.Fatal(err)
	}
	routes := a.routes()
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/test-number-game" {
			a.mu.Lock()
			defer a.mu.Unlock()
			now := time.Now()
			q := r.URL.Query()
			var err error
			if q.Get("action") == "finish" {
				err = a.finishNumberGameLocked(a.numberGame.EndsAt)
			} else {
				id := q.Get("id")
				if id == "mod" {
					id = a.channelID
				}
				e := gameEvent(a, id, q.Get("text"))
				e.ChatMessageID = now.String()
				_, err = a.numberGameChatLocked("", e, now)
				if q.Get("text") == "!startgame number 100" {
					a.numberGame.Target = 50
				}
			}
			if err != nil {
				t.Error(err)
				http.Error(w, "failed", 500)
				return
			}
			respond(w, a.numberGame.view())
			return
		}
		routes.ServeHTTP(w, r)
	})
	server := httptest.NewUnstartedServer(handler)
	defer server.Close()
	if err := a.setupHosting("https://" + server.Listener.Addr().String()); err != nil {
		t.Fatal(err)
	}
	server.StartTLS()
	command := exec.Command("node", "scripts/number-game-browser.cjs")
	command.Env = append(os.Environ(), "STREAMDESK_TEST_URL="+server.URL, "STREAMDESK_TEST_PASSWORD_FILE="+path)
	if out, err := command.CombinedOutput(); err != nil {
		t.Fatalf("number game browser: %v\n%s", err, out)
	}
}
