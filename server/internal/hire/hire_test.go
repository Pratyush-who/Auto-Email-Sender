package hire

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"emailauto-server/internal/llm"
	"emailauto-server/internal/model"

	"github.com/go-chi/chi/v5"
)

func TestSearchNormalize(t *testing.T) {
	tests := []struct {
		name  string
		in    Search
		field string // expected error field, "" for valid
	}{
		{"keywords only", Search{Keywords: " flutter "}, ""},
		{"pasted url", Search{URLOverride: "https://www.linkedin.com/jobs/search-results/?keywords=flutter"}, ""},
		{"empty", Search{}, "keywords"},
		{"foreign url", Search{URLOverride: "https://linkedin.com.evil.test/jobs/x"}, "url_override"},
		{"non jobs url", Search{URLOverride: "https://www.linkedin.com/feed/"}, "url_override"},
		{"userinfo url", Search{URLOverride: "https://a@www.linkedin.com/jobs/search/"}, "url_override"},
		{"bad mode", Search{Keywords: "x", WorkModes: []string{"moon"}}, "work_modes"},
		{"bad geo", Search{Keywords: "x", GeoID: "12a"}, "geo_id"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			errs := tc.in.Normalize()
			if tc.field == "" && len(errs) > 0 {
				t.Fatalf("unexpected errors: %v", errs)
			}
			if tc.field != "" && errs[tc.field] == "" {
				t.Fatalf("expected error on %s, got %v", tc.field, errs)
			}
		})
	}

	s := Search{Keywords: "go", MaxJobs: 9000}
	s.Normalize()
	if s.MaxJobs != maxJobsLimit || s.ApplyType != ApplyAny || s.DatePosted != "week" || s.WorkModes == nil {
		t.Fatalf("defaults not applied: %+v", s)
	}
}

func TestSettingsValidate(t *testing.T) {
	s := DefaultSettings()
	if err := s.Validate(); err != nil || s.DailyCap != 15 || s.ApplyMode != ModeDryRun {
		t.Fatalf("bad defaults: %v %+v", err, s)
	}
	s.MainModel = "../../x?key="
	if s.Validate() == nil {
		t.Fatal("expected unsafe model name to be rejected")
	}
}

func TestHardFilter(t *testing.T) {
	settings := DefaultSettings()
	settings.BlockedCompanies = []string{"Acme"}
	settings.ExcludeKeywords = []string{"intern", "C++"}
	seen := map[string]bool{listingKey("Beta", "Flutter Developer"): true}

	tests := []struct {
		name   string
		job    Job
		search Search
		want   string
	}{
		{"blocked company", Job{Company: "Acme Labs", Title: "Dev"}, Search{}, StatusFiltered},
		{"excluded word", Job{Company: "Z", Title: "Flutter Intern"}, Search{}, StatusFiltered},
		{"excluded symbol word", Job{Company: "Z", Title: "C++ Developer"}, Search{}, StatusFiltered},
		{"word boundary", Job{Company: "Z", Title: "Internal Tools Developer"}, Search{}, ""},
		{"duplicate", Job{Company: "beta", Title: "Flutter  developer"}, Search{}, StatusFiltered},
		{"easy only", Job{Company: "Z", Title: "Dev", ApplyType: ApplyExternal}, Search{ApplyType: ApplyEasy}, StatusFiltered},
		{"unknown apply type passes", Job{Company: "Z", Title: "Dev", ApplyType: ApplyUnknown}, Search{ApplyType: ApplyEasy}, ""},
		{"closed", Job{Status: StatusClosed}, Search{}, StatusClosed},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got, reason := HardFilter(tc.job, tc.search, settings, seen); got != tc.want {
				t.Fatalf("got %q (%s), want %q", got, reason, tc.want)
			}
		})
	}
}

func TestVerifySuggestionsRejectsUnbackedFacts(t *testing.T) {
	resume := "Jane Doe\nBengaluru, India\nB.Tech  Computer Science, Example University, 2025"
	got := VerifySuggestions(resume, []suggestion{
		{Key: "full_name", Value: "Jane Doe", Evidence: "Jane Doe"},
		{Key: "university", Value: "Example University", Evidence: "Computer Science, Example University"},
		{Key: "city", Value: "Mumbai", Evidence: "Bengaluru, India"},               // value not in resume
		{Key: "current_company", Value: "Google", Evidence: "Worked at Google"},    // invented evidence
		{Key: "expected_ctc", Value: "2025", Evidence: "Example University, 2025"}, // never suggested
		{Key: "needs_sponsorship", Value: "India", Evidence: "Bengaluru, India"},   // never suggested
	})
	if len(got) != 2 || got[0].Key != "full_name" || got[1].Key != "university" {
		t.Fatalf("unexpected suggestions: %+v", got)
	}
}

func TestSuggestWithRules(t *testing.T) {
	got := SuggestWithRules("jane@example.com | +91 98765 43210 | github.com/jane | linkedin.com/in/jane-doe")
	if len(got) != 4 {
		t.Fatalf("expected 4 contact facts, got %+v", got)
	}
}

func TestCandidateContextOmitsPrivateAnswers(t *testing.T) {
	ctx := CandidateContext("", "Flutter", "Reach me at jane@example.com or 9876543210", []Answer{
		{Key: "total_experience_years", Label: "Experience", Value: "2", Confirmed: true},
		{Key: "current_ctc", Label: "CTC", Value: "SECRET-CTC", Confirmed: true},
		{Key: "city", Label: "City", Value: "UNCONFIRMED", Confirmed: false},
	})
	for _, banned := range []string{"SECRET-CTC", "UNCONFIRMED", "jane@example.com", "9876543210"} {
		if strings.Contains(ctx, banned) {
			t.Fatalf("context leaked %q: %s", banned, ctx)
		}
	}
	if !strings.Contains(ctx, "Experience: 2") {
		t.Fatalf("missing experience: %s", ctx)
	}
}

func TestScoreBatchClampsAndIgnoresUnknownIDs(t *testing.T) {
	fake := llm.NewFakeClient(`{"scores":[{"id":"a","score":140,"reason":"ok"},{"id":"zzz","score":50,"reason":"?"}]}`)
	got, err := ScoreBatch(context.Background(), fake, "me", []Job{{ID: "a"}, {ID: "b"}})
	if err != nil || len(got) != 1 || got["a"].Score != 100 {
		t.Fatalf("unexpected result %v %v", got, err)
	}
}

func TestCustomKeyAndResolveAnswer(t *testing.T) {
	if CustomKey("Years with C++?") != "custom_years_with_cplusplus" || CustomKey("C#") == CustomKey("C") {
		t.Fatalf("unexpected key %q", CustomKey("Years with C++?"))
	}
	if _, err := resolveAnswer(answerInput{Key: "gender", Value: "banana"}); err == nil {
		t.Fatal("expected invalid option error")
	}
	if _, err := resolveAnswer(answerInput{Key: "made_up", Value: "x", Label: "y"}); err == nil {
		t.Fatal("expected unknown key error")
	}
}

type memStore struct {
	Store
	jobs  []*Job
	stats map[string]any
}

func (m *memStore) GetSearch(context.Context, string) (*Search, error) {
	return &Search{ID: "s1", ApplyType: ApplyAny}, nil
}
func (m *memStore) GetSettings(context.Context) (Settings, error) { return DefaultSettings(), nil }
func (m *memStore) KnownJobIDs(context.Context) ([]string, error) { return []string{}, nil }
func (m *memStore) ListingKeys(context.Context) (map[string]bool, error) {
	return map[string]bool{}, nil
}
func (m *memStore) ListAnswers(context.Context) ([]Answer, error) { return nil, nil }
func (m *memStore) InsertJob(_ context.Context, j *Job) (bool, error) {
	j.ID = j.LinkedInJobID
	cp := *j
	m.jobs = append(m.jobs, &cp)
	return true, nil
}
func (m *memStore) ListJobs(_ context.Context, status string, _ int) ([]Job, error) {
	var out []Job
	for _, j := range m.jobs {
		if j.Status == status {
			out = append(out, *j)
		}
	}
	return out, nil
}
func (m *memStore) SetScore(_ context.Context, id, status string, s Score) error {
	for _, j := range m.jobs {
		if j.ID == id {
			j.Status, j.FitScore = status, &s.Score
		}
	}
	return nil
}
func (m *memStore) MarkSearchRun(_ context.Context, _ string, stats map[string]any) error {
	m.stats = stats
	return nil
}

type fakeWorker struct{ resp CollectResponse }

func (f fakeWorker) Collect(context.Context, CollectRequest) (*CollectResponse, error) {
	return &f.resp, nil
}
func (f fakeWorker) Progress(context.Context) (string, error) { return "", nil }
func (f fakeWorker) Cancel(context.Context) error             { return nil }

type fakeProfile struct{}

func (fakeProfile) Get(context.Context) (*model.Profile, error) {
	return &model.Profile{Skills: "Flutter"}, nil
}

func TestRunSearchSavesFiltersAndScores(t *testing.T) {
	store := &memStore{}
	worker := fakeWorker{CollectResponse{Jobs: []CollectedJob{
		{JobID: "1", Company: "A", Title: "Flutter Dev", ApplyType: ApplyEasy},
		{JobID: "2", Company: "B", Title: "Lead", ApplyType: "weird"},
		{JobID: "3", Company: "A", Title: "Flutter Dev"},
		{JobID: "4", Company: "C", Title: "Dev", Closed: "already applied"},
	}}}
	fake := llm.NewFakeClient(`{"scores":[{"id":"1","score":90,"reason":"fit"},{"id":"2","score":10,"reason":"senior"}]}`)
	svc := NewService(store, worker, fakeProfile{}, func(string) llm.Client { return fake }, nil)

	if err := svc.RunSearch(context.Background(), "s1"); err != nil {
		t.Fatal(err)
	}
	svc.Wait()

	if a := svc.Status(context.Background()); a.Running || a.Error != "" {
		t.Fatalf("unexpected activity: %+v", a)
	}
	want := []string{StatusShortlisted, StatusLowFit, StatusFiltered, StatusClosed}
	for i, j := range store.jobs {
		if j.Status != want[i] {
			t.Errorf("job %s: got %s want %s", j.LinkedInJobID, j.Status, want[i])
		}
	}
	if store.jobs[1].ApplyType != ApplyUnknown || store.stats["new_jobs"] != 4 {
		t.Errorf("unexpected normalization or stats: %v %v", store.jobs[1].ApplyType, store.stats)
	}
}

func TestRunSearchKeepsPartialJobsOnAlert(t *testing.T) {
	store := &memStore{}
	worker := fakeWorker{CollectResponse{
		Jobs: []CollectedJob{{JobID: "1", Title: "Dev"}}, Alert: "LOGIN_REQUIRED", Message: "log in first",
	}}
	svc := NewService(store, worker, fakeProfile{}, nil, nil)
	if err := svc.RunSearch(context.Background(), "s1"); err != nil {
		t.Fatal(err)
	}
	svc.Wait()
	if a := svc.Status(context.Background()); a.Error != "log in first" || len(store.jobs) != 1 {
		t.Fatalf("unexpected: %+v jobs=%d", a, len(store.jobs))
	}
}

func TestRoutesRequireJSONForWrites(t *testing.T) {
	r := chi.NewRouter()
	NewHandler(&memStore{}, NewService(&memStore{}, nil, fakeProfile{}, nil, nil), fakeProfile{}).Routes(r)

	req := httptest.NewRequest(http.MethodPost, "/hire/jobs/score", nil)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("expected 415, got %d", rec.Code)
	}
}
