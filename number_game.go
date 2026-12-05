package main

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math/big"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

type NumberGuess struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Value int    `json:"value"`
	Order uint64 `json:"order"`
}
type NumberGameWins struct {
	Name    string            `json:"name"`
	Total   uint64            `json:"total"`
	Streams map[string]uint64 `json:"streams"`
}
type NumberGameScore struct {
	Total     uint64 `json:"total"`
	Stream    uint64 `json:"stream"`
	HasStream bool   `json:"hasStream"`
}
type NumberGame struct {
	StreamID  string                    `json:"streamId,omitempty"`
	Wins      map[string]NumberGameWins `json:"wins,omitempty"`
	Scored    bool                      `json:"scored,omitempty"`
	ChannelID string                    `json:"channelId"`
	Visible   bool                      `json:"visible"`
	Finished  bool                      `json:"finished"`
	Limit     int                       `json:"limit"`
	Target    int                       `json:"target"`
	EndsAt    time.Time                 `json:"endsAt"`
	Sequence  uint64                    `json:"sequence"`
	Guesses   map[string]NumberGuess    `json:"guesses"`
	Receipts  map[string]bool           `json:"receipts"`
}
type NumberGameView struct {
	WinnerWins *NumberGameScore `json:"winnerWins,omitempty"`
	Visible    bool             `json:"visible"`
	Finished   bool             `json:"finished"`
	Limit      int              `json:"limit"`
	EndsAt     time.Time        `json:"endsAt"`
	Guesses    []NumberGuess    `json:"guesses"`
	Target     *int             `json:"target,omitempty"`
	Winner     *NumberGuess     `json:"winner,omitempty"`
}

func numberGameCommand(name string) bool { return name == "!startgame" || name == "!resetgame" }
func (a *App) loadNumberGame() error {
	b, err := os.ReadFile(filepath.Join(a.dir, "number-game.json"))
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if json.Unmarshal(b, &a.numberGame) != nil {
		return errors.New("invalid number game file")
	}
	if a.numberGame.ChannelID != a.channelID {
		a.numberGame = NumberGame{}
	}
	return nil
}
func (g NumberGame) view() NumberGameView {
	v := NumberGameView{Visible: g.Visible, Finished: g.Finished, Limit: g.Limit, EndsAt: g.EndsAt, Guesses: []NumberGuess{}}
	if !g.Visible {
		return v
	}
	for _, guess := range g.Guesses {
		v.Guesses = append(v.Guesses, guess)
	}
	sort.Slice(v.Guesses, func(i, j int) bool { return v.Guesses[i].Order < v.Guesses[j].Order })
	if g.Finished {
		target := g.Target
		v.Target = &target
		best := g.Limit + 1
		for _, guess := range v.Guesses {
			distance := guess.Value - target
			if distance < 0 {
				distance = -distance
			}
			if distance < best {
				best = distance
				winner := guess
				v.Winner = &winner
			}
		}
	}
	if v.Winner != nil && g.Scored {
		wins := g.Wins[v.Winner.ID]
		v.WinnerWins = &NumberGameScore{Total: wins.Total, Stream: wins.Streams[g.StreamID], HasStream: g.StreamID != ""}
	}
	return v
}
func (a *App) saveNumberGameLocked(g NumberGame) error {
	if err := writeJSON(filepath.Join(a.dir, "number-game.json"), g); err != nil {
		return errors.New("cannot save number game")
	}
	a.numberGame = g
	a.broadcastLocked("numberGame", g.view())
	return nil
}
func (a *App) numberGameReplyLocked(text string) {
	select {
	case a.chatQueue <- chatReply{Text: text, UserID: a.credentials.UserID}:
	default:
	}
}
func (a *App) finishNumberGameLocked(now time.Time) error {
	g := a.numberGame
	if !g.Visible || g.Finished || now.Before(g.EndsAt) {
		return nil
	}
	g.Finished = true
	if winner := g.view().Winner; winner != nil {
		g.Wins = maps.Clone(g.Wins)
		if g.Wins == nil {
			g.Wins = map[string]NumberGameWins{}
		}
		wins := g.Wins[winner.ID]
		wins.Name = winner.Name
		wins.Total++
		wins.Streams = maps.Clone(wins.Streams)
		if wins.Streams == nil {
			wins.Streams = map[string]uint64{}
		}
		if g.StreamID != "" {
			wins.Streams[g.StreamID]++
		}
		g.Wins[winner.ID] = wins
		g.Scored = true
	}
	if err := a.saveNumberGameLocked(g); err != nil {
		return err
	}
	v := g.view()
	message := fmt.Sprintf("Number game: the number was %d. No guesses this round!", g.Target)
	if v.Winner != nil {
		message = fmt.Sprintf("Number game: the number was %d! %s wins with %d. Closest guess wins; ties go to the earliest current guess.", g.Target, v.Winner.Name, v.Winner.Value)
		if v.WinnerWins != nil {
			if v.WinnerWins.HasStream {
				message += fmt.Sprintf(" Wins: %d this stream; %d total.", v.WinnerWins.Stream, v.WinnerWins.Total)
			} else {
				message += fmt.Sprintf(" Wins: %d total.", v.WinnerWins.Total)
			}
		}
	}
	a.numberGameReplyLocked(message)
	return nil
}
func (a *App) numberGameChatLocked(eventID string, e TwitchEvent, now time.Time) (bool, error) {
	fields := strings.Fields(messageText(e.Message))
	if len(fields) == 0 {
		return false, nil
	}
	command := strings.ToLower(fields[0])
	control := numberGameCommand(command)
	if e.BroadcasterID != a.channelID || e.BroadcasterID != a.credentials.UserID || e.ChatterID == "" || e.ChatterID == a.botID || (e.SourceBroadcasterID != "" && e.SourceBroadcasterID != a.channelID) {
		return control, nil
	}
	if err := a.finishNumberGameLocked(now); err != nil {
		return true, err
	}
	if control {
		moderator := e.ChatterID == a.channelID
		for _, badge := range e.Badges {
			if badge.SetID == "moderator" {
				moderator = true
			}
		}
		if !moderator {
			return true, nil
		}
		usage := func() (bool, error) {
			a.numberGameReplyLocked(e.ChatterName + ": Use !startgame number <range> (2–1000000000), e.g. !startgame number 100 for 0–99, or !resetgame number.")
			return true, nil
		}
		if len(fields) < 2 || !strings.EqualFold(fields[1], "number") {
			return usage()
		}
		if command == "!resetgame" {
			if len(fields) != 2 {
				return usage()
			}
			return true, a.saveNumberGameLocked(NumberGame{ChannelID: a.channelID, Wins: a.numberGame.Wins})
		}
		if len(fields) != 3 {
			return usage()
		}
		limit, err := strconv.Atoi(fields[2])
		if err != nil || limit < 2 || limit > 1000000000 {
			return usage()
		}
		if a.numberGame.Visible && !a.numberGame.Finished {
			a.numberGameReplyLocked("A number game is already running. Use !resetgame number before starting over.")
			return true, nil
		}
		target, err := rand.Int(rand.Reader, big.NewInt(int64(limit)))
		if err != nil {
			return true, errors.New("cannot choose game number")
		}
		g := NumberGame{ChannelID: a.channelID, Wins: a.numberGame.Wins, Visible: true, Limit: limit, Target: int(target.Int64()), EndsAt: now.Add(3 * time.Minute), Guesses: map[string]NumberGuess{}, Receipts: map[string]bool{}}
		if a.commandCounts.Live && a.streamError == "" && !a.streamChecked.IsZero() && now.Sub(a.streamChecked) <= 45*time.Second {
			g.StreamID = a.commandCounts.StreamID
		}
		if err := a.saveNumberGameLocked(g); err != nil {
			return true, err
		}
		a.numberGameReplyLocked(fmt.Sprintf("Guess the number! Type a whole number from 0 to %d in chat. You have 3 minutes; another number replaces your guess. Closest wins; ties go to the earliest current guess.", limit-1))
		return true, nil
	}
	g := a.numberGame
	if !g.Visible || g.Finished || len(fields) != 1 {
		return false, nil
	}
	for _, c := range fields[0] {
		if c < '0' || c > '9' {
			return false, nil
		}
	}
	value, err := strconv.Atoi(fields[0])
	if err != nil || value < 0 || value >= g.Limit {
		return true, nil
	}
	receipt := e.ChatMessageID
	if receipt == "" {
		receipt = eventID
	}
	if receipt != "" && g.Receipts[receipt] {
		return true, nil
	}
	g.Guesses = maps.Clone(g.Guesses)
	g.Receipts = maps.Clone(g.Receipts)
	if g.Guesses == nil {
		g.Guesses = map[string]NumberGuess{}
	}
	if g.Receipts == nil {
		g.Receipts = map[string]bool{}
	}
	if previous, ok := g.Guesses[e.ChatterID]; ok && previous.Value == value {
		if receipt == "" {
			return true, nil
		}
		g.Receipts[receipt] = true
		return true, a.saveNumberGameLocked(g)
	}
	g.Sequence++
	g.Guesses[e.ChatterID] = NumberGuess{ID: e.ChatterID, Name: e.ChatterName, Value: value, Order: g.Sequence}
	if receipt != "" {
		g.Receipts[receipt] = true
	}
	return true, a.saveNumberGameLocked(g)
}
func (a *App) runNumberGame(ctx context.Context) {
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-tick.C:
			a.mu.Lock()
			_ = a.finishNumberGameLocked(now)
			a.mu.Unlock()
		}
	}
}
