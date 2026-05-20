// Package cards is the domain wrapper around the cards capability port.
// It owns the cross-cutting orchestration that doesn't belong inside
// any single adapter - currently the card-issuance saga, a River
// workflow that fans out after a successful CreateCard to do the
// follow-up work that shouldn't block the synchronous response.
//
// The saga is the second River workflow in the system (after
// approvals.expire). Producer side: the HTTP handler in
// internal/api/cards.go enqueues an IssuedArgs job after CreateCard
// succeeds. Consumer side: cmd/worker registers the welcome worker
// and processes the job durably with retries.
//
// Steps the saga is responsible for (today the welcome notification
// is the only step actually wired; the others are the documented
// extension points so the next worker doesn't have to redesign the
// saga shape):
//
//  1. Send the cardholder a welcome notification (email today,
//     push when that adapter lands). Idempotent on (card_id, channel).
//  2. (Future) Emit an audit event with operator-readable context.
//  3. (Future) Schedule a vendor-side reconciliation check 30s out
//     so we catch any divergence between our card record and the
//     issuer's representation.
//
// Anything that MUST happen before the API returns (ledger funding
// account, the actual issuer.CreateCard call) stays in the handler.
// The saga is for everything that's safe to delay.
package cards

import (
	"context"
	"log/slog"

	"github.com/riverqueue/river"

	"github.com/syntaqx/brexit/internal/domain/audit"
	"github.com/syntaqx/brexit/internal/platform/ids"
	"github.com/syntaqx/brexit/internal/ports/notifications"
)

// Engine is the slice of workflows.Engine the API handler needs to
// enqueue the saga. Implemented by
// *internal/adapters/workflows/postgres.Adapter.
type Engine interface {
	// InsertCardIssued schedules the card-issuance saga for the given
	// card. Idempotent on card_id so retries don't duplicate the
	// welcome notification.
	InsertCardIssued(ctx context.Context, args IssuedArgs) error
}

// IssuedArgs is the River JobArgs for the card-issuance saga.
type IssuedArgs struct {
	CardID        string `json:"card_id"`
	CardholderID  string `json:"cardholder_id"`
	LegalEntityID string `json:"legal_entity_id"`
	// CardholderEmail is captured at enqueue time so the worker can
	// dispatch without re-resolving the user. Empty string means
	// the welcome email is skipped (logged but not retried).
	CardholderEmail string `json:"cardholder_email,omitempty"`
	Last4           string `json:"last4,omitempty"`
	Nickname        string `json:"nickname,omitempty"`
}

// Kind satisfies river.JobArgs. Stable across worker versions so
// in-flight jobs survive deploys.
func (IssuedArgs) Kind() string { return "cards.issued" }

// welcomeWorker dispatches the welcome notification for an issued
// card. Other future steps in the saga (audit, reconciliation) get
// their own worker types behind the same IssuedArgs so they share
// scheduling and retry semantics.
type welcomeWorker struct {
	river.WorkerDefaults[IssuedArgs]
	email notifications.Email
	from  string
	audit *audit.Store
}

func (w *welcomeWorker) Work(ctx context.Context, job *river.Job[IssuedArgs]) error {
	args := job.Args

	// 1. Audit event. Writes are idempotent at the saga level because
	//    IssuedArgs is unique-keyed on (card_id) in the queue; River
	//    won't re-enqueue the same job, so we won't write duplicate
	//    rows under normal operation. Re-runs from retry attempts
	//    will produce one row per attempt - acceptable for an
	//    append-only audit stream and a useful debugging signal.
	if w.audit != nil {
		if _, err := w.audit.Write(ctx, audit.Event{
			ActorType:     audit.ActorSystem,
			ActorID:       "cards.welcome_worker",
			LegalEntityID: ids.LegalEntityID(args.LegalEntityID),
			SubjectType:   "card",
			SubjectID:     args.CardID,
			EventType:     "cards.issued",
			Payload: map[string]any{
				"cardholder_id": args.CardholderID,
				"last4":         args.Last4,
				"nickname":      args.Nickname,
				"attempt":       job.Attempt,
			},
		}); err != nil {
			// Audit failures should not block the welcome email - log
			// and continue so the cardholder still hears from us.
			slog.WarnContext(ctx, "cards.issued: audit write failed",
				"card_id", args.CardID, "err", err)
		}
	}

	// 2. Welcome notification.
	if w.email == nil {
		slog.WarnContext(ctx, "cards.issued: no email adapter wired; skipping welcome",
			"card_id", args.CardID, "attempt", job.Attempt)
		return nil
	}
	if args.CardholderEmail == "" {
		slog.WarnContext(ctx, "cards.issued: cardholder email missing; skipping welcome",
			"card_id", args.CardID, "cardholder_id", args.CardholderID)
		return nil
	}
	subject := "Your Brexit card is ready"
	if args.Nickname != "" {
		subject = "Your Brexit card \"" + args.Nickname + "\" is ready"
	}
	text := "Your new Brexit card"
	if args.Last4 != "" {
		text += " ending in " + args.Last4
	}
	text += " has been issued and is ready to use.\n\n" +
		"Sign in to app.brexit.dev to view details, set spend controls, " +
		"or freeze the card if anything looks wrong.\n"
	_, err := w.email.Send(ctx, notifications.EmailMessage{
		From:           w.from,
		To:             []string{args.CardholderEmail},
		Subject:        subject,
		Text:           text,
		IdempotencyKey: "cards.issued:" + args.CardID,
		Tags: map[string]string{
			"event":           "cards.issued",
			"card_id":         args.CardID,
			"legal_entity_id": args.LegalEntityID,
		},
	})
	if err != nil {
		// Defer to River's retry policy - transient SMTP/HTTP failures
		// will retry on the configured backoff.
		return err
	}
	slog.InfoContext(ctx, "cards.issued: welcome dispatched",
		"card_id", args.CardID, "cardholder_id", args.CardholderID)
	return nil
}

// RegisterWorkers attaches the cards saga worker(s) to a river.Workers
// registry. cmd/worker calls this before starting the River client.
//
// email may be nil (notifications adapter not yet wired); the worker
// degrades gracefully with a logged warning and treats the job as
// complete so retries don't pile up. auditStore may also be nil for
// tests; production deploys always pass one so the customer timeline
// stays complete.
func RegisterWorkers(workers *river.Workers, email notifications.Email, fromAddress string, auditStore *audit.Store) {
	if fromAddress == "" {
		fromAddress = "cards@brexit.dev"
	}
	river.AddWorker(workers, &welcomeWorker{email: email, from: fromAddress, audit: auditStore})
}

// IssuedArgsFor is a convenience constructor for the producer side
// (API handler). Keeps the JSON field names in one place.
func IssuedArgsFor(cardID ids.CardID, cardholderID ids.UserID, entityID ids.LegalEntityID,
	email, last4, nickname string) IssuedArgs {
	return IssuedArgs{
		CardID:          string(cardID),
		CardholderID:    string(cardholderID),
		LegalEntityID:   string(entityID),
		CardholderEmail: email,
		Last4:           last4,
		Nickname:        nickname,
	}
}
