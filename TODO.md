# TODO

The gap list. Things a real Brex-class platform would offer that this
prototype either doesn't have, has only locally, or has wired in the
backend without a UI. Intended as a single scannable surface so you
can see exactly what's missing without crawling the codebase.

Priority tags: **[must]** = blocker for real product parity, **[should]**
= meaningful gap that a serious user would feel, **[nice]** = polish.

State tags reference [`docs/capability-states.md`](./docs/capability-states.md):
**LIVE** / **WIRED** / **WIRED (local only)** / **STUB+UI** / **STUB** /
**NOT STARTED**.

Updated as gaps are closed or new ones are noticed. Add things here
rather than leaving inline `TODO(...)` comments scattered across the
codebase.

---

## A · Platform / backend gaps

### Card controls

- **[must]** MCC category blocks, merchant allow/deny lists, time-of-day windows, geolocation fencing. Today the policy port (`internal/ports/policy` + `internal/adapters/policy/local`) is wired into the hot path but only carries amount + velocity rules. Add a `CardControl` rule kind that the auth engine consults before the velocity check, and expose CRUD on `/v1/cards/{id}/controls`.
- **[should]** Per-card spend limits independent of velocity caps (e.g. "$500 / month, ever"). `cards` schema already carries `spending_limit_*`; the engine doesn't enforce it.
- **[should]** Card freeze / unfreeze / lost-stolen flow. No endpoint today. Should write to `cards.state`, fire a `card.frozen` audit event, and (in real adapter mode) call Lithic `cards/{id}` with `state=PAUSED`.
- **[should]** Card replacement / shipping tracking. No surface; would need `card_replacements` table + status enum and a webhook from Lithic for physical-card production events.
- **[nice]** 3D Secure step-up policy per card. Lithic supports it; we don't surface it.

### Disputes & chargebacks

- **[must]** `disputes` domain end-to-end. No `internal/domain/disputes`, no `/v1/disputes/*` endpoints, no operator queue, no customer-facing dispute filing on a transaction. Needs: state machine (filed → submitted → won / lost / withdrawn), evidence upload (via `object_store`), Lithic disputes API adapter, operator review surface in sudo.
- **[should]** Chargeback ledger reconciliation. When a dispute moves to `lost`, debit the funding account, post to a `chargeback_losses` GL account, and audit. None of this exists.

### Statements & reporting

- **[must]** Monthly card statements. Generate PDF, list on `/app/statements`, send via `notifications.email`. Nothing wired.
- **[should]** Account statements (banking). Same shape, different source data.
- **[nice]** Customer-facing reports: spend by category / merchant / entity / member, MoM trend, burn rate, runway estimate. `internal/domain/ledger` has the data; no aggregation surface.

### Tax & 1099s

- **[should]** W-9 / W-8BEN collection on vendors before paying them. `vendors` schema doesn't carry `tax_id`, `tax_id_status`, or `w9_doc_id`. Add a `tax_compliance` block + flow.
- **[should]** Year-end 1099-NEC generation for vendors who received >$600 via ACH/check during the year. Needs an annual River job that aggregates `bills` payments + emits PDFs.
- **[nice]** 1099-K reporting for cardholders where applicable. Mostly a sponsor-bank concern but the data plumbing is on us.

### Multi-currency & FX

- **[must]** International payments domain (`internal/ports/international` does not exist). Wire, SEPA, SWIFT. Quote → confirm → settle. FX rate snapshot persisted with the payment.
- **[should]** Multi-currency accounts. Ledger is one-currency-per-account today; would need a `ledger_accounts.currency` index and FX-conversion entries on cross-currency transfers.
- **[should]** Stored FX rates (`fx_rates` table) with daily refresh job + provider adapter port.

### Treasury

- **[nice]** Yield / money-market sweeps. `BREXIT_TREASURY=stub` env flag exists but no port, no adapter, no UI. Would need a `treasury` capability that sweeps idle balances between operating + MMF accounts on a schedule.
- **[nice]** Liquidity forecast / cash-on-hand projection.

### Reconciliation

- **[should]** Vendor sub-ledger reconciliation. Background River job that diffs in-house ledger vs Lithic + Increase balances daily, opens a `ledger_drift` case if delta > threshold. No code today.
- **[should]** Bank-feed → accounting reconciliation. `bank_linking` has the transactions, `accounting` has the journal entries, nothing crosses the streams.

### Onboarding (applications saga)

- **[should]** `runKYC` step in `internal/domain/onboarding` is documented but doesn't ingest KYC inputs. Needs `applications.kyc_inputs` JSONB column, a customer-facing intake page, and a real Persona-driven flow that pauses the saga on `requires_review`.
- **[should]** `runKYB` step. Same shape, Middesk as the planned vendor.
- **[should]** Sudo applications detail page approve / decline with reason capture (page exists, list-only).

### Approvals & policy

- **[should]** Spend-amount → approval-chain routing rules. Today every approval is binary and goes to the single approver chosen at request time. Add a `policy.approval_rules` table: "transactions over $X in category Y go to approver chain Z".
- **[should]** Budget enforcement in the hot path. `internal/domain/budgets` Store exists, `budget_remaining` is computed, but the auth engine doesn't consult it. Wire as a stage between policy and velocity.
- **[nice]** Per-user spend caps independent of card limits.

### Authn / authz

- **[must]** MFA / passkeys for high-impact actions. Today a bearer token is enough for everything. Add WebAuthn step-up on transfer-money, impersonate, change-limits, add-operator.
- **[should]** Device trust + session viewer. Show "active sessions across N devices, last seen at Y" + revoke.
- **[should]** Customer-issued API keys with scopes. `/v1/tokens` exists for self-issuance but only carries the full user scope; needs a scope enum + a settings page to mint + revoke.
- **[nice]** SCIM directory sync. WorkOS adapter already wired for SSO; SCIM is the next layer.

### Notifications

- **[should]** In-product notification inbox. `internal/domain/notifications` Store likely exists in pieces; no inbox UI on either app. Should be the same data source as the email digest.
- **[should]** User notification preferences. No surface today; settings says "read-only in the prototype".
- **[nice]** Push notifications (no port today). SMS adapter is local-only.

### Compliance

- **[must]** BSA/AML monitoring port. No `internal/ports/aml`. Would gate large / suspicious transfers and queue them for operator review. Real product requires a designated BSA officer + monthly SAR reporting.
- **[must]** Audit trail export. Customers can't see their own audit log today; only operators can via `/v1/audit/events`. Add a customer-scoped read endpoint + a Settings page that surfaces it.
- **[should]** Sanctions screening in onboarding. `identity.watchlist` is wired local-only against a tiny country list; real product needs ComplyAdvantage or equivalent.

### API / integration

- **[should]** Outbound webhooks for customers. Customer registers `https://...` endpoint, we POST on `transaction.posted`, `approval.decided`, etc. No code today.
- **[should]** Generated TypeScript SDK. `openapi/openapi.yaml` is generated from the Huma handlers and is the source of truth; an `sdk/` workspace that publishes `@syntaqx/brexit-sdk` to npm doesn't exist yet. The Makefile target was removed (see [Makefile](./Makefile)); bring it back when the workspace is added.
- **[nice]** Customer-facing developer portal (`/developers`) with API docs, key management, request inspector.

### Receipts & expenses

- **[should]** OCR → transaction auto-match. `enrichment.ocr` is WIRED (Mindee) but the result is never auto-linked to a `transactions` row or `expenses` row. Heuristic: amount within 1% + date within 7d + same merchant.
- **[should]** Receipt email forwarding. `notifications.email_recv` is NOT STARTED; would use Cloudflare Email Routing to ingest `receipts@<customer>.brexit.dev` → bills/expenses.
- **[should]** Reimbursement payout flow. `expenses.status = approved` should optionally trigger an ACH out to the employee. Today it just sits.

### Subscriptions

- **[nice]** Recurring-transaction detector. No port. Would scan `transactions` weekly for >= 3 same-merchant same-amount monthly hits and flag in a `subscriptions` table for review.

### Travel

- **[nice]** `BREXIT_TRAVEL=stub` env flag exists; no port, no adapter, no UI. Would need a `travel.Search/Book/Cancel` port over a vendor like TripActions / Spotnana.

### Vendor lifecycle

- **[should]** Vendor portal (vendors confirm bank details on the receiving side instead of customers typing them blindly).
- **[should]** Micro-deposit ACH verification when a customer adds a vendor bank account. Increase supports it; we don't expose it.
- **[nice]** Bulk vendor import from CSV.

### Bulk operations

- **[nice]** CSV import for users, cards, vendors, bills. Today everything is one-at-a-time.

---

## B · Customer-app UI gaps (`apps/web/app/app/(authed)/*`)

- **Dashboard** - entity rollups + activity feed are wired. Missing: cash-flow chart, burn-rate trend, MoM comparisons, KPI tiles (days cash on hand, utilization %). [nice]
- **Cards** - list page exists, `cards/new` exists. Missing: card detail page, freeze toggle, replace / report lost, transaction history per card, controls editor, statement download. [should]
- **Transactions** - list view only. Missing: date / amount / category / merchant filters, full-text search, CSV export, inline dispute filing, inline receipt attach. [should]
- **Bills** - list page. Missing: detail / schedule UI, bulk upload, vendor reconciliation, tax categorization, payment-method selector. [should]
- **Expenses** - list page. Missing: detail with receipt gallery + approval timeline, reimbursement-status tracker, OCR preview inline. [should]
- **Approvals** - list + decide. Missing: bulk approve (checkbox + confirm), delegation to alternate approver, audit thread per approval. [should]
- **Members / people** - list. Missing: invite flow, per-entity role editor, removal with offboarding (revoke cards, unlink), active-session viewer. [should]
- **Settings** - read-only stub. Missing: MFA setup, API-key CRUD, notification preferences, company profile editor, SSO / directory-sync admin. [should]
- **Notifications inbox** - no page. [should]
- **Vendors** - no customer-facing page. [nice]
- **Reports / analytics** - no `/reports` section. [nice]
- **Statements** - no `/statements` section. [must]
- **Disputes** - no `/disputes` section. [must]
- **Help / support** - no in-app help center or chat. [nice]
- **404 / not-found** - no `app/app/(authed)/not-found.tsx`. [nice]
- **Empty / loading / error states** - minimal across the board, no skeletons. [nice]
- **Mobile** - Tailwind responsive classes are used inconsistently; no mobile QA pass done. [should]

---

## C · Sudo UI gaps (`apps/sudo/app/(authed)/*`)

- **Dashboard** - queue tiles wired. Missing: real-time stream (currently refresh-driven), SLA countdown timers, quick action bar. [should]
- **Customer profile** - overview / entities / people / cases tabs wired. Impersonate button + modal now wired. Missing: memberships management (invite, remove, role-change from sudo), compliance flags / notes, change-history view. [should]
- **Applications queue** - list. Missing: detail page with step-by-step decision view, KYC/KYB doc review, funding-limit editor, approve/decline with reason. [should]
- **Fraud queue** - `/v1/fraud/decisions` UI wired with review action. Missing: bulk review, score-explainability panel, false-positive rate dashboard. [should]
- **Disputes queue** - no page (backend doesn't exist either; see A). [must]
- **CRM pipeline** - list + transitions wired. Missing: Kanban drag-and-drop board, bulk stage moves, win/loss metrics, SLA timers per stage. [nice]
- **Cases / tickets** - list + detail. Missing: SLA indicator, assignment UI, bulk close, satisfaction-survey hook. [should]
- **Audit log viewer** - backend wired (`/v1/audit/events`), no sudo page. [should]
- **Operators CRUD** - backend wired (`/v1/operators`), no sudo page (today operators are seed-only). [should]
- **Adapter switcher** - backend wired (`/v1/admin/customers/{id}/adapters`), no UI. [should]
- **Vendors** - no operator vendor-management surface. [nice]
- **Reports for ops** - no decline rate / fraud rate / volume dashboards. [nice]
- **Quick search / ⌘K palette** - none. [nice]
- **Bulk CSV ops** - none. [nice]
- **`/ops/simulate` page** - backend `/v1/admin/local/*` exists for injecting webhooks; no sudo page to drive it from. [should]
- **Capture / settlement simulator** - backend can authorize a card; no operator action to walk a single auth through `auth_decisions → ledger.posted_transactions`. [should]

---

## D · Engineering / production-readiness gaps

- **Observability** - slog is in use; OpenTelemetry packages are imported but no traces / metrics exported. No Prometheus, no dashboarding. [must]
- **Rate limiting** - none. No per-customer or per-endpoint token bucket. Cloudflare handles the absolute floor in production; we add nothing on top. [should]
- **Idempotency middleware** - the auth engine has internal idempotency, but the HTTP layer doesn't enforce `Idempotency-Key` on POSTs that should be safe to retry (issue card, transfer, approve). [should]
- **Circuit breakers** - no breaker around vendor HTTP calls. A bad Plaid or Lithic outage takes the whole request path down for the duration. [should]
- **Webhook delivery to customers** - doesn't exist yet (see A). When it does, it needs explicit retry policy + DLQ + signing. [nice]
- **Background-job dashboard** - River exposes a Postgres-backed dashboard. Not wired. [nice]
- **CI test coverage** - `go test ./... -race -count=1 -short` runs; `-short` skips long-running tests; no coverage threshold enforced. No frontend tests (vitest / Playwright) configured at all. [should]
- **Load / soak testing** - no k6 / vegeta suite. The "sub-100ms p99" claim in the README is design intent, not a measured number. [should]
- **Feature flags** - no runtime toggle system. Adapter selection is config-driven at boot per-customer; flipping an adapter mid-flight requires a deploy. [should]
- **Schema down-migrations** - all `.up.sql` files have a paired `.down.sql`, but the downs vary in completeness. A real review pass is overdue. [nice]
- **Backup / restore** - single Neon Postgres in production; implicit PITR is on; no documented RTO / RPO or restore drill. [should]
- **Secret rotation** - Fly secrets are set once; no scheduled rotation for vendor keys or WorkOS client secrets. [should]
- **Connection pool sizing** - pgx defaults; never tuned, never measured. [nice]

---

## What's deliberately out of scope

These come up regularly so they're called out explicitly:

- **A mobile app.** Not building one. The customer app is mobile-web only.
- **Embedded card issuing for customers' end-users.** Brex doesn't really do this either; the product is corporate cards for the company itself.
- **A consumer offering.** Business-only by design.
- **Becoming a real fintech.** See the README's "Going live for real" - sponsor bank, MSB licenses, BSA/AML program, SOC 2. Not happening from a portfolio repo.

---

## Notable strengths (for calibration)

The TODO is long; the foundation is solid. Things that are unusually
well-built for a prototype:

1. **Auth hot path** (`internal/domain/auth_engine` + `internal/adapters/cards/cached`) - L1 in-process cache with 60s TTL and singleflight, Postgres-backed velocity counters, `SELECT FOR UPDATE` serialization, designed to take a Redis L2 swap without touching call sites. Exercised end-to-end against real Lithic sandbox webhooks.
2. **Capability-port architecture** - every vendor lives behind a domain-shaped Go interface, with local + sandbox + production tiers independently swappable per-customer at runtime via `customer_adapter_config`.
3. **Double-entry ledger** (`internal/domain/ledger`) - in-house, multi-tenant, multi-entity, property-tested with `pgregory.net/rapid`, holds + clears + voids correct under concurrency. Vendor sub-ledgers reconcile against it as authoritative.
4. **Durable workflows on River-on-Postgres** - no second message bus, no Temporal cluster to operate. Approvals expiry, card-issuance saga, onboarding saga all run on the same Postgres instance as durable jobs.
5. **Operator surface** - Sudo is a real CRM + ops console with audit logging, fraud queue, cases, pipeline, impersonation. Not a debug UI.
6. **Local-dev story** - `make dev && make seed && make run` boots the entire stack with zero credentials. Local adapters are faithful Postgres-backed simulations, not in-memory stubs; the webhooks binary fires real signed HTTP.
