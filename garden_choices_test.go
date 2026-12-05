package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestGardenChoicesSurviveStreamsAndRandom(t *testing.T) {
	a, e, other, now := gardenCommandFixture(t)
	gardenSend(t, a, e, "!together other", now)
	gardenSend(t, a, e, "!change pumpkin", now)
	for _, id := range []string{e.ChatterID, other.ChatterID} {
		if a.garden.Choices[id].Character != "pumpkin" {
			t.Fatal("paired choice not saved")
		}
	}
	a.commandCounts.StreamID = "next-stream"
	a.streamChecked = now.Add(time.Hour)
	// Someone else starts the next roster; absent users must keep their preference.
	if err := a.captureGardenLocked(other, now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if _, ok := a.garden.Members[e.ChatterID]; ok {
		t.Fatal("old roster retained")
	}
	b, err := newApp(a.dir, a.addr)
	if err != nil {
		t.Fatal(err)
	}
	if b.garden.Choices[e.ChatterID].Character != "pumpkin" {
		t.Fatal("absent choice lost on restart")
	}
	e.ChatterLogin = "renamedviewer"
	if err := a.captureGardenLocked(e, now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	m := a.garden.Members[e.ChatterID]
	if m.Character != "pumpkin" || m.Partner != "" || a.garden.Choices[e.ChatterID].Login != "renamedviewer" {
		t.Fatal("choice not restored independently of roster/name")
	}
	gardenSend(t, a, e, "!change random", now.Add(time.Hour))
	if _, ok := a.garden.Choices[e.ChatterID]; ok || a.garden.Members[e.ChatterID].Character != "" {
		t.Fatal("random did not clear choice")
	}
	if !gardenTypeValid(gardenCharacter(a.garden.Members[e.ChatterID])) {
		t.Fatal("random invalid")
	}
	b, err = newApp(a.dir, a.addr)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := b.garden.Choices[e.ChatterID]; ok {
		t.Fatal("random choice resurrected")
	}
	a.commandCounts.StreamID = "third"
	a.captureGardenLocked(e, now.Add(time.Hour))
	if a.garden.Members[e.ChatterID].Character != "" {
		t.Fatal("new stream restored cleared choice")
	}
}

func TestGardenChoiceLegendSupersedesAbsentViewer(t *testing.T) {
	for _, rename := range []bool{false, true} {
		t.Run(map[bool]string{false: "remove", true: "rename"}[rename], func(t *testing.T) {
			a, e, other, now := gardenCommandFixture(t)
			gardenSend(t, a, e, "!change carrot", now)
			a.commandCounts.StreamID = "next"
			a.captureGardenLocked(other, now)
			if w := request(a, "PUT", "/api/garden/legends/gardenfriend", string(legendPNG(t)), "", "1"); w.Code != 200 {
				t.Fatal(w.Code)
			}
			method, path := "DELETE", "/api/garden/legends/gardenfriend"
			if rename {
				method, path = "PUT", "/api/garden/legends/newlegend?previous=gardenfriend"
			}
			if w := request(a, method, path, "", "", "1"); w.Code != 200 {
				t.Fatal(w.Code)
			}
			if _, ok := a.garden.Choices[e.ChatterID]; ok {
				t.Fatal("superseded choice retained")
			}
			a.captureGardenLocked(e, now)
			if a.garden.Members[e.ChatterID].Character != "" {
				t.Fatal("old choice returned after legend")
			}
		})
	}
}

func TestGardenChoiceMigrationAndRollback(t *testing.T) {
	a, e, _, now := gardenCommandFixture(t)
	m := a.garden.Members[e.ChatterID]
	m.Character = "eggplant"
	a.garden.Members[e.ChatterID] = m
	a.garden.Choices = nil
	if err := writeJSON(filepath.Join(a.dir, "garden.json"), a.garden); err != nil {
		t.Fatal(err)
	}
	b, err := newApp(a.dir, a.addr)
	if err != nil {
		t.Fatal(err)
	}
	if b.garden.Choices[e.ChatterID].Character != "eggplant" {
		t.Fatal("existing choice not migrated")
	}
	a.garden = b.garden
	path := filepath.Join(a.dir, "garden.json")
	os.Remove(path)
	os.Mkdir(path, 0700)
	e.Message = json.RawMessage(`{"text":"!change random"}`)
	e.ChatMessageID = "fail"
	if _, err := a.gardenCommandLocked("fail", e, now); err == nil {
		t.Fatal("write failure accepted")
	}
	if a.garden.Choices[e.ChatterID].Character != "eggplant" || a.garden.Members[e.ChatterID].Character != "eggplant" {
		t.Fatal("failed save changed preference")
	}
}
