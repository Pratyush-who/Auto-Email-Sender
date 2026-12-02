// Collects jobs from a LinkedIn job search. Read-only: it never clicks Apply.
import fs from 'node:fs/promises'
import path from 'node:path'
import { chromium } from 'playwright'
import { buildJobSearchUrl, PAGE_SIZE } from './jobsUrl.js'
import { readJobDetail, readJobIds } from './extract.js'

const MAX_PAGES = 10
const LOGIN_WAIT_MS = 90000
const AUTH_PATH = /\/(login|uas\/login|authwall|checkpoint|challenge|signup)(\/|$|\?)/i

const sleep = (min, max) => new Promise((r) => setTimeout(r, min + Math.random() * (max - min)))

class Stop extends Error {
  constructor(alert, message) {
    super(message)
    this.alert = alert
  }
}

async function launch(userDataDir) {
  const options = { headless: false, viewport: { width: 1280, height: 850 } }
  try {
    return await chromium.launchPersistentContext(userDataDir, { ...options, channel: 'chrome' })
  } catch (chromeError) {
    try {
      return await chromium.launchPersistentContext(userDataDir, options)
    } catch {
      throw new Error(
        `Could not open the browser. Close any Chrome window opened by this worker and try again. (${chromeError.message.split('\n')[0]})`,
      )
    }
  }
}

// Opens a LinkedIn page. If a login or security page appears, waits for the user to handle it.
async function open(page, url, state) {
  await page.goto(url, { waitUntil: 'domcontentloaded', timeout: 45000 })
  await sleep(1800, 3000)
  if (!AUTH_PATH.test(new URL(page.url()).pathname)) return

  state.onProgress('LinkedIn needs you: log in or complete the check in the Chrome window (90 seconds)...')
  try {
    await page.waitForURL((u) => !AUTH_PATH.test(u.pathname), { timeout: LOGIN_WAIT_MS })
  } catch {
    throw new Stop(
      'LOGIN_OR_SECURITY_CHECK',
      'LinkedIn asked for a login or security check. Complete it, then run the search again.',
    )
  }
  await page.goto(url, { waitUntil: 'domcontentloaded', timeout: 45000 })
  await sleep(1800, 3000)
}

// Scrolls every scrollable panel so lazily rendered job cards appear.
async function scrollResults(page) {
  for (let i = 0; i < 8; i++) {
    await page.evaluate(() => {
      window.scrollBy(0, 700)
      for (const el of document.querySelectorAll('div, ul, main')) {
        if (el.scrollHeight > el.clientHeight + 100 && /auto|scroll/.test(getComputedStyle(el).overflowY)) {
          el.scrollTop += 700
        }
      }
    })
    await sleep(350, 700)
  }
}

// Saves a screenshot and HTML so selector problems can be diagnosed.
async function saveDebug(page, debugDir, name) {
  try {
    await fs.mkdir(debugDir, { recursive: true })
    await page.screenshot({ path: path.join(debugDir, `${name}.png`) })
    await fs.writeFile(path.join(debugDir, `${name}.html`), await page.content(), 'utf8')
  } catch {
    // Debug output is best effort.
  }
}

export async function collectJobs({ search, knownIds = [], userDataDir, debugDir, onProgress, isCancelled, onContext }) {
  const result = { jobs: [], searchUrl: buildJobSearchUrl(search), skippedKnown: 0, incomplete: 0, alert: '', message: '' }
  const maxJobs = Math.min(Math.max(Number(search.max_jobs) || 25, 1), 100)
  const known = new Set(knownIds)
  const state = { onProgress }
  let context

  try {
    context = await launch(path.resolve(userDataDir))
    onContext(context)
    const page = context.pages()[0] || (await context.newPage())

    // 1. Collect job IDs across result pages.
    const wanted = []
    const seen = new Set()
    for (let pageNo = 0; pageNo < MAX_PAGES && wanted.length < maxJobs && !isCancelled(); pageNo++) {
      onProgress(`Reading results page ${pageNo + 1} (${wanted.length}/${maxJobs} new jobs)...`)
      await open(page, buildJobSearchUrl(search, pageNo * PAGE_SIZE), state)
      await page.waitForSelector('[data-occludable-job-id], [data-job-id], a[href*="/jobs/view/"]', { timeout: 10000 }).catch(() => {})
      // Some cards unmount while scrolling, so read before and after.
      const ids = await page.evaluate(readJobIds)
      await scrollResults(page)
      ids.push(...(await page.evaluate(readJobIds)))

      const fresh = [...new Set(ids)].filter((id) => !seen.has(id))
      if (fresh.length === 0) {
        if (pageNo === 0) {
          await saveDebug(page, debugDir, 'search-no-jobs')
          result.message =
            'No jobs were found on the results page. If LinkedIn shows jobs there, send the files in worker/data/hire_debug for a selector fix.'
        }
        break
      }
      for (const id of fresh) {
        seen.add(id)
        if (known.has(id)) result.skippedKnown++
        else if (wanted.length < maxJobs) wanted.push(id)
      }
    }

    // 2. Open each new job and read its details.
    for (const [index, id] of wanted.entries()) {
      if (isCancelled()) break
      onProgress(`Reading job ${index + 1} of ${wanted.length}...`)
      const url = `https://www.linkedin.com/jobs/view/${id}/`
      try {
        await open(page, url, state)
        await page.waitForSelector('main h1, main h2', { timeout: 10000 }).catch(() => {})
        const moreButton = page.locator('[data-testid="expandable-text-button"], .jobs-description__footer-button').first()
        if (await moreButton.isVisible().catch(() => false)) await moreButton.click({ timeout: 2000 }).catch(() => {})

        const detail = await page.evaluate(readJobDetail)
        if (!detail.title || !detail.description) {
          result.incomplete++
          await saveDebug(page, debugDir, 'job-incomplete')
          // Leave unread jobs out so a later run can try them again.
          continue
        }
        result.jobs.push({ jobId: id, url, ...detail })
      } catch (err) {
        if (err instanceof Stop || isCancelled()) throw err
        console.warn(`[Hire] Could not read job ${id}: ${err.message.split('\n')[0]}`)
        result.incomplete++
        if (page.isClosed()) throw err
      }
      await sleep(1500, 3500)
    }
  } catch (err) {
    if (isCancelled()) {
      result.message = 'Search cancelled.'
    } else {
      // Keep whatever was collected before the failure.
      result.alert = err.alert || 'SEARCH_FAILED'
      result.message = err.message.split('\n')[0]
      if (/closed/i.test(result.message)) result.message = 'The Chrome window was closed during the search.'
    }
  } finally {
    await context?.close().catch(() => {})
  }

  return result
}
