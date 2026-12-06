package store

import "strings"

// Reasons a request records besides the normalize reasons. stats and learn
// read them back from the event files, so they are spelled only here.
const (
	ReasonPlanMode    = "plan_mode"
	ReasonTrivial     = "trivial"
	ReasonRecord      = "record"
	ReasonShadowAllow = "shadow_allow"
	ReasonJudgeAsk    = "judge_ask"
	ReasonJudgeError  = "judge_error"
	// ReasonJudgeAllow is the reason of an automatic allow in enforce mode.
	ReasonJudgeAllow = "judge_allow"
)

// Prefixes of the reasons that name a hard rule or a key.
const (
	HardPrefix    = "hard:"
	NoCardPrefix  = "no_card:"
	CardAskPrefix = "card_ask:"
)

// HardReason is the reason recorded for a hard rule match.
func HardReason(rule string) string { return HardPrefix + rule }

// NoCardReason is the reason recorded when a key has no card.
func NoCardReason(key string) string { return NoCardPrefix + key }

// CardAskReason is the reason recorded when a card has no allow rule.
func CardAskReason(key string) string { return CardAskPrefix + key }

// IsHardReason reports whether reason records a hard rule match.
func IsHardReason(reason string) bool { return strings.HasPrefix(reason, HardPrefix) }
