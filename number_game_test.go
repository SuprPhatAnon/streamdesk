package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func gameEvent(a *App, id, text string) TwitchEvent {
	e := TwitchEvent{BroadcasterID: a.channelID, ChatterID: id, ChatterName: "Viewer" + id, ChatMessageID: fmt.Sprintf("%s-%s", id, text)}
	e.Message, _ = json.Marshal(map[string]string{"text": text})
	return e
}
func gameSend(t *testing.T, a *App, id, text string, now time.Time) {
	t.Helper()
	handled, err := a.numberGameChatLocked("", gameEvent(a, id, text), now)
	if !handled || err != nil {
		t.Fatalf("%s: handled %v, err %v", text, handled, err)
	}
}
func gameFixture(t *testing.T) (*App, time.Time) {
	t.Helper()
	a, err := newApp(t.TempDir(), "127.0.0.1:8095")
	if err != nil {
		t.Fatal(err)
	}
	a.credentials.UserID = a.channelID
	return a, time.Now()
}
func TestNumberGameLifecycleAndTieOrder(t *testing.T) {
	a, now := gameFixture(t)
	gameSend(t, a, a.channelID, "!startgame number 100", now)
	if a.numberGame.Limit != 100 || a.numberGame.Target < 0 || a.numberGame.Target > 99 || !a.numberGame.EndsAt.Equal(now.Add(3*time.Minute)) {
		t.Fatal("wrong range or duration")
	}
	a.numberGame.Target = 50
	gameSend(t, a, "one", "40", now)
	gameSend(t, a, "two", "60", now)
	gameSend(t, a, "one", "40", now.Add(time.Second))
	if a.numberGame.Guesses["one"].Order != 1 {
		t.Fatal("same guess reset priority")
	}
	gameSend(t, a, "one", "41", now.Add(2*time.Second))
	e := gameEvent(a, "one", "40")
	e.ChatMessageID = "changed-back"
	_, err := a.numberGameChatLocked("", e, now.Add(3*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	if len(a.numberGame.Guesses) != 2 || a.numberGame.Guesses["one"].Order != 4 {
		t.Fatal("guess not replaced")
	}
	// Replayed old receipt cannot replace the new guess or regain priority.
	gameSend(t, a, "one", "41", now.Add(4*time.Second))
	if a.numberGame.Guesses["one"].Value != 40 {
		t.Fatal("replayed receipt applied")
	}
	before, _ := json.Marshal(a.numberGame.view())
	if strings.Contains(string(before), "target") || strings.Contains(string(before), "winner") {
		t.Fatal("answer leaked before deadline")
	}
	if err := a.finishNumberGameLocked(now.Add(179 * time.Second)); err != nil {
		t.Fatal(err)
	}
	if a.numberGame.Finished {
		t.Fatal("finished early")
	}
	if err := a.finishNumberGameLocked(now.Add(180 * time.Second)); err != nil {
		t.Fatal(err)
	}
	view := a.numberGame.view()
	if view.Winner == nil || view.Winner.ID != "two" || view.Target == nil || *view.Target != 50 {
		t.Fatalf("incorrect tie result: %+v", view)
	}
	count := len(a.chatQueue)
	_ = a.finishNumberGameLocked(now.Add(181 * time.Second))
	if len(a.chatQueue) != count {
		t.Fatal("duplicate completion reply")
	}
	_, _ = a.numberGameChatLocked("", gameEvent(a, "late", "50"), now.Add(180*time.Second))
	if len(a.numberGame.Guesses) != 2 {
		t.Fatal("late guess accepted")
	}
	gameSend(t, a, a.channelID, "!resetgame number", now.Add(181*time.Second))
	if a.numberGame.view().Visible || len(a.numberGame.Guesses) > 0 {
		t.Fatal("reset did not clear/hide")
	}
	gameSend(t, a, a.channelID, "!startgame number 1000", now.Add(182*time.Second))
	if a.numberGame.Limit != 1000 || a.numberGame.Target >= 1000 {
		t.Fatal("wrong thousand range")
	}
}
func TestNumberGameAccessValidationAndDeadline(t *testing.T) {
	a, now := gameFixture(t)
	for _, id := range []string{"viewer", a.botID} {
		gameSend(t, a, id, "!startgame number 100", now)
		if a.numberGame.Visible {
			t.Fatal("unprivileged start")
		}
	}
	e := gameEvent(a, a.channelID, "!startgame number 100")
	e.SourceBroadcasterID = "other"
	_, _ = a.numberGameChatLocked("", e, now)
	if a.numberGame.Visible {
		t.Fatal("shared chat started game")
	}
	for _, text := range []string{"!startgame", "!startgame number", "!startgame number 0", "!startgame number 1", "!startgame number -1", "!startgame number 1000000001", "!startgame number 1.5", "!startgame number 100 extra", "!startgame unknown 100"} {
		gameSend(t, a, a.channelID, text, now)
		if a.numberGame.Visible {
			t.Fatal("invalid start")
		}
	}
	e = gameEvent(a, "mod", "!startgame number 100")
	e.Badges = append(e.Badges, struct {
		SetID string `json:"set_id"`
	}{"moderator"})
	_, _ = a.numberGameChatLocked("", e, now)
	if !a.numberGame.Visible {
		t.Fatal("moderator cannot start")
	}
	gameSend(t, a, a.channelID, "!startgame number 1000", now)
	if a.numberGame.Limit != 100 {
		t.Fatal("active game replaced")
	}
	for _, text := range []string{"-1", "100", "1.5", "42 hello", "+42", "1e1"} {
		_, _ = a.numberGameChatLocked("", gameEvent(a, "one", text), now)
	}
	if len(a.numberGame.Guesses) != 0 {
		t.Fatal("invalid guess accepted")
	}
	for _, id := range []string{a.botID, "remote"} {
		e = gameEvent(a, id, "42")
		if id == "remote" {
			e.SourceBroadcasterID = "other"
		}
		_, _ = a.numberGameChatLocked("", e, now)
	}
	if len(a.numberGame.Guesses) != 0 {
		t.Fatal("bot/shared guess accepted")
	}
	gameSend(t, a, "one", "0", now)
	gameSend(t, a, "two", "99", now)
	gameSend(t, a, "viewer", "!resetgame number", now)
	if !a.numberGame.Visible {
		t.Fatal("viewer reset")
	}
	_, _ = a.numberGameChatLocked("", gameEvent(a, "late", "50"), now.Add(3*time.Minute))
	if len(a.numberGame.Guesses) != 2 || !a.numberGame.Finished {
		t.Fatal("deadline not enforced before tick")
	}
}
func TestNumberGameRestartAndRollback(t *testing.T) {
	a, now := gameFixture(t)
	gameSend(t, a, a.channelID, "!startgame number 100", now)
	gameSend(t, a, "one", "42", now)
	b, err := newApp(a.dir, a.addr)
	if err != nil {
		t.Fatal(err)
	}
	if b.numberGame.Target != a.numberGame.Target || b.numberGame.Guesses["one"].Value != 42 || !b.numberGame.EndsAt.Equal(a.numberGame.EndsAt) {
		t.Fatal("restart lost game")
	}
	if err := b.finishNumberGameLocked(now.Add(3 * time.Minute)); err != nil {
		t.Fatal(err)
	}
	if b.numberGame.view().Winner.ID != "one" {
		t.Fatal("restart failed to resolve")
	}
	path := filepath.Join(a.dir, "number-game.json")
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
	_, err = a.numberGameChatLocked("", gameEvent(a, "two", "41"), now)
	if err == nil || len(a.numberGame.Guesses) != 1 {
		t.Fatal("failed save changed guesses")
	}
	if err := a.finishNumberGameLocked(now.Add(3 * time.Minute)); err == nil || a.numberGame.Finished {
		t.Fatal("failed finish mutated game")
	}
	_, err = a.numberGameChatLocked("", gameEvent(a, a.channelID, "!resetgame number"), now)
	if err == nil || !a.numberGame.Visible {
		t.Fatal("failed reset hid game")
	}
}
func TestNumberGameNoGuessesAndSecretSnapshot(t *testing.T) {
	a, now := gameFixture(t)
	gameSend(t, a, a.channelID, "!startgame number 100", now)
	snapshot, _ := json.Marshal(map[string]any{"type": "snapshot", "data": a.snapshotLocked()})
	filtered := overlayMessage(snapshot)
	var msg struct {
		Data struct {
			Game map[string]any `json:"numberGame"`
		}
	}
	if json.Unmarshal(filtered, &msg) != nil {
		t.Fatal("invalid snapshot")
	}
	if msg.Data.Game["target"] != nil || msg.Data.Game["visible"] != true {
		t.Fatal("snapshot leaks target or omits game")
	}
	if err := a.finishNumberGameLocked(now.Add(3 * time.Minute)); err != nil {
		t.Fatal(err)
	}
	if a.numberGame.view().Winner != nil || a.numberGame.view().Target == nil {
		t.Fatal("empty game result")
	}
}

func TestNumberGameTimerFinishesWithoutChat(t *testing.T) {
	a, now := gameFixture(t)
	gameSend(t, a, a.channelID, "!startgame number 100", now)
	gameSend(t, a, "exact", fmt.Sprint(a.numberGame.Target), now)
	if a.numberGame.Finished {
		t.Fatal("exact guess ended the game early")
	}
	a.numberGame.EndsAt = now.Add(-time.Second)
	updates := make(chan []byte, 2)
	a.clients[updates] = true
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go a.runNumberGame(ctx)
	select {
	case data := <-updates:
		var message struct {
			Type string
			Data NumberGameView
		}
		if json.Unmarshal(data, &message) != nil || message.Type != "numberGame" || !message.Data.Finished || message.Data.Winner.ID != "exact" {
			t.Fatal("missing automatic result")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("game did not finish without chat")
	}
}
func TestNumberGameEventRoutingAndDedup(t *testing.T) {
	a, _ := gameFixture(t)
	e := gameEvent(a, a.channelID, "!startgame number 100")
	if err := a.processEvent("start-game", "channel.chat.message", e, false); err != nil {
		t.Fatal(err)
	}
	if !a.numberGame.Visible {
		t.Fatal("event not routed to game")
	}
	deadline := a.numberGame.EndsAt
	if err := a.processEvent("start-game", "channel.chat.message", e, false); err != nil {
		t.Fatal(err)
	}
	if !a.numberGame.EndsAt.Equal(deadline) || len(a.chatQueue) != 1 {
		t.Fatal("duplicate start was processed")
	}
	e = gameEvent(a, "viewer", "42")
	if err := a.processEvent("guess-game", "channel.chat.message", e, false); err != nil {
		t.Fatal(err)
	}
	if a.numberGame.Guesses["viewer"].Value != 42 {
		t.Fatal("guess event not routed")
	}
}

func TestNumberGameWinsPersistAcrossRoundsAndStreams(t *testing.T) {
	a, now := gameFixture(t)
	a.commandCounts.Live = true
	a.commandCounts.StreamID = "stream-a"
	play := func() {
		t.Helper()
		a.streamChecked = now
		gameSend(t, a, a.channelID, "!startgame number 100", now)
		gameSend(t, a, "winner", "42", now)
		if err := a.finishNumberGameLocked(now.Add(3 * time.Minute)); err != nil {
			t.Fatal(err)
		}
		now = now.Add(4 * time.Minute)
	}
	play()
	if got := a.numberGame.view().WinnerWins; got == nil || got.Total != 1 || got.Stream != 1 || !got.HasStream {
		t.Fatalf("first score: %+v", got)
	}
	if err := a.finishNumberGameLocked(now); err != nil {
		t.Fatal(err)
	}
	gameSend(t, a, a.channelID, "!resetgame number", now)
	if a.numberGame.Wins["winner"].Total != 1 {
		t.Fatal("reset cleared wins")
	}
	play()
	if a.numberGame.view().WinnerWins.Total != 2 || a.numberGame.view().WinnerWins.Stream != 2 {
		t.Fatal("second win not accumulated")
	}
	b, err := newApp(a.dir, a.addr)
	if err != nil {
		t.Fatal(err)
	}
	a = b
	a.credentials.UserID = a.channelID
	a.commandCounts.Live = true
	a.commandCounts.StreamID = "stream-b"
	play()
	wins := a.numberGame.Wins["winner"]
	if wins.Total != 3 || wins.Streams["stream-a"] != 2 || wins.Streams["stream-b"] != 1 {
		t.Fatalf("stream history: %+v", wins)
	}
	// Restarting a completed round never awards it again.
	if err := a.finishNumberGameLocked(now); err != nil {
		t.Fatal(err)
	}
	if a.numberGame.Wins["winner"].Total != 3 {
		t.Fatal("duplicate completion awarded")
	}
	a.streamChecked = now
	gameSend(t, a, a.channelID, "!startgame number 100", now)
	gameSend(t, a, "winner", "42", now)
	gameSend(t, a, a.channelID, "!resetgame number", now)
	if a.numberGame.Wins["winner"].Total != 3 {
		t.Fatal("cancel awarded a win")
	}
	a.commandCounts.Live = false
	play()
	if a.numberGame.view().WinnerWins.HasStream || a.numberGame.Wins["winner"].Total != 4 || a.numberGame.Wins["winner"].Streams["stream-b"] != 1 {
		t.Fatal("offline round counted against previous stream")
	}
}
func TestNumberGameWinRollbackAndStreamBoundary(t *testing.T) {
	a, now := gameFixture(t)
	a.commandCounts.Live = true
	a.commandCounts.StreamID = "start-stream"
	a.streamChecked = now
	gameSend(t, a, a.channelID, "!startgame number 100", now)
	gameSend(t, a, "winner", "42", now)
	a.commandCounts.StreamID = "next-stream"
	path := filepath.Join(a.dir, "number-game.json")
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
	if err := a.finishNumberGameLocked(now.Add(3 * time.Minute)); err == nil {
		t.Fatal("expected save error")
	}
	if a.numberGame.Scored || a.numberGame.Wins["winner"].Total != 0 {
		t.Fatal("failed save awarded win")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := a.finishNumberGameLocked(now.Add(3 * time.Minute)); err != nil {
		t.Fatal(err)
	}
	wins := a.numberGame.Wins["winner"]
	if wins.Total != 1 || wins.Streams["start-stream"] != 1 || wins.Streams["next-stream"] != 0 {
		t.Fatal("win attributed to wrong stream")
	}
}
