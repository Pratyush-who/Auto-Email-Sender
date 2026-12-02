package hire

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"emailauto-server/internal/llm"
	"emailauto-server/internal/model"
)

// ErrBusy is returned when another /hire task is already running.
var ErrBusy = errors.New("another /hire task is already running")

// ProfileReader gives read-only access to the shared candidate profile.
type ProfileReader interface {
	Get(ctx context.Context) (*model.Profile, error)
}

// LLMProvider returns a client for the named model, or nil when no API key is configured.
type LLMProvider func(modelName string) llm.Client

// Activity describes the current or most recent background task.
type Activity struct {
	Kind       string     `json:"kind"` // search | score | suggest
	Running    bool       `json:"running"`
	Message    string     `json:"message"`
	Error      string     `json:"error"`
	StartedAt  *time.Time `json:"started_at"`
	FinishedAt *time.Time `json:"finished_at"`
}

// Service runs /hire tasks one at a time in the background.
type Service struct {
	store   Store
	worker  Worker
	profile ProfileReader
	llm     LLMProvider
	logger  *slog.Logger

	mu       sync.Mutex
	activity Activity
	cancel   context.CancelFunc
	wg       sync.WaitGroup
}

// NewService creates a Service.
func NewService(store Store, worker Worker, profile ProfileReader, provider LLMProvider, logger *slog.Logger) *Service {
	if logger == nil {
		logger = slog.Default()
	}
	if provider == nil {
		provider = func(string) llm.Client { return nil }
	}
	return &Service{store: store, worker: worker, profile: profile, llm: provider, logger: logger}
}

// start launches a background task. The task returns the final message shown to the user.
func (s *Service) start(kind, message string, task func(ctx context.Context) (string, error)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.activity.Running {
		return ErrBusy
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Hour)
	now := time.Now()
	s.activity = Activity{Kind: kind, Running: true, Message: message, StartedAt: &now}
	s.cancel = cancel
	s.wg.Add(1)

	go func() {
		defer s.wg.Done()
		defer cancel()
		var result string
		var err error
		defer func() {
			if p := recover(); p != nil {
				err = fmt.Errorf("task crashed: %v", p)
			}
			done := time.Now()
			s.mu.Lock()
			defer s.mu.Unlock()
			s.activity.Running = false
			s.activity.FinishedAt = &done
			s.activity.Message = result
			if err != nil {
				s.activity.Error = err.Error()
				s.logger.Warn("hire task failed", "kind", kind, "error", err)
			}
		}()
		result, err = task(ctx)
	}()
	return nil
}

func (s *Service) setMessage(msg string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.activity.Message = msg
}

// Wait blocks until the background task finishes.
func (s *Service) Wait() { s.wg.Wait() }

// Status returns the activity, with live worker progress during a search.
func (s *Service) Status(ctx context.Context) Activity {
	s.mu.Lock()
	a := s.activity
	s.mu.Unlock()
	if a.Running && a.Kind == "search" && s.worker != nil {
		if msg, err := s.worker.Progress(ctx); err == nil && msg != "" {
			a.Message = msg
		}
	}
	return a
}

// Cancel stops the active task. A search keeps the jobs collected so far.
func (s *Service) Cancel(ctx context.Context) error {
	s.mu.Lock()
	a, cancel := s.activity, s.cancel
	s.mu.Unlock()
	if !a.Running {
		return nil
	}
	if a.Kind == "search" && s.worker != nil {
		if msg, err := s.worker.Progress(ctx); err == nil && msg != "" {
			return s.worker.Cancel(ctx)
		}
	}
	if cancel != nil {
		cancel()
	}
	return nil
}

// RunSearch collects jobs for a saved search, filters them and scores the rest.
func (s *Service) RunSearch(ctx context.Context, searchID string) error {
	search, err := s.store.GetSearch(ctx, searchID)
	if err != nil {
		return err
	}
	return s.start("search", "Starting LinkedIn job search...", func(ctx context.Context) (string, error) {
		return s.runSearch(ctx, *search)
	})
}

func (s *Service) runSearch(ctx context.Context, search Search) (string, error) {
	settings, err := s.store.GetSettings(ctx)
	if err != nil {
		return "", err
	}
	known, err := s.store.KnownJobIDs(ctx)
	if err != nil {
		return "", err
	}
	seen, err := s.store.ListingKeys(ctx)
	if err != nil {
		return "", err
	}

	resp, err := s.worker.Collect(ctx, CollectRequest{Search: search, KnownIDs: known})
	if err != nil {
		return "", err
	}

	added, filtered := 0, 0
	for _, c := range resp.Jobs {
		if c.JobID == "" {
			continue
		}
		job := Job{
			LinkedInJobID: c.JobID, SearchID: search.ID, URL: c.URL, Title: c.Title, Company: c.Company,
			Location: c.Location, Description: truncate(c.Description, 20000), ApplyType: c.ApplyType,
			ExternalURL: c.ExternalURL, PostedText: c.PostedText, Status: StatusNew,
		}
		if job.ApplyType != ApplyEasy && job.ApplyType != ApplyExternal {
			job.ApplyType = ApplyUnknown
		}
		if c.Closed != "" {
			job.Status, job.SkipReason = StatusClosed, c.Closed
		}
		if status, reason := HardFilter(job, search, settings, seen); status != "" {
			job.Status, job.SkipReason = status, reason
		}
		inserted, err := s.store.InsertJob(ctx, &job)
		if err != nil {
			return "", err
		}
		if !inserted {
			continue
		}
		added++
		if job.Status == StatusNew {
			seen[listingKey(job.Company, job.Title)] = true
		} else {
			filtered++
		}
	}

	stats := map[string]any{
		"search_url": resp.SearchURL, "new_jobs": added, "filtered": filtered,
		"already_known": resp.SkippedKnown, "incomplete": resp.Incomplete, "alert": resp.Alert,
	}
	if err := s.store.MarkSearchRun(ctx, search.ID, stats); err != nil {
		return "", err
	}

	summary := fmt.Sprintf("%d new jobs (%d filtered out, %d already known).", added, filtered, resp.SkippedKnown)
	if resp.Incomplete > 0 {
		summary += fmt.Sprintf(" %d job pages could not be read.", resp.Incomplete)
	}
	if resp.Alert != "" {
		return summary, errors.New(resp.Message)
	}
	if added == 0 && resp.Message != "" {
		summary += " " + resp.Message
	}

	if added > filtered {
		s.setMessage(summary + " Scoring fit...")
		scored, err := s.score(ctx, settings)
		if err != nil {
			return summary, fmt.Errorf("jobs were saved, but scoring failed: %w", err)
		}
		summary += fmt.Sprintf(" %d scored.", scored)
	}
	return summary, nil
}

// ScoreUnscored scores jobs still waiting for a fit score.
func (s *Service) ScoreUnscored() error {
	return s.start("score", "Scoring jobs...", func(ctx context.Context) (string, error) {
		settings, err := s.store.GetSettings(ctx)
		if err != nil {
			return "", err
		}
		n, err := s.score(ctx, settings)
		return fmt.Sprintf("%d jobs scored.", n), err
	})
}

func (s *Service) score(ctx context.Context, settings Settings) (int, error) {
	jobs, err := s.store.ListJobs(ctx, StatusNew, 500)
	if err != nil || len(jobs) == 0 {
		return 0, err
	}
	client := s.llm(settings.LiteModel)
	if client == nil {
		return 0, errors.New("GEMINI_API_KEY is not configured")
	}
	profile, err := s.profile.Get(ctx)
	if err != nil {
		return 0, err
	}
	answers, err := s.store.ListAnswers(ctx)
	if err != nil {
		return 0, err
	}
	candidate := CandidateContext(profile.Summary, profile.Skills, profile.ResumeText, answers)
	if candidate == "" {
		return 0, errors.New("no candidate details yet: upload a resume in /auto or fill in My Answers")
	}

	scored := 0
	for start := 0; start < len(jobs); start += scoreBatchSize {
		batch := jobs[start:min(start+scoreBatchSize, len(jobs))]
		s.setMessage(fmt.Sprintf("Scoring jobs %d-%d of %d...", start+1, start+len(batch), len(jobs)))
		results, err := ScoreBatch(ctx, client, candidate, batch)
		if err != nil {
			return scored, err
		}
		for id, r := range results {
			status := StatusShortlisted
			if r.Score < settings.MinFitScore {
				status = StatusLowFit
			}
			if err := s.store.SetScore(ctx, id, status, r); err != nil {
				return scored, err
			}
			scored++
		}
	}
	return scored, nil
}

// SuggestAnswers pre-fills unconfirmed answers from the uploaded resume.
func (s *Service) SuggestAnswers() error {
	return s.start("suggest", "Reading your resume...", func(ctx context.Context) (string, error) {
		profile, err := s.profile.Get(ctx)
		if err != nil {
			return "", err
		}
		resume := strings.TrimSpace(profile.ResumeText)
		if resume == "" {
			return "", errors.New("no resume text found: upload your resume PDF in /auto (Settings & Profile) first")
		}
		settings, err := s.store.GetSettings(ctx)
		if err != nil {
			return "", err
		}

		saved := map[string]bool{}
		save := func(list []Answer) error {
			for _, a := range list {
				ok, err := s.store.SaveSuggestion(ctx, a)
				if err != nil {
					return err
				}
				if ok {
					saved[a.Key] = true
				}
			}
			return nil
		}

		client := s.llm(settings.MainModel)
		var llmErr error
		if client != nil {
			var found []Answer
			if found, llmErr = SuggestWithLLM(ctx, client, resume); llmErr == nil {
				if err := save(found); err != nil {
					return "", err
				}
			}
		} else {
			llmErr = errors.New("GEMINI_API_KEY is not configured")
		}
		// Pattern matches run last so exact contact details win over model output.
		if err := save(SuggestWithRules(resume)); err != nil {
			return "", err
		}

		summary := fmt.Sprintf("%d answers suggested. Review and confirm them.", len(saved))
		if llmErr != nil {
			return summary, fmt.Errorf("only contact details were read, because the AI step failed: %w", llmErr)
		}
		return summary, nil
	})
}
