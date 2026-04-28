# Claude Code API Proxy — Plan

## Overview

An internal HTTP proxy that sits between company employees and the Anthropic API.
Employees point Claude Code at this server and authenticate with a company-issued token.
The proxy forwards requests to Anthropic using a single company API key.

---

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

---

## Data Model

### `users`
| Column | Type | Notes |
|---|---|---|
| id | UUID | primary key |
| name | TEXT | employee display name |
| email | TEXT | unique |
| token | TEXT | hashed Bearer token |
| daily_token_limit | INT | 0 = unlimited |
| is_active | BOOL | false = revoked |
| created_at | TIMESTAMPTZ | |

### `usage_logs`
| Column | Type | Notes |
|---|---|---|
| id | UUID | primary key |
| user_id | UUID | FK → users |
| model | TEXT | e.g. `claude-sonnet-4-6` |
| input_tokens | INT | |
| output_tokens | INT | |
| cost_usd | NUMERIC(10,6) | calculated at write time |
| endpoint | TEXT | e.g. `/v1/messages` |
| created_at | TIMESTAMPTZ | |

> Prompt and response content are **not** stored.

---

## API Surface

### Proxied (forwarded to Anthropic)
All requests under `/v1/*` are proxied transparently after auth + rate-limit checks.

Supported endpoints:
- `POST /v1/messages` — standard and streaming
- `POST /v1/messages/batches`
- `GET /v1/models`

### Admin (internal only, separate port or `/admin` prefix)
| Method | Path | Description |
|---|---|---|
| POST | `/admin/users` | Create user, returns plain token (shown once) |
| DELETE | `/admin/users/:id` | Revoke user (sets is_active=false) |
| PATCH | `/admin/users/:id` | Update limits or name |
| GET | `/admin/users` | List all users |
| GET | `/admin/usage` | Aggregate usage (filter by user, date range) |

---

## Key Decisions

| Decision | Choice | Reason |
|---|---|---|
| Language | Go | I/O-bound proxy, simple ops, fast compile |
| Auth | Static Bearer token per employee | Simple, no SSO dependency for MVP |
| Token storage | Hashed (bcrypt) in Postgres | Tokens are secrets |
| Rate limit unit | Input + output tokens per day | Aligns with Anthropic's billing unit |
| Content logging | Metadata only, no prompt/response | Privacy by default |
| Admin auth | Separate admin token via env var | Keeps MVP simple |
| Streaming | Pass-through SSE, parse chunks for token count | Must support Claude Code's streaming |

---

## Project Structure

```
.
├── cmd/
│   └── server/
│       └── main.go
├── internal/
│   ├── handler/        # HTTP layer only: decode → service → encode
│   │   ├── proxy.go
│   │   └── admin.go
│   ├── service/        # business logic: auth, rate limit, usage
│   │   ├── auth.go
│   │   └── usage.go
│   ├── repository/     # DB queries
│   │   ├── user.go
│   │   └── usage_log.go
│   ├── domain/         # structs only, no infra imports
│   │   ├── user.go
│   │   └── usage_log.go
│   └── config/
│       └── config.go
├── migrations/
│   ├── 20260428000001_create_users.up.sql
│   ├── 20260428000001_create_users.down.sql
│   ├── 20260428000002_create_usage_logs.up.sql
│   └── 20260428000002_create_usage_logs.down.sql
├── .env.example
├── Dockerfile
└── docker-compose.yml
```

---

## Milestones

### M1 — Working Proxy ✅
- [x] Project scaffold, config, DB connection
- [x] `users` and `usage_logs` migrations
- [x] Employee token auth middleware
- [x] Transparent proxy to Anthropic (`/v1/*`)
- [x] Streaming passthrough (SSE)
- [x] Parse response to extract token counts and write usage log

### M2 — Rate Limiting ✅
- [x] Daily token budget per user
- [x] Reject with `429` when over limit
- [x] Budget resets at midnight UTC

### M3 — Admin API ✅
- [x] Create / revoke / update user
- [x] List users
- [x] Usage report endpoint (by user, by date range)

### M4 — Ops Readiness ✅
- [x] Dockerfile + docker-compose (app + postgres)
- [x] Health check endpoint (`GET /health`)
- [x] Structured logging (request ID, user ID, latency)
- [x] `.env.example` with all required vars

### M5 — Hardening ✅
- [x] Migration runner on startup (embed migrations, auto-apply)
- [x] Graceful degradation: if usage log write fails, don't fail the request
- [x] Response latency logging (upstream round-trip time)
- [x] `/admin/usage/summary` view (total cost per user, not raw rows)

### M6 — Self-Service Visibility ✅

**Goal:** let employees see their own usage without going through an admin.
Reduces support load and gives users feedback on their own consumption.

- [x] `GET /me/usage` — authenticated with employee token, returns today's usage
  - input/output tokens used today, daily limit, % consumed, estimated cost
- [x] `GET /me/usage/history?days=7` — daily breakdown for last N days
- [x] `GET /me` — current user info (name, email, daily limit)
- [x] Add `X-Proxy-Request-Id` header on all proxy responses for support tickets
- [x] Lightweight HTML page at `/me` rendering the same data (no JS framework, just `html/template`)

**Out of scope (kept for later milestones):**
- SSO / OAuth (M7)
- Per-team / department quotas (M8)
- Real-time usage alerts (M9)

---

## Environment Variables

```bash
# .env.example
SERVER_PORT=8080
ADMIN_PORT=8081
ADMIN_TOKEN=changeme

ANTHROPIC_API_KEY=your-anthropic-key-here
ANTHROPIC_BASE_URL=https://api.anthropic.com

DATABASE_URL=postgres://user:pass@localhost:5432/ccproxy?sslmode=disable
```

---

## Employee Setup

```bash
# ~/.bashrc or ~/.zshrc
export ANTHROPIC_BASE_URL=https://proxy.company.com
export ANTHROPIC_API_KEY=<company-issued-token>
```

Or in Claude Code settings — no other changes needed.

---

## Out of Scope (Post-MVP)

- Web UI for usage dashboards
- Per-team / department quotas
- SSO / OAuth integration
- Prompt/response content logging (opt-in later)
- Multi-provider support
- Request caching
