# Capability States

Single source of truth for the LIVE / WIRED / STUB+UI / STUB / DEFERRED
matrix per capability. Update this when a capability transitions.

Legend:

- **LIVE** - port + local adapter + real adapter, exercised end-to-end.
- **WIRED** - port + working local adapter; real adapter documented, not
  yet contracted.
- **STUB+UI** - port + minimal local adapter, surface present in product.
- **STUB** - port + minimal local adapter, no UI surface yet.
- **DEFERRED** - no port; documented in spec only.
- **NOT STARTED** - listed in spec but no code yet.

## Core platform

| Capability        | State       | Where                                          | Notes |
|-------------------|-------------|------------------------------------------------|-------|
| ids               | LIVE        | `internal/platform/ids`                        | Prefixed typed IDs + tests. |
| money             | LIVE        | `internal/platform/money`                      | Minor units + currency, BXP supported. |
| clock             | LIVE        | `internal/platform/clock`                      | System + Fake. |
| config            | LIVE        | `internal/platform/config`                     | `.env.local` over `.env` over process env. |
| db pool           | LIVE        | `internal/platform/db`                         | pgx defaults. |
| logging           | LIVE        | `internal/platform/logging`                    | slog. |
| adapter router    | LIVE        | `internal/platform/adapterrouter`              | Cards wired; new caps add a `Registries` field. |
| authn             | LIVE        | `internal/platform/authn`                      | Bearer tokens, SHA-256-hashed in `api_tokens` (migration 0008). Principal hydrates memberships + entity_access for users, roles for operators. Token may be customer-scoped. `GenerateToken` + `HashToken` exposed for issuance flows. |
| tenancy           | LIVE        | `internal/platform/tenancy`                    | Middleware extracts bearer, populates Principal + Scope on context (resolves `X-Brexit-Customer` / `X-Brexit-Entity`). `ResolveCustomer`, `ResolveEntity`, `AccessibleEntities` helpers encode the §5.3 rules (owner/admin implicit-admin on every entity). Operator principals bypass scoping; handlers audit explicitly. |
| HTTP API          | LIVE (thin) | `internal/api`                                 | Health + `/v1/me` + cards CRUD + ledger balance + admin simulate-auth via Huma v2. Auth middleware mounted; `/health`, `/openapi.*`, and `/v1/admin/local/*` bypass. |
| ledger            | LIVE        | `internal/domain/ledger`                       | Double-entry, multi-entity, materialized balances, holds with FOR UPDATE serialization. `PostTransaction`, `PlaceHold`, `ClearHold`, `VoidHold`, `GetBalance` all live; property-tested with `pgregory.net/rapid`. Per-account `credit_limit` still TODO. |
| auth hot path     | WIRED       | `internal/domain/auth_engine`                  | Sync decision pipeline live: card resolve → status/funding/currency checks → fraud scorer → policy → **velocity (count/amount caps, Postgres-backed via `velocity_events`)** → ledger `PlaceHold`. Velocity violations hard-decline with `velocity_exceeded`. Lithic-shaped webhook handler in `cmd/webhooks` wires `velocity.NewPostgres` with caps {20/min count, $50k/24h amount}. **L1 in-process card-metadata cache LIVE** (`internal/adapters/cards/cached`, 60s TTL, singleflight-collapsed concurrent misses). **Compiled-policy L1 cache LIVE** (`internal/adapters/policy/local` with 60s TTL, invalidated on writes). **DecisionRecorder LIVE**: every Authorize call fans a row into `auth_decisions` (background goroutine, never blocks the hot path) feeding the fraud queue at `/v1/fraud/decisions`. **Latency caveat:** the sub-100ms p99 budget is a design target. No benchmarks or load tests live in the repo; nobody has measured the path under contention. |

## Money movement

| Capability        | State        | Notes |
|-------------------|--------------|-------|
| cards             | WIRED        | Local adapter + Lithic sandbox/production adapter. Brexit IDs stashed in Lithic per-card metadata so no separate mapping table is needed. Webhook signature verification live (HMAC-SHA256 + constant-time compare). |
| banking           | WIRED        | Local adapter handles open + transfer (≤$25k auto-settle). Increase sandbox/production adapter now full: OpenAccount, GetAccount, ListAccounts, InitiateTransfer, GetTransfer, ListTransfers all real, backed by the `vendor_id_map` table (capability=`banking` + `banking_transfer`). Webhook handler signs against `INCREASE_WEBHOOK_SECRET` (Stripe-style `t=,v1=` HMAC). |
| bank_linking      | WIRED        | Local adapter seeds 60d of plausible transactions on ExchangePublicToken. Plaid sandbox/production adapter now full: ExchangePublicToken, GetLink, ListLinks, RefreshBalance, Unlink, ListTransactions all real, backed by `vendor_id_map` (capability=`bank_linking`) with `access_token` + `item_id` stored in metadata. Webhook handler gates on `Plaid-Verification` presence (JWKS verify TODO). |

## Identity & risk

| Capability             | State       |
|------------------------|-------------|
| identity.individual    | WIRED       | Local adapter with deterministic heuristics + Persona sandbox/production adapter for Start/Get inquiry. Webhook ingestion (production happy path) not yet implemented. |
| identity.business      | WIRED (local only) | Local adapter only; Middesk is the planned real vendor. |
| identity.watchlist     | WIRED (local only) | Local adapter screens by name keyword + high-risk country list. ComplyAdvantage is the planned real vendor. |
| fraud.scorer           | WIRED (local only) | In-house port + minimal local scorer; wired into hot path. **Fraud queue HTTP LIVE**: `/v1/fraud/decisions` (filterable) + `/v1/fraud/decisions/{id}` + `/v1/fraud/decisions/{id}/review` (operator-only, audited) reads from `auth_decisions`. |
| underwriting.credit    | WIRED        | In-house `internal/domain/underwriting` engine implements §12.4 formula (min(avg·0.5, monthly_inflows, runway·burn·0.1) · industry · stage, floor $1k, cap $50k). Tiered A/B/C/D/decline output with reasoning string persisted to `underwriting_decisions`. HTTP at `/v1/underwriting/decisions`. |

## Product engines

| Capability   | State       |
|--------------|-------------|
| policy       | WIRED (local only) | `internal/domain/auth_engine` evaluates compiled rules in the hot path with L1 caching. Today the rules library is small (status / funding / currency / velocity primitives). **MCC blocks, merchant allow/deny lists, time-of-day windows, and geo-fencing are not implemented.** They sit on top of the existing substrate as a roadmap item, not in code today. |
| approvals    | WIRED        | In-house `internal/domain/approvals` Store backed by `approval_requests`. Kinds: spend/bill/vendor_change/limit_change. Status pending→approved/denied/expired. HTTP at `/v1/approvals` + `/v1/approvals/{id}/decision`. **Durable expiry live**: Create-with-ExpiresIn enqueues an `approvals.ExpireArgs` River job at the expiration; `cmd/worker` executes it and flips pending→expired idempotently (no-op if already decided). Producer side type-asserts the workflows engine to `approvals.Engine`. |
| budgets      | WIRED (read-only) | `internal/domain/budgets` Store backed by `budgets` table. Period monthly/quarterly/yearly/rolling_30d, per-category and per-entity. HTTP at `/v1/budgets`. **Not enforced in the auth hot path today.** `policy.SetBudgetReader` is the hook; nothing calls it yet. |
| expenses     | WIRED        | `internal/domain/expenses` Store backed by `expenses` table. Status submitted/needs_receipt/approved/rejected/reimbursed with optional `transaction_id` link to the ledger and `receipt_object_key` link to the object store. HTTP at `/v1/expenses`. |
| vendors      | WIRED        | `internal/domain/vendors` Store backed by `spend_vendors`. Payment methods check/ach/wire/card/virtual_card. HTTP at `/v1/vendors`. Distinct from accounting.Vendor (QBO sync) and CRM contacts. |
| rewards      | WIRED        | In-house `internal/domain/rewards` engine modeled as BXP currency. `EarnRule` table with basis-points multiplier per category; `rewards_ledger` records every earn/redeem. HTTP at `/v1/rewards/{earn-rules,earn,redeem,balance,history}`. Redemption guards against insufficient balance. |
| workflows    | WIRED        | `internal/ports/workflows` capability with Postgres+River adapter (`internal/adapters/workflows/postgres`) as the default. Provides durable enqueue, scheduled timers, periodic jobs, unique jobs, per-queue worker pools. River schema migrated by `cmd/migrate` + `cmd/api` boot via `migrate.ApplyRiver`. `cmd/worker` runs the River client with `approvals.expire` registered (more workers as domains land). Adapter also implements `approvals.Engine` so `approvals.Store.WithEngine(...)` enables durable expiry scheduling. Temporal adapter intentionally NOT implemented - see `internal/adapters/workflows/temporal/doc.go` for the rationale and migration path. |

## Data enrichment

| Capability             | State       |
|------------------------|-------------|
| enrichment.merchant    | WIRED (local only) | In-house port (`internal/ports/enrichment.MerchantEnricher`) + local adapter (`internal/adapters/enrichment/local.Merchant`) matches descriptors via exact alias → prefix → substring with confidence floor. HTTP at `/v1/merchants/lookup` (any principal), `/v1/merchants/{id}` (read), `POST /v1/merchants` + `POST /v1/merchants/{id}/aliases` (operator-only, audited). Tables `merchants` + `merchant_aliases` from migration 0013. **A dedicated training UI in Sudo is on the roadmap;** today operators curate via the API. |
| enrichment.ocr         | WIRED        | Local adapter synthesizes deterministic receipt/invoice output keyed by file SHA-256. Mindee sandbox/production adapter calls `/v1/products/mindee/expense_receipts/v5/predict` and `/v1/products/mindee/invoices/v4/predict` with multipart upload. Raw vendor JSON retained on the result for audit. |

## Accounting & bills

| Capability        | State       |
|-------------------|-------------|
| accounting.sync   | WIRED        | Port shaped around journal entries + vendors + chart-of-accounts, with explicit `Connection` (realm + tokens) passed per call so adapters are stateless. Local adapter persists to `local.accounting_entries` / `local.accounting_vendors` (migration 0007) and returns a canned chart of accounts. QBO sandbox + production adapters call `/v3/company/<realmId>/journalentry` and `/vendor` with bearer-auth; 401 surfaces as `ErrConnectionInvalid` so the connection-mgmt layer can refresh. `accounting_connections` table holds per-customer realm/token state. |
| bills.intake      | WIRED (partial) | `internal/domain/bills` Store backed by `bills` table with sources upload/email/api, status draft/pending_approval/scheduled/paid/cancelled. **Today only the upload + API sources actually ingest;** the `email` source is reserved in the enum but Cloudflare Email Routing isn't wired. HTTP at `/v1/bills`. |
| bills.payment     | WIRED        | Same Store handles schedule + mark-paid + cancel. Real payment execution still uses banking.Rails for ACH/wire; check + virtual_card paths are recorded but no rails wired yet. HTTP at `/v1/bills/{id}/{schedule,paid}`. |

## Communications & infra

| Capability                | State       |
|---------------------------|-------------|
| notifications.email       | WIRED        | Local adapter writes JSON envelopes to `./outbox/`. Resend adapter posts to `https://api.resend.com/emails` with idempotency-key support; same code path for sandbox + production domains. |
| notifications.email_recv  | NOT STARTED |
| notifications.sms         | WIRED (local only) | Local adapter writes JSON envelopes to `./outbox/sms/`. Twilio adapter TODO. |
| notifications.push        | NOT STARTED |
| object_store              | WIRED        | Local adapter writes to `./local-storage/<bucket>/<key>` with `.meta.json` sidecars; presigned URLs map to API-relative admin endpoints. R2 adapter implements SigV4 inline (PUT/GET/HEAD/DELETE + query-string presigning) against `<account>.r2.cloudflarestorage.com`. |
| sso                       | WIRED        | Local adapter returns a single hardcoded dev user via `code=local-dev`. WorkOS adapter posts `/user_management/authenticate` and reads `/user_management/users/me`; both `workos-customers` and `workos-sudo` selectable independently. |
| hris                      | WIRED (local only) | Local connector returns a deterministic per-customer roster (8-17 employees, one terminated). Production targets (Merge.dev, Finch) slot in behind the same Connector interface. |

## Stub+UI surfaces (carry env flag `BREXIT_<CAP>=stub`)

| Capability            | State       |
|-----------------------|-------------|
| treasury              | NOT STARTED |
| international         | NOT STARTED |
| travel                | NOT STARTED |
| subscription_detector | NOT STARTED |

## Sudo / CRM

| Capability         | State       |
|--------------------|-------------|
| applications queue | WIRED        | `internal/domain/onboarding` saga (migration 0011) + `internal/api/applications.go` HTTP surface. `POST /v1/applications` creates the row and enqueues `StepKYC`; `GET /v1/applications[/{id}]` reads (scoped per principal); `POST /v1/applications/{id}/{resume,decline}` are operator-only via `requireOperator`. Each saga step records an outcome, writes an audit event, and chains via River. **Live ports today:** `runBankLink` consults `bank_linking.Linker.ListLinks` (parks for review when no link exists); `runUnderwrite` pulls 90 days of transactions via `bank_linking.Linker.ListTransactions` for the first link, builds the §12.4 factors (incl. `legal_entities.industry_naics` for the multiplier), calls `underwriting.Engine.Decide`, and either records the tiered approval + limit on the application or terminates as `declined` for `TierDecline`; `runProvision` provisions a starter funding account via the in-house ledger and issues a virtual card via `cards.Issuer` (Lithic sandbox in non-local tiers), then hands off to the cards saga for the welcome notification. **Still stubbed:** `runKYC`/`runKYB` (need `applications` rows to carry KYC/KYB inputs). |
| fraud queue        | WIRED        | `internal/domain/authdecisions` Store + `auth_decisions` table (migration 0013). Every authorization decision is recorded by `internal/adapters/auth_engine_recorder` from the hot path. Operator HTTP at `/v1/fraud/decisions[/{id}][/review]` (filter by decision, score, customer, card, untriaged, since). Review writes one of {confirmed_fraud, false_positive, dismissed} and audit-logs. |
| pipeline / CRM     | WIRED        | `internal/domain/crm` Store backed by `company_records`, `contacts`, `activities`, `pipeline_stages`, `pipeline_transitions` (migration 0013). Operator HTTP at `/v1/crm/{companies/{id}, contacts, activities, pipeline/stages, pipeline/transitions}`. Pipeline move is transactional and writes back to `customers.lifecycle_stage`. |
| cases              | WIRED        | `internal/domain/cases` Store backed by `cases` + `case_events` (migration 0013). Status open/pending/resolved/closed (auto-stamps `closed_at`). HTTP at `/v1/cases[/{id}][/events]`. Users can open + comment on cases for their own customer; operators can assign, change status, and append events on any case. |
| adapter switcher   | WIRED (backend) | Operator HTTP at `/v1/admin/customers/{id}/adapters[/{capability}]` reads, sets, and clears per-customer overrides in `customer_adapter_config` (migration 0001). Each mutation writes an audit event. UI surface still TBD. |
| operators CRUD     | WIRED        | Operator HTTP at `/v1/operators[/{id}]` for list/create/update (create + update gated to `admin` role, audited). Backed by `operators` from migration 0001. |
| audit query        | WIRED        | `internal/domain/audit` Store + operator HTTP at `/v1/audit/events` with filters {customer, entity, subject_type, subject_id, actor_type, event_type, since, limit}. Every write across operator surfaces (adapter overrides, operator CRUD, fraud review, case state transitions, CRM pipeline moves, merchant seeding) records into `audit_events`. |
| auth / sign-in     | WIRED        | `internal/api/auth.go` exposes `POST /v1/auth/sso/{start,exchange}` (open paths). Exchange resolves the SSO session, upserts the user or operator (surface=`customers` or `sudo`), and issues a bearer token via `authn.Issuer`. Customer SSO uses the customers WorkOS env; sudo SSO uses the sudo env. |

## Not built / fabrications cleanup

Things that exist in this matrix, in marketing copy, in a config enum,
or in the README of older drafts, but don't have code behind them
yet. Listed here so they don't quietly slip into a LIVE/WIRED row by
accident.

| Capability                  | State        | Notes |
|-----------------------------|--------------|-------|
| disputes                    | NOT STARTED  | Listed in `internal/platform/config/config.go` `CapabilityKeys` slice and in seeded case-category strings, but no port, no domain, no UI, no workflow. The key is reserved; nothing reads it. |
| card controls (MCC / merchant allow-deny / time-of-day / geo) | NOT STARTED | The policy engine is the substrate; the rules library on top is small. Today only status / funding / currency / velocity primitives are wired. |
| budget enforcement in auth path | NOT STARTED | Reads exist; `policy.SetBudgetReader` is the hook. Nothing calls it yet. See `budgets` row above. |
| receipt -> transaction auto-match | NOT STARTED | OCR runs (Mindee adapter), expenses link manually. The join hasn't been written. |
| email-to-bill ingestion     | NOT STARTED  | Cloudflare Email Routing not wired. `bills.intake` accepts `email` as a source enum but nothing produces those rows. |
| continuous re-underwriting  | NOT STARTED  | One-shot decision at onboarding. No re-evaluation against fresh bank data. |
| outbound webhooks           | NOT STARTED  | Inbound vendor webhooks verify + process; the outbound delivery surface (customer-facing webhooks with HMAC + retries) isn't built. |
| customer audit export       | NOT STARTED  | Operator audit query is live; customer-side surface isn't. |
| notification inbox (in-product) | NOT STARTED | Email delivery works (Resend); the in-app notification center isn't built. |
| TypeScript SDK              | NOT STARTED  | `openapi/openapi.yaml` is generated and is the source of truth; the `sdk/` workspace and the `@syntaqx/brexit-sdk` npm package don't exist. The aspirational `make sdk` target has been removed; bring it back when there's an SDK to generate. |
| multi-currency ledger       | NOT STARTED (in code) | Currency fields exist on the schema and `internal/platform/money` carries ISO-4217; the FX path and the multi-currency invariants on the ledger haven't been written. USD + BXP only today. |
| operator UI: adapter switcher | UI MISSING | Backend live (`/v1/admin/customers/{id}/adapters[/{capability}]`); no Sudo screen yet. |
| operator UI: operators CRUD | UI MISSING | Backend live (`/v1/operators[/{id}]`); no Sudo screen yet. |
| operator UI: audit log viewer | UI MISSING | Backend live (`/v1/audit/events`); no Sudo screen yet. |
| operator UI: applications detail | UI MISSING | Backend live; only the queue list is rendered. |
| operator UI: merchant enrichment training | UI MISSING | Backend live (`POST /v1/merchants`, `POST /v1/merchants/{id}/aliases`); no Sudo screen yet. |

If you implement any of these, move the row out of this section and
into the relevant capability table above. If you delete one, prune
the related copy in `README.md`, `apps/web/app/(marketing)/page.tsx`,
and any ADR that mentions it.
