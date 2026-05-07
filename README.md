# Claude Code API Proxy

An internal HTTP proxy that sits between company employees and the Anthropic API. Employees authenticate with company-issued tokens, and the proxy forwards requests to Anthropic using a single company API key with rate limiting and usage tracking.

## Features

- **Token-based authentication** — each employee gets a unique Bearer token
- **Rate limiting** — daily token budget per user (input + output tokens)
- **Usage tracking** — logs tokens, costs, and request counts (no prompt/response content stored)
- **Admin API** — create/revoke users, view usage reports
- **Self-service visibility** — employees can check their own usage via `/me` endpoints
- **Streaming support** — full SSE passthrough for Claude Code streaming

## Quick Start

### Using Docker Compose (recommended)

```bash
cp .env.example .env
# Edit .env with your Anthropic API key and admin token
docker-compose up -d
```

The proxy will be available at `http://localhost:8080` and the admin API at `http://localhost:8081`.

### Local Development

```bash
# Install dependencies
go mod download

# Set up PostgreSQL (using Docker or existing instance)
docker run -d --name ccproxy-db \
  -e POSTGRES_USER=ccproxy \
  -e POSTGRES_PASSWORD=ccproxy \
  -e POSTGRES_DB=ccproxy \
  -p 5432:5432 \
  postgres:16-alpine

# Configure environment
cp .env.example .env
# Edit .env with your settings

# Run the server
go run cmd/server/main.go
```

## Configuration

Required environment variables (see `.env.example`):

```bash
SERVER_PORT=8080              # Proxy server port
ADMIN_PORT=8081               # Admin API port
ADMIN_TOKEN=changeme          # Token for admin API access

ANTHROPIC_API_KEY=sk-...      # Your Anthropic API key
ANTHROPIC_BASE_URL=https://api.anthropic.com

DATABASE_URL=postgres://ccproxy:ccproxy@localhost:5432/ccproxy?sslmode=disable
DB_SCHEMA=public              # PostgreSQL schema
```

## API Endpoints

### Proxy (forwarded to Anthropic)

All requests under `/v1/*` are proxied after auth and rate-limit checks:

- `POST /v1/messages` — standard and streaming
- `POST /v1/messages/batches`
- `GET /v1/models`

**Authentication:** Use your company-issued token as `Authorization: Bearer <token>` header.

### Admin API (port 8081)

All admin endpoints require `Authorization: Bearer <ADMIN_TOKEN>`.

| Method | Path | Description |
|--------|------|-------------|
| POST | `/admin/users` | Create user (returns plain token, shown once) |
| GET | `/admin/users` | List all users |
| DELETE | `/admin/users/:id` | Revoke user (sets `is_active=false`) |
| PATCH | `/admin/users/:id` | Update name or daily token limit |
| GET | `/admin/usage` | Query usage logs (filter by `user_id`, `start`, `end`) |
| GET | `/admin/usage/summary` | Usage summary per user (tokens, cost, request count) |

### Self-Service (port 8080)

Employees can check their own usage using their assigned token:

| Method | Path | Description |
|--------|------|-------------|
| GET | `/me` | Current user info (name, email, daily limit) |
| GET | `/me/usage` | Today's usage (tokens used, % of limit, cost) |
| GET | `/me/usage/history?days=7` | Daily breakdown for last N days (1-90) |

Visit `/me` in a browser for a simple HTML dashboard.

## Employee Setup

Employees configure Claude Code to point at the proxy:

```bash
# In ~/.bashrc or ~/.zshrc
export ANTHROPIC_BASE_URL=https://proxy.company.com
export ANTHROPIC_API_KEY=<company-issued-token>
```

Or configure in Claude Code settings — no other changes needed.

## Project Structure

```
.
├── cmd/server/main.go          # Application entry point
├── internal/
│   ├── handler/                # HTTP handlers (proxy, admin, me)
│   ├── service/                # Business logic (auth, usage)
│   ├── repository/             # Database queries
│   ├── domain/                 # Data structures (no infra imports)
│   ├── config/                 # Configuration loading
│   └── database/               # Migration runner (embedded migrations)
├── docs/                       # Design docs (PLAN.md)
├── .env.example                # Configuration template
├── Dockerfile                  # Container image
└── docker-compose.yml          # Local development setup
```

## Development

- **Go version:** 1.25.0
- **Database migrations:** Embedded in `internal/database/migrations/`, auto-run on startup
- **Layer separation:** Handlers → Services → Repositories (no direct repo calls from handlers)
- **Logging:** Structured with `log/slog`, includes request ID for tracing

## Architecture

```
Employee (Claude Code)
        │
        │  Bearer <employee-token>
        ▼
┌───────────────────┐
│   Proxy Server    │
│                   │
│  1. Auth          │  ← validate employee token
│  2. Rate Limit    │  ← check daily token budget
│  3. Forward       │  ← swap to Anthropic API key, proxy request
│  4. Log Usage     │  ← record tokens used, cost
└───────────────────┘
        │
        │  Bearer <anthropic-api-key>
        ▼
  api.anthropic.com
```

## License

Internal use only.
