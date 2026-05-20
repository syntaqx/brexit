# Brexit

Brexit is a prototype corporate financial platform. Think corporate cards,
bill pay, expense management, business banking, and accounting sync, all
wired end-to-end against real vendor sandboxes (Lithic, Increase, Plaid,
Persona, Mindee, QuickBooks Online). On top of that sits the stuff
spend platforms actually compete on: an in-house fraud engine, merchant
enrichment, credit underwriting, a policy engine in the auth hot path,
rewards as a ledger currency, and a double-entry ledger we own outright.

Brexit is **not a real fintech**. There's no sponsor bank, no money
transmitter license, and no real money moving. It exists as an
architectural artifact: a working demonstration of how this kind of
platform should be built, with a playground anyone can poke at.

> **A note on the monorepo.** Everything ships in one repo for the sake
> of the prototype: the Go backend, the two Next.js apps, and the
> seeded data. In a real build I would split these into separate
> services with a published SDK in the middle (the OpenAPI spec at
> [openapi/openapi.yaml](./openapi/openapi.yaml) is the source of
> truth and an SDK can be generated from it; no SDK is published
> today), and the capability adapters would each get their own
> deployable surface so they could scale independently. The local
> adapters here are real and exercised end-to-end; the sandbox and
> production adapters are scaffolded against the actual vendor SDKs
> but are neither tested nor intended to be enabled from this repo.
> Architecturally they slot in the moment a sponsor-bank-blessed
> environment exists. See the
> [go-live section of the marketing page](https://brexit.dev/#go-live)
> for the realistic path.

If you're here to read code, the things worth your time:

- This README is the architecture narrative.
- [AGENTS.md](./AGENTS.md) is the short working-notes file for whoever
  is editing the repo (human or AI): conventions, gotchas, where
  things live.
- [TODO.md](./TODO.md) is the gap list of what a real Brex-class
  platform would have that this prototype doesn't.
- [docs/capability-states.md](./docs/capability-states.md) is the
  LIVE / WIRED / STUB matrix per capability.
- The live playground is at [app.brexit.dev](https://app.brexit.dev).
  Demo credentials live at
  [brexit.dev/playground](https://brexit.dev/playground).

## What's worth looking at

**Capability-port architecture.** Every external dependency sits behind
a domain-shaped Go interface. Each capability has independently
selectable adapters at three tiers (local, sandbox, production), chosen
per-capability per-customer at runtime. The exact same domain code
runs against a fully-simulated local Postgres stack or against real
Lithic, Plaid, Persona, and Increase sandboxes. No `if env == "prod"`
branches anywhere.

**Authorization hot path.** The synchronous card-auth decision pipeline
runs on every transaction with a sub-100ms p99 budget. Multi-region
webhook receivers, an in-process LRU as the L1 cache (`internal/adapters/cards/cached`),
velocity counters in Postgres (sized for the prototype; the auth path
is written so the velocity store and L2 cache can swap to Redis
without touching the hot path; `internal/platform/cache` no-ops
cleanly when `REDIS_URL` is unset), and single-writer-per-account
ledger semantics via `SELECT FOR UPDATE` so concurrent holds against
the same account can't double-spend. Demonstrated against real Lithic
sandbox webhooks.

**In-house engines.** The pieces you can't buy off the shelf at the
quality enterprise spend platforms need: fraud scoring with
explainable feature weights, merchant enrichment with an
operator-in-the-loop training loop, credit underwriting that reads
real Plaid data, a policy engine evaluated inside the hot path
(rules-as-data), and rewards modeled as a ledger currency (`BXP`) so
the same invariants and audit story cover points too.

**Double-entry ledger.** In-house, multi-tenant, multi-entity,
property-tested with `pgregory.net/rapid`. Vendor sub-ledgers (Lithic,
Increase) reconcile against ours as authoritative.

**Sudo, the operator + CRM console.** A real CRM, not a debug page.
Two modes (Ops queues + CRM records) sharing the customer profile as
the bridge. It's what enterprise spend platforms typically buy
Salesforce for, owned in-house.

## Repository layout

One repository, one Go module, multiple binaries, two Next.js apps.

```
brexit/
├── cmd/
│   ├── api/                    HTTP API (api.brexit.dev)
│   ├── webhooks/               vendor webhook receiver (webhooks.brexit.dev)
│   ├── worker/                 River-on-Postgres consumer (no HTTP surface)
│   ├── migrate/                schema migration runner
│   └── dump-openapi/           regenerates openapi/openapi.yaml
├── internal/
│   ├── ports/<capability>/     domain-shaped interfaces
│   ├── adapters/<capability>/  {local, <vendor>}/ implementations
│   ├── domain/                 ledger, auth_engine, fraud, etc.
│   ├── platform/               db, cache, config, ids, adapterrouter, ...
│   ├── api/                    Huma v2 handlers
│   └── migrations/sql/         golang-migrate up/down pairs
├── apps/
│   ├── web/                    brexit.dev + app.brexit.dev + /docs
│   └── sudo/                   sudo.brexit.dev
├── scripts/seed/               idempotent demo-data fixture
├── openapi/                    spec dumped from Huma handlers (source of truth; SDK generation is a roadmap item, not in the repo today)
└── docs/                       running state + ADRs
```

The repo deploys to two places: backend Go binaries to Fly.io (three
apps sharing one Docker image) and front-ends to Vercel (two
projects). Workflows currently use River on Postgres; the
Temporal-backed adapter is a documented stub
([internal/adapters/workflows/temporal/doc.go](internal/adapters/workflows/temporal/doc.go))
that gets re-introduced when a workflow materially justifies the
additional operational surface.

## Running it locally

You need Docker, Go 1.26, and pnpm. No vendor credentials are required
for local development. The local adapters are full Postgres-backed
simulations of vendor behavior, not in-memory stubs, so state persists
across restarts and the full webhook code path is exercised.

```bash
git clone https://github.com/syntaqx/brexit
cd brexit
make dev    # docker compose: postgres + migrations (auto-creates .env from .env.example)
make seed   # idempotent demo data (5 customer scenarios, 50+ merchants)
make run    # cmd/api on :8080
```

`make dev` writes a local `.env` from `.env.example` on first run if you
don't already have one. The example is the local-dev default: no
credentials, all capabilities pinned to their local adapter, pointed at
the Docker Compose Postgres. Edit it freely; it's gitignored.

For the full fan-out (api + webhooks + worker + both Next.js apps in
one terminal):

```bash
make play   # Ctrl-C stops everything; `make stop` cleans up orphans
```

Then:

- API docs and the OpenAPI spec are served by the API itself at
  http://localhost:8080/docs and http://localhost:8080/openapi.yaml.
- Front-ends run separately:

```bash
pnpm -C apps/web  dev      # http://localhost:3000
pnpm -C apps/sudo dev      # http://localhost:3001
```

Local URL conventions match what production does *minus* the host
split. Both deploy targets are unified into a single Next.js project
at `apps/web/`:

- `localhost:3000/` → apex marketing pages.
- `localhost:3000/app/sign-in`, `/app/dashboard`, `/app/docs/...` →
  customer product. In production these live at `app.brexit.dev/...`
  without the `/app` prefix; the `proxy.ts` rewrite hides the prefix
  on the product host.
- `localhost:3001/` → sudo operator console (separate app, separate
  Vercel project, separate auth cookie scope).

To try a real vendor sandbox instead of the local adapter for one
capability, create a `.env.local` (gitignored, takes precedence over
`.env`), set the credentials for that vendor, and flip the
`BREXIT_<CAPABILITY>` selector. For example, to issue real Lithic
sandbox cards:

```bash
# .env.local
LITHIC_SANDBOX_API_KEY=...
BREXIT_CARDS=lithic-sandbox
```

Every capability is independently selectable. There is no global
"environment" knob. Resolution order is per-customer DB override →
`BREXIT_<CAPABILITY>` env var → opt-in `BREXIT_DEFAULT_ADAPTER`
fallback (typically `local` for first deploys and demos). With nothing
configured for a capability the process panics at startup naming the
missing env var. There is no implicit fallback.

## Useful Make targets

```
make dev                start docker stack + migrate
make seed               seed demo data (idempotent, safe to re-run)
make run                run cmd/api
make run-webhooks       run cmd/webhooks
make run-worker         run cmd/worker
make build              build every binary into ./bin
make test               go test -race -count=1
make generate           regenerate openapi.yaml from Huma handlers
make migrate            apply pending migrations against the local DB
make migrate-new NAME=  scaffold the next migration pair
make fly-bootstrap      create the three Fly apps (one-time, idempotent)
make fly-deploy-all     deploy every Fly app sequentially
make fly-migrate        run pending migrations against brexit-api over SSH
make fly-seed           seed (or re-seed) production via brexit-api over SSH
```

`make help` lists everything with descriptions.

## Production deploy

The backend deploys to Fly.io as three apps that share one Docker
image built by the repo-root `Dockerfile`. Each `cmd/<bin>/fly.toml`
just picks a different entrypoint out of `/usr/local/bin/`.

| App | Entrypoint | Notes |
|---|---|---|
| `brexit-api` | `/usr/local/bin/api` | Migrations run via `release_command = /usr/local/bin/migrate` before any new VM takes traffic. Failed migrations abort the rollout. The seed binary also ships in the image so `make fly-seed` can re-seed without redeploying. |
| `brexit-webhooks` | `/usr/local/bin/webhooks` | Vendor webhook receiver. Designed to be multi-region (currently `iad`; add `sjc` once healthy). |
| `brexit-worker` | `/usr/local/bin/worker` | River-on-Postgres consumer for durable jobs, scheduled timers, and event fan-out. No HTTP surface. |

Push to `main` triggers
[`.github/workflows/deploy.yml`](./.github/workflows/deploy.yml), which
runs `flyctl deploy` for every app in parallel. One-time setup:

```bash
flyctl auth login
make fly-bootstrap                                      # create the three apps
flyctl secrets set --app brexit-api DATABASE_URL=... REDIS_URL=...
# repeat per app.
```

Then add `FLY_API_TOKEN` (from `flyctl auth token`) as a GitHub repo
secret and push. CI is in
[`.github/workflows/ci.yml`](./.github/workflows/ci.yml): build, vet,
tests, an OpenAPI drift check, and a Docker build smoke test on every
PR.

To seed (or reset and re-seed) the production database:

```bash
make fly-seed           # idempotent; safe to re-run anytime
```

The seed prints a credentials block on success. The demo accounts
referenced from [brexit.dev/playground](https://brexit.dev/playground).

The front-ends deploy to Vercel as two projects: `apps/web/` with both
`brexit.dev` and `app.brexit.dev` attached (one project, host-aware
routing via `proxy.ts`), and `apps/sudo/` at `sudo.brexit.dev` gated
by Cloudflare Access in production.

## What this is, what it isn't

What this is:

1. A working architecture you can read top-to-bottom.
2. A real codebase you can `make dev && make run` and have a functional
   simulated spend platform inside a minute, no credentials required.
3. A playground hosted at `app.brexit.dev` that lets anyone exercise
   the customer surfaces against real vendor sandboxes.

What this isn't, and what would be required to make it real, is laid
out on the marketing page under
[Going live for real](https://brexit.dev/#go-live). Short version:
a real fintech is years of regulatory, capital, and compliance work on
top of the engineering. Brexit doesn't have any of that and isn't
pursuing it. The engineering, however, is built like it might.

## Honest gap list

The capability matrix in
[docs/capability-states.md](./docs/capability-states.md) is the
authoritative LIVE / WIRED / STUB view per capability. Above that,
there are claims about Brexit's *shape* that need their own caveats:

- **The auth-path latency claim** (sub-100ms p99) is a design target,
  not a measured number. There are no benchmarks or load tests in the
  repo. The hot path is structured for it (single-writer per account,
  in-process LRU L1, swappable L2, velocity in Postgres), but nobody
  has run it under load.
- **The vendor sandbox adapters compile and follow each vendor's API
  shape**, but only the `local` tier is exercised end-to-end in CI.
  Lithic / Increase / Plaid / Persona / Mindee / QuickBooks sandbox
  adapters are wired far enough to be credible, not far enough to be
  trusted unattended.
- **The ledger is USD-only today.** Currency fields exist on the schema
  and the money type carries ISO-4217, but the FX path and
  multi-currency invariants haven't been written.
- **Card controls beyond velocity caps are not implemented.** No MCC
  blocks, no merchant allow/deny lists, no time-of-day or geo-fencing.
  The policy engine is the substrate; the rules library on top of it
  is small.
- **Budgets are queryable but not enforced in the auth path.** The
  budgets domain is built and surfaced over HTTP; the policy engine
  has a hook to read budget state that nothing calls yet.
- **Email-to-bill ingestion isn't wired** (Cloudflare Email Routing is
  a TODO). Bills come from upload or API.
- **Receipt-to-transaction auto-match isn't built.** OCR runs and
  expenses link manually.
- **Disputes is config-only** (a `disputes` capability key exists; no
  port, no domain, no UI).
- **Continuous re-underwriting isn't wired.** A decision is produced
  once at onboarding; nothing re-evaluates against fresh bank data.
- **Outbound webhooks to customers are not implemented.** Inbound
  vendor webhooks verify and process; outbound delivery is a roadmap
  item.
- **Customer-facing audit export doesn't exist** (the operator-side
  audit query is live).
- **An SDK isn't published.** `openapi/openapi.yaml` is generated from
  the Huma handlers and is the source of truth; the npm package
  referenced in earlier drafts of this README does not exist yet.
- **Operator-console UI gaps**: a per-customer adapter switcher, an
  operators CRUD surface, a global audit log viewer, and an
  applications-detail page are all backed by API but not by UI.

If you find a claim in this repo (marketing page, README, capability
matrix, an ADR, a docstring) that overpromises beyond this list,
that's a bug. Open an issue or fix it inline.

## License

MIT. See [LICENSE](./LICENSE).
