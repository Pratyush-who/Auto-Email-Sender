#!/usr/bin/env bash
# Linux/macOS counterpart of start.ps1: start postgres, server and web in Docker,
# then run the Playwright Chrome worker on the host (it needs a visible browser).
set -euo pipefail
cd "$(dirname "$0")"

if [[ ! -f .env ]]; then
  echo "Missing .env. Copy .env.example to .env and fill it in first." >&2
  exit 1
fi

# Create the shared uploads folder as the current user before Docker does,
# otherwise Docker creates it as root and the worker cannot write .hire_token.
mkdir -p server/uploads

echo "Starting Docker services (postgres, server, web)..."
docker compose up -d --build

# Stop a stale worker on port 3001 so startup never fails with EADDRINUSE.
WORKER_PORT="${WORKER_PORT:-3001}"
pid=$(ss -ltnpH "sport = :$WORKER_PORT" 2>/dev/null | grep -oP 'pid=\K[0-9]+' | head -1 || true)
if [[ -n "$pid" ]]; then
  echo "Stopping existing worker on port $WORKER_PORT (PID $pid)..."
  kill $pid || true
  sleep 1
fi

api_port=$(grep -E '^SERVER_PORT=' .env | cut -d= -f2 || true)
echo "Docker services are up. Web UI: http://localhost:5173/auto | API: http://localhost:${api_port:-8080}"
echo "Starting Playwright Chrome worker on http://localhost:$WORKER_PORT ..."
cd worker
[[ -d node_modules ]] || npm install
exec npm start
