package hire

import (
	"sort"
	"strings"
	"time"
)

// Question is a fact commonly asked on application forms.
type Question struct {
	Key     string   `json:"key"`
	Group   string   `json:"group"`
	Label   string   `json:"label"`
	Type    string   `json:"type"` // text | textarea | number | select
	Options []string `json:"options,omitempty"`
	Hint    string   `json:"hint,omitempty"`
	// FromResume marks facts that may be suggested from the resume.
	// Salary, legal and personal questions are never suggested or guessed.
	FromResume bool `json:"from_resume"`
}

var yesNo = []string{"Yes", "No"}

const preferNot = "Prefer not to say"

// Catalog is the starter question list for the setup wizard.
var Catalog = []Question{
	{Key: "full_name", Group: "Basics", Label: "Full name", Type: "text", FromResume: true},
	{Key: "email", Group: "Basics", Label: "Email address", Type: "text", FromResume: true},
	{Key: "phone", Group: "Basics", Label: "Phone number (with country code)", Type: "text", FromResume: true},
	{Key: "city", Group: "Basics", Label: "Current city", Type: "text", FromResume: true},
	{Key: "linkedin_url", Group: "Basics", Label: "LinkedIn profile URL", Type: "text", FromResume: true},
	{Key: "github_url", Group: "Basics", Label: "GitHub URL", Type: "text", FromResume: true},
	{Key: "portfolio_url", Group: "Basics", Label: "Portfolio or website URL", Type: "text", FromResume: true},

	{Key: "total_experience_years", Group: "Work", Label: "Total years of professional experience", Type: "number", Hint: "Use 0 if you are a fresher"},
	{Key: "skill_years", Group: "Work", Label: "Years of experience per skill", Type: "textarea", Hint: "One per line, e.g. Flutter: 2"},
	{Key: "current_company", Group: "Work", Label: "Current or most recent company", Type: "text", FromResume: true},
	{Key: "current_title", Group: "Work", Label: "Current or most recent job title", Type: "text", FromResume: true},
	{Key: "highest_degree", Group: "Work", Label: "Highest degree and field", Type: "text", FromResume: true},
	{Key: "university", Group: "Work", Label: "College or university", Type: "text", FromResume: true},
	{Key: "graduation_year", Group: "Work", Label: "Graduation year", Type: "number", FromResume: true},
	{Key: "grade", Group: "Work", Label: "CGPA or percentage", Type: "text", FromResume: true},

	{Key: "current_ctc", Group: "Terms", Label: "Current annual CTC (with currency)", Type: "text"},
	{Key: "expected_ctc", Group: "Terms", Label: "Expected annual CTC (with currency)", Type: "text"},
	{Key: "expected_stipend", Group: "Terms", Label: "Expected monthly internship stipend", Type: "text"},
	{Key: "notice_period_days", Group: "Terms", Label: "Notice period in days", Type: "number", Hint: "Use 0 if you can join immediately"},
	{Key: "earliest_start", Group: "Terms", Label: "Earliest start date", Type: "text"},
	{Key: "willing_to_relocate", Group: "Terms", Label: "Willing to relocate?", Type: "select", Options: yesNo},
	{Key: "work_mode_preference", Group: "Terms", Label: "Preferred work mode", Type: "select", Options: []string{"Remote", "Hybrid", "On-site", "Any"}},

	{Key: "authorized_countries", Group: "Legal", Label: "Countries you are authorized to work in", Type: "text"},
	{Key: "needs_sponsorship", Group: "Legal", Label: "Do you need visa sponsorship to work outside those countries?", Type: "select", Options: yesNo},

	{Key: "gender", Group: "Optional", Label: "Gender", Type: "select", Options: []string{preferNot, "Male", "Female", "Non-binary"}},
	{Key: "disability", Group: "Optional", Label: "Do you have a disability?", Type: "select", Options: []string{preferNot, "Yes", "No"}},
	{Key: "veteran", Group: "Optional", Label: "Veteran status", Type: "select", Options: []string{preferNot, "Veteran", "Not a veteran"}},

	{Key: "why_looking", Group: "Written", Label: "Why are you looking for a new role?", Type: "textarea"},
	{Key: "proud_project", Group: "Written", Label: "Describe a project you are proud of", Type: "textarea", FromResume: true},
	{Key: "about_me", Group: "Written", Label: "Short introduction about yourself", Type: "textarea", FromResume: true},
}

const customPrefix = "custom_"

func catalogByKey(key string) (Question, bool) {
	for _, q := range Catalog {
		if q.Key == key {
			return q, true
		}
	}
	return Question{}, false
}

// Answer is a stored fact.
type Answer struct {
	Key       string    `json:"key"`
	Label     string    `json:"label"`
	Value     string    `json:"value"`
	Source    string    `json:"source"`
	Evidence  string    `json:"evidence"`
	Confirmed bool      `json:"confirmed"`
	UpdatedAt time.Time `json:"updated_at"`
}

// AnswerView is a question merged with its stored answer.
type AnswerView struct {
	Question
	Value     string `json:"value"`
	Source    string `json:"source"`
	Evidence  string `json:"evidence"`
	Confirmed bool   `json:"confirmed"`
}

// MergeAnswers combines the catalog with stored answers, appending custom facts at the end.
func MergeAnswers(stored []Answer) []AnswerView {
	byKey := make(map[string]Answer, len(stored))
	for _, a := range stored {
		byKey[a.Key] = a
	}

	views := make([]AnswerView, 0, len(Catalog)+len(stored))
	for _, q := range Catalog {
		a := byKey[q.Key]
		views = append(views, AnswerView{Question: q, Value: a.Value, Source: a.Source, Evidence: a.Evidence, Confirmed: a.Confirmed})
	}

	var custom []Answer
	for _, a := range stored {
		if strings.HasPrefix(a.Key, customPrefix) {
			custom = append(custom, a)
		}
	}
	sort.Slice(custom, func(i, j int) bool { return custom[i].Key < custom[j].Key })
	for _, a := range custom {
		views = append(views, AnswerView{
			Question:  Question{Key: a.Key, Group: "Custom", Label: a.Label, Type: "text"},
			Value:     a.Value,
			Source:    a.Source,
			Evidence:  a.Evidence,
			Confirmed: a.Confirmed,
		})
	}
	return views
}

// CustomKey builds a stable storage key for a user-defined question.
func CustomKey(label string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(strings.TrimSpace(label)) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
		case r == '+':
			b.WriteString("plus")
		case r == '#':
			b.WriteString("sharp")
		default:
			if s := b.String(); s != "" && !strings.HasSuffix(s, "_") {
				b.WriteByte('_')
			}
		}
		if b.Len() >= 80 {
			break
		}
	}
	slug := strings.Trim(b.String(), "_")
	if slug == "" {
		return ""
	}
	return customPrefix + slug
}
