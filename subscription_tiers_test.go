package main

import (
	"encoding/json"
	"testing"
)

func TestSubscriptionTierRouting(t *testing.T) {
	a := testApp(t)
	a.settings.SubscriptionRules = map[string]AlertRule{}
	for _, kind := range []string{"subscription", "resub"} {
		for _, tier := range []string{"prime", "1000", "2000", "3000"} {
			r := a.settings.Rules[kind]
			r.Template = kind + ":" + tier + " {tier}"
			r.Media = &AlertMedia{Volume: 71}
			a.settings.SubscriptionRules[kind+":"+tier] = r
		}
	}
	for _, kind := range []string{"sub", "resub"} {
		for _, tier := range []string{"prime", "1000", "2000", "3000"} {
			raw := tier
			prime := tier == "prime"
			if prime {
				raw = "1000"
			}
			notice := &SubscriptionNotice{Tier: raw, Prime: &prime, Months: 12}
			e := TwitchEvent{BroadcasterID: a.channelID, ChatterName: "Viewer", NoticeType: kind, Sub: notice, Resub: notice}
			a.processEvent(kind+tier, "channel.chat.notification", e, false)
			last := a.history[len(a.history)-1]
			key := "subscription"
			if kind == "resub" {
				key = "resub"
			}
			if last.Message != renderTemplate(a.settings.SubscriptionRules[key+":"+tier].Template, map[string]string{"tier": map[string]string{"prime": "Prime", "1000": "Tier 1", "2000": "Tier 2", "3000": "Tier 3"}[tier]}) || last.Media == nil || last.Media.Volume != 71 {
				t.Fatalf("wrong %s %s alert: %+v", kind, tier, last)
			}
			a.processEvent(kind+tier, "channel.chat.notification", e, false)
		}
	}
	if len(a.history) != 8 {
		t.Fatal("duplicate alerts")
	}
	a.processEvent("legacy1", "channel.subscribe", TwitchEvent{BroadcasterID: a.channelID, User: "Viewer", Tier: "1000"}, false)
	a.processEvent("legacy2", "channel.subscription.message", TwitchEvent{BroadcasterID: a.channelID, User: "Viewer", Tier: "1000"}, false)
	for _, e := range []TwitchEvent{{BroadcasterID: a.channelID, NoticeType: "shared_chat_sub", Sub: &SubscriptionNotice{Tier: "1000"}}, {BroadcasterID: a.channelID, SourceBroadcasterID: "other", NoticeType: "sub", Sub: &SubscriptionNotice{Tier: "1000"}}, {BroadcasterID: a.channelID, NoticeType: "sub"}, {BroadcasterID: a.channelID, NoticeType: "sub_gift"}} {
		a.processEvent("", "channel.chat.notification", e, false)
	}
	if len(a.history) != 8 {
		t.Fatal("legacy/shared/invalid notification alerted")
	}
	e := TwitchEvent{BroadcasterID: a.channelID, NoticeType: "resub", ChatterName: "Viewer", Resub: &SubscriptionNotice{Tier: "1000", Months: 12}, Message: json.RawMessage(`{"text":"Hello"}`)}
	a.processEvent("unknown-prime", "channel.chat.notification", e, false)
	last := a.history[len(a.history)-1]
	if last.Message != "Viewer is back · 12 months" || last.Detail != "Hello" || last.Media != nil {
		t.Fatal("unknown Prime must use default")
	}
	r := a.settings.Rules["resub"]
	r.Enabled = false
	a.settings.Rules["resub"] = r
	n := len(a.history)
	a.processEvent("disabled", "channel.chat.notification", e, false)
	if len(a.history) != n {
		t.Fatal("master toggle ignored")
	}
	if err := a.saveLocked(); err != nil {
		t.Fatal(err)
	}
	loaded, err := newApp(a.dir, a.addr)
	if err != nil || len(loaded.settings.SubscriptionRules) != 8 {
		t.Fatal("tier settings did not persist")
	}
}
func TestSubscriptionTierValidationAndPreview(t *testing.T) {
	a := testApp(t)
	r := a.settings.Rules["subscription"]
	r.Template = "{tier} special"
	a.settings.SubscriptionRules = map[string]AlertRule{"subscription:prime": r}
	w := request(a, "POST", "/api/test", `{"kind":"subscription","tier":"prime"}`, "", "1")
	if w.Code != 200 || a.history[0].Message != "Prime special" {
		t.Fatal("Prime preview failed")
	}
	if request(a, "POST", "/api/test", `{"kind":"subscription","tier":"unknown"}`, "", "1").Code != 400 {
		t.Fatal("invalid preview accepted")
	}
	a.settings.SubscriptionRules["gift:prime"] = r
	if validateSettings(a.settings) == nil {
		t.Fatal("invalid tier rule accepted")
	}
}
