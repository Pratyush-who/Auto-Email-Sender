package model

import "time"

// UnknownRole is stored when no job title could be read from a post. The composer then asks
// the model to take the role from the post text.
const UnknownRole = "Software Developer"

// PostExtracted contains structured metadata extracted from a post.
type PostExtracted struct {
	Stipend             *float64       `json:"stipend,omitempty"`
	ExperienceYears     *float64       `json:"experience_years,omitempty"`
	Keywords            []string       `json:"keywords,omitempty"`
	TechStack           []string       `json:"tech_stack,omitempty"`
	Emails              []string       `json:"emails,omitempty"`
	Phones              []string       `json:"phones,omitempty"`
	RequiredSubjectLine string         `json:"required_subject_line,omitempty"`
	ApplyInstructions   string         `json:"apply_instructions,omitempty"`
	ApplyViaDM          bool           `json:"apply_via_dm,omitempty"`
	PostedAt            string         `json:"posted_at,omitempty"`
	CompanySummary      string         `json:"company_summary,omitempty"`
	IsSuspicious        bool           `json:"is_suspicious,omitempty"`
	SuspicionReason     string         `json:"suspicion_reason,omitempty"`
	RedFlags            []string       `json:"red_flags,omitempty"`
	AuthorHeadline      string         `json:"author_headline,omitempty"`
	AuthorURL           string         `json:"author_url,omitempty"`
	AuthorVerified      bool           `json:"author_verified,omitempty"`
	Quality             *PostQuality   `json:"quality,omitempty"`
	Raw                 map[string]any `json:"raw,omitempty"`
}

// PostQuality is the result of the fake-post check: reasons the post looks fake (Hard skips it),
// weaker warning signs (Minus) and signs of a real opening (Plus). Points is added to the trust
// score.
type PostQuality struct {
	Hard   []string `json:"hard,omitempty"`
	Minus  []string `json:"minus,omitempty"`
	Plus   []string `json:"plus,omitempty"`
	Points int      `json:"points"`
	// PersonalEmailOK is true when a Gmail-style address fits the post (founder, name match,
	// no company website). PersonalEmailNote says why.
	PersonalEmailOK   bool   `json:"personal_email_ok,omitempty"`
	PersonalEmailNote string `json:"personal_email_note,omitempty"`
}

// Post represents an opportunity or job post found by scraper/worker.
type Post struct {
	ID         string        `json:"id"`
	URL        string        `json:"url"`
	Author     string        `json:"author"`
	Text       string        `json:"text"`
	Company    string        `json:"company"`
	Role       string        `json:"role"`
	WorkMode   string        `json:"work_mode"`   // e.g. "remote", "hybrid", "onsite"
	PaidStatus string        `json:"paid_status"` // e.g. "paid", "unpaid", "unknown"
	Location   string        `json:"location"`    // e.g. "Bangalore", "San Francisco"
	Extracted  PostExtracted `json:"extracted"`
	Status     string        `json:"status"`
	SkipReason string        `json:"skip_reason,omitempty"`
	FoundAt    time.Time     `json:"found_at"`
	CreatedAt  time.Time     `json:"created_at"`
}
