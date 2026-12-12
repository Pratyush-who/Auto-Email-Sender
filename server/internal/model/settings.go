package model

import (
	"fmt"
	"net/mail"
	"regexp"
	"strings"
	"time"
)

// MaxDefaultCopies limits how many addresses are copied (CC or BCC) on every email.
const MaxDefaultCopies = 5

var replyTagRe = regexp.MustCompile(`^[A-Za-z0-9._-]{1,32}$`)

// Settings represents all configurable search, filter, and scheduling options.
// All filters are optional (nil = disabled).
type Settings struct {
	MinStipend         *float64 `json:"min_stipend"`          // null = disabled
	AllowedLocations   []string `json:"allowed_locations"`    // null/empty = disabled
	WorkModes          []string `json:"work_modes"`           // null/empty = disabled
	MinExperienceYears *float64 `json:"min_experience_years"` // null = disabled
	MaxExperienceYears *float64 `json:"max_experience_years"` // null = disabled
	IncludeKeywords    []string `json:"include_keywords"`     // null/empty = disabled
	ExcludeKeywords    []string `json:"exclude_keywords"`     // null/empty = disabled
	SkipUnpaid         bool     `json:"skip_unpaid"`          // always true: Validate forces it
	SkipUnknownPaid    bool     `json:"skip_unknown_paid"`    // default false
	TrustThreshold     int      `json:"trust_threshold"`      // default 40
	DailyCap           int      `json:"daily_cap"`            // default 30
	SendWindow         string   `json:"send_window"`          // default "09:00-19:00 IST"
	GapMinMinutes      int      `json:"gap_min_minutes"`      // default 2
	GapMaxMinutes      int      `json:"gap_max_minutes"`      // default 6
	ApprovalMode       bool     `json:"approval_mode"`        // default true
	FollowupAfterHours int      `json:"followup_after_hours"` // default 24
	MaxFollowups       int      `json:"max_followups"`        // default 2

	// Mail options applied to every email this app sends.
	DefaultCc  []string `json:"default_cc"`   // addresses copied in CC (visible to recipients); empty = none
	DefaultBcc []string `json:"default_bcc"`  // addresses copied in BCC; empty = none
	ReplyToTag string   `json:"reply_to_tag"` // "jobs" -> Reply-To: you+jobs@gmail.com; empty = off
	GmailLabel string   `json:"gmail_label"`  // label put on tracked mail (app-password accounts); empty = off

	UpdatedAt time.Time `json:"updated_at,omitempty"`
}

// DefaultSettings returns a Settings instance populated with all standard defaults.
func DefaultSettings() Settings {
	return Settings{
		MinStipend:         nil,
		AllowedLocations:   nil,
		WorkModes:          nil,
		MinExperienceYears: nil,
		MaxExperienceYears: nil,
		IncludeKeywords:    nil,
		ExcludeKeywords:    nil,
		SkipUnpaid:         true,
		SkipUnknownPaid:    false,
		TrustThreshold:     40,
		DailyCap:           100,
		SendWindow:         "09:00-19:00 IST",
		GapMinMinutes:      2,
		GapMaxMinutes:      6,
		ApprovalMode:       true,
		FollowupAfterHours: 24,
		MaxFollowups:       2,
		UpdatedAt:          time.Now().UTC(),
	}
}

// Validate checks settings values and returns a map of field -> error message.
func (s *Settings) Validate() map[string]string {
	errs := make(map[string]string)

	// Unpaid posts are always skipped.
	s.SkipUnpaid = true

	if s.MinStipend != nil && *s.MinStipend < 0 {
		errs["min_stipend"] = "min_stipend cannot be negative"
	}
	if s.MinExperienceYears != nil && *s.MinExperienceYears < 0 {
		errs["min_experience_years"] = "min_experience_years cannot be negative"
	}
	if s.MaxExperienceYears != nil && *s.MaxExperienceYears < 0 {
		errs["max_experience_years"] = "max_experience_years cannot be negative"
	}
	if s.MinExperienceYears != nil && s.MaxExperienceYears != nil && *s.MinExperienceYears > *s.MaxExperienceYears {
		errs["experience_years"] = "min_experience_years cannot be greater than max_experience_years"
	}
	if s.GapMinMinutes <= 0 {
		errs["gap_min_minutes"] = "gap_min_minutes must be greater than 0"
	}
	if s.GapMaxMinutes < s.GapMinMinutes {
		errs["gap_max_minutes"] = "gap_max_minutes must be greater than or equal to gap_min_minutes"
	}
	if s.TrustThreshold < 0 || s.TrustThreshold > 100 {
		errs["trust_threshold"] = "trust_threshold must be between 0 and 100"
	}
	if s.DailyCap <= 0 {
		errs["daily_cap"] = "daily_cap must be greater than 0"
	}
	if strings.TrimSpace(s.SendWindow) == "" {
		errs["send_window"] = "send_window cannot be empty"
	}
	if s.FollowupAfterHours <= 0 {
		errs["followup_after_hours"] = "followup_after_hours must be greater than 0"
	}
	if s.MaxFollowups < 0 {
		errs["max_followups"] = "max_followups cannot be negative"
	}

	s.DefaultCc = cleanAddresses(s.DefaultCc)
	s.DefaultBcc = cleanAddresses(s.DefaultBcc)
	if msg := checkAddresses("default_cc", s.DefaultCc); msg != "" {
		errs["default_cc"] = msg
	}
	if msg := checkAddresses("default_bcc", s.DefaultBcc); msg != "" {
		errs["default_bcc"] = msg
	}
	s.ReplyToTag = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(s.ReplyToTag), "+"))
	if s.ReplyToTag != "" && !replyTagRe.MatchString(s.ReplyToTag) {
		errs["reply_to_tag"] = "reply_to_tag can only use letters, digits, '.', '_' and '-' (max 32)"
	}
	s.GmailLabel = strings.TrimSpace(s.GmailLabel)
	if len(s.GmailLabel) > 100 || strings.ContainsAny(s.GmailLabel, "\r\n\x00\"\\") {
		errs["gmail_label"] = "gmail_label must be under 100 characters without quotes, backslashes or line breaks"
	} else if l := strings.ToLower(s.GmailLabel); l == "inbox" || strings.HasPrefix(l, "[gmail]") {
		errs["gmail_label"] = "gmail_label cannot be a Gmail system folder"
	}

	return errs
}

// checkAddresses returns an error message for a bad copy list, or "".
func checkAddresses(field string, list []string) string {
	if len(list) > MaxDefaultCopies {
		return fmt.Sprintf("%s can have at most %d addresses", field, MaxDefaultCopies)
	}
	for _, a := range list {
		if parsed, err := mail.ParseAddress(a); err != nil || parsed.Address != a {
			return fmt.Sprintf("%q is not a valid email address", a)
		}
	}
	return ""
}

// cleanAddresses trims, lowercases and removes blank or repeated addresses.
func cleanAddresses(in []string) []string {
	var out []string
	seen := map[string]bool{}
	for _, a := range in {
		a = strings.ToLower(strings.TrimSpace(a))
		if a == "" || seen[a] {
			continue
		}
		seen[a] = true
		out = append(out, a)
	}
	return out
}
