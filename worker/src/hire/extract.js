// In-page readers for LinkedIn job pages. They rely on visible text, links and data
// attributes rather than LinkedIn's generated class names, which change often.

// Returns the job IDs listed on a search results page, in page order.
export function readJobIds() {
  const ids = []
  const add = (id) => {
    if (id && /^\d{6,}$/.test(id) && !ids.includes(id)) ids.push(id)
  }
  const nodes = document.querySelectorAll(
    '[data-occludable-job-id], [data-job-id], a[href*="/jobs/view/"], a[href*="currentJobId="], [componentkey*="job-card"]',
  )
  for (const el of nodes) {
    add(el.getAttribute('data-occludable-job-id'))
    add(el.getAttribute('data-job-id'))
    const href = el.getAttribute('href') || ''
    add(href.match(/\/jobs\/view\/(?:[^/?#]*-)?(\d+)/)?.[1])
    add(href.match(/[?&]currentJobId=(\d+)/)?.[1])
    add((el.getAttribute('componentkey') || '').match(/job-card\D*(\d{6,})/)?.[1])
  }
  return ids
}

// Reads one /jobs/view/{id} page.
export function readJobDetail() {
  const clean = (s) => (s || '').replace(/\xa0/g, ' ').trim()
  const root = document.querySelector('main') || document.body

  // The tab title is the most stable source: "Title | Company | LinkedIn".
  const docTitle = clean(document.title).replace(/^\(\d+\+?\)\s*/, '')
  let title = ''
  let company = ''
  const parts = docTitle.split(' | ')
  if (parts.length >= 3 && parts.at(-1) === 'LinkedIn') {
    company = parts.at(-2)
    title = parts.slice(0, -2).join(' | ')
  }
  const hiring = docTitle.match(/^(.+?) hiring (.+?) in (.+?) \| LinkedIn$/)
  if (hiring) [, company, title] = hiring
  if (!title) title = clean(root.querySelector('h1')?.innerText)
  if (!company) {
    const link = [...root.querySelectorAll('a[href*="/company/"]')].find((a) => clean(a.innerText))
    company = clean(link?.innerText).split('\n')[0]
  }

  // Description: the block under "About the job".
  let description = ''
  const heading = [...root.querySelectorAll('h1, h2, h3')].find((h) => /^about the job$/i.test(clean(h.innerText)))
  for (let el = heading?.parentElement; el && el !== document.body; el = el.parentElement) {
    const text = clean(el.innerText)
    if (text.length > 200) {
      description = text
      break
    }
  }
  if (!description) {
    const box = root.querySelector(
      '#job-details, .jobs-description__content, .show-more-less-html__markup, [data-testid="expandable-text-box"]',
    )
    description = clean(box?.innerText)
  }
  description = description.replace(/^about the job\s*/i, '').replace(/\s*(…\s*)?(see|show) (more|less)\s*$/i, '')

  // Everything above the description is the job's top card. Restricting to it avoids
  // matching "Easy Apply" labels from the similar-jobs list.
  const all = clean(root.innerText)
  const cut = all.search(/about the job/i)
  const top = cut > 0 ? all.slice(0, cut) : all.slice(0, 1500)

  let location = ''
  let postedText = ''
  const meta = top.split('\n').find((l) => l.includes('·') && /(ago|applicant|clicked apply|reposted)/i.test(l))
  if (meta) {
    const bits = meta.split('·').map(clean)
    location = bits[0] || ''
    postedText = bits.find((b) => /ago/i.test(b)) || ''
  }

  let applyType = 'unknown'
  let externalUrl = ''
  for (const el of root.querySelectorAll('button, a')) {
    const label = clean(el.innerText).split('\n')[0]
    const aria = el.getAttribute('aria-label') || ''
    if (/^easy apply$/i.test(label) || /^easy apply to/i.test(aria)) {
      applyType = 'easy_apply'
      break
    }
    if (/^apply$/i.test(label) || /^apply (to .+ )?on company (web)?site/i.test(aria)) {
      applyType = 'external'
      const href = el.getAttribute('href') || ''
      if (href) {
        try {
          const u = new URL(href, 'https://www.linkedin.com')
          const wrapped = u.searchParams.get('url')
          if (wrapped && /^https?:\/\//i.test(wrapped)) externalUrl = wrapped
          else if (!u.hostname.endsWith('linkedin.com') && /^https?:$/.test(u.protocol)) externalUrl = u.href
        } catch {
          // Unreadable link; the URL can be found later when applying.
        }
      }
      break
    }
  }

  let closed = ''
  if (/no longer accepting applications/i.test(top)) closed = 'no longer accepting applications'
  else if (/(^|\n)\s*(applied\s+\d+\s+\w+\s+ago|application submitted)/i.test(top)) closed = 'already applied'

  return { title: clean(title), company: clean(company), location, description, postedText, applyType, externalUrl, closed }
}
