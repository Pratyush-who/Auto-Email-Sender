import { useState } from 'react'
import { mailApi } from './mailApi'
import './mail.css'

const STATUS_LABEL = { active: 'Connected', error: 'Needs attention', disconnected: 'Disconnected' }

export default function AccountsPanel({ data, error, dailyCap, onChanged, notify }) {
  const [method, setMethod] = useState('')
  const [oauth, setOauth] = useState({ id: '', secret: '', custom: false })
  const [app, setApp] = useState({ email: '', password: '' })
  const [busy, setBusy] = useState(false)
  const accounts = data?.accounts || []

  const signIn = async (e) => {
    e.preventDefault()
    setBusy(true)
    try {
      const { url } = await mailApi.startOAuth(oauth.custom ? oauth.id : '', oauth.custom ? oauth.secret : '')
      window.location.assign(url)
    } catch (err) {
      notify(err.message)
      setBusy(false)
    }
  }

  const addApp = async (e) => {
    e.preventDefault()
    setBusy(true)
    try {
      const res = await mailApi.addAppPassword(app.email, app.password)
      setApp({ email: '', password: '' })
      setMethod('')
      await onChanged()
      notify(`Connected ${res.email}`)
    } catch (err) {
      notify(err.message)
    } finally {
      setBusy(false)
    }
  }

  const disconnect = async (a) => {
    if (!window.confirm(`Disconnect ${a.email}? Its history stays. Its queued first emails move back to drafts.`)) return
    try {
      await mailApi.disconnect(a.id)
      await onChanged()
      notify(`Disconnected ${a.email}`)
    } catch (err) {
      notify(err.message)
    }
  }

  return (
    <section className="card mail-stack">
      <div>
        <h2 style={{ margin: 0 }}>Gmail Accounts</h2>
        <p className="muted">Add as many accounts as you need. You pick one for each batch you send. The daily cap of {dailyCap} applies to each account.</p>
      </div>
      {error && <p className="mail-error" role="alert">{error}</p>}
      {data && accounts.length === 0 && <p className="muted">No account connected yet.</p>}

      {accounts.map((a) => (
        <div key={a.id} className="mail-row">
          <div>
            <strong>{a.email}</strong>
            <div className="muted">
              {a.auth_type === 'app_password' ? 'App password' : a.custom_client ? 'Google sign-in (own client)' : 'Google sign-in'}
              {' · '}{STATUS_LABEL[a.status]}{' · '}{a.sent_today}/{dailyCap} sent today
              {a.last_synced_at ? ` · mail checked ${new Date(a.last_synced_at).toLocaleString()}` : ' · mail not checked yet'}
            </div>
            {a.last_error && <div className="mail-error">{a.last_error}</div>}
          </div>
          {a.status !== 'disconnected' && (
            <button type="button" className="btn-kill" onClick={() => disconnect(a)}>Disconnect</button>
          )}
        </div>
      ))}

      <div className="mail-actions">
        <button type="button" className="btn-poll" aria-expanded={method === 'oauth'} onClick={() => setMethod(method === 'oauth' ? '' : 'oauth')}>
          + Sign in with Google (client ID &amp; secret)
        </button>
        <button type="button" className="btn-poll" aria-expanded={method === 'app'} onClick={() => setMethod(method === 'app' ? '' : 'app')}>
          + Use an app password
        </button>
      </div>

      {method === 'oauth' && (
        <form className="mail-form" onSubmit={signIn}>
          <label className="mail-check">
            <input type="checkbox" checked={oauth.custom} onChange={(e) => setOauth({ ...oauth, custom: e.target.checked })} />
            Use a different client ID and secret for this account
          </label>
          {!oauth.custom && data && !data.default_oauth_ready && (
            <p className="mail-warn">No default Google client is set on the server, so enter one here.</p>
          )}
          {oauth.custom && (
            <>
              <label>Client ID<input required value={oauth.id} autoComplete="off" onChange={(e) => setOauth({ ...oauth, id: e.target.value })} /></label>
              <label>Client secret<input required type="password" value={oauth.secret} autoComplete="off" onChange={(e) => setOauth({ ...oauth, secret: e.target.value })} /></label>
              <p className="muted">Add this redirect URI to that client in Google Cloud: <code>{data?.redirect_url}</code></p>
            </>
          )}
          <p className="muted">If the Google app is in testing mode, add the address as a test user. Testing-mode access expires after 7 days.</p>
          <button type="submit" className="btn-send-now" disabled={busy}>Continue to Google</button>
        </form>
      )}

      {method === 'app' && (
        <form className="mail-form" onSubmit={addApp}>
          <label>Gmail address<input required type="email" value={app.email} autoComplete="off" onChange={(e) => setApp({ ...app, email: e.target.value })} /></label>
          <label>16-letter app password<input required type="password" value={app.password} autoComplete="new-password" onChange={(e) => setApp({ ...app, password: e.target.value })} /></label>
          <p className="muted">
            Create one at <a href="https://myaccount.google.com/apppasswords" target="_blank" rel="noreferrer">myaccount.google.com/apppasswords</a> (requires 2-Step Verification). It is stored encrypted. Do not enter your normal password.
          </p>
          <button type="submit" className="btn-send-now" disabled={busy}>{busy ? 'Checking with Gmail...' : 'Verify and connect'}</button>
        </form>
      )}
    </section>
  )
}
