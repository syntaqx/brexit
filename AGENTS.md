# AGENTS.md

Working notes for whoever is editing this repo (human or AI agent).
This file is intentionally short. The architectural narrative lives in
the [README](./README.md); the current LIVE/WIRED/STUB matrix lives in
[`docs/capability-states.md`](./docs/capability-states.md); the running
list of things a real Brex-class product would have but we don't is in
[`TODO.md`](./TODO.md).

If you're an AI assistant: read the three files above before touching
anything substantive, then come back here.

## What this repo is

A portfolio-grade Brex clone. Cards + banking + bill pay + expenses +
rewards + an in-house ledger and authorization engine, sitting behind
a capability-port architecture so every vendor lives in one place and
can be swapped per-customer at runtime. Two Next.js front-ends:
`apps/web` (customer) and `apps/sudo` (operator). The deployment
topology targets `brexit.dev` (marketing + product) and
`sudo.brexit.dev` (operator), but there is no public deployment running
today — it runs locally.

It is **not** a fintech product. No real money, no sponsor bank, no
regulated activity. The path to becoming one is laid out in the
marketing copy under "Going live for real" (`apps/web`).

## Where to look

| You want to…                                       | Read                                                   |
|----------------------------------------------------|--------------------------------------------------------|
| Understand the architecture                        | [README.md](./README.md)                               |
| See what's actually built vs. stubbed              | [docs/capability-states.md](./docs/capability-states.md) |
| See what's missing for a real Brex-class platform  | [TODO.md](./TODO.md)                                   |
| Reason about a design decision                     | [docs/decisions/](./docs/decisions/)                   |
| Run things locally                                 | `make help`                                            |
| Contribute or report a security issue              | [CONTRIBUTING.md](./CONTRIBUTING.md), [SECURITY.md](./SECURITY.md) |

## Code layout, at a glance

```
cmd/                  binaries: api, webhooks, worker (River), temporal-worker (stub), migrate, dump-openapi, seed
internal/
  api/                Huma v2 HTTP handlers, organised by domain (cards.go, ledger.go, accounting.go, ...)
  domain/             business logic: ledger, auth_engine, approvals, rewards, crm, cases, fraud, ...
  ports/              capability interfaces, one folder per capability (cards, banking, bank_linking, ...)
  adapters/           implementations of those interfaces (local + sandbox/production vendor adapters)
  platform/           cross-cutting: ids, money, clock, config, db, logging, authn, tenancy, velocity, ...
  migrations/         golang-migrate SQL files, embedded
apps/
  web/                Next.js 16 customer app (port 3000 local; brexit.dev + app.brexit.dev prod)
  sudo/               Next.js 16 operator app (port 3001 local; sudo.brexit.dev prod)
openapi/openapi.yaml  generated from Huma operations, diff-checked in CI
```

## Conventions

### Backend (Go)

- **One capability = one port + at least a `local` adapter + optionally a sandbox/production vendor adapter.** Never call a vendor SDK from `internal/domain/`; always go through the port. New capability? Add `internal/ports/<cap>/`, `internal/adapters/<cap>/local/`, register in `internal/adapters/<cap>/registry.go`, and update `docs/capability-states.md`.
- **Tenancy is non-optional.** Every customer-facing handler resolves the principal via `tenancy.ResolveCustomer` / `ResolveEntity` (`internal/platform/tenancy`). Operator handlers gate on `requireOperator` and audit explicitly. Operator + `CustomerScope` tokens (impersonation) synthesize a synthetic owner-membership in `authn.hydrateOperator`, so the same handler code works for both while audit attribution stays on the operator.
- **Money lives in `internal/platform/money`.** Minor units + ISO currency. Don't use `int64` for amounts directly.
- **IDs lives in `internal/platform/ids`.** Prefixed typed IDs. Don't `string(...)` IDs into other ID types.
- **Writes from operator surfaces append an `audit_events` row** via `internal/domain/audit.Store`. If a handler mutates state on behalf of a customer and was triggered by an operator (impersonation, override, manual action), it must audit.
- **Background work is River** (`internal/adapters/workflows/postgres`). Enqueue from a handler, run in `cmd/worker`. Don't introduce a second job system.
- **HTTP is Huma v2.** Typed request/response structs; OpenAPI is the output, not the source.
- **Logs are slog.** Pull the logger from `logging.FromContext(ctx)`. Don't `log.Printf`.
- **Tests:** prefer table-driven; the ledger has property tests via `pgregory.net/rapid`; the auth engine has scenario tests. New domain → at least one happy-path test per public function.

### Frontend (Next.js)

- **Two apps, never one.** `apps/web` is host-aware via `apps/web/proxy.ts` (apex = marketing, `app.brexit.dev` = product, `/docs` = arch docs). `apps/sudo` is its own app at port 3001.
- **Cookies are host-scoped and named per surface.** `brexit_token` for customer, `brexit_sudo_token` for sudo, `brexit_imp` (localStorage) for impersonation state. They never share.
- **API calls go through `apiFetch` in each app's `lib/api.ts`.** It injects the bearer + tenancy headers automatically.
- **Sudo is monospace + dark; web is system font + light-default.** Don't mix the design languages.
- **All authed routes live under `(authed)/`** so the layout can bootstrap `/v1/dashboard` (web) or `/v1/me` + `/v1/me/summary` (sudo) before unblocking children.

## Things to not do

- Don't add a second message bus. River + Postgres handles it.
- Don't introduce Redis without wiring it; `internal/platform/cache` is intentionally a noop until there's a reason. The auth path is designed to take a real implementation later without changing call sites.
- Don't bypass `authn` middleware on a new route. If you're adding a public route, add it to `openPaths` in `internal/api/httpapi.go` deliberately.
- Don't add real-money code paths. This stays a prototype.
- Don't commit secrets. `.env.local` is gitignored; everything else loads from process env at boot.
- Don't write a migration that doesn't have a corresponding `.down.sql` even if it's just a one-liner.
- Don't add a feature without a matching row in `docs/capability-states.md`.

## Running it locally

```bash
make dev    # docker compose up postgres
make seed   # apply migrations + load fixtures
make run    # api (8080) + webhooks (8081) + worker + web (3000) + sudo (3001)
make stop   # stop everything that make run started
make help   # see everything
```

Sign in at `http://localhost:3000/app/sign-in` (customer) or
`http://localhost:3001/sign-in` (sudo) with any seeded persona shown
on the page. No password.

## When you change things

- Update `docs/capability-states.md` if a capability moved between
  states.
- Update `TODO.md` if you closed a gap or noticed a new one.
- Don't add new entries to a chronological build diary; we don't
  keep one anymore. Use commit messages.
- If you're an AI and the user asked you to commit, propose the
  commit message; don't push without confirmation. Don't `git add -A`
  without reading the diff.

## What this file is not

- It is not the architecture spec. That's the README.
- It is not the to-do list. That's `TODO.md`.
- It is not the current-state matrix. That's `docs/capability-states.md`.
- It is not a chronological log of what was built when. That's
  intentionally gone. `git log` is the log.
