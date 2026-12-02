import { useState } from 'react'
import { Link } from 'react-router-dom'
import { hireApi } from './api'

function Field({ question, value, onChange }) {
  const props = { id: `q-${question.key}`, value, onChange: (e) => onChange(e.target.value) }
  if (question.type === 'select') {
    return (
      <select {...props}>
        <option value="">Not answered</option>
        {question.options.map((o) => (
          <option key={o} value={o}>{o}</option>
        ))}
      </select>
    )
  }
  if (question.type === 'textarea') return <textarea rows={3} {...props} />
  return <input type={question.type === 'number' ? 'number' : 'text'} min="0" step="any" {...props} />
}

export default function AnswersTab({ answers, hasResume, busy, onChanged, onSaved, onSuggest, notify }) {
  // Only fields the user has typed in are stored here, so reloads never discard edits.
  const [edits, setEdits] = useState({})
  const [custom, setCustom] = useState({ label: '', value: '' })
  const [saving, setSaving] = useState(false)

  const valueOf = (a) => edits[a.key] ?? a.value
  const changed = answers.filter((a) => a.key in edits && edits[a.key] !== a.value)
  const pending = answers.filter((a) => a.value && !a.confirmed)
  const confirmed = answers.filter((a) => a.value && a.confirmed).length
  const groups = [...new Set(answers.map((a) => a.group))]

  const save = async (list, message) => {
    setSaving(true)
    try {
      onSaved(await hireApi.saveAnswers(list))
      setEdits((current) => {
        const next = { ...current }
        for (const item of list) delete next[item.key]
        return next
      })
      notify(message)
      await onChanged()
      return true
    } catch (err) {
      notify(err.message)
      return false
    } finally {
      setSaving(false)
    }
  }

  const asInput = (a) => ({ key: a.key, label: a.label, value: valueOf(a) })

  return (
    <>
      <section className="hire-card">
        <h2>My answers</h2>
        <p className="hire-dim">
          {confirmed} of {answers.length} confirmed. Only confirmed answers will be used on application forms. Salary,
          legal and personal questions are never guessed.
        </p>
        {!hasResume && (
          <p className="hire-note">
            No resume found. Upload your PDF under <Link to="/auto">/auto → Settings &amp; Profile</Link> to pre-fill answers.
          </p>
        )}
        <div className="hire-actions">
          <button type="button" className="hire-btn" disabled={!hasResume || busy} onClick={onSuggest}>Pre-fill from resume</button>
          {pending.length > 0 && (
            <button type="button" className="hire-btn" disabled={saving} onClick={() => save(pending.map(asInput), 'Suggestions confirmed')}>
              Confirm all suggestions ({pending.length})
            </button>
          )}
          <button type="button" className="hire-btn primary" disabled={saving || !changed.length} onClick={() => save(changed.map(asInput), 'Answers saved')}>
            Save changes ({changed.length})
          </button>
        </div>
      </section>

      {groups.map((group) => (
        <section key={group} className="hire-card">
          <h2>{group}</h2>
          {answers.filter((a) => a.group === group).map((a) => (
            <div key={a.key} className="hire-field">
              <label htmlFor={`q-${a.key}`}>{a.label}</label>
              <Field question={a} value={valueOf(a)} onChange={(v) => setEdits((e) => ({ ...e, [a.key]: v }))} />
              {a.hint && <small className="hire-dim">{a.hint}</small>}
              {a.value && !a.confirmed && (
                <div className="hire-suggestion">
                  <span>Suggested from your resume: “{a.evidence}”</span>
                  <button type="button" className="hire-btn" disabled={saving} onClick={() => save([asInput(a)], 'Answer confirmed')}>Confirm</button>
                  <button type="button" className="hire-btn danger" disabled={saving} onClick={() => save([{ key: a.key, label: a.label, value: '' }], 'Suggestion removed')}>Reject</button>
                </div>
              )}
            </div>
          ))}
        </section>
      ))}

      <form
        className="hire-card"
        onSubmit={async (e) => {
          e.preventDefault()
          if (await save([{ key: '', ...custom }], 'Question added')) setCustom({ label: '', value: '' })
        }}
      >
        <h2>Add your own question</h2>
        <label className="hire-field">
          Question
          <input required maxLength={300} value={custom.label} onChange={(e) => setCustom({ ...custom, label: e.target.value })} placeholder="Years of experience with Firebase" />
        </label>
        <label className="hire-field">
          Answer
          <input required value={custom.value} onChange={(e) => setCustom({ ...custom, value: e.target.value })} />
        </label>
        <div className="hire-actions">
          <button type="submit" className="hire-btn primary" disabled={saving}>Add</button>
        </div>
      </form>
    </>
  )
}
