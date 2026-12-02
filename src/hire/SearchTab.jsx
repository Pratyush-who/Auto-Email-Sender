import { useState } from 'react'
import { hireApi } from './api'

const EMPTY = {
  id: '',
  name: '',
  keywords: '',
  location: '',
  geo_id: '',
  distance: 0,
  date_posted: 'week',
  work_modes: [],
  experience: [],
  job_types: [],
  apply_type: 'any',
  sort_by: 'recent',
  max_jobs: 25,
  url_override: '',
}

const WORK_MODES = [['onsite', 'On-site'], ['remote', 'Remote'], ['hybrid', 'Hybrid']]
const EXPERIENCE = [
  ['internship', 'Internship'], ['entry', 'Entry'], ['associate', 'Associate'],
  ['mid_senior', 'Mid-Senior'], ['director', 'Director'], ['executive', 'Executive'],
]
const JOB_TYPES = [
  ['full_time', 'Full-time'], ['part_time', 'Part-time'], ['contract', 'Contract'],
  ['temporary', 'Temporary'], ['internship', 'Internship'],
]

function Chips({ label, options, value, onChange }) {
  const toggle = (key) => onChange(value.includes(key) ? value.filter((v) => v !== key) : [...value, key])
  return (
    <fieldset className="hire-field hire-wide">
      <legend>{label}</legend>
      <div className="hire-chips">
        {options.map(([key, text]) => (
          <button
            key={key}
            type="button"
            className={`hire-chip ${value.includes(key) ? 'on' : ''}`}
            aria-pressed={value.includes(key)}
            onClick={() => toggle(key)}
          >
            {text}
          </button>
        ))}
      </div>
    </fieldset>
  )
}

export default function SearchTab({ searches, busy, onChanged, onRun, notify }) {
  const [form, setForm] = useState(EMPTY)
  const [saving, setSaving] = useState(false)
  const set = (key, value) => setForm((f) => ({ ...f, [key]: value }))
  const pasted = form.url_override.trim() !== ''

  const submit = async (run) => {
    setSaving(true)
    try {
      const saved = await hireApi.saveSearch({ ...form, distance: Number(form.distance), max_jobs: Number(form.max_jobs) })
      setForm(EMPTY)
      await onChanged()
      if (run) await onRun(saved.id)
      else notify('Search saved')
    } catch (err) {
      notify(err.message)
    } finally {
      setSaving(false)
    }
  }

  const remove = async (id) => {
    if (!window.confirm('Delete this saved search? Jobs already found are kept.')) return
    try {
      await hireApi.deleteSearch(id)
      if (form.id === id) setForm(EMPTY)
      await onChanged()
    } catch (err) {
      notify(err.message)
    }
  }

  return (
    <>
      <form
        className="hire-card"
        onSubmit={(e) => {
          e.preventDefault()
          submit(true)
        }}
      >
        <h2>{form.id ? 'Edit search' : 'New job search'}</h2>
        <div className="hire-grid">
          <label className="hire-field">
            Keywords
            <input value={form.keywords} onChange={(e) => set('keywords', e.target.value)} placeholder="flutter developer" disabled={pasted} />
          </label>
          <label className="hire-field">
            Location
            <input value={form.location} onChange={(e) => set('location', e.target.value)} placeholder="Bengaluru, India" disabled={pasted} />
          </label>
          <label className="hire-field">
            Date posted
            <select value={form.date_posted} onChange={(e) => set('date_posted', e.target.value)} disabled={pasted}>
              <option value="24h">Past 24 hours</option>
              <option value="week">Past week</option>
              <option value="month">Past month</option>
              <option value="any">Any time</option>
            </select>
          </label>
          <label className="hire-field">
            Distance
            <select value={form.distance} onChange={(e) => set('distance', Number(e.target.value))} disabled={pasted}>
              <option value={0}>LinkedIn default</option>
              {[5, 10, 25, 50, 100].map((d) => (
                <option key={d} value={d}>{d} miles</option>
              ))}
            </select>
          </label>
          <label className="hire-field">
            Apply type
            <select value={form.apply_type} onChange={(e) => set('apply_type', e.target.value)}>
              <option value="any">Easy Apply and external</option>
              <option value="easy_apply">Easy Apply only</option>
              <option value="external">External websites only</option>
            </select>
          </label>
          <label className="hire-field">
            Sort by
            <select value={form.sort_by} onChange={(e) => set('sort_by', e.target.value)} disabled={pasted}>
              <option value="recent">Most recent</option>
              <option value="relevant">Most relevant</option>
            </select>
          </label>
          <label className="hire-field">
            Max new jobs per run
            <input type="number" min="1" max="100" value={form.max_jobs} onChange={(e) => set('max_jobs', e.target.value)} />
          </label>
          <label className="hire-field">
            LinkedIn geo ID (optional)
            <input inputMode="numeric" value={form.geo_id} onChange={(e) => set('geo_id', e.target.value)} placeholder="From a LinkedIn URL" disabled={pasted} />
          </label>
          {!pasted && (
            <>
              <Chips label="Work mode" options={WORK_MODES} value={form.work_modes} onChange={(v) => set('work_modes', v)} />
              <Chips label="Experience level" options={EXPERIENCE} value={form.experience} onChange={(v) => set('experience', v)} />
              <Chips label="Job type" options={JOB_TYPES} value={form.job_types} onChange={(v) => set('job_types', v)} />
            </>
          )}
          <label className="hire-field hire-wide">
            Or paste a LinkedIn jobs search URL (replaces the filters above)
            <input type="url" value={form.url_override} onChange={(e) => set('url_override', e.target.value)} placeholder="https://www.linkedin.com/jobs/search-results/?keywords=flutter" />
          </label>
        </div>
        <div className="hire-actions">
          <button type="submit" className="hire-btn primary" disabled={saving || busy}>Save and run</button>
          <button type="button" className="hire-btn" disabled={saving} onClick={() => submit(false)}>Save only</button>
          {form.id && (
            <button type="button" className="hire-btn" onClick={() => setForm(EMPTY)}>Cancel edit</button>
          )}
        </div>
      </form>

      <section className="hire-card">
        <h2>Saved searches</h2>
        {searches.length === 0 && <p className="hire-dim">No saved searches yet.</p>}
        {searches.map((s) => (
          <div key={s.id} className="hire-row">
            <div>
              <strong>{s.name}</strong>
              <div className="hire-dim">
                {s.last_run_at
                  ? `Last run ${new Date(s.last_run_at).toLocaleString()}: ${s.last_run_stats?.new_jobs ?? 0} new, ${s.last_run_stats?.already_known ?? 0} already known`
                  : 'Never run'}
              </div>
              {s.last_run_stats?.search_url && (
                <a href={s.last_run_stats.search_url} target="_blank" rel="noreferrer">Open the LinkedIn search that was used</a>
              )}
            </div>
            <div className="hire-actions">
              <button type="button" className="hire-btn primary" disabled={busy} onClick={() => onRun(s.id)}>Run</button>
              <button type="button" className="hire-btn" onClick={() => setForm({ ...EMPTY, ...s })}>Edit</button>
              <button type="button" className="hire-btn danger" onClick={() => remove(s.id)}>Delete</button>
            </div>
          </div>
        ))}
      </section>
    </>
  )
}
