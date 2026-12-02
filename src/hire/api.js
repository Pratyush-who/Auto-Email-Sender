// API calls for the /hire section.
const API_BASE = import.meta.env.VITE_API_URL || 'http://localhost:8080'

async function request(path, { method = 'GET', body } = {}) {
  const res = await fetch(`${API_BASE}/api/hire${path}`, {
    method,
    headers: { 'Content-Type': 'application/json' },
    body: body === undefined ? undefined : JSON.stringify(body),
  })
  const data = await res.json().catch(() => null)
  if (!res.ok) {
    if (res.status === 404 && !data) {
      throw new Error('The server does not have /hire yet. Rebuild it: docker compose up -d --build server')
    }
    throw new Error(data?.error || `Request failed with status ${res.status}`)
  }
  return data
}

export const hireApi = {
  status: () => request('/status'),
  cancel: () => request('/cancel', { method: 'POST' }),

  searches: () => request('/searches'),
  saveSearch: (search) =>
    request(search.id ? `/searches/${search.id}` : '/searches', { method: search.id ? 'PUT' : 'POST', body: search }),
  deleteSearch: (id) => request(`/searches/${id}`, { method: 'DELETE' }),
  runSearch: (id) => request(`/searches/${id}/run`, { method: 'POST' }),

  jobs: () => request('/jobs'),
  setJobStatus: (ids, status) => request('/jobs/status', { method: 'POST', body: { ids, status } }),
  scoreJobs: () => request('/jobs/score', { method: 'POST' }),

  answers: () => request('/answers'),
  saveAnswers: (answers) => request('/answers', { method: 'PUT', body: { answers } }),
  suggestAnswers: () => request('/answers/suggest', { method: 'POST' }),

  settings: () => request('/settings'),
  saveSettings: (settings) => request('/settings', { method: 'PUT', body: settings }),
}
