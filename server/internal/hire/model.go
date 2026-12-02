// Package hire implements the /hire section: LinkedIn job search, fit scoring and the answer bank.
package hire

import (
	"errors"
	"net/url"
	"slices"
	"strings"
	"time"
)

// Job statuses.
const (
	StatusNew         = "new"         // collected, not yet scored
	StatusShortlisted = "shortlisted" // scored at or above the minimum
	StatusLowFit      = "low_fit"     // scored below the minimum
	StatusFiltered    = "filtered"    // removed by a hard rule
	StatusQueued      = "queued"      // picked by the user for applying
	StatusSkipped     = "skipped"     // dismissed by the user
	StatusClosed      = "closed"      // already applied or no longer accepting
)

// Apply types.
const (
	ApplyAny      = "any"
	ApplyEasy     = "easy_apply"
	ApplyExternal = "external"
	ApplyUnknown  = "unknown"
)

const (
	defaultMaxJobs = 25
	maxJobsLimit   = 100
)

// Search is a saved LinkedIn job search.
type Search struct {
	ID           string         `json:"id"`
	Name         string         `json:"name"`
	Keywords     string         `json:"keywords"`
	Location     string         `json:"location"`
	GeoID        string         `json:"geo_id"`
	Distance     int            `json:"distance"` // miles, 0 = LinkedIn default
	DatePosted   string         `json:"date_posted"`
	WorkModes    []string       `json:"work_modes"`
	Experience   []string       `json:"experience"`
	JobTypes     []string       `json:"job_types"`
	ApplyType    string         `json:"apply_type"`
	SortBy       string         `json:"sort_by"`
	MaxJobs      int            `json:"max_jobs"`
	URLOverride  string         `json:"url_override"`
	LastRunAt    *time.Time     `json:"last_run_at"`
	LastRunStats map[string]any `json:"last_run_stats"`
	CreatedAt    time.Time      `json:"created_at"`
}

var (
	validDatePosted = []string{"any", "24h", "week", "month"}
	validWorkModes  = []string{"onsite", "remote", "hybrid"}
	validExperience = []string{"internship", "entry", "associate", "mid_senior", "director", "executive"}
	validJobTypes   = []string{"full_time", "part_time", "contract", "temporary", "internship"}
	validDistances  = []int{0, 5, 10, 25, 50, 100}
)

func cleanList(in, allowed []string) ([]string, bool) {
	out := []string{}
	for _, v := range in {
		v = strings.ToLower(strings.TrimSpace(v))
		if !slices.Contains(allowed, v) {
			return nil, false
		}
		if !slices.Contains(out, v) {
			out = append(out, v)
		}
	}
	return out, true
}

// IsLinkedInJobsURL reports whether raw is an https LinkedIn jobs page.
func IsLinkedInJobsURL(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Scheme != "https" || u.User != nil {
		return false
	}
	host := strings.ToLower(u.Host)
	return (host == "www.linkedin.com" || host == "linkedin.com") && strings.HasPrefix(u.Path, "/jobs/")
}

// Normalize trims and defaults the search fields and returns field errors.
func (s *Search) Normalize() map[string]string {
	errs := map[string]string{}

	s.Keywords = strings.TrimSpace(s.Keywords)
	s.Location = strings.TrimSpace(s.Location)
	s.GeoID = strings.TrimSpace(s.GeoID)
	s.Name = strings.TrimSpace(s.Name)
	s.URLOverride = strings.TrimSpace(s.URLOverride)

	if s.URLOverride != "" && !IsLinkedInJobsURL(s.URLOverride) {
		errs["url_override"] = "must be an https://www.linkedin.com/jobs/... URL"
	}
	if s.Keywords == "" && s.URLOverride == "" {
		errs["keywords"] = "enter keywords or paste a LinkedIn jobs URL"
	}
	if len(s.Keywords) > 300 || len(s.Location) > 200 || len(s.URLOverride) > 2000 {
		errs["keywords"] = "search text is too long"
	}
	if strings.Trim(s.GeoID, "0123456789") != "" {
		errs["geo_id"] = "geo ID must be digits only"
	}

	if s.DatePosted == "" {
		s.DatePosted = "week"
	}
	if !slices.Contains(validDatePosted, s.DatePosted) {
		errs["date_posted"] = "must be any, 24h, week or month"
	}
	if !slices.Contains(validDistances, s.Distance) {
		errs["distance"] = "unsupported distance"
	}

	var ok bool
	if s.WorkModes, ok = cleanList(s.WorkModes, validWorkModes); !ok {
		errs["work_modes"] = "unsupported work mode"
	}
	if s.Experience, ok = cleanList(s.Experience, validExperience); !ok {
		errs["experience"] = "unsupported experience level"
	}
	if s.JobTypes, ok = cleanList(s.JobTypes, validJobTypes); !ok {
		errs["job_types"] = "unsupported job type"
	}

	if s.ApplyType == "" {
		s.ApplyType = ApplyAny
	}
	if s.ApplyType != ApplyAny && s.ApplyType != ApplyEasy && s.ApplyType != ApplyExternal {
		errs["apply_type"] = "must be any, easy_apply or external"
	}
	if s.SortBy == "" {
		s.SortBy = "recent"
	}
	if s.SortBy != "recent" && s.SortBy != "relevant" {
		errs["sort_by"] = "must be recent or relevant"
	}
	if s.MaxJobs <= 0 {
		s.MaxJobs = defaultMaxJobs
	}
	if s.MaxJobs > maxJobsLimit {
		s.MaxJobs = maxJobsLimit
	}

	if s.Name == "" {
		s.Name = strings.Trim(s.Keywords+" · "+s.Location, " ·")
		if s.Name == "" {
			s.Name = "Pasted URL search"
		}
	}
	return errs
}

// Job is a LinkedIn job collected by a search.
type Job struct {
	ID            string    `json:"id"`
	LinkedInJobID string    `json:"linkedin_job_id"`
	SearchID      string    `json:"search_id"`
	URL           string    `json:"url"`
	Title         string    `json:"title"`
	Company       string    `json:"company"`
	Location      string    `json:"location"`
	Description   string    `json:"description"`
	ApplyType     string    `json:"apply_type"`
	ExternalURL   string    `json:"external_url"`
	PostedText    string    `json:"posted_text"`
	Status        string    `json:"status"`
	SkipReason    string    `json:"skip_reason"`
	FitScore      *int      `json:"fit_score"`
	FitReason     string    `json:"fit_reason"`
	FoundAt       time.Time `json:"found_at"`
}

// Apply modes (used when applying is built).
const (
	ModeDryRun = "dry_run"
	ModeReview = "review"
	ModeAuto   = "auto"
)

// Settings holds the /hire configuration.
type Settings struct {
	ApplyMode        string   `json:"apply_mode"`
	DailyCap         int      `json:"daily_cap"`
	MinFitScore      int      `json:"min_fit_score"`
	BlockedCompanies []string `json:"blocked_companies"`
	IncludeKeywords  []string `json:"include_keywords"`
	ExcludeKeywords  []string `json:"exclude_keywords"`
	LiteModel        string   `json:"lite_model"` // scoring and form matching
	MainModel        string   `json:"main_model"` // resume reading and written answers
}

// DefaultSettings returns the agreed defaults.
func DefaultSettings() Settings {
	return Settings{
		ApplyMode:        ModeDryRun,
		DailyCap:         15,
		MinFitScore:      60,
		BlockedCompanies: []string{},
		IncludeKeywords:  []string{},
		ExcludeKeywords:  []string{},
		LiteModel:        "gemini-3.5-flash-lite",
		MainModel:        "gemini-3.5-flash",
	}
}

func trimAll(in []string) []string {
	out := []string{}
	for _, v := range in {
		if v = strings.TrimSpace(v); v != "" {
			out = append(out, v)
		}
	}
	return out
}

func validModelName(name string) bool {
	if name == "" || len(name) > 80 {
		return false
	}
	// Model names are placed in the request URL path, so restrict the character set.
	return strings.Trim(name, "abcdefghijklmnopqrstuvwxyz0123456789-.") == ""
}

// Validate normalizes settings and returns the first problem found.
func (s *Settings) Validate() error {
	s.BlockedCompanies = trimAll(s.BlockedCompanies)
	s.IncludeKeywords = trimAll(s.IncludeKeywords)
	s.ExcludeKeywords = trimAll(s.ExcludeKeywords)
	s.LiteModel = strings.TrimSpace(s.LiteModel)
	s.MainModel = strings.TrimSpace(s.MainModel)

	switch {
	case s.ApplyMode != ModeDryRun && s.ApplyMode != ModeReview && s.ApplyMode != ModeAuto:
		return errors.New("apply mode must be dry_run, review or auto")
	case s.DailyCap < 1 || s.DailyCap > 50:
		return errors.New("daily cap must be between 1 and 50")
	case s.MinFitScore < 0 || s.MinFitScore > 100:
		return errors.New("minimum fit score must be between 0 and 100")
	case !validModelName(s.LiteModel) || !validModelName(s.MainModel):
		return errors.New("model names may only contain lowercase letters, digits, dots and dashes")
	}
	return nil
}
