package main

import (
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestHostedBrowser(t *testing.T) {
	runHostedBrowser(t, "scripts/browser-smoke.cjs")
}

func TestGardenLabBrowser(t *testing.T) {
	runHostedBrowser(t, "scripts/garden-lab-browser.cjs")
}

func TestMediaLibraryBrowser(t *testing.T) {
	runHostedBrowser(t, "scripts/media-library-browser.cjs")
}

func TestCheckinBrowser(t *testing.T) {
	runHostedBrowser(t, "scripts/checkins-browser.cjs")
}

func runHostedBrowser(t *testing.T, script string) {
	t.Helper()
	if os.Getenv("STREAMDESK_BROWSER_TEST") != "1" {
		t.Skip("set STREAMDESK_BROWSER_TEST=1 and install Playwright for browser verification")
	}
	a, err := newApp(t.TempDir(), "127.0.0.1:8095")
	if err != nil {
		t.Fatal(err)
	}
	a.settings.Rewards = []RewardRule{{ID: "browser-checkin", Title: "Checkin", AlertRule: a.settings.Rules["redeem"]}}
	a.checkins.Viewers["browser-checkin"] = map[string]ViewerCheckins{"sample-viewer": {Name: "SampleViewer", Count: 7}}
	password := "test-only-dashboard-password"
	if err := setDashboardPassword(a.dir, password); err != nil {
		t.Fatal(err)
	}
	if err := writeJSON(filepath.Join(a.dir, "browser-test-password.json"), password); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewUnstartedServer(a.routes())
	defer server.Close()
	if err := a.setupHosting("https://" + server.Listener.Addr().String()); err != nil {
		t.Fatal(err)
	}
	server.StartTLS()
	command := exec.Command("node", script)
	command.Env = append(os.Environ(), "STREAMDESK_TEST_URL="+server.URL, "STREAMDESK_TEST_PASSWORD_FILE="+filepath.Join(a.dir, "browser-test-password.json"))
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("browser verification failed: %v\n%s", err, output)
	}
	t.Log(string(output))
}

func TestHostedBrowserCustomAccounts(t *testing.T) {
	setIdentityEnv(t, "other_streamer", "123", "other_bot", "456")
	TestHostedBrowser(t)
}
