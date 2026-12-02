import { useState } from 'react'
import { hireApi } from './api'

const toText = (list) => (list || []).join(', ')
const toList = (text) => text.split(',').map((s) => s.trim()).filter(Boolean)

export default function SettingsTab({ settings, onSaved, notify }) {
  const [form, setForm] = useState(() => ({
    ...settings,
    blocked_companies: toText(settings.blocked_companies),
    include_keywords: toText(settings.include_keywords),
    exclude_keywords: toText(settings.exclude_keywords),
  }))
  const set = (key) => (e) => setForm((f) => ({ ...f, [key]: e.target.value }))

  const submit = async (e) => {
    e.preventDefault()
    try {
      const saved = await hireApi.saveSettings({
        ...form,
        daily_cap: Number(form.daily_cap),
        min_fit_score: Number(form.min_fit_score),
        blocked_companies: toList(form.blocked_companies),
        include_keywords: toList(form.include_keywords),
        exclude_keywords: toList(form.exclude_keywords),
      })
      onSaved(saved)
      notify('Settings saved. Filters apply to jobs found from now on.')
    } catch (err) {
      notify(err.message)
    }
  }

  return (
    <form className="hire-card" onSubmit={submit}>
      <h2>Job filters</h2>
      <div className="hire-grid">
        <label className="hire-field hire-wide">
          Blocked companies (comma separated)
          <input value={form.blocked_companies} onChange={set('blocked_companies')} />
        </label>
        <label className="hire-field hire-wide">
          Skip titles containing (comma separated)
          <input value={form.exclude_keywords} onChange={set('exclude_keywords')} placeholder="senior, lead, manager" />
        </label>
        <label className="hire-field hire-wide">
          Require at least one of these in the title or description
          <input value={form.include_keywords} onChange={set('include_keywords')} />
        </label>
        <label className="hire-field">
          Minimum fit score to shortlist
          <input type="number" min="0" max="100" value={form.min_fit_score} onChange={set('min_fit_score')} />
        </label>
        <label className="hire-field">
          Model for scoring
          <input value={form.lite_model} onChange={set('lite_model')} />
        </label>
        <label className="hire-field">
          Model for resume reading
          <input value={form.main_model} onChange={set('main_model')} />
        </label>
      </div>

      <h2>Applying</h2>
      <p className="hire-note">Applying is not built yet. These two settings are saved for the next phase.</p>
      <div className="hire-grid">
        <label className="hire-field">
          Mode
          <select value={form.apply_mode} onChange={set('apply_mode')}>
            <option value="dry_run">Dry run: fill, never submit</option>
            <option value="review">Review each application</option>
            <option value="auto">Auto submit</option>
          </select>
        </label>
        <label className="hire-field">
          Daily application cap
          <input type="number" min="1" max="50" value={form.daily_cap} onChange={set('daily_cap')} />
        </label>
      </div>
      <div className="hire-actions">
        <button type="submit" className="hire-btn primary">Save settings</button>
      </div>
    </form>
  )
}
