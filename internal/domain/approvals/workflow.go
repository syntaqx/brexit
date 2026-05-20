package approvals

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/riverqueue/river"

	"github.com/syntaqx/brexit/internal/platform/ids"
)

// Engine is the slice of workflows.Engine's underlying River client
// the Store needs to enqueue expiry jobs. Kept local + small so the
// approvals package doesn't depend on the broader workflows port
// abstraction.
//
// Implemented by *internal/adapters/workflows/postgres.Adapter.
type Engine interface {
	// InsertExpire schedules a one-shot job that will flip a pending
	// approval to expired at the supplied time. The job is idempotent:
	// if the approval has already been decided when it fires, it
	// no-ops.
	InsertExpire(ctx context.Context, id ids.ApprovalID, at time.Time) error
}

// WithEngine attaches a workflows engine to the Store so that
// Create-with-ExpiresIn schedules a durable expiry job. Returns the
// receiver for chaining at construction time. Calling with a nil
// engine clears any previously attached engine.
//
// The Store still works without an engine: Create just won't schedule
// anything, and expiries are then a caller responsibility (e.g. a
// cron or manual sweep). Production deploys always attach the engine.
func (s *Store) WithEngine(e Engine) *Store {
	s.engine = e
	return s
}

// Expire flips a pending approval to expired. Idempotent: a no-op
// against already-decided requests, returns ErrNotFound if the ID
// is unknown.
func (s *Store) Expire(ctx context.Context, id ids.ApprovalID) (*Request, error) {
	now := s.clock.Now()
	const q = `
		UPDATE approval_requests
		   SET status = 'expired', decided_at = $2
		 WHERE id = $1 AND status = 'pending'
	`
	tag, err := s.pool.Exec(ctx, q, string(id), now)
	if err != nil {
		return nil, fmt.Errorf("approvals: expire: %w", err)
	}
	if tag.RowsAffected() == 0 {
		// Either already decided or not found; Get distinguishes.
		return s.Get(ctx, id)
	}
	return s.Get(ctx, id)
}

// ExpireArgs is the River JobArgs for the approvals-expire worker.
// One job per approval ID, scheduled for the approval's ExpiresAt.
type ExpireArgs struct {
	ApprovalID string `json:"approval_id"`
}

// Kind satisfies river.JobArgs. Stays stable across worker versions
// so in-flight scheduled jobs survive deploys.
func (ExpireArgs) Kind() string { return "approvals.expire" }

// expireWorker executes ExpireArgs jobs.
type expireWorker struct {
	river.WorkerDefaults[ExpireArgs]
	store *Store
}

func (w *expireWorker) Work(ctx context.Context, job *river.Job[ExpireArgs]) error {
	id := ids.ApprovalID(job.Args.ApprovalID)
	r, err := w.store.Expire(ctx, id)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			slog.WarnContext(ctx, "approvals.expire: id not found, dropping", "approval_id", id)
			return nil
		}
		return err
	}
	// Either we flipped pending→expired, or it was already decided.
	slog.InfoContext(ctx, "approvals.expire: processed",
		"approval_id", id, "final_status", r.Status)
	return nil
}

// RegisterWorkers attaches the approvals worker set to a river.Workers
// registry. cmd/worker calls this before starting the River client.
func RegisterWorkers(workers *river.Workers, store *Store) {
	river.AddWorker(workers, &expireWorker{store: store})
}
