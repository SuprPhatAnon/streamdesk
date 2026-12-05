package main

import (
	"os"
	"strings"
	"testing"
)

// New garden commands/types must appear in the shared lab/live client vocabulary.
func TestGardenClientParity(t *testing.T) {
	common, err := os.ReadFile("web/garden-common.js")
	if err != nil {
		t.Fatal(err)
	}
	text := string(common)
	for _, kind := range gardenTypes {
		if !strings.Contains(text, "'"+kind+"'") {
			t.Fatalf("missing shared garden type %s", kind)
		}
	}
	a := testApp(t)
	for _, line := range a.commandListLocked() {
		for _, entry := range strings.Split(strings.TrimPrefix(line, "Commands: "), ", ") {
			name := strings.Fields(entry)[0]
			if gardenCommand(name) && !strings.Contains(text, "'"+entry+"'") {
				t.Fatalf("garden command %s missing from shared lab/live list", entry)
			}
		}
	}
	for _, message := range []string{defaultGardenJailMessage, defaultGardenJailExtendedMessage} {
		if !strings.Contains(text, message) {
			t.Fatal("lab jail message default differs from server")
		}
	}
	for _, file := range []string{"web/garden-lab.html", "web/overlay.html"} {
		b, err := os.ReadFile(file)
		if err != nil || !strings.Contains(string(b), "/static/garden-common.js") {
			t.Fatalf("%s must load shared garden rules", file)
		}
	}
}
