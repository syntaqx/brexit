// Package onboarding owns the application state machine that takes a
// prospect from "signed up" through KYC → KYB → bank link →
// underwrite → provision (first card issued). Each step is a typed
// River worker; the saga progresses by enqueueing the next step at
// the end of the prior one's Work method.
//
// Why a step-per-worker layout (vs one workflow function):
//
//   - Each step has its own retry policy, idempotency key, and
//     scheduling concerns. KYC may take days (vendor manual
//     review); underwrite is sub-second. River's per-job knobs map
//     cleanly to per-step knobs.
//   - The application row is the authoritative state. Workers read
//     it, decide, persist the outcome, and enqueue the next step.
//     This means the saga can be resumed at any step just by
//     enqueuing the corresponding worker - no in-flight workflow
//     state to recover.
//   - Failures park the application in 'review' or 'declined' and
//     the saga stops. An operator action (Sudo) is required to
//     re-enqueue from a given step, which is exactly the desired
//     human-in-the-loop behavior.
//
// The current implementation makes deterministic decisions inline
// based on the application data (no live port calls yet); real
// IndividualVerifier / BusinessVerifier / Linker / CreditUnderwriter
// integrations land in a follow-up that swaps the decide* helpers
// for port calls. The state machine, audit writes, and chaining
// are the parts under test today.
package onboarding

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"

	"github.com/syntaqx/brexit/internal/domain/audit"
	cardsdomain "github.com/syntaqx/brexit/internal/domain/cards"
	"github.com/syntaqx/brexit/internal/domain/ledger"
	"github.com/syntaqx/brexit/internal/domain/underwriting"
	"github.com/syntaqx/brexit/internal/platform/ids"
	"github.com/syntaqx/brexit/internal/platform/money"
	"github.com/syntaqx/brexit/internal/ports/bank_linking"
	"github.com/syntaqx/brexit/internal/ports/cards"
	"github.com/syntaqx/brexit/internal/ports/identity"
)

// Resolver is the slice of the AdapterRouter the onboarding workers
// need. Defined in this package (not imported from adapterrouter) so
// the domain stays free of vendor + platform plumbing and so tests
// can pass a tiny fake. A nil Resolver leaves every step in stub
// mode - useful for tests and for the boot path before any vendor
// credentials are configured.
type Resolver interface {
	BankLinker(ctx context.Context, customerID *ids.CustomerID) bank_linking.Linker
	CardIssuer(ctx context.Context, customerID *ids.CustomerID) cards.Issuer
	IndividualVerifier(ctx context.Context, customerID *ids.CustomerID) identity.IndividualVerifier
	BusinessVerifier(ctx context.Context, customerID *ids.CustomerID) identity.BusinessVerifier
}

// Step is one node in the application state machine.
type Step string

const (
	StepKYC        Step = "kyc"
	StepKYB        Step = "kyb"
	StepBankLink   Step = "bank_link"
	StepUnderwrite Step = "underwrite"
	StepProvision  Step = "provision"
)

// Status is the top-level lifecycle.
type Status string

const (
	StatusCreated     Status = "created"
	StatusKYC         Status = "kyc"
	StatusKYB         Status = "kyb"
	StatusBankLink    Status = "bank_link"
	StatusUnderwrite  Status = "underwrite"
	StatusProvision   Status = "provision"
	StatusProvisioned Status = "provisioned"
	StatusReview      Status = "review"
	StatusDeclined    Status = "declined"
)

// Decision is a per-step outcome.
type Decision string

const (
	DecisionApproved Decision = "approved"
	DecisionReview   Decision = "review"
	DecisionDeclined Decision = "declined"
)

// Outcome is one entry in the step_outcomes JSON log.
type Outcome struct {
	Step     Step      `json:"step"`
	Decision Decision  `json:"decision"`
	Reason   string    `json:"reason,omitempty"`
	VendorID string    `json:"vendor_id,omitempty"`
	At       time.Time `json:"at"`
}

// Application is the persisted application row.
type Application struct {
	ID               ids.ApplicationID
	CustomerID       ids.CustomerID
	LegalEntityID    ids.LegalEntityID
	PrimaryUserID    ids.UserID
	Status           Status
	CurrentStep      Step
	StepOutcomes     []Outcome
	CreditLimitMinor int64
	CreditCurrency   string
	DeclineReason    string
	CreatedAt        time.Time
	UpdatedAt        time.Time
}

// Engine is the producer-side handle for the saga. The postgres
// workflows adapter satisfies this so handlers and other workers
// can kick off the saga without importing River directly.
type Engine interface {
	InsertOnboardingStep(ctx context.Context, args StepArgs) error
}

// StepArgs is the river.JobArgs payload for every saga step. The
// step field selects which worker runs; one args type keeps the
// engine surface minimal (one Insert* method on the adapter).
type StepArgs struct {
	ApplicationID string `json:"application_id"`
	Step          string `json:"step"`
}

// Kind satisfies river.JobArgs.
func (StepArgs) Kind() string { return "onboarding.step" }

// Store persists Application rows.
type Store struct {
	pool *pgxpool.Pool
}

// NewStore constructs a Store.
func NewStore(pool *pgxpool.Pool) *Store { return &Store{pool: pool} }

// ErrNotFound is returned when an application id doesn't resolve.
var ErrNotFound = errors.New("onboarding: application not found")

// Create inserts a new application in the 'created' status. The
// caller should immediately call engine.InsertOnboardingStep with
// StepKYC to start the saga.
func (s *Store) Create(ctx context.Context, customerID ids.CustomerID, entityID ids.LegalEntityID, primaryUserID ids.UserID) (*Application, error) {
	row := &Application{
		ID:            ids.NewApplicationID(),
		CustomerID:    customerID,
		LegalEntityID: entityID,
		PrimaryUserID: primaryUserID,
		Status:        StatusCreated,
		StepOutcomes:  []Outcome{},
	}
	err := s.pool.QueryRow(ctx, `
		INSERT INTO applications (id, customer_id, legal_entity_id, primary_user_id, status)
		VALUES ($1, $2, NULLIF($3,''), NULLIF($4,''), 'created')
		RETURNING created_at, updated_at
	`, string(row.ID), string(customerID), string(entityID), string(primaryUserID),
	).Scan(&row.CreatedAt, &row.UpdatedAt)
	if err != nil {
		return nil, fmt.Errorf("onboarding: insert application: %w", err)
	}
	return row, nil
}

// Get loads an application by id.
func (s *Store) Get(ctx context.Context, id ids.ApplicationID) (*Application, error) {
	app := &Application{ID: id}
	var outcomes []byte
	var entityID, primaryUserID, currentStep, declineReason, creditCurrency *string
	var creditLimit *int64
	err := s.pool.QueryRow(ctx, `
		SELECT customer_id, legal_entity_id, primary_user_id, status,
		       current_step, step_outcomes, credit_limit_minor, credit_currency,
		       decline_reason, created_at, updated_at
		FROM applications
		WHERE id = $1
	`, string(id)).Scan(
		&app.CustomerID, &entityID, &primaryUserID, &app.Status,
		&currentStep, &outcomes, &creditLimit, &creditCurrency,
		&declineReason, &app.CreatedAt, &app.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("onboarding: get application: %w", err)
	}
	if entityID != nil {
		app.LegalEntityID = ids.LegalEntityID(*entityID)
	}
	if primaryUserID != nil {
		app.PrimaryUserID = ids.UserID(*primaryUserID)
	}
	if currentStep != nil {
		app.CurrentStep = Step(*currentStep)
	}
	if creditLimit != nil {
		app.CreditLimitMinor = *creditLimit
	}
	if creditCurrency != nil {
		app.CreditCurrency = *creditCurrency
	}
	if declineReason != nil {
		app.DeclineReason = *declineReason
	}
	if len(outcomes) > 0 {
		if err := json.Unmarshal(outcomes, &app.StepOutcomes); err != nil {
			return nil, fmt.Errorf("onboarding: decode step_outcomes: %w", err)
		}
	}
	return app, nil
}

// ListFilter narrows a List call. Zero values are ignored.
type ListFilter struct {
	CustomerID ids.CustomerID
	Status     Status
	Limit      int
}

// List returns applications matching the filter, newest first. A
// zero CustomerID lists across all tenants - operator-only use only;
// callers are responsible for tenant scoping.
func (s *Store) List(ctx context.Context, filter ListFilter) ([]Application, error) {
	// Hand-built WHERE so we don't have to fight pgx with NULLIF
	// for the empty cases. Both columns are indexed.
	const baseSelect = `
		SELECT id, customer_id, legal_entity_id, primary_user_id, status,
		       current_step, step_outcomes, credit_limit_minor, credit_currency,
		       decline_reason, created_at, updated_at
		FROM applications
	`
	args := make([]any, 0, 3)
	where := ""
	if filter.CustomerID != "" {
		args = append(args, string(filter.CustomerID))
		where = fmt.Sprintf(" WHERE customer_id = $%d", len(args))
	}
	if filter.Status != "" {
		args = append(args, string(filter.Status))
		if where == "" {
			where = fmt.Sprintf(" WHERE status = $%d", len(args))
		} else {
			where += fmt.Sprintf(" AND status = $%d", len(args))
		}
	}
	limit := filter.Limit
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	args = append(args, limit)
	query := baseSelect + where + fmt.Sprintf(" ORDER BY created_at DESC LIMIT $%d", len(args))

	rows, err := s.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("onboarding: list applications: %w", err)
	}
	defer rows.Close()

	out := make([]Application, 0, limit)
	for rows.Next() {
		var app Application
		var outcomes []byte
		var entityID, primaryUserID, currentStep, declineReason, creditCurrency *string
		var creditLimit *int64
		if err := rows.Scan(
			&app.ID, &app.CustomerID, &entityID, &primaryUserID, &app.Status,
			&currentStep, &outcomes, &creditLimit, &creditCurrency,
			&declineReason, &app.CreatedAt, &app.UpdatedAt,
		); err != nil {
			return nil, fmt.Errorf("onboarding: scan application: %w", err)
		}
		if entityID != nil {
			app.LegalEntityID = ids.LegalEntityID(*entityID)
		}
		if primaryUserID != nil {
			app.PrimaryUserID = ids.UserID(*primaryUserID)
		}
		if currentStep != nil {
			app.CurrentStep = Step(*currentStep)
		}
		if creditLimit != nil {
			app.CreditLimitMinor = *creditLimit
		}
		if creditCurrency != nil {
			app.CreditCurrency = *creditCurrency
		}
		if declineReason != nil {
			app.DeclineReason = *declineReason
		}
		if len(outcomes) > 0 {
			if err := json.Unmarshal(outcomes, &app.StepOutcomes); err != nil {
				return nil, fmt.Errorf("onboarding: decode step_outcomes: %w", err)
			}
		}
		out = append(out, app)
	}
	return out, rows.Err()
}

// ResumeAt records an operator-initiated outcome moving the
// application to the given step and clears any decline/review
// state. The next step is queued by the caller via
// Engine.InsertOnboardingStep; this method only mutates the row.
func (s *Store) ResumeAt(ctx context.Context, id ids.ApplicationID, step Step, operatorID, reason string) error {
	outcome := Outcome{
		Step:     step,
		Decision: DecisionApproved,
		Reason:   "operator resume: " + reason,
		VendorID: operatorID,
		At:       time.Now().UTC(),
	}
	// Mapping step → top-level status that matches that step.
	statusForStep := map[Step]Status{
		StepKYC:        StatusKYC,
		StepKYB:        StatusKYB,
		StepBankLink:   StatusBankLink,
		StepUnderwrite: StatusUnderwrite,
		StepProvision:  StatusProvision,
	}
	next, ok := statusForStep[step]
	if !ok {
		return fmt.Errorf("onboarding: resume to unknown step %q", step)
	}
	payload, err := json.Marshal(outcome)
	if err != nil {
		return fmt.Errorf("onboarding: encode outcome: %w", err)
	}
	_, err = s.pool.Exec(ctx, `
		UPDATE applications
		SET step_outcomes = step_outcomes || $2::jsonb,
		    status = $3,
		    current_step = $4,
		    decline_reason = NULL,
		    updated_at = now()
		WHERE id = $1
	`, string(id), payload, string(next), string(step))
	if err != nil {
		return fmt.Errorf("onboarding: resume application: %w", err)
	}
	return nil
}

// Decline marks the application terminally declined. Operator action.
func (s *Store) Decline(ctx context.Context, id ids.ApplicationID, operatorID, reason string) error {
	outcome := Outcome{
		Step:     "",
		Decision: DecisionDeclined,
		Reason:   reason,
		VendorID: operatorID,
		At:       time.Now().UTC(),
	}
	payload, err := json.Marshal(outcome)
	if err != nil {
		return fmt.Errorf("onboarding: encode outcome: %w", err)
	}
	_, err = s.pool.Exec(ctx, `
		UPDATE applications
		SET step_outcomes = step_outcomes || $2::jsonb,
		    status = 'declined',
		    current_step = NULL,
		    decline_reason = $3,
		    updated_at = now()
		WHERE id = $1
	`, string(id), payload, reason)
	if err != nil {
		return fmt.Errorf("onboarding: decline application: %w", err)
	}
	return nil
}

// recordOutcome appends an outcome to step_outcomes and updates
// status / current_step / credit fields in one transaction. Worker
// callers pass the next step (or "" for terminal) so the saga moves
// forward atomically with the outcome record.
func (s *Store) recordOutcome(ctx context.Context, id ids.ApplicationID, outcome Outcome, nextStatus Status, nextStep Step, creditLimitMinor int64, declineReason string) error {
	payload, err := json.Marshal(outcome)
	if err != nil {
		return fmt.Errorf("onboarding: encode outcome: %w", err)
	}
	var nextStepPtr any
	if nextStep != "" {
		nextStepPtr = string(nextStep)
	}
	var declinePtr any
	if declineReason != "" {
		declinePtr = declineReason
	}
	var creditPtr any
	if creditLimitMinor > 0 {
		creditPtr = creditLimitMinor
	}
	_, err = s.pool.Exec(ctx, `
		UPDATE applications
		SET step_outcomes = step_outcomes || $2::jsonb,
		    status = $3,
		    current_step = $4,
		    credit_limit_minor = COALESCE($5::bigint, credit_limit_minor),
		    decline_reason = COALESCE($6::text, decline_reason),
		    updated_at = now()
		WHERE id = $1
	`, string(id), payload, string(nextStatus), nextStepPtr, creditPtr, declinePtr)
	if err != nil {
		return fmt.Errorf("onboarding: update application: %w", err)
	}
	return nil
}

// Workers is the saga's River worker set.
type Workers struct {
	store        *Store
	engine       Engine
	audit        *audit.Store
	resolver     Resolver             // optional; nil keeps every step in stub mode
	ledger       *ledger.Store        // optional; required for live runProvision (funding account)
	cardsSaga    cardsdomain.Engine   // optional; enqueues the welcome-email saga after provision
	underwriting *underwriting.Engine // optional; required for live runUnderwrite
}

// RegisterWorkers attaches the onboarding saga workers to a
// river.Workers registry. Pass nil for audit / resolver / ledger /
// cardsSaga / underwriting in tests; production wires the full set
// so the saga makes real port calls and the customer timeline stays
// complete.
func RegisterWorkers(
	workers *river.Workers,
	store *Store,
	engine Engine,
	auditStore *audit.Store,
	resolver Resolver,
	ledgerStore *ledger.Store,
	cardsSaga cardsdomain.Engine,
	underwritingEngine *underwriting.Engine,
) {
	w := &Workers{
		store:        store,
		engine:       engine,
		audit:        auditStore,
		resolver:     resolver,
		ledger:       ledgerStore,
		cardsSaga:    cardsSaga,
		underwriting: underwritingEngine,
	}
	river.AddWorker(workers, &stepWorker{w: w})
}

// stepWorker dispatches each StepArgs job to the right per-step
// handler. Keeping all steps under one River worker type means we
// only register one entry in river.Workers and the saga's job kind
// stays "onboarding.step" everywhere - useful for River UI grouping.
type stepWorker struct {
	river.WorkerDefaults[StepArgs]
	w *Workers
}

func (sw *stepWorker) Work(ctx context.Context, job *river.Job[StepArgs]) error {
	args := job.Args
	appID := ids.ApplicationID(args.ApplicationID)
	step := Step(args.Step)

	app, err := sw.w.store.Get(ctx, appID)
	if err != nil {
		// Application disappeared (cascading delete?): nothing to do.
		// Returning nil drops the job; if it's a transient db error
		// the surrounding context cancellation will surface elsewhere.
		slog.WarnContext(ctx, "onboarding: app not found, dropping job",
			"application_id", appID, "step", step, "err", err)
		return nil
	}

	// Terminal applications shouldn't process more steps.
	if app.Status == StatusProvisioned || app.Status == StatusDeclined {
		slog.InfoContext(ctx, "onboarding: skipping step on terminal application",
			"application_id", appID, "step", step, "status", app.Status)
		return nil
	}

	switch step {
	case StepKYC:
		return sw.w.runKYC(ctx, app)
	case StepKYB:
		return sw.w.runKYB(ctx, app)
	case StepBankLink:
		return sw.w.runBankLink(ctx, app)
	case StepUnderwrite:
		return sw.w.runUnderwrite(ctx, app)
	case StepProvision:
		return sw.w.runProvision(ctx, app)
	default:
		return fmt.Errorf("onboarding: unknown step %q", step)
	}
}

// runKYC: verify the primary user's identity through the identity
// port. With no resolver/verifier configured we fall back to a
// deterministic approve so the saga stays runnable in environments
// without a configured KYC adapter.
func (w *Workers) runKYC(ctx context.Context, app *Application) error {
	verifier := w.individualVerifierFor(ctx, app.CustomerID)
	if verifier == nil || app.PrimaryUserID == "" {
		outcome := Outcome{
			Step:     StepKYC,
			Decision: DecisionApproved,
			Reason:   "stub: no individual verifier or primary user; KYC skipped",
			At:       time.Now().UTC(),
		}
		return w.advance(ctx, app, outcome, StatusKYB, StepKYB)
	}

	profile := w.lookupUserProfile(ctx, app.PrimaryUserID)
	inq, err := verifier.Start(ctx, identity.StartIndividualRequest{
		UserID:    app.PrimaryUserID,
		Email:     profile.email,
		FirstName: profile.firstName,
		LastName:  profile.lastName,
		Country:   "US",
	})
	if err != nil {
		return fmt.Errorf("onboarding: start KYC: %w", err)
	}
	outcome := Outcome{
		Step:     StepKYC,
		VendorID: inq.ExternalID,
		Reason:   inq.Reason,
		At:       time.Now().UTC(),
	}
	switch inq.Result {
	case identity.ResultApproved:
		outcome.Decision = DecisionApproved
		if outcome.Reason == "" {
			outcome.Reason = "identity verified"
		}
		return w.advance(ctx, app, outcome, StatusKYB, StepKYB)
	case identity.ResultDeclined:
		outcome.Decision = DecisionDeclined
		if outcome.Reason == "" {
			outcome.Reason = "identity verification declined"
		}
		return w.decline(ctx, app, outcome, outcome.Reason)
	default: // Pending / Review
		outcome.Decision = DecisionReview
		if outcome.Reason == "" {
			outcome.Reason = "identity verification pending operator review"
		}
		return w.park(ctx, app, outcome, outcome.Reason)
	}
}

// runKYB: verify the legal entity through the identity port.
func (w *Workers) runKYB(ctx context.Context, app *Application) error {
	// An application with no legal entity can't pass KYB; park for
	// operator review.
	if app.LegalEntityID == "" {
		outcome := Outcome{
			Step:     StepKYB,
			Decision: DecisionReview,
			Reason:   "no legal entity attached to application",
			At:       time.Now().UTC(),
		}
		return w.park(ctx, app, outcome, "no legal entity attached")
	}
	verifier := w.businessVerifierFor(ctx, app.CustomerID)
	if verifier == nil {
		outcome := Outcome{
			Step:     StepKYB,
			Decision: DecisionApproved,
			Reason:   "stub: no business verifier configured; KYB skipped",
			At:       time.Now().UTC(),
		}
		return w.advance(ctx, app, outcome, StatusBankLink, StepBankLink)
	}

	profile := w.lookupEntityProfile(ctx, app.LegalEntityID)
	inq, err := verifier.Start(ctx, identity.StartBusinessRequest{
		EntityID:         app.LegalEntityID,
		LegalName:        profile.legalName,
		TaxID:            profile.taxID,
		StateOfFormation: profile.stateOfFormation,
		Country:          profile.country,
		EntityType:       profile.entityType,
	})
	if err != nil {
		return fmt.Errorf("onboarding: start KYB: %w", err)
	}
	outcome := Outcome{
		Step:     StepKYB,
		VendorID: inq.ExternalID,
		Reason:   inq.Reason,
		At:       time.Now().UTC(),
	}
	switch inq.Result {
	case identity.ResultApproved:
		outcome.Decision = DecisionApproved
		if outcome.Reason == "" {
			outcome.Reason = "business verified"
		}
		return w.advance(ctx, app, outcome, StatusBankLink, StepBankLink)
	case identity.ResultDeclined:
		outcome.Decision = DecisionDeclined
		if outcome.Reason == "" {
			outcome.Reason = "business verification declined"
		}
		return w.decline(ctx, app, outcome, outcome.Reason)
	default:
		outcome.Decision = DecisionReview
		if outcome.Reason == "" {
			outcome.Reason = "business verification pending operator review"
		}
		return w.park(ctx, app, outcome, outcome.Reason)
	}
}

// runBankLink: ensure the customer has at least one linked external
// funding source before underwriting can read cash-flow data. We
// don't initiate the link here - the user completes the vendor flow
// (Plaid Link, etc.) via the customer app and we observe the result.
// No links yet → park for review so the saga doesn't decline a
// customer who simply hasn't finished the UI step.
func (w *Workers) runBankLink(ctx context.Context, app *Application) error {
	linker := w.linkerFor(ctx, app.CustomerID)
	if linker == nil {
		outcome := Outcome{
			Step:     StepBankLink,
			Decision: DecisionApproved,
			Reason:   "stub: resolver not configured; bank link step skipped",
			At:       time.Now().UTC(),
		}
		return w.advance(ctx, app, outcome, StatusUnderwrite, StepUnderwrite)
	}

	links, err := linker.ListLinks(ctx, app.CustomerID)
	if err != nil {
		return fmt.Errorf("onboarding: list bank links: %w", err)
	}
	if len(links) == 0 {
		outcome := Outcome{
			Step:     StepBankLink,
			Decision: DecisionReview,
			Reason:   "no linked bank account; customer must complete the Plaid Link flow",
			At:       time.Now().UTC(),
		}
		return w.park(ctx, app, outcome, "awaiting bank link from customer")
	}

	outcome := Outcome{
		Step:     StepBankLink,
		Decision: DecisionApproved,
		Reason:   fmt.Sprintf("%d linked account(s) detected", len(links)),
		VendorID: string(links[0].ID),
		At:       time.Now().UTC(),
	}
	return w.advance(ctx, app, outcome, StatusUnderwrite, StepUnderwrite)
}

// runUnderwrite: assign a credit limit. When the underwriting
// engine + a linker are configured we pull 90 days of transactions
// from the customer's first linked bank account, build §12.4
// factors, and persist a real tiered decision. Otherwise we fall
// back to a conservative $5,000 stub so the saga can still complete
// in environments without a configured resolver.
func (w *Workers) runUnderwrite(ctx context.Context, app *Application) error {
	linker := w.linkerFor(ctx, app.CustomerID)
	if w.underwriting == nil || linker == nil {
		const stubLimitUSD = int64(5_000_00)
		outcome := Outcome{
			Step:     StepUnderwrite,
			Decision: DecisionApproved,
			Reason:   fmt.Sprintf("stub: assigned $%d limit (underwriting engine not configured)", stubLimitUSD/100),
			At:       time.Now().UTC(),
		}
		if err := w.store.recordOutcome(ctx, app.ID, outcome, StatusProvision, StepProvision, stubLimitUSD, ""); err != nil {
			return err
		}
		w.writeAudit(ctx, app, outcome)
		return w.engine.InsertOnboardingStep(ctx, StepArgs{ApplicationID: string(app.ID), Step: string(StepProvision)})
	}

	links, err := linker.ListLinks(ctx, app.CustomerID)
	if err != nil {
		return fmt.Errorf("onboarding: list links for underwriting: %w", err)
	}
	if len(links) == 0 {
		// Should not happen - runBankLink parks when there are no
		// links - but guard rather than divide by zero.
		outcome := Outcome{
			Step:     StepUnderwrite,
			Decision: DecisionReview,
			Reason:   "no linked bank account; cannot underwrite",
			At:       time.Now().UTC(),
		}
		return w.park(ctx, app, outcome, "underwriting requires a linked bank account")
	}

	now := time.Now().UTC()
	txns, err := linker.ListTransactions(ctx, bank_linking.ListTransactionsRequest{
		LinkID: links[0].ID,
		From:   now.AddDate(0, 0, -90),
		To:     now,
		Limit:  10_000,
	})
	if err != nil {
		return fmt.Errorf("onboarding: list transactions for underwriting: %w", err)
	}

	currency := links[0].BalanceCurrent.Currency()
	if currency == "" {
		currency = money.USD
	}
	factors := buildUnderwritingFactors(links[0], txns, now)
	industry := w.lookupIndustryNAICS(ctx, app.LegalEntityID)
	if industry != "" {
		factors.IndustryNAICS = industry
		factors.IndustryMultiplier = industryMultiplier(industry)
	}

	decision, err := w.underwriting.Decide(ctx, underwriting.Request{
		CustomerID:          app.CustomerID,
		LegalEntityID:       app.LegalEntityID,
		Factors:             factors,
		RequestedLimitMinor: 0, // application has no requested limit field today
		Currency:            currency,
	})
	if err != nil {
		return fmt.Errorf("onboarding: underwriting decide: %w", err)
	}

	if decision.Tier == underwriting.TierDecline {
		outcome := Outcome{
			Step:     StepUnderwrite,
			Decision: DecisionDeclined,
			Reason:   decision.Reasoning,
			VendorID: string(decision.ID),
			At:       now,
		}
		if err := w.store.recordOutcome(ctx, app.ID, outcome, StatusDeclined, "", 0, decision.Reasoning); err != nil {
			return err
		}
		w.writeAudit(ctx, app, outcome)
		return nil
	}

	outcome := Outcome{
		Step:     StepUnderwrite,
		Decision: DecisionApproved,
		Reason:   decision.Reasoning,
		VendorID: string(decision.ID),
		At:       now,
	}
	if err := w.store.recordOutcome(ctx, app.ID, outcome, StatusProvision, StepProvision, decision.ApprovedLimitMinor, string(decision.Currency)); err != nil {
		return err
	}
	w.writeAudit(ctx, app, outcome)
	return w.engine.InsertOnboardingStep(ctx, StepArgs{ApplicationID: string(app.ID), Step: string(StepProvision)})
}

// buildUnderwritingFactors aggregates 90 days of bank transactions
// into the cash-flow factors §12.4 needs. Sign convention from the
// port: positive Amount = outflow from customer.
func buildUnderwritingFactors(link bank_linking.LinkedAccount, txns []bank_linking.Transaction, now time.Time) underwriting.Factors {
	var inflowMinor, outflowMinor int64
	for _, t := range txns {
		if t.Pending {
			continue
		}
		amt := t.Amount.Minor()
		if amt > 0 {
			outflowMinor += amt
		} else {
			inflowMinor += -amt
		}
	}
	// 90-day window collapses to monthly averages.
	monthlyIn := inflowMinor / 3
	monthlyOut := outflowMinor / 3
	burn := monthlyOut - monthlyIn // positive when spending exceeds inflows
	if burn < 0 {
		burn = 0
	}
	current := link.BalanceCurrent.Minor()
	avg := current // single point today; full balance-history pull is a later refinement
	minBal := current
	var runway float64
	if burn > 0 {
		runway = float64(current) / float64(burn)
	} else {
		runway = 36 // no burn ⇒ effectively unlimited runway, cap at 3y for the formula
	}
	return underwriting.Factors{
		AvgBalanceMinor:      avg,
		MinBalanceMinor:      minBal,
		MonthlyInflowsMinor:  monthlyIn,
		MonthlyOutflowsMinor: monthlyOut,
		BurnMinor:            burn,
		RunwayMonths:         runway,
		IndustryMultiplier:   1.0,
		StageMultiplier:      1.0,
	}
}

// industryMultiplier maps a NAICS prefix to a risk adjustment.
// Conservative defaults; the spec hints at a per-tier multiplier
// table this can grow into.
func industryMultiplier(naics string) float64 {
	if len(naics) < 2 {
		return 1.0
	}
	switch naics[:2] {
	case "54": // Professional services
		return 1.10
	case "51": // Information / SaaS
		return 1.05
	case "52": // Finance / insurance - extra scrutiny
		return 0.80
	case "72": // Accommodation / food services
		return 0.85
	case "23": // Construction
		return 0.90
	default:
		return 1.0
	}
}

// lookupIndustryNAICS reads the legal entity's industry code, or
// returns "" on miss/error so the multiplier defaults to 1.0.
func (w *Workers) lookupIndustryNAICS(ctx context.Context, entityID ids.LegalEntityID) string {
	if w.store == nil || w.store.pool == nil || entityID == "" {
		return ""
	}
	var naics *string
	err := w.store.pool.QueryRow(ctx,
		`SELECT industry_naics FROM legal_entities WHERE id = $1`, string(entityID),
	).Scan(&naics)
	if err != nil || naics == nil {
		return ""
	}
	return *naics
}

// runProvision: provision the first card and mark the application
// provisioned. With a resolver + ledger configured, this issues a
// real virtual card against a newly minted funding account through
// cards.Issuer (Lithic sandbox in non-local tiers). The cards saga
// then dispatches the welcome notification asynchronously.
func (w *Workers) runProvision(ctx context.Context, app *Application) error {
	issuer := w.issuerFor(ctx, app.CustomerID)
	if issuer == nil || w.ledger == nil {
		outcome := Outcome{
			Step:     StepProvision,
			Decision: DecisionApproved,
			Reason:   "stub: resolver/ledger not configured; provisioning recorded without card issuance",
			At:       time.Now().UTC(),
		}
		if err := w.store.recordOutcome(ctx, app.ID, outcome, StatusProvisioned, "", 0, ""); err != nil {
			return err
		}
		w.writeAudit(ctx, app, outcome)
		return nil
	}

	// Provision needs an entity and a cardholder. Missing either is
	// an operator-review situation, not a decline.
	if app.LegalEntityID == "" || app.PrimaryUserID == "" {
		outcome := Outcome{
			Step:     StepProvision,
			Decision: DecisionReview,
			Reason:   "missing legal entity or primary user; cannot issue starter card",
			At:       time.Now().UTC(),
		}
		return w.park(ctx, app, outcome, "missing entity/cardholder for provision")
	}

	limitMinor := app.CreditLimitMinor
	if limitMinor <= 0 {
		limitMinor = 5_000_00 // $5,000 conservative starter limit
	}
	currency := money.Currency(app.CreditCurrency)
	if currency == "" {
		currency = money.USD
	}

	funding, err := w.ledger.CreateAccount(ctx, ledger.CreateAccountRequest{
		LegalEntityID:    app.LegalEntityID,
		Type:             ledger.AccountAsset,
		Currency:         currency,
		Name:             "onboarding starter card funding",
		ExternalRef:      "onboarding:" + string(app.ID),
		CreditLimitMinor: limitMinor,
	})
	if err != nil {
		return fmt.Errorf("onboarding: provision funding account: %w", err)
	}

	card, err := issuer.CreateCard(ctx, cards.CreateCardRequest{
		CardholderID:     app.PrimaryUserID,
		LegalEntityID:    app.LegalEntityID,
		FundingAccountID: funding.ID,
		Type:             cards.CardTypeVirtual,
		Limit:            money.New(limitMinor, currency),
		Nickname:         "Starter",
	})
	if err != nil {
		return fmt.Errorf("onboarding: issue starter card: %w", err)
	}

	outcome := Outcome{
		Step:     StepProvision,
		Decision: DecisionApproved,
		Reason:   fmt.Sprintf("issued starter virtual card \u2022\u2022\u2022\u2022%s", card.Last4),
		VendorID: string(card.ID),
		At:       time.Now().UTC(),
	}
	if err := w.store.recordOutcome(ctx, app.ID, outcome, StatusProvisioned, "", 0, ""); err != nil {
		return err
	}
	w.writeAudit(ctx, app, outcome)

	// Best-effort: hand off to the cards saga for the welcome email.
	// Failure here is logged but does not undo the issuance - the
	// card exists and the customer can be re-notified manually.
	if w.cardsSaga != nil {
		email := w.lookupCardholderEmail(ctx, card.CardholderID)
		if err := w.cardsSaga.InsertCardIssued(ctx, cardsdomain.IssuedArgsFor(
			card.ID, card.CardholderID, card.LegalEntityID,
			email, card.Last4, card.Nickname,
		)); err != nil {
			slog.WarnContext(ctx, "onboarding: cards saga enqueue failed",
				"application_id", app.ID, "card_id", card.ID, "err", err)
		}
	}
	return nil
}

// linkerFor returns the per-customer bank_linking adapter via the
// resolver, or nil when no resolver is configured.
func (w *Workers) linkerFor(ctx context.Context, customerID ids.CustomerID) bank_linking.Linker {
	if w.resolver == nil {
		return nil
	}
	return w.resolver.BankLinker(ctx, &customerID)
}

// issuerFor returns the per-customer cards adapter via the resolver,
// or nil when no resolver is configured.
func (w *Workers) issuerFor(ctx context.Context, customerID ids.CustomerID) cards.Issuer {
	if w.resolver == nil {
		return nil
	}
	return w.resolver.CardIssuer(ctx, &customerID)
}

// individualVerifierFor returns the per-customer KYC adapter via the
// resolver, or nil when no resolver is configured.
func (w *Workers) individualVerifierFor(ctx context.Context, customerID ids.CustomerID) identity.IndividualVerifier {
	if w.resolver == nil {
		return nil
	}
	return w.resolver.IndividualVerifier(ctx, &customerID)
}

// businessVerifierFor returns the per-customer KYB adapter via the
// resolver, or nil when no resolver is configured.
func (w *Workers) businessVerifierFor(ctx context.Context, customerID ids.CustomerID) identity.BusinessVerifier {
	if w.resolver == nil {
		return nil
	}
	return w.resolver.BusinessVerifier(ctx, &customerID)
}

// userProfile is the small projection runKYC needs from the users
// table - enough to give the identity adapter a realistic-looking
// inquiry payload. Empty fields are fine; the local KYC adapter
// degrades to "approved" on missing data.
type userProfile struct {
	email     string
	firstName string
	lastName  string
}

func (w *Workers) lookupUserProfile(ctx context.Context, userID ids.UserID) userProfile {
	var p userProfile
	if w.store == nil || w.store.pool == nil || userID == "" {
		return p
	}
	var first, last *string
	err := w.store.pool.QueryRow(ctx,
		`SELECT email, first_name, last_name FROM users WHERE id = $1`, string(userID),
	).Scan(&p.email, &first, &last)
	if err != nil {
		slog.WarnContext(ctx, "onboarding: user profile lookup failed",
			"user_id", userID, "err", err)
		return p
	}
	if first != nil {
		p.firstName = *first
	}
	if last != nil {
		p.lastName = *last
	}
	return p
}

// entityProfile is the small projection runKYB needs from the
// legal_entities table. The local KYB adapter sends a Review when
// tax_id is empty; for the prototype, we substitute a deterministic
// placeholder so demo entities created without a real tax_id still
// proceed past KYB instead of stalling in review.
type entityProfile struct {
	legalName        string
	taxID            string
	stateOfFormation string
	country          string
	entityType       string
}

func (w *Workers) lookupEntityProfile(ctx context.Context, entityID ids.LegalEntityID) entityProfile {
	p := entityProfile{country: "US"}
	if w.store == nil || w.store.pool == nil || entityID == "" {
		return p
	}
	var (
		state    *string
		taxIDRaw []byte
	)
	err := w.store.pool.QueryRow(ctx, `
        SELECT legal_name, tax_id_encrypted, state_of_formation, country, entity_type
          FROM legal_entities WHERE id = $1
    `, string(entityID)).Scan(&p.legalName, &taxIDRaw, &state, &p.country, &p.entityType)
	if err != nil {
		slog.WarnContext(ctx, "onboarding: entity profile lookup failed",
			"entity_id", entityID, "err", err)
		return p
	}
	if state != nil {
		p.stateOfFormation = *state
	}
	if len(taxIDRaw) > 0 {
		p.taxID = string(taxIDRaw)
	} else {
		// Deterministic placeholder so the local KYB adapter doesn't
		// park demo entities for missing tax_id. Real adapters ignore
		// this and rely on whatever the vendor returned.
		p.taxID = "prototype-tax-id-" + string(entityID)
	}
	if p.country == "" {
		p.country = "US"
	}
	return p
}

// lookupCardholderEmail fetches the cardholder's email for the
// welcome-notification saga. Returns empty on miss; the saga skips
// (with a log) when the email is empty rather than retrying.
func (w *Workers) lookupCardholderEmail(ctx context.Context, userID ids.UserID) string {
	if w.store == nil || w.store.pool == nil || userID == "" {
		return ""
	}
	var email string
	err := w.store.pool.QueryRow(ctx, `SELECT email FROM users WHERE id = $1`, string(userID)).Scan(&email)
	if err != nil {
		slog.WarnContext(ctx, "onboarding: cardholder email lookup failed",
			"user_id", userID, "err", err)
		return ""
	}
	return email
}

// advance is the happy-path helper: record an approved outcome and
// enqueue the next step.
func (w *Workers) advance(ctx context.Context, app *Application, outcome Outcome, nextStatus Status, nextStep Step) error {
	if err := w.store.recordOutcome(ctx, app.ID, outcome, nextStatus, nextStep, 0, ""); err != nil {
		return err
	}
	w.writeAudit(ctx, app, outcome)
	if nextStep == "" {
		return nil
	}
	return w.engine.InsertOnboardingStep(ctx, StepArgs{ApplicationID: string(app.ID), Step: string(nextStep)})
}

// park pushes the application into 'review' and stops the saga.
// An operator action (in Sudo) is required to re-enqueue.
func (w *Workers) park(ctx context.Context, app *Application, outcome Outcome, reason string) error {
	if err := w.store.recordOutcome(ctx, app.ID, outcome, StatusReview, "", 0, reason); err != nil {
		return err
	}
	w.writeAudit(ctx, app, outcome)
	return nil
}

// decline pushes the application into 'declined' and stops the saga.
// Terminal state - no operator action revives a declined application;
// the customer must reapply.
func (w *Workers) decline(ctx context.Context, app *Application, outcome Outcome, reason string) error {
	if err := w.store.recordOutcome(ctx, app.ID, outcome, StatusDeclined, "", 0, reason); err != nil {
		return err
	}
	w.writeAudit(ctx, app, outcome)
	return nil
}

// writeAudit best-effort writes an audit row. Failure is logged
// but does not fail the job; the application table is the
// authoritative state record.
func (w *Workers) writeAudit(ctx context.Context, app *Application, outcome Outcome) {
	if w.audit == nil {
		return
	}
	_, err := w.audit.Write(ctx, audit.Event{
		ActorType:     audit.ActorSystem,
		ActorID:       "onboarding.step_worker",
		CustomerID:    app.CustomerID,
		LegalEntityID: app.LegalEntityID,
		SubjectType:   "application",
		SubjectID:     string(app.ID),
		EventType:     "onboarding." + string(outcome.Step),
		Payload: map[string]any{
			"decision":  outcome.Decision,
			"reason":    outcome.Reason,
			"vendor_id": outcome.VendorID,
		},
	})
	if err != nil {
		slog.WarnContext(ctx, "onboarding: audit write failed",
			"application_id", app.ID, "step", outcome.Step, "err", err)
	}
}
