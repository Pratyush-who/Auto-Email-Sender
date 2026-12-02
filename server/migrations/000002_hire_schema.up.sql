-- 000002_hire_schema.up.sql
-- Tables for the /hire job application section. Existing /auto tables are untouched.

CREATE TABLE IF NOT EXISTS hire_searches (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    name TEXT NOT NULL DEFAULT '',
    keywords TEXT NOT NULL DEFAULT '',
    location TEXT NOT NULL DEFAULT '',
    geo_id TEXT NOT NULL DEFAULT '',
    distance INTEGER NOT NULL DEFAULT 0,
    date_posted TEXT NOT NULL DEFAULT 'week',
    work_modes JSONB NOT NULL DEFAULT '[]'::jsonb,
    experience JSONB NOT NULL DEFAULT '[]'::jsonb,
    job_types JSONB NOT NULL DEFAULT '[]'::jsonb,
    apply_type TEXT NOT NULL DEFAULT 'any' CHECK (apply_type IN ('any', 'easy_apply', 'external')),
    sort_by TEXT NOT NULL DEFAULT 'recent' CHECK (sort_by IN ('recent', 'relevant')),
    max_jobs INTEGER NOT NULL DEFAULT 25,
    url_override TEXT NOT NULL DEFAULT '',
    last_run_at TIMESTAMPTZ,
    last_run_stats JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS hire_jobs (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    linkedin_job_id TEXT NOT NULL UNIQUE,
    search_id UUID REFERENCES hire_searches(id) ON DELETE SET NULL,
    url TEXT NOT NULL,
    title TEXT NOT NULL DEFAULT '',
    company TEXT NOT NULL DEFAULT '',
    location TEXT NOT NULL DEFAULT '',
    description TEXT NOT NULL DEFAULT '',
    apply_type TEXT NOT NULL DEFAULT 'unknown' CHECK (apply_type IN ('unknown', 'easy_apply', 'external')),
    external_url TEXT NOT NULL DEFAULT '',
    posted_text TEXT NOT NULL DEFAULT '',
    status TEXT NOT NULL DEFAULT 'new'
        CHECK (status IN ('new', 'shortlisted', 'low_fit', 'filtered', 'queued', 'skipped', 'closed')),
    skip_reason TEXT NOT NULL DEFAULT '',
    fit_score INTEGER,
    fit_reason TEXT NOT NULL DEFAULT '',
    found_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_hire_jobs_status ON hire_jobs(status);
CREATE INDEX IF NOT EXISTS idx_hire_jobs_found_at ON hire_jobs(found_at DESC);

CREATE TABLE IF NOT EXISTS hire_answers (
    key TEXT PRIMARY KEY,
    label TEXT NOT NULL DEFAULT '',
    value TEXT NOT NULL DEFAULT '',
    source TEXT NOT NULL DEFAULT 'user' CHECK (source IN ('user', 'resume')),
    evidence TEXT NOT NULL DEFAULT '',
    confirmed BOOLEAN NOT NULL DEFAULT FALSE,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
