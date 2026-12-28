import { useCallback, useEffect, useState } from 'react'
import { mailApi } from './mailApi'
import './mail.css'

const STATES = [['replied', 'Replied'], ['awaiting', 'Awaiting reply'], ['auto', 'Auto-reply only'], ['bounced', 'Bounced'], ['', 'All']]
const STATE_LABEL = { replied: 'REPLIED', awaiting: 'AWAITING', auto: 'AUTO-REPLY', bounced: 'BOUNCED' }
const KIND_LABEL = { sent: 'You', reply: 'Reply', auto: 'Automatic', bounce: 'Delivery failure' }
const PAGE = 50

function Stat({ label, value, hint }) {
  return (
    <div className="mail-stat">
      <span className="muted">{label}</span>
      <strong>{value}</strong>
      {hint && <small className="muted">{hint}</small>}
    </div>
  )
}

export default function RepliesTab({ notify, onSynced }) {
  const [stats, setStats] = useState(null)
  const [sync, setSync] = useState(null)
  const [filter, setFilter] = useState({ accountId: '', state: 'replied', q: '', offset: 0 })
  const [page, setPage] = useState({ items: [], total: 0 })
  const [open, setOpen] = useState('')
  const [thread, setThread] = useState({ key: '', messages: [] })
  const [drafts, setDrafts] = useState({})
  const [sending, setSending] = useState(false)
  const [error, setError] = useState('')
  const [version, setVersion] = useState(0)

  const refresh = useCallback(() => setVersion((v) => v + 1), [])

  useEffect(() => {
    let ignore = false
    // A short delay avoids a request for every keystroke in the search box.
    const timer = setTimeout(async () => {
      try {
        const [st, list, sy] = await Promise.all([mailApi.stats(), mailApi.conversations(filter), mailApi.syncState()])
        if (ignore) return
        setStats(st)
        setPage(list)
        setSync(sy)
        setError('')
      } catch (err) {
        if (!ignore) setError(err.message)
      }
    }, 250)
    return () => {
      ignore = true
      clearTimeout(timer)
    }
  }, [filter, version])

  const running = Boolean(sync?.running)
  useEffect(() => {
    if (!running) return undefined
    const timer = setInterval(async () => {
      try {
        const next = await mailApi.syncState()
        setSync(next)
        if (!next.running) {
          refresh()
          onSynced?.()
        }
      } catch {
        // Try again on the next tick.
      }
    }, 2000)
    return () => clearInterval(timer)
  }, [running, refresh, onSynced])

  const checkNow = async () => {
    try {
      setSync(await mailApi.syncNow())
    } catch (err) {
      notify(err.message)
    }
  }

  const openThread = async (c) => {
    const key = `${c.account_id}/${c.contact_id}`
    if (open === key) {
      setOpen('')
      return
    }
    setOpen(key)
    try {
      const messages = await mailApi.thread(c.account_id, c.contact_id)
      setThread({ key, messages })
      if (c.unread) refresh()
    } catch (err) {
      notify(err.message)
    }
  }

  const sendReply = async (c) => {
    const key = `${c.account_id}/${c.contact_id}`
    setSending(true)
    try {
      const res = await mailApi.reply(c.account_id, c.contact_id, drafts[key])
      setDrafts((d) => ({ ...d, [key]: '' }))
      notify(`Reply sent to ${res.to} from ${c.account_email}`)
      setThread({ key, messages: await mailApi.thread(c.account_id, c.contact_id) })
      refresh()
    } catch (err) {
      notify(err.message)
    } finally {
      setSending(false)
    }
  }

  const change = (patch) => {
    setOpen('')
    setFilter((f) => ({ ...f, offset: 0, ...patch }))
  }

  const total = stats?.total
  const report = sync?.last_report
  const problems = [sync?.last_error, ...(report?.errors || [])].filter(Boolean)

  return (
    <div className="mail-stack">
      <section className="card mail-stack">
        <div className="mail-row mail-row-plain">
          <div>
            <h2 style={{ margin: 0 }}>Replies &amp; Tracker</h2>
            <p className="muted">
              {running
                ? 'Checking all connected mailboxes. The first check can take a few minutes.'
                : sync?.last_run_at
                  ? `Last checked ${new Date(sync.last_run_at).toLocaleString()}. Checks run every 30 minutes and cover the last 60 days.`
                  : 'Not checked since the server started. Checks run every 30 minutes and cover the last 60 days.'}
            </p>
          </div>
          <button type="button" className="btn-poll" onClick={checkNow} disabled={running}>{running ? 'Checking...' : '⟳ Check mail now'}</button>
        </div>
        {error && <p className="mail-error" role="alert">{error}</p>}
        {problems.map((p) => <p key={p} className="mail-error">{p}</p>)}

        {total && (
          <div className="mail-stats">
            <Stat label="Reply rate" value={`${total.reply_rate}%`} hint={`${total.replied} of ${total.contacted - total.bounced} people reached`} />
            <Stat label="Replies per email sent" value={`${total.reply_per_email}%`} hint={`${total.emails_sent} emails sent`} />
            <Stat label="Awaiting" value={total.awaiting} />
            <Stat label="Auto-reply only" value={total.auto_only} />
            <Stat label="Bounced" value={total.bounced} />
          </div>
        )}
        {stats?.accounts.length > 0 && (
          <div className="runs-table-wrap">
            <table className="runs-table">
              <thead>
                <tr><th>Account</th><th>Emails sent</th><th>People</th><th>Replied</th><th>Bounced</th><th>Reply rate</th></tr>
              </thead>
              <tbody>
                {stats.accounts.map((a) => (
                  <tr key={a.account_id}>
                    <td>{a.email}</td><td>{a.emails_sent}</td><td>{a.contacted}</td><td>{a.replied}</td><td>{a.bounced}</td><td>{a.reply_rate}%</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </section>

      <section className="card mail-stack">
        <div className="mail-actions">
          {STATES.map(([key, label]) => (
            <button key={label} type="button" className={`tab-btn ${filter.state === key ? 'active' : ''}`} aria-pressed={filter.state === key} onClick={() => change({ state: key })}>
              {label}
            </button>
          ))}
        </div>
        <div className="mail-filters">
          <select aria-label="Account" value={filter.accountId} onChange={(e) => change({ accountId: e.target.value })}>
            <option value="">All accounts</option>
            {stats?.accounts.map((a) => <option key={a.account_id} value={a.account_id}>{a.email}</option>)}
          </select>
          <input aria-label="Search conversations" placeholder="Search email, company or subject" value={filter.q} onChange={(e) => change({ q: e.target.value })} />
        </div>

        {page.items.length === 0 && <p className="muted">No conversations here.</p>}
        {page.items.map((c) => {
          const key = `${c.account_id}/${c.contact_id}`
          return (
            <article key={key} className="item-card">
              <button type="button" className="mail-conversation" aria-expanded={open === key} onClick={() => openThread(c)}>
                <span className="mail-row mail-row-plain">
                  <strong>{c.subject}</strong>
                  <span className={`tag ${c.state === 'bounced' ? 'tag-bounce' : 'tag-paid'}`}>{STATE_LABEL[c.state]}</span>
                </span>
                <span className="muted">
                  {c.contact_email}{c.company ? ` · ${c.company}` : ''} · via {c.account_email} · {c.emails_sent} sent · {new Date(c.last_at).toLocaleString()}
                  {c.unread > 0 ? ` · ${c.unread} unread` : ''}
                </span>
                {c.warning && (
                  <span className="mail-error" role="alert">⚠️ {c.warning}. Real employers don't charge candidates: don't pay or send documents.</span>
                )}
                {c.snippet && open !== key && <span className="mail-snippet">{c.snippet}</span>}
              </button>

              {open === key && (
                <div className="mail-stack">
                  {thread.key !== key && <p className="muted">Loading...</p>}
                  {thread.key === key && thread.messages.map((m) => (
                    <div key={m.id} className={`mail-message ${m.kind}`}>
                      <div className="muted">
                        <strong>{KIND_LABEL[m.kind]}</strong> · {m.from}{m.to ? ` → ${m.to}` : ''} · {new Date(m.received_at).toLocaleString()}
                      </div>
                      <pre>{m.body || '(no text content)'}</pre>
                    </div>
                  ))}
                  {c.state !== 'bounced' && (
                    <form
                      className="mail-form"
                      onSubmit={(e) => {
                        e.preventDefault()
                        sendReply(c)
                      }}
                    >
                      <label>
                        Reply from {c.account_email}
                        <textarea rows={5} required value={drafts[key] || ''} onChange={(e) => setDrafts((d) => ({ ...d, [key]: e.target.value }))} />
                      </label>
                      <button type="submit" className="btn-send-now" disabled={sending || !(drafts[key] || '').trim()}>
                        {sending ? 'Sending...' : 'Send reply'}
                      </button>
                    </form>
                  )}
                </div>
              )}
            </article>
          )
        })}

        {page.total > PAGE && (
          <div className="mail-actions">
            <button type="button" className="btn-poll" disabled={filter.offset === 0} onClick={() => change({ offset: Math.max(0, filter.offset - PAGE) })}>Previous</button>
            <span className="muted">{filter.offset + 1}-{Math.min(filter.offset + PAGE, page.total)} of {page.total}</span>
            <button type="button" className="btn-poll" disabled={filter.offset + PAGE >= page.total} onClick={() => change({ offset: filter.offset + PAGE })}>Next</button>
          </div>
        )}
      </section>
    </div>
  )
}
