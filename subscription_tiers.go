package main

import "strings"

type SubscriptionNotice struct {
	Tier   string `json:"sub_tier"`
	Prime  *bool  `json:"is_prime"`
	Gift   bool   `json:"is_gift"`
	Months int    `json:"cumulative_months"`
}

func subscriptionTierKey(e TwitchEvent) string {
	if e.Prime != nil && *e.Prime {
		return "prime"
	}
	if e.Tier == "1000" && e.Prime == nil && !e.Gift {
		return ""
	}
	if e.Tier == "1000" || e.Tier == "2000" || e.Tier == "3000" {
		return e.Tier
	}
	return ""
}
func validSubscriptionRuleKey(key string) bool {
	p := strings.Split(key, ":")
	return len(p) == 2 && (p[0] == "subscription" || p[0] == "resub") && (p[1] == "prime" || p[1] == "1000" || p[1] == "2000" || p[1] == "3000")
}
func selectSubscriptionRule(s Settings, kind string, e TwitchEvent) AlertRule {
	base := s.Rules[kind]
	if !base.Enabled {
		return base
	}
	if r, ok := s.SubscriptionRules[kind+":"+subscriptionTierKey(e)]; ok {
		return r
	}
	return base
}
