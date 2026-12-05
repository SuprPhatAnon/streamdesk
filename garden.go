package main

import (
	"context"
	"encoding/json"
	"errors"
	"hash/fnv"
	"maps"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode/utf8"
)

type GardenConfig struct {
	Enabled             bool   `json:"enabled"`
	Position            string `json:"position"`
	Width               int    `json:"width"`
	Size                int    `json:"size"`
	Scale               int    `json:"scale,omitempty"`
	PageSeconds         int    `json:"pageSeconds"`
	Names               bool   `json:"names"`
	JailMessage         string `json:"jailMessage,omitempty"`
	JailExtendedMessage string `json:"jailExtendedMessage,omitempty"`
}

const defaultGardenJailMessage = "{user} was sent to garden jail for 5 minutes!"
const defaultGardenJailExtendedMessage = "{user}’s sentence was extended by 5 minutes! Time left: {remaining}."

func gardenConfig(c *GardenConfig) GardenConfig {
	if c == nil {
		return GardenConfig{Enabled: true, Position: "bottom-center", Width: 100, Size: 76, PageSeconds: 10, Names: true, Scale: 100, JailMessage: defaultGardenJailMessage, JailExtendedMessage: defaultGardenJailExtendedMessage}
	}
	g := *c
	if g.JailMessage == "" {
		g.JailMessage = defaultGardenJailMessage
	}
	if g.JailExtendedMessage == "" {
		g.JailExtendedMessage = defaultGardenJailExtendedMessage
	}
	return g
}
func validateGarden(c *GardenConfig) error {
	g := gardenConfig(c)
	for _, message := range []string{g.JailMessage, g.JailExtendedMessage} {
		if utf8.RuneCountInString(message) > 300 || strings.ContainsAny(message, "\r\n") {
			return errors.New("garden jail messages must be a single line of at most 300 characters")
		}
	}
	if (!positionValid(g.Position) && g.Position != "bottom-center" && g.Position != "top-center") || g.Width < 25 || g.Width > 100 || g.Size < 48 || g.Size > 120 || g.PageSeconds < 5 || g.PageSeconds > 60 || (g.Scale != 0 && (g.Scale < 50 || g.Scale > 200)) {
		return errors.New("garden needs a valid position, width 25–100%, legacy size 48–120px, page time 5–60s, and character scale 50–200%")
	}
	return nil
}

type GardenAction struct {
	Name    string    `json:"name"`
	Target  string    `json:"target,omitempty"`
	Started time.Time `json:"started"`
	Ends    time.Time `json:"ends"`
}
type GardenMember struct {
	JailUntil   time.Time    `json:"jailUntil,omitempty"`
	Login       string       `json:"login,omitempty"`
	LastCommand string       `json:"lastCommand,omitempty"`
	Character   string       `json:"character,omitempty"`
	Moderator   bool         `json:"moderator"`
	Subscriber  bool         `json:"subscriber"`
	Follower    bool         `json:"follower"`
	RoleChecked time.Time    `json:"roleChecked"`
	Left        bool         `json:"left"`
	Partner     string       `json:"partner,omitempty"`
	Action      GardenAction `json:"action"`

	ID      string    `json:"id"`
	Name    string    `json:"name"`
	Avatar  string    `json:"avatar,omitempty"`
	VIP     bool      `json:"vip"`
	Joined  time.Time `json:"joined"`
	Checked time.Time `json:"checked"`
}
type GardenChoice struct {
	Login     string `json:"login"`
	Character string `json:"character"`
}
type GardenState struct {
	Choices   map[string]GardenChoice `json:"choices,omitempty"`
	ChannelID string                  `json:"channelId"`
	StreamID  string                  `json:"streamId"`
	Members   map[string]GardenMember `json:"members"`
}
type GardenPlant struct {
	Pinned    bool          `json:"pinned,omitempty"`
	JailUntil *time.Time    `json:"jailUntil,omitempty"`
	ID        string        `json:"id"`
	Name      string        `json:"name"`
	VIP       bool          `json:"vip"`
	Moderator bool          `json:"moderator"`
	Image     string        `json:"image,omitempty"`
	Tier      string        `json:"tier"`
	Character string        `json:"character"`
	Partner   string        `json:"partner,omitempty"`
	Action    *GardenAction `json:"action,omitempty"`
}

var gardenTypes = []string{"strawberry", "tomato", "carrot", "eggplant", "pumpkin", "cucumber"}

func gardenTypeValid(value string) bool {
	for _, v := range gardenTypes {
		if value == v {
			return true
		}
	}
	return false
}
func gardenCharacter(m GardenMember) string {
	if gardenTypeValid(m.Character) {
		return m.Character
	}
	h := fnv.New32a()
	h.Write([]byte(m.ID))
	h.Write([]byte(m.Joined.UTC().Format(time.RFC3339Nano)))
	return gardenTypes[int(h.Sum32())%len(gardenTypes)]
}
func gardenTier(m GardenMember) string {
	if m.Subscriber {
		return "sub"
	}
	if m.Follower {
		return "follower"
	}
	return "chat"
}

type GardenView struct {
	Plants    []GardenPlant `json:"plants"`
	ExpiresAt time.Time     `json:"expiresAt"`
	Test      bool          `json:"test,omitempty"`
}

func validGardenAvatar(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && u.Scheme == "https" && u.Host == "static-cdn.jtvnw.net" && u.User == nil && u.RawQuery == "" && u.Fragment == "" && strings.HasPrefix(u.Path, "/jtv_user_pictures/") && !strings.Contains(u.Path, "..")
}
func (a *App) loadGarden() error {
	a.garden = GardenState{Members: map[string]GardenMember{}}
	a.gardenActive = map[string]time.Time{}
	b, err := os.ReadFile(filepath.Join(a.dir, "garden.json"))
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if json.Unmarshal(b, &a.garden) != nil || a.garden.Members == nil {
		return errors.New("invalid garden state")
	}
	if a.garden.Choices == nil {
		a.garden.Choices = map[string]GardenChoice{}
		for id, m := range a.garden.Members {
			if gardenTypeValid(m.Character) && a.gardenTier(m) != "legend" {
				a.garden.Choices[id] = GardenChoice{Login: m.Login, Character: m.Character}
			}
		}
	}
	for id, choice := range a.garden.Choices {
		if !gardenTypeValid(choice.Character) {
			delete(a.garden.Choices, id)
		}
	}
	for id, m := range a.garden.Members {
		if m.Avatar != "" && !validGardenAvatar(m.Avatar) {
			m.Avatar = ""
			a.garden.Members[id] = m
		}
	}
	return nil
}
func (a *App) gardenChatEligible(e TwitchEvent) bool {
	return a.gardenChatSourceEligible(e) && e.ChatterID != a.botID
}
func (a *App) gardenChatSourceEligible(e TwitchEvent) bool {
	return gardenConfig(a.settings.Garden).Enabled && e.BroadcasterID != "" && e.BroadcasterID == a.credentials.UserID && e.ChatterID != "" && (e.SourceBroadcasterID == "" || e.SourceBroadcasterID == e.BroadcasterID)
}
func (a *App) captureGardenLocked(e TwitchEvent, now time.Time) error {
	if !a.gardenChatSourceEligible(e) || (e.ChatterID == a.botID && !a.isGardenBot(e.ChatterID)) || !a.commandCounts.Live || a.streamError != "" || a.streamChecked.IsZero() || now.Sub(a.streamChecked) > 45*time.Second {
		return nil
	}
	old := a.garden
	next := old
	if old.StreamID != a.commandCounts.StreamID || old.ChannelID != a.channelID {
		next = GardenState{Choices: old.Choices, ChannelID: a.channelID, StreamID: a.commandCounts.StreamID, Members: map[string]GardenMember{}}
	}
	member, exists := next.Members[e.ChatterID]
	vip, moderator, subscriber := false, false, false
	for _, b := range e.Badges {
		if b.SetID == "moderator" || b.SetID == "broadcaster" {
			moderator = true
		}
		if b.SetID == "subscriber" || b.SetID == "founder" {
			subscriber = true
		}
		if b.SetID == "vip" {
			vip = true
		}
	}
	name := e.ChatterName
	if name == "" {
		name = e.ChatterLogin
	}
	if name == "" {
		name = "Chatter"
	}
	if a.isGardenBot(e.ChatterID) {
		name = "PhatBotSlim"
	}
	if !exists || member.VIP != vip || member.Name != name || member.Moderator != moderator || member.Subscriber != subscriber || member.Login != e.ChatterLogin || (a.isGardenStreamer(e.ChatterID) && member.Left) {
		if !exists && len(next.Members) >= 10000 {
			return nil
		}
		next.Members = maps.Clone(next.Members)
		if !exists {
			member = GardenMember{ID: e.ChatterID, Joined: now, Character: next.Choices[e.ChatterID].Character}
		}
		if choice, ok := next.Choices[e.ChatterID]; ok && choice.Login != e.ChatterLogin {
			next.Choices = maps.Clone(next.Choices)
			choice.Login = e.ChatterLogin
			next.Choices[e.ChatterID] = choice
		}
		if a.isGardenStreamer(e.ChatterID) {
			member.Left = false
		}
		member.Name, member.VIP = name, vip
		member.Login, member.Moderator, member.Subscriber = e.ChatterLogin, moderator, subscriber
		next.Members[e.ChatterID] = member
		if err := writeJSON(filepath.Join(a.dir, "garden.json"), next); err != nil {
			return errors.New("cannot save chat garden")
		}
		a.garden = next
		if old.StreamID != next.StreamID || old.ChannelID != next.ChannelID {
			a.gardenActive = map[string]time.Time{}
		}
	}
	a.gardenActive[e.ChatterID] = now.Add(75 * time.Second)
	a.broadcastLocked("garden", a.gardenViewLocked(now))
	return nil
}
func (a *App) gardenPresenceLocked(present map[string]bool, now time.Time) {
	if a.garden.StreamID != a.commandCounts.StreamID || a.garden.ChannelID != a.channelID {
		return
	}
	for id := range a.garden.Members {
		if present[id] {
			a.gardenActive[id] = now.Add(90 * time.Second)
		} else {
			delete(a.gardenActive, id)
		}
	}
	a.broadcastLocked("garden", a.gardenViewLocked(now))
}
func (a *App) gardenViewLocked(now time.Time) GardenView {
	view := GardenView{Plants: []GardenPlant{}, ExpiresAt: now}
	if !gardenConfig(a.settings.Garden).Enabled || !a.commandCounts.Live || (a.chatMode.Known && !a.chatMode.Live) {
		return view
	}
	members := []GardenMember{}
	current := a.garden.StreamID == a.commandCounts.StreamID && a.garden.ChannelID == a.channelID
	if a.isGardenStreamer(a.channelID) && a.streamError == "" && !a.streamChecked.IsZero() && now.Sub(a.streamChecked) <= 45*time.Second {
		members = append(members, a.gardenStreamerMemberLocked())
		view.ExpiresAt = now.Add(15 * time.Second)
	}
	pairedMembers := a.gardenMembersWithRoyalPairLocked(now)
	if len(members) > 0 {
		members[0] = pairedMembers[streamerID]
	}
	for id, m := range pairedMembers {
		if !current || a.isGardenStreamer(id) {
			continue
		}
		if !m.Left && a.gardenActive[id].After(now) {
			members = append(members, m)
			if a.gardenActive[id].After(view.ExpiresAt) {
				view.ExpiresAt = a.gardenActive[id]
			}
		}
	}
	sort.Slice(members, func(i, j int) bool {
		if members[i].Joined.Equal(members[j].Joined) {
			return members[i].ID < members[j].ID
		}
		return members[i].Joined.Before(members[j].Joined)
	})
	for _, m := range members {
		plant := GardenPlant{Pinned: a.isGardenStreamer(m.ID), ID: m.ID, Name: m.Name, VIP: m.VIP, Moderator: m.Moderator, Tier: a.gardenTier(m), Character: gardenCharacter(m)}
		if m.JailUntil.After(now) {
			until := m.JailUntil
			plant.JailUntil = &until
		}
		if legend, ok := a.gardenLegend(m); ok {
			plant.Character = "legend"
			plant.Image = legend.Image
		}
		if partner, ok := pairedMembers[m.Partner]; ok && !partner.Left && partner.Partner == m.ID && (a.gardenActive[partner.ID].After(now) || a.isGardenStreamer(partner.ID)) {
			plant.Partner = m.Partner
		}
		if m.Action.Ends.After(now) {
			action := m.Action
			plant.Action = &action
		}
		view.Plants = append(view.Plants, plant)
	}
	return view
}

// Check a small batch with the broadcaster token; never infer following from a display name.
func (a *App) refreshGardenFollowers(ctx context.Context) error {
	a.mu.Lock()
	if !gardenConfig(a.settings.Garden).Enabled || !a.commandCounts.Live || a.garden.StreamID != a.commandCounts.StreamID {
		a.mu.Unlock()
		return nil
	}
	stream, channel := a.garden.StreamID, a.garden.ChannelID
	now := time.Now()
	ids := []string{}
	for id, m := range a.garden.Members {
		if a.gardenActive[id].After(now) && now.Sub(m.RoleChecked) > 5*time.Minute {
			ids = append(ids, id)
		}
	}
	sort.Slice(ids, func(i, j int) bool {
		return a.garden.Members[ids[i]].RoleChecked.Before(a.garden.Members[ids[j]].RoleChecked)
	})
	if len(ids) > 10 {
		ids = ids[:10]
	}
	a.mu.Unlock()
	for _, id := range ids {
		var out struct {
			Data []struct {
				ID string `json:"user_id"`
			} `json:"data"`
		}
		if err := a.helix(ctx, "GET", "channels/followers?"+url.Values{"broadcaster_id": {channel}, "user_id": {id}}.Encode(), nil, &out); err != nil {
			return err
		}
		if out.Data == nil {
			return errors.New("follower response missing authorized data")
		}
		follows := false
		for _, u := range out.Data {
			if u.ID == id {
				follows = true
			}
		}
		a.mu.Lock()
		if a.garden.StreamID != stream || a.garden.ChannelID != channel || a.commandCounts.StreamID != stream {
			a.mu.Unlock()
			return nil
		}
		next := a.garden
		next.Members = maps.Clone(next.Members)
		m, ok := next.Members[id]
		if !ok {
			a.mu.Unlock()
			continue
		}
		m.Follower = follows
		m.RoleChecked = now
		next.Members[id] = m
		err := writeJSON(filepath.Join(a.dir, "garden.json"), next)
		if err == nil {
			a.garden = next
			a.broadcastLocked("garden", a.gardenViewLocked(time.Now()))
		}
		a.mu.Unlock()
		if err != nil {
			return err
		}
	}
	return nil
}
func (a *App) runGarden(ctx context.Context) {
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			a.mu.Lock()
			a.broadcastLocked("garden", a.gardenViewLocked(time.Now()))
			a.mu.Unlock()
			c, cancel := context.WithTimeout(ctx, 8*time.Second)
			a.refreshGardenFollowers(c)
			cancel()
		}
	}
}
func (a *App) previewGarden(w http.ResponseWriter, r *http.Request) {
	a.mu.Lock()
	defer a.mu.Unlock()
	view := GardenView{Plants: []GardenPlant{}, ExpiresAt: time.Now().Add(30 * time.Second), Test: true}
	for i, name := range []string{"BerryNice", "CoolCucumber", "CarrotCaptain"} {
		view.Plants = append(view.Plants, GardenPlant{ID: name, Name: name, Tier: []string{"chat", "follower", "sub"}[i], Character: []string{"strawberry", "cucumber", "carrot"}[i], VIP: i == 1, Moderator: i == 2})
	}
	for _, legend := range a.legendListLocked() {
		if (a.isGardenStreamer(a.channelID) && legend.Login == a.channelLogin) || (a.isGardenBot(a.botID) && legend.Login == chatBotLogin) {
			continue
		}
		view.Plants = append(view.Plants, GardenPlant{ID: legend.Login, Name: legend.Login, Tier: "legend", Character: "legend", Image: legend.Image})
	}

	if a.isGardenStreamer(a.channelID) {
		view.Plants = append(view.Plants, GardenPlant{ID: streamerID, Name: a.streamerName(), Tier: "legend", Character: "legend", Image: streamerGardenImage, Pinned: true})
		for i := range view.Plants {
			if view.Plants[i].ID == "kiwibern27" {
				view.Plants[i].Partner = streamerID
				view.Plants[len(view.Plants)-1].Partner = view.Plants[i].ID
				break
			}
		}
	}
	if a.isGardenBot(a.botID) {
		view.Plants = append(view.Plants, GardenPlant{ID: chatBotID, Name: "PhatBotSlim", Tier: "legend", Character: "legend", Image: botGardenImage})
	}
	a.broadcastLocked("gardenPreview", view)
	respond(w, map[string]bool{"ok": true})
}

func (a *App) gardenRoleEventLocked(kind string, e TwitchEvent, now time.Time) error {
	if kind != "channel.follow" && kind != "channel.subscribe" && kind != "channel.subscription.message" {
		return nil
	}
	if e.BroadcasterID != a.channelID || !a.commandCounts.Live || a.garden.StreamID != a.commandCounts.StreamID || a.garden.ChannelID != a.channelID {
		return nil
	}
	m, ok := a.garden.Members[e.UserID]
	if !ok {
		return nil
	}
	if kind == "channel.follow" {
		m.Follower = true
		m.RoleChecked = now
	} else {
		m.Subscriber = true
	}
	next := a.garden
	next.Members = maps.Clone(next.Members)
	next.Members[m.ID] = m
	if err := writeJSON(filepath.Join(a.dir, "garden.json"), next); err != nil {
		return err
	}
	a.garden = next
	a.broadcastLocked("garden", a.gardenViewLocked(now))
	return nil
}

const streamerGardenImage = "/static/garden-lab-assets/phatanon-king-v1.png"

func (a *App) isGardenStreamer(id string) bool { return a.channelID == streamerID && id == streamerID }
func (a *App) gardenStreamerMemberLocked() GardenMember {
	m := GardenMember{ID: streamerID, Login: streamerLogin, Name: a.streamerName(), Moderator: true}
	if a.garden.ChannelID == a.channelID && a.garden.StreamID == a.commandCounts.StreamID {
		if stored, ok := a.garden.Members[streamerID]; ok {
			m = stored
		}
	}
	m.Name = a.streamerName()
	m.Login = streamerLogin
	m.Left = false
	return m
}

// Identity comes from Twitch's authenticated login, never the display name.
func (a *App) gardenRoyalPartnerLocked(now time.Time) string {
	if !a.isGardenStreamer(a.channelID) || a.garden.ChannelID != a.channelID || a.garden.StreamID != a.commandCounts.StreamID {
		return ""
	}
	for id, m := range a.garden.Members {
		if strings.EqualFold(m.Login, "kiwibern27") && !m.Left && a.gardenActive[id].After(now) {
			return id
		}
	}
	return ""
}

// Derive the automatic pair for both snapshots and commands, without writing on reads.
func (a *App) gardenMembersWithRoyalPairLocked(now time.Time) map[string]GardenMember {
	members := maps.Clone(a.garden.Members)
	if members == nil {
		members = map[string]GardenMember{}
	}
	if !a.isGardenStreamer(a.channelID) {
		return members
	}
	members[streamerID] = a.gardenStreamerMemberLocked()
	kiwi := a.gardenRoyalPartnerLocked(now)
	if kiwi == "" || (members[streamerID].Partner == kiwi && members[kiwi].Partner == streamerID) {
		return members
	}
	separateGarden(members, streamerID)
	separateGarden(members, kiwi)
	host, queen := members[streamerID], members[kiwi]
	host.Partner = kiwi
	queen.Partner = streamerID
	members[streamerID] = host
	members[kiwi] = queen
	return members
}

const botGardenImage = "/static/garden-lab-assets/phatbotslim-robot-v1.png"

func (a *App) isGardenBot(id string) bool {
	return a.channelID == streamerID && a.botID == chatBotID && id == chatBotID
}
