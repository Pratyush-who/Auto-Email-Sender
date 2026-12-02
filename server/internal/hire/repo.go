package hire

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// ErrNotFound is returned when a record does not exist.
var ErrNotFound = errors.New("not found")

const settingsKey = "hire_settings"

// Store is the persistence needed by the /hire section.
type Store interface {
	ListSearches(ctx context.Context) ([]Search, error)
	GetSearch(ctx context.Context, id string) (*Search, error)
	SaveSearch(ctx context.Context, s *Search) (*Search, error)
	DeleteSearch(ctx context.Context, id string) error
	MarkSearchRun(ctx context.Context, id string, stats map[string]any) error

	KnownJobIDs(ctx context.Context) ([]string, error)
	ListingKeys(ctx context.Context) (map[string]bool, error)
	InsertJob(ctx context.Context, job *Job) (bool, error)
	ListJobs(ctx context.Context, status string, limit int) ([]Job, error)
	SetScore(ctx context.Context, id, status string, score Score) error
	SetJobStatus(ctx context.Context, ids []string, status string) (int64, error)
	CountJobs(ctx context.Context) (map[string]int, error)

	ListAnswers(ctx context.Context) ([]Answer, error)
	SaveAnswer(ctx context.Context, a Answer) error
	SaveSuggestion(ctx context.Context, a Answer) (bool, error)
	DeleteAnswer(ctx context.Context, key string) error

	GetSettings(ctx context.Context) (Settings, error)
	SaveSettings(ctx context.Context, s Settings) error
}

// Repository is the PostgreSQL implementation of Store.
type Repository struct {
	pool *pgxpool.Pool
}

// NewRepository creates a Repository.
func NewRepository(pool *pgxpool.Pool) *Repository {
	return &Repository{pool: pool}
}

const searchColumns = `id, name, keywords, location, geo_id, distance, date_posted, work_modes, experience,
	job_types, apply_type, sort_by, max_jobs, url_override, last_run_at, last_run_stats, created_at`

func scanSearch(row pgx.Row) (*Search, error) {
	var s Search
	var modes, experience, types, stats []byte
	err := row.Scan(&s.ID, &s.Name, &s.Keywords, &s.Location, &s.GeoID, &s.Distance, &s.DatePosted, &modes,
		&experience, &types, &s.ApplyType, &s.SortBy, &s.MaxJobs, &s.URLOverride, &s.LastRunAt, &stats, &s.CreatedAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("failed to read search: %w", err)
	}
	for _, f := range []struct {
		raw []byte
		out any
	}{{modes, &s.WorkModes}, {experience, &s.Experience}, {types, &s.JobTypes}, {stats, &s.LastRunStats}} {
		if err := json.Unmarshal(f.raw, f.out); err != nil {
			return nil, fmt.Errorf("failed to decode search field: %w", err)
		}
	}
	return &s, nil
}

// ListSearches returns saved searches, newest first.
func (r *Repository) ListSearches(ctx context.Context) ([]Search, error) {
	rows, err := r.pool.Query(ctx, `SELECT `+searchColumns+` FROM hire_searches ORDER BY created_at DESC`)
	if err != nil {
		return nil, fmt.Errorf("failed to list searches: %w", err)
	}
	defer rows.Close()

	out := []Search{}
	for rows.Next() {
		s, err := scanSearch(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *s)
	}
	return out, rows.Err()
}

// GetSearch loads one search.
func (r *Repository) GetSearch(ctx context.Context, id string) (*Search, error) {
	return scanSearch(r.pool.QueryRow(ctx, `SELECT `+searchColumns+` FROM hire_searches WHERE id::text = $1`, id))
}

// SaveSearch inserts a search, or updates it when s.ID is set.
func (r *Repository) SaveSearch(ctx context.Context, s *Search) (*Search, error) {
	modes, _ := json.Marshal(s.WorkModes)
	experience, _ := json.Marshal(s.Experience)
	types, _ := json.Marshal(s.JobTypes)
	args := []any{s.Name, s.Keywords, s.Location, s.GeoID, s.Distance, s.DatePosted, modes, experience, types,
		s.ApplyType, s.SortBy, s.MaxJobs, s.URLOverride}

	if s.ID == "" {
		return scanSearch(r.pool.QueryRow(ctx, `
			INSERT INTO hire_searches (name, keywords, location, geo_id, distance, date_posted, work_modes,
				experience, job_types, apply_type, sort_by, max_jobs, url_override)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13)
			RETURNING `+searchColumns, args...))
	}
	return scanSearch(r.pool.QueryRow(ctx, `
		UPDATE hire_searches SET name=$1, keywords=$2, location=$3, geo_id=$4, distance=$5, date_posted=$6,
			work_modes=$7, experience=$8, job_types=$9, apply_type=$10, sort_by=$11, max_jobs=$12,
			url_override=$13, updated_at=NOW()
		WHERE id::text = $14
		RETURNING `+searchColumns, append(args, s.ID)...))
}

// DeleteSearch removes a saved search. Its jobs are kept.
func (r *Repository) DeleteSearch(ctx context.Context, id string) error {
	tag, err := r.pool.Exec(ctx, `DELETE FROM hire_searches WHERE id::text = $1`, id)
	if err != nil {
		return fmt.Errorf("failed to delete search: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// MarkSearchRun records the outcome of the latest run.
func (r *Repository) MarkSearchRun(ctx context.Context, id string, stats map[string]any) error {
	raw, err := json.Marshal(stats)
	if err != nil {
		return err
	}
	_, err = r.pool.Exec(ctx,
		`UPDATE hire_searches SET last_run_at = NOW(), last_run_stats = $2 WHERE id::text = $1`, id, raw)
	return err
}

// KnownJobIDs returns LinkedIn job IDs already stored, so they are not opened again.
func (r *Repository) KnownJobIDs(ctx context.Context) ([]string, error) {
	rows, err := r.pool.Query(ctx, `SELECT linkedin_job_id FROM hire_jobs ORDER BY found_at DESC LIMIT 5000`)
	if err != nil {
		return nil, fmt.Errorf("failed to list job ids: %w", err)
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if ids == nil {
		ids = []string{}
	}
	return ids, err
}

// ListingKeys returns company+title keys of jobs that were not filtered out.
func (r *Repository) ListingKeys(ctx context.Context) (map[string]bool, error) {
	rows, err := r.pool.Query(ctx, `SELECT company, title FROM hire_jobs WHERE status <> 'filtered'`)
	if err != nil {
		return nil, fmt.Errorf("failed to list listings: %w", err)
	}
	defer rows.Close()
	keys := map[string]bool{}
	for rows.Next() {
		var company, title string
		if err := rows.Scan(&company, &title); err != nil {
			return nil, err
		}
		if k := listingKey(company, title); k != "" {
			keys[k] = true
		}
	}
	return keys, rows.Err()
}

// InsertJob stores a new job. It returns false if the job already exists.
func (r *Repository) InsertJob(ctx context.Context, j *Job) (bool, error) {
	err := r.pool.QueryRow(ctx, `
		INSERT INTO hire_jobs (linkedin_job_id, search_id, url, title, company, location, description,
			apply_type, external_url, posted_text, status, skip_reason)
		VALUES ($1, NULLIF($2,'')::uuid, $3,$4,$5,$6,$7,$8,$9,$10,$11,$12)
		ON CONFLICT (linkedin_job_id) DO NOTHING
		RETURNING id, found_at`,
		j.LinkedInJobID, j.SearchID, j.URL, j.Title, j.Company, j.Location, j.Description,
		j.ApplyType, j.ExternalURL, j.PostedText, j.Status, j.SkipReason,
	).Scan(&j.ID, &j.FoundAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("failed to insert job: %w", err)
	}
	return true, nil
}

// ListJobs returns jobs, optionally filtered by status, best fit first.
func (r *Repository) ListJobs(ctx context.Context, status string, limit int) ([]Job, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT id, linkedin_job_id, COALESCE(search_id::text,''), url, title, company, location, description,
			apply_type, external_url, posted_text, status, skip_reason, fit_score, fit_reason, found_at
		FROM hire_jobs
		WHERE ($1 = '' OR status = $1)
		ORDER BY fit_score DESC NULLS LAST, found_at DESC
		LIMIT $2`, status, limit)
	if err != nil {
		return nil, fmt.Errorf("failed to list jobs: %w", err)
	}
	defer rows.Close()

	out := []Job{}
	for rows.Next() {
		var j Job
		if err := rows.Scan(&j.ID, &j.LinkedInJobID, &j.SearchID, &j.URL, &j.Title, &j.Company, &j.Location,
			&j.Description, &j.ApplyType, &j.ExternalURL, &j.PostedText, &j.Status, &j.SkipReason,
			&j.FitScore, &j.FitReason, &j.FoundAt); err != nil {
			return nil, fmt.Errorf("failed to scan job: %w", err)
		}
		out = append(out, j)
	}
	return out, rows.Err()
}

// SetScore stores the fit score. Only unscored jobs are updated, so a user choice is never overwritten.
func (r *Repository) SetScore(ctx context.Context, id, status string, s Score) error {
	_, err := r.pool.Exec(ctx, `
		UPDATE hire_jobs SET status=$2, fit_score=$3, fit_reason=$4, updated_at=NOW()
		WHERE id::text = $1 AND status = 'new'`, id, status, s.Score, s.Reason)
	return err
}

// SetJobStatus changes the status of the given jobs. Closed jobs cannot be changed.
func (r *Repository) SetJobStatus(ctx context.Context, ids []string, status string) (int64, error) {
	tag, err := r.pool.Exec(ctx, `
		UPDATE hire_jobs SET status=$2, skip_reason='', updated_at=NOW()
		WHERE id::text = ANY($1) AND status <> 'closed'`, ids, status)
	if err != nil {
		return 0, fmt.Errorf("failed to update jobs: %w", err)
	}
	return tag.RowsAffected(), nil
}

// CountJobs returns the number of jobs per status.
func (r *Repository) CountJobs(ctx context.Context) (map[string]int, error) {
	rows, err := r.pool.Query(ctx, `SELECT status, COUNT(*) FROM hire_jobs GROUP BY status`)
	if err != nil {
		return nil, fmt.Errorf("failed to count jobs: %w", err)
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var status string
		var n int
		if err := rows.Scan(&status, &n); err != nil {
			return nil, err
		}
		out[status] = n
	}
	return out, rows.Err()
}

// ListAnswers returns every stored answer.
func (r *Repository) ListAnswers(ctx context.Context) ([]Answer, error) {
	rows, err := r.pool.Query(ctx,
		`SELECT key, label, value, source, evidence, confirmed, updated_at FROM hire_answers ORDER BY key`)
	if err != nil {
		return nil, fmt.Errorf("failed to list answers: %w", err)
	}
	defer rows.Close()
	out := []Answer{}
	for rows.Next() {
		var a Answer
		if err := rows.Scan(&a.Key, &a.Label, &a.Value, &a.Source, &a.Evidence, &a.Confirmed, &a.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// SaveAnswer stores a user-confirmed answer.
func (r *Repository) SaveAnswer(ctx context.Context, a Answer) error {
	_, err := r.pool.Exec(ctx, `
		INSERT INTO hire_answers (key, label, value, source, evidence, confirmed, updated_at)
		VALUES ($1,$2,$3,'user','',TRUE,NOW())
		ON CONFLICT (key) DO UPDATE SET label=EXCLUDED.label, value=EXCLUDED.value,
			source = CASE WHEN hire_answers.value = EXCLUDED.value THEN hire_answers.source ELSE 'user' END,
			evidence = CASE WHEN hire_answers.value = EXCLUDED.value THEN hire_answers.evidence ELSE '' END,
			confirmed=TRUE, updated_at=NOW()`, a.Key, a.Label, a.Value)
	return err
}

// SaveSuggestion stores an unconfirmed suggestion without touching confirmed answers.
func (r *Repository) SaveSuggestion(ctx context.Context, a Answer) (bool, error) {
	tag, err := r.pool.Exec(ctx, `
		INSERT INTO hire_answers (key, label, value, source, evidence, confirmed, updated_at)
		VALUES ($1,$2,$3,'resume',$4,FALSE,NOW())
		ON CONFLICT (key) DO UPDATE SET label=EXCLUDED.label, value=EXCLUDED.value, source='resume',
			evidence=EXCLUDED.evidence, updated_at=NOW()
		WHERE hire_answers.confirmed = FALSE`, a.Key, a.Label, a.Value, a.Evidence)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() > 0, nil
}

// DeleteAnswer removes a stored answer.
func (r *Repository) DeleteAnswer(ctx context.Context, key string) error {
	_, err := r.pool.Exec(ctx, `DELETE FROM hire_answers WHERE key = $1`, key)
	return err
}

// GetSettings loads /hire settings, falling back to defaults.
func (r *Repository) GetSettings(ctx context.Context) (Settings, error) {
	s := DefaultSettings()
	var raw []byte
	err := r.pool.QueryRow(ctx, `SELECT value FROM settings WHERE key = $1`, settingsKey).Scan(&raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return s, nil
	}
	if err != nil {
		return s, fmt.Errorf("failed to load hire settings: %w", err)
	}
	if err := json.Unmarshal(raw, &s); err != nil {
		return DefaultSettings(), fmt.Errorf("failed to decode hire settings: %w", err)
	}
	return s, nil
}

// SaveSettings stores /hire settings.
func (r *Repository) SaveSettings(ctx context.Context, s Settings) error {
	raw, err := json.Marshal(s)
	if err != nil {
		return err
	}
	_, err = r.pool.Exec(ctx, `
		INSERT INTO settings (key, value, updated_at) VALUES ($1, $2, NOW())
		ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, updated_at = NOW()`, settingsKey, raw)
	return err
}
