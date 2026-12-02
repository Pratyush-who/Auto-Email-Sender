// /hire endpoints of the worker. Only the Go server may call them: it proves this by sending a
// token that is shared through the server's uploads folder.
import { Buffer } from 'node:buffer'
import crypto from 'node:crypto'
import fs from 'node:fs'
import path from 'node:path'
import process from 'node:process'
import { fileURLToPath } from 'node:url'
import express from 'express'
import { collectJobs } from './search.js'
import { isLinkedInJobsUrl } from './jobsUrl.js'

const here = path.dirname(fileURLToPath(import.meta.url))
const DEFAULT_TOKEN_FILE = path.resolve(here, '../../../server/uploads/.hire_token')
const DEBUG_DIR = path.resolve(here, '../../data/hire_debug')

export function loadToken(file = process.env.HIRE_TOKEN_FILE || DEFAULT_TOKEN_FILE) {
  try {
    const existing = fs.readFileSync(file, 'utf8').trim()
    if (existing.length >= 32) return existing
  } catch {
    // Not created yet.
  }
  const token = crypto.randomBytes(32).toString('hex')
  fs.mkdirSync(path.dirname(file), { recursive: true })
  fs.writeFileSync(file, token, { encoding: 'utf8', mode: 0o644 })
  return token
}

function sameToken(given, expected) {
  const a = Buffer.from(String(given || ''))
  const b = Buffer.from(expected)
  return a.length === b.length && crypto.timingSafeEqual(a, b)
}

// isOtherBrowserBusy reports whether the /auto scraper currently holds the Chrome profile.
export function createHireRoutes({ userDataDir, isOtherBrowserBusy, token = loadToken(), collect = collectJobs }) {
  const router = express.Router()
  const job = { busy: false, cancelled: false, message: '', context: null }

  router.use((req, res, next) => {
    // Web pages send an Origin header on cross-origin writes; the Go server never does.
    if (req.headers.origin || !sameToken(req.headers['x-hire-token'], token)) {
      return res.status(401).json({ error: 'UNAUTHORIZED', message: 'Invalid worker token' })
    }
    next()
  })

  router.get('/status', (req, res) => {
    res.json({ busy: job.busy, message: job.message })
  })

  router.post('/search', async (req, res) => {
    const { search, knownIds } = req.body || {}
    if (!search || (!search.keywords && !search.url_override)) {
      return res.status(400).json({ error: 'BAD_REQUEST', message: 'A search with keywords or a URL is required' })
    }
    if (search.url_override && !isLinkedInJobsUrl(search.url_override)) {
      return res.status(400).json({ error: 'BAD_REQUEST', message: 'The pasted URL is not a LinkedIn jobs URL' })
    }
    if (job.busy || isOtherBrowserBusy()) {
      return res.status(409).json({ error: 'BROWSER_BUSY', message: 'The browser is busy with another run. Try again when it finishes.' })
    }

    Object.assign(job, { busy: true, cancelled: false, message: 'Opening LinkedIn jobs...', context: null })
    try {
      const result = await collect({
        search,
        knownIds,
        userDataDir,
        debugDir: DEBUG_DIR,
        onProgress: (message) => {
          job.message = message
          console.log(`[Hire] ${message}`)
        },
        onContext: (context) => {
          job.context = context
        },
        isCancelled: () => job.cancelled,
      })
      res.json(result)
    } catch (err) {
      console.error('[Hire] Search failed:', err)
      res.status(500).json({ error: 'SEARCH_FAILED', message: err.message })
    } finally {
      Object.assign(job, { busy: false, message: '', context: null })
    }
  })

  router.post('/cancel', async (req, res) => {
    const wasBusy = job.busy
    if (wasBusy) {
      job.cancelled = true
      await job.context?.close().catch(() => {})
    }
    res.json({ success: true, cancelled: wasBusy })
  })

  return { router, isBusy: () => job.busy }
}
