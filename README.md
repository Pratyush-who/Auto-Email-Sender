# Auto-Email-Sender

An autonomous job prospecting and cold outreach platform built with **React 19**, **Go**, **PostgreSQL 16**, **Playwright**, **Gemini 2.5 Flash**, and **Gmail** (OAuth 2.0 & App Password SMTP/IMAP).

---

## Quick Start (One Command)

Make sure **Docker Desktop** is running and your `.env` file is configured (see [Environment Setup](#environment-setup) below), then run:

```bash
# Windows (PowerShell)
npm run start:all
```

```bash
# Linux / macOS
npm run start:linux
```

`npm run start:all` runs [`start.ps1`](start.ps1), which brings up the entire stack at once:
1. Builds and starts Docker containers:
   - `emailauto-postgres` (PostgreSQL 16 on `127.0.0.1:5432`)
   - `emailauto-server` (Go API on `127.0.0.1:8080`, runs migrations automatically)
   - `emailauto-web` (React/Vite UI on `127.0.0.1:5173`)
2. Stops any stale process on port `3001` to avoid `EADDRINUSE`.
3. Starts the **Playwright Chrome Worker** (`worker/src/index.js`) on your host at `http://localhost:3001`.

> On first run, the worker opens a persistent headed Chrome window (`worker/user_data`). Sign in to LinkedIn once — your session is saved across restarts.

Open **[http://localhost:5173/auto](http://localhost:5173/auto)** in your browser.

---

## Features

- **Autonomous LinkedIn Prospecting (`/auto`)**: Scrapes LinkedIn content search posts, expands `"see more"` text, deduplicates posts, and extracts structured hiring metadata with regex + Gemini 2.5 Flash.
- **Smart Job-Seeker & Fake-Post Filtering**: Filters out `#OpenToWork` and self-promotion posts (students/freshers, referral requests, standalone "immediate joiner" posts, resume-sharing intros) so only actual recruiters/hiring posts are kept, alongside scam/fee/lead-farming detection.
- **Batch AI Email Drafting**: Groups eligible posts into batched Gemini calls (up to 15 per call) to draft personalized cold emails with your resume attached.
- **Outreach Queue + Manual Entry**: Review drafts, approve into the queue, schedule dispatch windows with randomized gaps, send individually or in bulk, or click **`+ Add Manual Entry`** directly in the Queue tab to add a custom recipient email, company, subject, optional schedule time, and body (queued or saved as draft).
- **Multi-Account Gmail Support**: Connect multiple Gmail accounts using Google OAuth 2.0 or Gmail App Passwords (credentials encrypted with `ENCRYPTION_KEY`).
- **Reply & Bounce Tracking**: Polls connected mailboxes every 30 minutes (and on demand) to detect replies, auto-responses, and bounces, cancel pending follow-ups when someone replies, and allow in-thread responses.
- **Safety Controls**: Armed daily scheduler (never cold-starts sends), no catch-up bursts after sleep/restart, daily send caps per account, human-in-the-loop approval mode, and an emergency **Kill Switch**.
- **Manual Bulk Mailer (`/`)**: Simple standalone page for sending one message to multiple recipients directly from the browser.
- **Job Applications (`/hire`)**: Saved LinkedIn job searches, filtering, AI fit scoring, and an answer bank (uses the same Docker stack and host worker).

---

## Architecture

```
                         +------------------------------+
                         |      Browser (React 19)      |
                         |  "/"     : Manual Mailer     |
                         |  "/auto" : Auto Dashboard    |
                         |  "/hire" : Job Applications  |
                         +--------------+---------------+
                                        |
                              HTTP / REST (:8080)
                                        v
+---------------------------------------+---------------------------------------+
|                       Go API Server (Docker :8080)                            |
|  Scrape -> Extract -> Filter -> Verify -> Batch Compose -> Queue -> Dispatch  |
+--------------+------------------------+------------------------+--------------+
               |                        |                        |
               v                        v                        v
     +------------------+     +------------------+     +------------------+
     |  PostgreSQL 16   |     | Gemini 2.5 Flash |     | Gmail / SMTP+IMAP|
     | (Docker :5432)   |     | (Structured JSON)|     | (OAuth / App PW) |
     +------------------+     +------------------+     +------------------+
               ^
               | HTTP (host.docker.internal:3001)
+--------------+------------------------+
|    Playwright Worker (Host Node.js)   |
|  Persistent Headed Chrome Profile     |
+---------------------------------------+
```

---

## Prerequisites

- [Docker Desktop](https://www.docker.com/) (Docker Compose v2)
- [Node.js 18+](https://nodejs.org/)
- [Go 1.22+](https://golang.org/) *(only needed if running the server outside Docker or running Go tests)*
- A [Gemini API key](https://aistudio.google.com/)
- Google Cloud project with Gmail API enabled *(optional if using Gmail App Passwords)*

---

## Environment Setup

Copy `.env.example` to `.env` in the repository root and fill in your values. `docker-compose.yml` reads directly from this file:

```env
# Frontend
VITE_GOOGLE_CLIENT_ID=your-client-id.apps.googleusercontent.com
VITE_API_URL=http://localhost:8080

# PostgreSQL (Docker Compose)
POSTGRES_USER=emailauto
POSTGRES_PASSWORD=emailauto
POSTGRES_DB=emailauto
POSTGRES_PORT=5432

# Go Server
SERVER_PORT=8080
CORS_ALLOWED_ORIGINS=http://localhost:5173,http://127.0.0.1:5173
LOG_LEVEL=info
ENV=development
MIGRATE_ON_STARTUP=true

# Gemini LLM
GEMINI_API_KEY=your_gemini_api_key_here
GEMINI_MODEL=gemini-2.5-flash
GEMINI_TIMEOUT_SECONDS=90

# Google OAuth 2.0 & Token Encryption
GOOGLE_CLIENT_ID=your-client-id.apps.googleusercontent.com
GOOGLE_CLIENT_SECRET=your-google-client-secret
GOOGLE_REDIRECT_URL=http://localhost:8080/auth/callback
ENCRYPTION_KEY=replace-with-a-secure-32-byte-or-more-key-for-aes-gcm
FRONTEND_URL=http://localhost:5173
```

> If port `8080` is already in use, set `SERVER_PORT` and `VITE_API_URL` in `.env` to another port (e.g. `8081`) and re-run `npm run start:all`.

> **Linux firewall note:** If `ufw` drops incoming traffic by default, allow the Docker server container to reach the host worker once:
> ```bash
> sudo ufw allow in proto tcp from 172.16.0.0/12 to 172.17.0.1 port 3001 comment 'emailauto worker'
> ```

---

## Connecting Gmail Accounts

Go to **`/auto` → Settings & Profile → Gmail Accounts** and connect one or more accounts via either method:

1. **Google sign-in (OAuth 2.0):** Uses `GOOGLE_CLIENT_ID` / `GOOGLE_CLIENT_SECRET` (or per-account credentials). Grants `gmail.send`, `gmail.readonly`, and `userinfo.email`.
2. **App password:** Enter your Gmail address and a 16-character [Google App Password](https://myaccount.google.com/apppasswords) (requires 2-Step Verification). Uses SMTP to send and IMAP to track replies.

Credentials are encrypted at rest with `ENCRYPTION_KEY`. Changing that key requires reconnecting accounts.

---

## Useful Commands

### Docker & Stack Management

```bash
# Start everything at once (Docker services + host Playwright worker)
npm run start:all        # Windows
npm run start:linux      # Linux / macOS

# Rebuild and restart only the Go server after backend edits
docker compose up -d --build server

# Tail container logs
docker compose logs -f server web

# Stop Docker containers
docker compose down
```

### Manual Step-by-Step Startup

If you prefer starting pieces separately:

```bash
# 1. Start PostgreSQL, Go API, and Web UI in Docker
docker compose up -d --build

# 2. Start the Playwright worker on your host machine
cd worker
npm install
npm start
```

### Running Outside Docker (Optional)

```bash
# Go API server
cd server && go run cmd/api/main.go

# Vite dev server
npm install && npm run dev
```

### Tests & Verification

```bash
# Backend unit tests
cd server
go test ./...

# Worker tests
cd ../worker
npm test

# Frontend lint & production build
cd ..
npm run lint
npm run build
```

---

## License

MIT
