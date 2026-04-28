# Claude Code API Proxy — MVP Brainstorm

## Problem Statement

Employees need access to Claude Code without managing individual Anthropic API keys.
The company needs centralized control over cost, usage, and access.

---

## Core Value Proposition

| Without Proxy | With Proxy |
|---|---|
| Each employee manages their own API key | One company API key, centrally managed |
| No visibility into spend per user | Full cost attribution per user/team |
| No way to revoke access per employee | Instant access control |
| No audit trail | Full request/response logging |

---

## MVP Feature Set

### 1. Authentication
- Employees authenticate with a company-issued token (not the Anthropic key)
- Token issued per employee (can be revoked individually)
- Simple approach: static tokens or integrate with existing SSO (e.g., Google OAuth, LDAP)

### 2. Request Proxying
- Transparent proxy — Claude Code points to your server instead of `api.anthropic.com`
- Forward all requests to Anthropic with the company's API key
- Support all Claude Code endpoints (Messages, Streaming, Files, Batches)

### 3. Usage Tracking
- Log per-user token usage (input + output tokens)
- Track cost per user/request (based on Anthropic's pricing)
- Store: `user_id`, `model`, `input_tokens`, `output_tokens`, `cost_usd`, `timestamp`

### 4. Rate Limiting
- Per-user rate limit (e.g., max tokens/day or requests/minute)
- Return `429 Too Many Requests` when exceeded
- Configurable limits per user or globally

### 5. Audit Logging
- Log every request: who, when, which model, token count
- Compliance and security requirement
- **Do NOT log prompt/response content** by default (privacy concern)

### 6. User Management (Admin)
- Simple admin endpoints: create user, revoke token, set limits
- No fancy UI needed for MVP — API or config-file based is fine

---

## Out of Scope for MVP

- Per-team/department quotas
- Cost chargeback / billing dashboard
- Web UI for users to see their own usage
- Prompt filtering or content moderation
- Multi-provider support (OpenAI, Gemini, etc.)
- Request caching

---

## MVP Tech Stack (Suggestion)

- **Language:** Go (fast, low overhead for a proxy)
- **Auth:** Bearer token per employee, stored in DB
- **Storage:** PostgreSQL — usage logs + user table
- **Infra:** Single binary, deploy as a Docker container

---

## Employee Setup (UX)

Employees configure Claude Code with two settings:

```bash
# In ~/.claude/settings.json or via env vars
ANTHROPIC_BASE_URL=https://proxy.company.com
ANTHROPIC_API_KEY=<employee-token>  # company-issued, not Anthropic key
```

That's it — Claude Code works as normal, proxy handles the rest.

---

## Key Questions to Resolve Before Building

1. **Auth method** — static tokens vs SSO integration?
2. **Content logging** — log prompt/response content or just metadata?
3. **Rate limit unit** — tokens/day, requests/minute, or cost/month?
4. **Who manages users** — self-service or IT admin only?
5. **Compliance requirements** — does audit log need to be immutable?
