package main

import (
	"errors"
	"fmt"
	"os"
	"regexp"
	"strings"
)

const streamerLogin = "phatanon"
const streamerID = "29918156"
const chatBotLogin = "phatbotslim"
const chatBotID = "611325223"

var accountLoginPattern = regexp.MustCompile(`^[a-z0-9_]{1,25}$`)
var accountIDPattern = regexp.MustCompile(`^[1-9][0-9]*$`)

type accountIdentity struct {
	Login string
	ID    string
}

// Read once before loading credentials or starting workers. Custom accounts must
// be pinned explicitly so changing a name cannot authorize a different user ID.
func identityFromEnv(prefix, defaultLogin, defaultID string) (accountIdentity, error) {
	login := strings.ToLower(strings.TrimSpace(os.Getenv(prefix + "_NAME")))
	if login == "" {
		login = defaultLogin
	}
	id := strings.TrimSpace(os.Getenv(prefix + "_ID"))
	if id == "" && login == defaultLogin {
		id = defaultID
	}
	if !accountLoginPattern.MatchString(login) {
		return accountIdentity{}, fmt.Errorf("%s_NAME must be a Twitch login (letters, digits, underscores; no @)", prefix)
	}
	if !accountIDPattern.MatchString(id) {
		return accountIdentity{}, fmt.Errorf("%s_ID must be a positive numeric Twitch account ID; required for a custom name", prefix)
	}
	if login == defaultLogin && id != defaultID {
		return accountIdentity{}, fmt.Errorf("%s_ID does not match the known default account", prefix)
	}
	return accountIdentity{Login: login, ID: id}, nil
}

func identitiesFromEnv() (accountIdentity, accountIdentity, error) {
	channel, err := identityFromEnv("STREAMDESK_STREAMER", streamerLogin, streamerID)
	if err != nil {
		return channel, accountIdentity{}, err
	}
	bot, err := identityFromEnv("STREAMDESK_BOT", chatBotLogin, chatBotID)
	if err == nil && (channel.Login == bot.Login || channel.ID == bot.ID) {
		err = errors.New("streamer and bot must be different Twitch accounts")
	}
	return channel, bot, err
}

func (a *App) streamerName() string {
	if a.channelLogin == streamerLogin {
		return "PhatAnon"
	}
	return a.channelLogin
}
func (a *App) botName() string {
	if a.botLogin == chatBotLogin {
		return "PhatBotSlim"
	}
	return a.botLogin
}
