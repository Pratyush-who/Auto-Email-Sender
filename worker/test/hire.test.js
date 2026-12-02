import { test } from 'node:test'
import assert from 'node:assert/strict'
import express from 'express'
import { chromium } from 'playwright'
import { buildJobSearchUrl, isLinkedInJobsUrl } from '../src/hire/jobsUrl.js'
import { readJobDetail, readJobIds } from '../src/hire/extract.js'
import { createHireRoutes } from '../src/hire/routes.js'

test('Hire - Builds a job search URL with filters', () => {
  const url = new URL(
    buildJobSearchUrl(
      {
        keywords: 'flutter developer',
        location: 'Bengaluru',
        distance: 25,
        date_posted: '24h',
        work_modes: ['remote', 'hybrid'],
        experience: ['internship', 'entry'],
        job_types: ['full_time'],
        apply_type: 'easy_apply',
        sort_by: 'recent',
      },
      25,
    ),
  )
  assert.equal(url.pathname, '/jobs/search/')
  assert.deepEqual(Object.fromEntries(url.searchParams), {
    keywords: 'flutter developer',
    location: 'Bengaluru',
    distance: '25',
    f_TPR: 'r86400',
    f_WT: '2,3',
    f_E: '1,2',
    f_JT: 'F',
    f_AL: 'true',
    sortBy: 'DD',
    start: '25',
  })
})

test('Hire - Pasted URLs are kept, paginated and restricted to LinkedIn jobs', () => {
  const pasted = 'https://www.linkedin.com/jobs/search-results/?keywords=flutter&currentJobId=1&origin=X'
  const url = new URL(buildJobSearchUrl({ url_override: pasted }, 50))
  assert.equal(url.searchParams.get('keywords'), 'flutter')
  assert.equal(url.searchParams.get('start'), '50')
  assert.equal(url.searchParams.has('currentJobId'), false)

  for (const bad of ['http://www.linkedin.com/jobs/x', 'https://linkedin.com.evil.test/jobs/', 'file:///etc/passwd']) {
    assert.equal(isLinkedInJobsUrl(bad), false, bad)
  }
  assert.throws(() => buildJobSearchUrl({ url_override: 'https://evil.test/jobs/' }))
})

test('Hire - Reads job IDs and details from a page', async (t) => {
  let browser
  try {
    browser = await chromium.launch({ channel: 'chrome' })
  } catch {
    try {
      browser = await chromium.launch()
    } catch {
      return t.skip('no browser available')
    }
  }
  try {
    const page = await browser.newPage()
    await page.setContent(`<ul>
      <li data-occludable-job-id="4000000001"><a href="/jobs/view/4000000001/?x=1">A</a></li>
      <li><a href="https://www.linkedin.com/jobs/view/flutter-dev-4000000002">B</a></li>
      <li><a href="/jobs/search/?currentJobId=4000000003">C</a></li></ul>`)
    assert.deepEqual(await page.evaluate(readJobIds), ['4000000001', '4000000002', '4000000003'])

    await page.setContent(`<html><head><title>(2) Flutter Developer | Acme Labs | LinkedIn</title></head><body><main>
      <h1>Flutter Developer</h1>
      <p>Bengaluru, Karnataka, India · 2 days ago · 40 applicants</p>
      <a href="https://www.linkedin.com/safety/go/?url=https%3A%2F%2Fjobs.example.com%2Fa" aria-label="Apply on company website">Apply</a>
      <section><h2>About the job</h2><div>${'We build mobile apps with Flutter. '.repeat(12)}</div></section>
      <aside><button>Easy Apply</button><p>No longer accepting applications</p></aside>
    </main></body></html>`)
    const job = await page.evaluate(readJobDetail)
    assert.equal(job.title, 'Flutter Developer')
    assert.equal(job.company, 'Acme Labs')
    assert.equal(job.location, 'Bengaluru, Karnataka, India')
    assert.equal(job.postedText, '2 days ago')
    assert.equal(job.applyType, 'external')
    assert.equal(job.externalUrl, 'https://jobs.example.com/a')
    assert.equal(job.closed, '', 'text below the description must not close the job')
    assert.match(job.description, /^We build mobile apps/)
  } finally {
    await browser.close()
  }
})

test('Hire - Routes require the token, reject browser origins and respect the busy lock', async () => {
  const token = 'a'.repeat(64)
  let otherBusy = false
  const app = express()
  app.use(express.json())
  const hire = createHireRoutes({
    userDataDir: './unused',
    isOtherBrowserBusy: () => otherBusy,
    token,
    collect: async () => ({ jobs: [] }),
  })
  app.use('/hire', hire.router)
  const server = app.listen(0, '127.0.0.1')
  await new Promise((r) => server.once('listening', r))
  const base = `http://127.0.0.1:${server.address().port}/hire`
  const call = (headers) =>
    fetch(`${base}/search`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', ...headers },
      body: JSON.stringify({ search: { keywords: 'go' } }),
    }).then((r) => r.status)

  try {
    assert.equal(await call({}), 401)
    assert.equal(await call({ 'X-Hire-Token': 'wrong' }), 401)
    assert.equal(await call({ 'X-Hire-Token': token, Origin: 'https://evil.test' }), 401)
    assert.equal(await call({ 'X-Hire-Token': token }), 200)
    otherBusy = true
    assert.equal(await call({ 'X-Hire-Token': token }), 409)
  } finally {
    server.close()
  }
})
