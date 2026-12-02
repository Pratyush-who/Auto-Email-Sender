import { useState } from 'react'
import { hireApi } from './api'

const FILTERS = [
  ['shortlisted', 'Shortlisted'],
  ['queued', 'Queued'],
  ['new', 'Unscored'],
  ['low_fit', 'Low fit'],
  ['filtered', 'Filtered'],
  ['skipped', 'Skipped'],
  ['closed', 'Closed'],
]

const APPLY_LABEL = { easy_apply: 'Easy Apply', external: 'External site', unknown: 'Apply type unknown' }

export default function JobsTab({ jobs, counts, busy, onChanged, onScore, notify }) {
  const [filter, setFilter] = useState('shortlisted')
  const [selected, setSelected] = useState([])
  const [openId, setOpenId] = useState('')

  const visible = jobs.filter((j) => j.status === filter)
  // Only act on rows that are still visible in this filter.
  const chosen = selected.filter((id) => visible.some((j) => j.id === id))
  const allChosen = visible.length > 0 && chosen.length === visible.length

  const move = async (ids, status) => {
    try {
      await hireApi.setJobStatus(ids, status)
      setSelected([])
      await onChanged()
    } catch (err) {
      notify(err.message)
    }
  }

  return (
    <section className="hire-card">
      <div className="hire-chips" role="group" aria-label="Filter jobs">
        {FILTERS.map(([key, text]) => (
          <button
            key={key}
            type="button"
            className={`hire-chip ${filter === key ? 'on' : ''}`}
            aria-pressed={filter === key}
            onClick={() => {
              setFilter(key)
              setSelected([])
            }}
          >
            {text} ({counts[key] || 0})
          </button>
        ))}
      </div>

      {filter === 'queued' && (
        <p className="hire-note">Queued jobs wait here. Applying is not built yet, so nothing is submitted.</p>
      )}
      {filter === 'new' && visible.length > 0 && (
        <button type="button" className="hire-btn primary" disabled={busy} onClick={onScore}>Score these jobs</button>
      )}

      {filter !== 'closed' && visible.length > 0 && (
        <div className="hire-actions">
          <label className="hire-check">
            <input type="checkbox" checked={allChosen} onChange={() => setSelected(allChosen ? [] : visible.map((j) => j.id))} />
            Select all
          </label>
          {filter !== 'queued' && (
            <button type="button" className="hire-btn primary" disabled={!chosen.length} onClick={() => move(chosen, 'queued')}>
              Queue ({chosen.length})
            </button>
          )}
          {filter !== 'skipped' && (
            <button type="button" className="hire-btn" disabled={!chosen.length} onClick={() => move(chosen, 'skipped')}>Skip</button>
          )}
          {['skipped', 'filtered', 'queued'].includes(filter) && (
            <button type="button" className="hire-btn" disabled={!chosen.length} onClick={() => move(chosen, 'shortlisted')}>
              Move to shortlist
            </button>
          )}
        </div>
      )}

      {visible.length === 0 && <p className="hire-dim">No jobs here.</p>}
      {visible.map((j) => (
        <article key={j.id} className="hire-job">
          {filter !== 'closed' && (
            <input
              type="checkbox"
              aria-label={`Select ${j.title}`}
              checked={chosen.includes(j.id)}
              onChange={() => setSelected(chosen.includes(j.id) ? chosen.filter((id) => id !== j.id) : [...chosen, j.id])}
            />
          )}
          <div className="hire-job-body">
            <div className="hire-job-head">
              <a href={j.url} target="_blank" rel="noreferrer">{j.title || 'Untitled job'}</a>
              {j.fit_score !== null && <span className="hire-score">{j.fit_score}/100</span>}
            </div>
            <div className="hire-dim">
              {[j.company, j.location, j.posted_text, APPLY_LABEL[j.apply_type]].filter(Boolean).join(' · ')}
            </div>
            {j.fit_reason && <p>{j.fit_reason}</p>}
            {j.skip_reason && <p className="hire-dim">Reason: {j.skip_reason}</p>}
            <button type="button" className="hire-link" aria-expanded={openId === j.id} onClick={() => setOpenId(openId === j.id ? '' : j.id)}>
              {openId === j.id ? 'Hide description' : 'Show description'}
            </button>
            {openId === j.id && <pre className="hire-desc">{j.description || 'No description captured.'}</pre>}
          </div>
        </article>
      ))}
    </section>
  )
}
