import { useCallback, useEffect, useRef, useState } from 'react'
import { Link } from 'react-router-dom'
import { hireApi } from './api'
import SearchTab from './SearchTab.jsx'
import JobsTab from './JobsTab.jsx'
import AnswersTab from './AnswersTab.jsx'
import SettingsTab from './SettingsTab.jsx'
import './HirePage.css'

const TABS = [['search', 'Search'], ['jobs', 'Jobs'], ['answers', 'My Answers'], ['settings', 'Settings']]

export default function HirePage() {
  const [tab, setTab] = useState('search')
  const [status, setStatus] = useState(null)
  const [searches, setSearches] = useState([])
  const [jobs, setJobs] = useState([])
  const [answers, setAnswers] = useState([])
  const [settings, setSettings] = useState(null)
  const [error, setError] = useState('')
  const [toast, setToast] = useState('')
  const toastTimer = useRef(null)
  const wasRunning = useRef(false)

  const notify = useCallback((message) => {
    clearTimeout(toastTimer.current)
    setToast(message)
    toastTimer.current = setTimeout(() => setToast(''), 6000)
  }, [])

  const reload = useCallback(async () => {
    try {
      const [st, se, jo, an, cfg] = await Promise.all([
        hireApi.status(), hireApi.searches(), hireApi.jobs(), hireApi.answers(), hireApi.settings(),
      ])
      setStatus(st)
      setSearches(se)
      setJobs(jo)
      setAnswers(an)
      setSettings(cfg)
      wasRunning.current = st.activity.running
      setError('')
    } catch (err) {
      setError(err.message === 'Failed to fetch' ? `Cannot reach the server at ${import.meta.env.VITE_API_URL || 'http://localhost:8080'}.` : err.message)
    }
  }, [])

  const running = Boolean(status?.activity.running)

  useEffect(() => {
    const first = setTimeout(reload, 0)
    return () => clearTimeout(first)
  }, [reload])

  // Poll while a task runs, and reload everything once it finishes.
  useEffect(() => {
    if (!running) return undefined
    const timer = setInterval(async () => {
      try {
        const next = await hireApi.status()
        if (wasRunning.current && !next.activity.running) await reload()
        else setStatus(next)
      } catch {
        // Keep polling; a brief outage should not drop the banner.
      }
    }, 2000)
    return () => clearInterval(timer)
  }, [running, reload])

  const startTask = async (call) => {
    try {
      await call()
      wasRunning.current = true
      const next = await hireApi.status()
      if (next.activity.running) setStatus(next)
      else await reload()
    } catch (err) {
      notify(err.message)
    }
  }

  const activity = status?.activity

  return (
    <main className="hire-shell">
      <header className="hire-header">
        <div>
          <h1>Hire</h1>
          <span className="hire-dim">Find jobs, check fit and prepare your answers</span>
        </div>
        <nav className="hire-actions">
          <Link to="/">Manual mailer</Link>
          <Link to="/auto">Auto outreach</Link>
        </nav>
      </header>

      {error && (
        <div className="hire-banner bad" role="alert">
          <span>{error}</span>
          <button type="button" className="hire-btn" onClick={reload}>Retry</button>
        </div>
      )}
      {running && (
        <div className="hire-banner" role="status">
          <span>{activity.message}</span>
          <button type="button" className="hire-btn danger" onClick={() => startTask(hireApi.cancel)}>Stop</button>
        </div>
      )}
      {!running && activity?.finished_at && (
        <div className={`hire-banner ${activity.error ? 'bad' : ''}`} role="status">
          <span>{[activity.message, activity.error].filter(Boolean).join(' ')}</span>
        </div>
      )}

      <nav className="hire-chips" aria-label="Sections">
        {TABS.map(([key, text]) => (
          <button key={key} type="button" className={`hire-chip ${tab === key ? 'on' : ''}`} aria-pressed={tab === key} onClick={() => setTab(key)}>
            {text}
          </button>
        ))}
      </nav>

      {/* Tabs stay mounted so unsaved input survives switching between them. */}
      <div hidden={tab !== 'search'} className="hire-stack">
        <SearchTab searches={searches} busy={running} onChanged={reload} onRun={(id) => startTask(() => hireApi.runSearch(id))} notify={notify} />
      </div>
      <div hidden={tab !== 'jobs'} className="hire-stack">
        <JobsTab jobs={jobs} counts={status?.counts || {}} busy={running} onChanged={reload} onScore={() => startTask(hireApi.scoreJobs)} notify={notify} />
      </div>
      <div hidden={tab !== 'answers'} className="hire-stack">
        <AnswersTab
          answers={answers}
          hasResume={Boolean(status?.has_resume)}
          busy={running}
          onChanged={reload}
          onSaved={setAnswers}
          onSuggest={() => startTask(hireApi.suggestAnswers)}
          notify={notify}
        />
      </div>
      <div hidden={tab !== 'settings'} className="hire-stack">
        {settings && <SettingsTab settings={settings} onSaved={setSettings} notify={notify} />}
      </div>

      {toast && <div className="hire-toast" role="status">{toast}</div>}
    </main>
  )
}
