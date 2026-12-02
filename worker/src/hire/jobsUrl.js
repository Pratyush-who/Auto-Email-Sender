// Builds LinkedIn job search URLs. The filter parameters are community-documented rather than
// official, so a pasted URL can always be used instead.

const DATE_POSTED = { '24h': 'r86400', week: 'r604800', month: 'r2592000' }
const WORK_MODES = { onsite: '1', remote: '2', hybrid: '3' }
const EXPERIENCE = { internship: '1', entry: '2', associate: '3', mid_senior: '4', director: '5', executive: '6' }
const JOB_TYPES = { full_time: 'F', part_time: 'P', contract: 'C', temporary: 'T', internship: 'I' }

export const PAGE_SIZE = 25

export function isLinkedInJobsUrl(raw) {
  try {
    const u = new URL(raw)
    return (
      u.protocol === 'https:' &&
      !u.username &&
      (u.hostname === 'www.linkedin.com' || u.hostname === 'linkedin.com') &&
      u.pathname.startsWith('/jobs/')
    )
  } catch {
    return false
  }
}

function codes(values, table) {
  return (values || []).map((v) => table[v]).filter(Boolean).join(',')
}

export function buildJobSearchUrl(search, start = 0) {
  if (search.url_override) {
    if (!isLinkedInJobsUrl(search.url_override)) {
      throw new Error('The pasted URL is not a LinkedIn jobs URL')
    }
    const u = new URL(search.url_override)
    u.searchParams.delete('currentJobId')
    if (start > 0) u.searchParams.set('start', String(start))
    else u.searchParams.delete('start')
    return u.toString()
  }

  const params = new URLSearchParams()
  const set = (key, value) => {
    if (value) params.set(key, value)
  }
  set('keywords', search.keywords)
  set('location', search.location)
  set('geoId', search.geo_id)
  if (search.distance > 0) params.set('distance', String(search.distance))
  set('f_TPR', DATE_POSTED[search.date_posted])
  set('f_WT', codes(search.work_modes, WORK_MODES))
  set('f_E', codes(search.experience, EXPERIENCE))
  set('f_JT', codes(search.job_types, JOB_TYPES))
  if (search.apply_type === 'easy_apply') params.set('f_AL', 'true')
  params.set('sortBy', search.sort_by === 'relevant' ? 'R' : 'DD')
  if (start > 0) params.set('start', String(start))

  return `https://www.linkedin.com/jobs/search/?${params.toString()}`
}
