// API calls for Gmail accounts, batch sending and conversations.
const API_BASE = import.meta.env.VITE_API_URL || 'http://localhost:8080'

async function request(path, { method = 'GET', body } = {}) {
  const res = await fetch(`${API_BASE}/api/mail${path}`, {
    method,
    headers: { 'Content-Type': 'application/json' },
    body: body === undefined ? undefined : JSON.stringify(body),
  })
  const data = await res.json().catch(() => null)
  if (!res.ok) {
    if (res.status === 404 && !data) {
      throw new Error('The server is out of date. Rebuild it: docker compose up -d --build server')
    }
    throw new Error(data?.error || `Request failed with status ${res.status}`)
  }
  return data
}

export const mailApi = {
  accounts: () => request('/accounts'),
  startOAuth: (clientId, clientSecret) =>
    request('/accounts/oauth', { method: 'POST', body: { client_id: clientId, client_secret: clientSecret } }),
  addAppPassword: (email, appPassword) =>
    request('/accounts/app-password', { method: 'POST', body: { email, app_password: appPassword } }),
  disconnect: (id) => request(`/accounts/${id}`, { method: 'DELETE' }),

  assign: (ids, accountId) => request('/assign', { method: 'POST', body: { outreach_ids: ids, account_id: accountId } }),
  send: (id) => request('/send', { method: 'POST', body: { outreach_id: id } }),

  // Queues the chosen emails on one account, then sends exactly those, one by one.
  async sendBatch(ids, accountId, onProgress) {
    await this.assign(ids, accountId)
    let sentCount = 0
    let failedCount = 0
    let reason = ''
    for (const [index, id] of ids.entries()) {
      onProgress?.(index + 1, ids.length)
      try {
        const res = await this.send(id)
        if (res?.sent) sentCount++
        else {
          failedCount++
          reason = res?.reason || reason || 'Failed to send'
          // Stop when no further email from this account can succeed.
          if (/daily send cap|sending limit|sign-in expired|paused|stopped|not connected/i.test(reason)) {
            failedCount += ids.length - index - 1
            break
          }
        }
      } catch (err) {
        // The outcome is unknown, so stop instead of continuing blindly.
        failedCount += ids.length - index
        reason = err.message
        break
      }
    }
    return { sentCount, failedCount, reason }
  },

  stats: () => request('/stats'),
  conversations: ({ accountId = '', state = '', q = '', offset = 0 }) =>
    request(`/conversations?${new URLSearchParams({ account_id: accountId, state, q, offset: String(offset) })}`),
  thread: (accountId, contactId) => request(`/conversations/${accountId}/${contactId}`),
  reply: (accountId, contactId, body) =>
    request(`/conversations/${accountId}/${contactId}/reply`, { method: 'POST', body: { body } }),
  syncState: () => request('/sync'),
  syncNow: () => request('/sync', { method: 'POST' }),
}
