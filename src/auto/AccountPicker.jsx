import { useEffect, useRef, useState } from 'react'
import './mail.css'

// Asks which Gmail account should be used for the current batch.
export default function AccountPicker({ request, accounts, dailyCap, onChoose }) {
  const [selected, setSelected] = useState('')
  const dialog = useRef(null)
  const usable = accounts.filter((a) => a.status !== 'disconnected')

  useEffect(() => {
    dialog.current?.showModal()
  }, [])

  const chosen = usable.find((a) => a.id === selected)
  const remaining = chosen ? Math.max(0, dailyCap - chosen.sent_today) : 0

  return (
    <dialog ref={dialog} className="mail-dialog" onCancel={() => onChoose(null)} aria-labelledby="picker-title">
      <h2 id="picker-title">{request.title}</h2>
      <p className="muted">
        Which account should handle {request.count === 1 ? 'this email' : `these ${request.count} emails`}?
      </p>
      {usable.length === 0 && <p className="mail-error">No account is connected. Add one under Settings &amp; Profile.</p>}
      <div className="mail-options">
        {usable.map((a) => (
          <label key={a.id} className={`mail-option ${selected === a.id ? 'on' : ''}`}>
            <input type="radio" name="mail-account" checked={selected === a.id} onChange={() => setSelected(a.id)} />
            <span>
              <strong>{a.email}</strong>
              <small>
                {a.auth_type === 'app_password' ? 'App password' : 'Google sign-in'} · {a.sent_today}/{dailyCap} sent today
              </small>
              {a.status === 'error' && <small className="mail-error">{a.last_error}</small>}
            </span>
          </label>
        ))}
      </div>
      {chosen && request.sends && request.count > remaining && (
        <p className="mail-warn">Only {remaining} can be sent from this account today. The rest will stay in the queue.</p>
      )}
      <p className="muted">Follow-ups are always sent from the account that sent the first email.</p>
      <div className="mail-actions">
        <button type="button" className="btn-send-now" disabled={!chosen} onClick={() => onChoose(chosen)}>
          {request.sends ? 'Send from this account' : 'Queue on this account'}
        </button>
        <button type="button" className="btn-poll" onClick={() => onChoose(null)}>Cancel</button>
      </div>
    </dialog>
  )
}
