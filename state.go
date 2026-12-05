package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

type AlertRule struct {
	HideNotification bool        `json:"hideNotification,omitempty"`
	TTS              *TTSConfig  `json:"tts,omitempty"`
	Media            *AlertMedia `json:"media,omitempty"`
	Enabled          bool        `json:"enabled"`
	Template         string      `json:"template"`
	Duration         int         `json:"duration"`
	Color            string      `json:"color"`
	MinBits          int         `json:"minBits"`
}
type RewardRule struct {
	Checkin      bool   `json:"checkin"`
	CheckinReply string `json:"checkinReply"`
	ID           string `json:"id"`
	Title        string `json:"title"`
	AlertRule
}
type Command struct {
	Alert    *AlertRule `json:"alert,omitempty"`
	Counters bool       `json:"counters"`
	Name     string     `json:"name"`
	Reply    string     `json:"reply"`
	Enabled  bool       `json:"enabled"`
	Cooldown int        `json:"cooldown"`
	Access   string     `json:"access"`
}
type Settings struct {
	Garden            *GardenConfig        `json:"garden,omitempty"`
	FirstChats        []FirstChatRule      `json:"firstChats,omitempty"`
	EmoteBounce       *EmoteBounceConfig   `json:"emoteBounce,omitempty"`
	SubscriptionRules map[string]AlertRule `json:"subscriptionRules,omitempty"`
	BitRules          []BitRule            `json:"bitRules,omitempty"`
	Enabled           bool                 `json:"enabled"`
	Position          string               `json:"position"`
	Scale             int                  `json:"scale"`
	Sound             bool                 `json:"sound"`
	Volume            int                  `json:"volume"`
	AdsEnabled        bool                 `json:"adsEnabled"`
	AdLabel           string               `json:"adLabel"`
	AdPosition        string               `json:"adPosition"`
	Rules             map[string]AlertRule `json:"rules"`
	Rewards           []RewardRule         `json:"rewards"`
	Commands          []Command            `json:"commands"`
}
type Credentials struct {
	Bot          *Credentials `json:"bot,omitempty"`
	ClientID     string       `json:"clientId"`
	ClientSecret string       `json:"clientSecret"`
	AccessToken  string       `json:"accessToken"`
	RefreshToken string       `json:"refreshToken"`
	ExpiresAt    time.Time    `json:"expiresAt"`
	UserID       string       `json:"userId"`
	Login        string       `json:"login"`
	Scopes       []string     `json:"scopes"`
}
type Alert struct {
	CheckinPunch     int          `json:"checkinPunch,omitempty"`
	HideNotification bool         `json:"hideNotification,omitempty"`
	Speech           *AlertSpeech `json:"speech,omitempty"`
	Media            *AlertMedia  `json:"media,omitempty"`
	ID               string       `json:"id"`
	Kind             string       `json:"kind"`
	User             string       `json:"user"`
	Message          string       `json:"message"`
	Detail           string       `json:"detail"`
	Color            string       `json:"color"`
	Duration         int          `json:"duration"`
	At               time.Time    `json:"at"`
	Test             bool         `json:"test"`
}
type Ad struct {
	EndsAt   time.Time `json:"endsAt"`
	Duration int       `json:"duration"`
	Test     bool      `json:"test"`
}
type DiskState struct {
	Settings Settings `json:"settings"`
	Ad       Ad       `json:"ad"`
}
type Status struct {
	Connected     bool              `json:"connected"`
	Message       string            `json:"message"`
	Subscriptions map[string]string `json:"subscriptions"`
}
type App struct {
	numberGame                           NumberGame
	garden                               GardenState
	gardenLegends                        map[string]GardenLegend
	legendMu                             sync.Mutex
	gardenActive                         map[string]time.Time
	firstChats                           FirstChatState
	emoteBounceAt                        time.Time
	emoteBounceCount                     int
	adWarning                            *AdWarning
	adWarningReceipts                    map[string]time.Time
	ttsMu                                sync.Mutex
	ttsURL                               string
	ttsCache                             map[string]ttsCacheEntry
	ttsClearedAt                         time.Time
	watchTime                            WatchTimeState
	watchSampleAt                        time.Time
	watchPresent                         map[string]bool
	watchStreamID, watchError            string
	shoutouts                            ShoutoutState
	shoutoutQueue                        chan ShoutoutRequest
	mediaMu                              sync.Mutex
	predictionMu                         sync.Mutex
	predictions                          PredictionState
	predictionWake                       chan struct{}
	rewardGroups                         []RewardGroup
	rewardGroupStatus, rewardCategory    RewardGroupStatus
	rewardCategoryAt                     time.Time
	rewardGroupWake                      chan struct{}
	rewardMu                             sync.Mutex
	rewardCopies                         map[string]RewardCopy
	chatMode                             ChatMode
	chatModeRevision                     uint64
	chatModeEventAt, chatModeRetryAt     time.Time
	chatModeWake                         chan struct{}
	channelEmotes                        map[string]ChatEmote
	emotes                               map[string]ChatEmote
	obsMu                                sync.Mutex
	adsMu                                sync.Mutex
	obsConfig                            OBSConfig
	obsState                             OBSState
	ads                                  AdsState
	chatFeed                             []ChatEntry
	redemptionFeed                       []RedemptionEntry
	mu                                   sync.Mutex
	authMu                               sync.Mutex
	streamMu                             sync.Mutex
	commandCounts                        CommandCounterState
	streamChecked                        time.Time
	streamError                          string
	dir, addr                            string
	settings                             Settings
	credentials                          Credentials
	checkins                             CheckinState
	ad                                   Ad
	status                               Status
	history                              []Alert
	clients                              map[chan []byte]bool
	seen                                 map[string]time.Time
	cooldowns                            map[string]time.Time
	oauth                                map[string]time.Time
	oauthBot                             map[string]bool
	botReady                             bool
	botModeratorReady                    bool
	botMessage                           string
	channelID, botID                     string
	channelLogin, botLogin               string
	webhookURL, webhookSecret, publicURL string
	overlaySecret                        string
	adminAuth                            dashboardAuth
	appToken                             Credentials
	restart                              chan struct{}
	chatQueue                            chan chatReply
}

func defaults() Settings {
	return Settings{Enabled: true, Position: "top-right", Scale: 100, Volume: 35, AdsEnabled: true, AdLabel: "Ad break · back in", AdPosition: "bottom-left", Rules: map[string]AlertRule{
		"raid":         {Enabled: true, Template: "{user} raided with {count} viewers", Duration: 10, Color: "#fb923c", MinBits: 0},
		"follow":       {Enabled: true, Template: "{user} just followed", Duration: 6, Color: "#a5b4fc", MinBits: 0},
		"bits":         {Enabled: true, Template: "{user} cheered {bits} bits", Duration: 8, Color: "#67e8f9", MinBits: 1},
		"subscription": {Enabled: true, Template: "{user} subscribed · {tier}", Duration: 8, Color: "#c4b5fd", MinBits: 0},
		"gift":         {Enabled: true, Template: "{user} gifted {count} subscriptions", Duration: 8, Color: "#f9a8d4", MinBits: 0},
		"resub":        {Enabled: true, Template: "{user} is back · {months} months", Duration: 8, Color: "#c4b5fd", MinBits: 0},
		"redeem":       {Enabled: true, Template: "{user} redeemed {reward}", Duration: 8, Color: "#fcd34d", MinBits: 0},
	}, Rewards: []RewardRule{}, Commands: []Command{{Name: "!hello", Reply: "Hey {user}, welcome in!", Enabled: true, Cooldown: 15, Access: "everyone"}}}
}
func newApp(dir, addr string) (*App, error) {
	channel, bot, err := identitiesFromEnv()
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	if err := os.Chmod(dir, 0700); err != nil {
		return nil, err
	}
	a := &App{shoutoutQueue: make(chan ShoutoutRequest, 8), predictionWake: make(chan struct{}, 1), rewardGroupWake: make(chan struct{}, 1), chatModeWake: make(chan struct{}, 1), channelID: channel.ID, botID: bot.ID, channelLogin: channel.Login, botLogin: bot.Login, oauthBot: map[string]bool{}, dir: dir, addr: addr, settings: defaults(), clients: map[chan []byte]bool{}, seen: map[string]time.Time{}, cooldowns: map[string]time.Time{}, oauth: map[string]time.Time{}, restart: make(chan struct{}, 1), chatQueue: make(chan chatReply, 32), status: Status{Message: "Connect your Twitch account to receive live events", Subscriptions: map[string]string{}}}
	var d DiskState
	if b, err := os.ReadFile(filepath.Join(dir, "settings.json")); err == nil {
		if json.Unmarshal(b, &d) != nil {
			return nil, errors.New("invalid settings file")
		}
		// Add the incoming raid rule to settings saved before raid support.
		if d.Settings.Rules != nil {
			if _, ok := d.Settings.Rules["raid"]; !ok {
				d.Settings.Rules["raid"] = defaults().Rules["raid"]
			}
		}
		// Migrate the retired beet size/hidden-name layout to the approved pixel garden.
		if d.Settings.Garden != nil && d.Settings.Garden.Scale == 0 {
			d.Settings.Garden.Scale = 100
			d.Settings.Garden.Names = true
		}
		if err = validateSettings(d.Settings); err != nil {
			return nil, err
		}
		a.settings = d.Settings
		a.ad = d.Ad
	} else if !os.IsNotExist(err) {
		return nil, err
	}
	if b, err := os.ReadFile(filepath.Join(dir, "credentials.json")); err == nil {
		if json.Unmarshal(b, &a.credentials) != nil {
			return nil, errors.New("invalid credentials file")
		}
	} else if !os.IsNotExist(err) {
		return nil, err
	}
	// Remove grants for other configured identities without contacting them.
	credentialsChanged := false
	if a.credentials.UserID != "" && (a.credentials.UserID != a.channelID || !strings.EqualFold(a.credentials.Login, a.channelLogin)) {
		a.credentials = Credentials{ClientID: a.credentials.ClientID, ClientSecret: a.credentials.ClientSecret, Bot: a.credentials.Bot}
		credentialsChanged = true
	}
	// Remove credentials for a different bot without contacting that account.
	if a.credentials.Bot != nil && !a.isChatBot(a.credentials.Bot) {
		a.credentials.Bot = nil
		credentialsChanged = true
	}
	if credentialsChanged {
		if err := writeJSON(filepath.Join(dir, "credentials.json"), a.credentials); err != nil {
			return nil, errors.New("Cannot remove credentials for other accounts")
		}
	}
	if err := a.loadShoutouts(); err != nil {
		return nil, err
	}
	if err := a.loadCheckins(); err != nil {
		return nil, err
	}
	if err := a.loadWatchTime(); err != nil {
		return nil, err
	}
	if err := a.loadCommandCounters(); err != nil {
		return nil, err
	}
	if err := a.loadFirstChats(); err != nil {
		return nil, err
	}
	if err := a.loadGardenLegends(); err != nil {
		return nil, err
	}
	if err := a.loadNumberGame(); err != nil {
		return nil, err
	}
	if err := a.loadGarden(); err != nil {
		return nil, err
	}
	if err := a.loadOBS(); err != nil {
		return nil, err
	}
	if err := a.loadChatMode(); err != nil {
		return nil, err
	}
	if err := a.loadAdWarnings(); err != nil {
		return nil, err
	}
	if err := a.loadAds(); err != nil {
		return nil, err
	}
	if err := a.loadRewardGroups(); err != nil {
		return nil, err
	}
	if err := a.loadRewardCopies(); err != nil {
		return nil, err
	}
	return a, nil
}
func writeJSON(path string, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".write-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(b); err != nil {
		f.Close()
		return err
	}
	if err = f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}
func (a *App) saveLocked() error {
	return writeJSON(filepath.Join(a.dir, "settings.json"), DiskState{a.settings, a.ad})
}

var regexpPlaceholder = regexp.MustCompile(`\{[a-z]+\}`)
var colorRE = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)
var commandRE = regexp.MustCompile(`^![a-z0-9_]{1,30}$`)

func positionValid(p string) bool {
	return p == "top-left" || p == "top-right" || p == "bottom-left" || p == "bottom-right"
}
func validateRule(r AlertRule) error {
	if !validTTS(r.TTS) {
		return errors.New("TTS needs a valid text source, speed 75–150%, and volume 0–100%")
	}
	if !validMedia(r.Media) {
		return errors.New("Invalid alert media or volume")
	}
	if len(r.Template) > 240 || r.Template == "" || r.Duration < 2 || r.Duration > 120 || !colorRE.MatchString(r.Color) || r.MinBits < 0 || r.MinBits > 1000000 {
		return errors.New("alert needs a message (1–240 characters), duration (2–120s), valid color, and minimum bits (0–1000000)")
	}
	return nil
}
func validateSettings(s Settings) error {
	if err := validateGarden(s.Garden); err != nil {
		return err
	}
	if err := validateFirstChats(s.FirstChats); err != nil {
		return err
	}
	if err := validateBounce(s.EmoteBounce); err != nil {
		return err
	}
	if !positionValid(s.Position) || !positionValid(s.AdPosition) || s.Scale < 50 || s.Scale > 150 || s.Volume < 0 || s.Volume > 100 || len(s.AdLabel) > 100 {
		return errors.New("invalid layout, scale, volume, or ad label")
	}
	if len(s.Rules) != len(defaults().Rules) {
		return errors.New("all alert types are required")
	}
	for k := range defaults().Rules {
		r, ok := s.Rules[k]
		if !ok {
			return fmt.Errorf("missing %s alert", k)
		}
		if err := validateRule(r); err != nil {
			return err
		}
	}
	if len(s.SubscriptionRules) > 8 {
		return errors.New("maximum eight subscription tier overrides")
	}
	for key, r := range s.SubscriptionRules {
		if !validSubscriptionRuleKey(key) {
			return errors.New("Invalid subscription tier override")
		}
		if err := validateRule(r); err != nil {
			return err
		}
	}
	if len(s.BitRules) > 50 {
		return errors.New("maximum 50 bits overrides")
	}
	bitSeen := map[string]bool{}
	for _, r := range s.BitRules {
		key := fmt.Sprintf("%s:%d", r.Match, r.Amount)
		if (r.Match != "exact" && r.Match != "minimum") || r.Amount < 1 || r.Amount > 1000000 || bitSeen[key] || r.MinBits != 0 {
			return errors.New("Bits overrides need unique exact/minimum amounts (1–1000000)")
		}
		bitSeen[key] = true
		if err := validateRule(r.AlertRule); err != nil {
			return err
		}
	}
	if len(s.Rewards) > 100 || len(s.Commands) > 100 {
		return errors.New("maximum 100 rewards and commands")
	}
	seen := map[string]bool{}
	for _, r := range s.Rewards {
		if r.ID == "" || len(r.ID) > 100 || len(r.Title) > 100 || seen[r.ID] {
			return errors.New("reward IDs must be nonempty and unique")
		}
		seen[r.ID] = true
		if len(r.CheckinReply) > 400 {
			return errors.New("check-in replies must be at most 400 characters")
		}
		if err := validateRule(r.AlertRule); err != nil {
			return err
		}
	}
	seen = map[string]bool{}
	for _, c := range s.Commands {
		if c.Alert != nil {
			if err := validateRule(*c.Alert); err != nil {
				return err
			}
		}
		if numberGameCommand(c.Name) || gardenCommand(c.Name) || c.Name == "!commands" || c.Name == "!so" || c.Name == "!watchtime" || c.Name == "!deathstats" {
			return errors.New("!commands, !so, !watchtime, !deathstats, game commands, and garden commands are built in and cannot be overridden")
		}
		if !commandRE.MatchString(c.Name) || seen[c.Name] || len(c.Reply) == 0 || len(c.Reply) > 400 || c.Cooldown < 5 || c.Cooldown > 3600 || (c.Access != "everyone" && c.Access != "moderators") {
			return errors.New("commands need unique lowercase !names, replies (1–400 characters), cooldowns (5–3600s), and a valid access level")
		}
		seen[c.Name] = true
	}
	return nil
}
func (a *App) broadcastLocked(kind string, v any) {
	b, _ := json.Marshal(map[string]any{"type": kind, "data": v})
	for ch := range a.clients {
		select {
		case ch <- b:
		default:
			delete(a.clients, ch)
			close(ch)
		}
	}
}
func (a *App) snapshotLocked() map[string]any {
	return map[string]any{"numberGame": a.numberGame.view(), "garden": a.gardenViewLocked(time.Now()), "prediction": a.predictions.Current, "control": a.controlSnapshotLocked(), "settings": a.settings, "checkins": a.checkinSnapshotLocked(), "commandCounters": a.commandCounterSnapshotLocked(), "ad": a.ad, "history": a.history, "serverTime": time.Now()}
}
func (a *App) setStatus(connected bool, message string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.status.Connected = connected
	a.status.Message = message
}
