// Package postgres implements workflows.Engine on top of River
// (https://riverqueue.com), using the existing Postgres cluster as
// the durable backing store.
//
// River gives us, all in one Postgres-backed package:
//
//   - durable job enqueue with at-least-once execution
//   - retries with exponential backoff
//   - scheduled-for-future jobs (durable timers)
//   - periodic/cron jobs
//   - unique jobs (idempotent enqueue)
//   - per-queue worker pools with their own concurrency
//   - a `riverui` dashboard we can mount inside Sudo
//
// State-machine workflows (onboarding, bill payment, etc.) compose
// on top of this primitive: each state transition is one River job,
// each durable wait is a scheduled job firing a signal, and the
// state itself lives in the domain's own table.
package postgres

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"
	"github.com/riverqueue/river/rivertype"

	"github.com/syntaqx/brexit/internal/domain/approvals"
	cardsdomain "github.com/syntaqx/brexit/internal/domain/cards"
	"github.com/syntaqx/brexit/internal/domain/onboarding"
	"github.com/syntaqx/brexit/internal/platform/ids"
	"github.com/syntaqx/brexit/internal/ports/workflows"
)

// Adapter is the River-backed implementation of workflows.Engine.
type Adapter struct {
	client *river.Client[pgx.Tx]
}

var _ workflows.Engine = (*Adapter)(nil)

// rawPayload is the engine-agnostic escape hatch for callers that
// don't want to define a typed River Args struct. Domain workers
// will define their own typed Args and call the River client
// directly; this exists so the workflows.Engine port has a sane
// generic Enqueue.
type rawPayload struct {
	TypeName workflows.Kind `json:"type"`
	Body     []byte         `json:"body,omitempty"`
}

// Kind satisfies river.JobArgs.
func (r rawPayload) Kind() string { return "brexit.raw:" + string(r.TypeName) }

// New constructs an Adapter wrapping a producer-only River client.
// cmd/api and other producer-only binaries should use this.
//
// For the worker process that ALSO executes jobs, call
// NewWithWorkers and supply the river.Workers registered by domain
// packages.
func New(pool *pgxpool.Pool) (*Adapter, error) {
	return NewWithWorkers(pool, nil)
}

// NewWithWorkers constructs an Adapter with a real river.Workers
// registry. Pass nil for a producer-only client.
func NewWithWorkers(pool *pgxpool.Pool, workers *river.Workers) (*Adapter, error) {
	cfg := &river.Config{}
	if workers != nil {
		cfg.Queues = map[string]river.QueueConfig{
			river.QueueDefault: {MaxWorkers: 25},
		}
		cfg.Workers = workers
	}
	c, err := river.NewClient(riverpgxv5.New(pool), cfg)
	if err != nil {
		return nil, fmt.Errorf("workflows/postgres: new client: %w", err)
	}
	return &Adapter{client: c}, nil
}

// Client returns the underlying river.Client. cmd/worker needs this
// to call Start; producers should never touch it.
func (a *Adapter) Client() *river.Client[pgx.Tx] { return a.client }

// Enqueue ships a payload as a generic rawPayload job. See the
// rawPayload comment for the trade-off vs typed River Args.
func (a *Adapter) Enqueue(ctx context.Context, kind workflows.Kind, payload []byte, opts workflows.EnqueueOptions) (workflows.RunID, error) {
	insertOpts := &river.InsertOpts{Queue: opts.Queue}
	if !opts.ScheduledAt.IsZero() {
		insertOpts.ScheduledAt = opts.ScheduledAt
	}
	if opts.MaxAttempts > 0 {
		insertOpts.MaxAttempts = opts.MaxAttempts
	}
	if opts.UniqueKey != "" {
		insertOpts.UniqueOpts = river.UniqueOpts{
			ByArgs: true,
			ByState: []rivertype.JobState{
				rivertype.JobStateAvailable,
				rivertype.JobStateRunning,
				rivertype.JobStateRetryable,
				rivertype.JobStateScheduled,
			},
		}
	}
	res, err := a.client.Insert(ctx, rawPayload{TypeName: kind, Body: payload}, insertOpts)
	if err != nil {
		return "", fmt.Errorf("workflows/postgres: insert: %w", err)
	}
	return workflows.RunID(strconv.FormatInt(res.Job.ID, 10)), nil
}

// SchedulePeriodic is a no-op at runtime: River's periodic-job
// registry is set at client-construction time. Domain packages
// declare their periodic jobs in cmd/worker via PeriodicJobs;
// calling this method at runtime is a misuse.
func (a *Adapter) SchedulePeriodic(_ context.Context, _ workflows.Kind, _ string, _ time.Duration, _ []byte) error {
	return errors.New("workflows/postgres: periodic jobs are declared at worker boot, not at runtime")
}

// Cancel best-effort-cancels a job by River job ID.
func (a *Adapter) Cancel(ctx context.Context, runID workflows.RunID, _ string) error {
	id, err := strconv.ParseInt(string(runID), 10, 64)
	if err != nil {
		return fmt.Errorf("workflows/postgres: bad run id %q: %w", runID, err)
	}
	if _, err := a.client.JobCancel(ctx, id); err != nil {
		return fmt.Errorf("workflows/postgres: cancel: %w", err)
	}
	return nil
}

// InsertExpire schedules an approvals.ExpireArgs job at the given
// time. Uniqueness is keyed on the approval ID so repeated calls
// (e.g., on retry) don't pile up duplicate timers.
//
// This satisfies the internal/domain/approvals.Engine interface.
// Kept here (rather than in the approvals package) so the typed
// River insert can use the producer-side client without exposing
// it across domain code.
func (a *Adapter) InsertExpire(ctx context.Context, id ids.ApprovalID, at time.Time) error {
	_, err := a.client.Insert(ctx, approvals.ExpireArgs{ApprovalID: string(id)}, &river.InsertOpts{
		ScheduledAt: at,
		Queue:       river.QueueDefault,
		MaxAttempts: 5,
		UniqueOpts: river.UniqueOpts{
			ByArgs: true,
			ByState: []rivertype.JobState{
				rivertype.JobStateAvailable,
				rivertype.JobStateRunning,
				rivertype.JobStateRetryable,
				rivertype.JobStateScheduled,
			},
		},
	})
	if err != nil {
		return fmt.Errorf("workflows/postgres: insert approvals.expire: %w", err)
	}
	return nil
}

// InsertCardIssued enqueues the card-issuance saga (cards.issued).
// Idempotent on card_id so an at-least-once producer (HTTP handler
// retried by a client) doesn't double-send the welcome notification.
//
// Satisfies internal/domain/cards.Engine.
func (a *Adapter) InsertCardIssued(ctx context.Context, args cardsdomain.IssuedArgs) error {
	_, err := a.client.Insert(ctx, args, &river.InsertOpts{
		Queue:       river.QueueDefault,
		MaxAttempts: 5,
		UniqueOpts: river.UniqueOpts{
			ByArgs: true,
			ByState: []rivertype.JobState{
				rivertype.JobStateAvailable,
				rivertype.JobStateRunning,
				rivertype.JobStateRetryable,
				rivertype.JobStateScheduled,
				rivertype.JobStateCompleted,
			},
		},
	})
	if err != nil {
		return fmt.Errorf("workflows/postgres: insert cards.issued: %w", err)
	}
	return nil
}

// InsertOnboardingStep enqueues one step of the onboarding saga.
// Uniqueness is by args so the same (application_id, step) pair
// can't be doubly enqueued while one is in flight. Once a step
// completes, a fresh enqueue of the SAME step is allowed - the
// saga itself is idempotent at the application-row level, and
// operators may legitimately re-run a step from Sudo.
//
// Satisfies internal/domain/onboarding.Engine.
func (a *Adapter) InsertOnboardingStep(ctx context.Context, args onboarding.StepArgs) error {
	_, err := a.client.Insert(ctx, args, &river.InsertOpts{
		Queue:       river.QueueDefault,
		MaxAttempts: 5,
		UniqueOpts: river.UniqueOpts{
			ByArgs: true,
			ByState: []rivertype.JobState{
				rivertype.JobStateAvailable,
				rivertype.JobStateRunning,
				rivertype.JobStateRetryable,
				rivertype.JobStateScheduled,
			},
		},
	})
	if err != nil {
		return fmt.Errorf("workflows/postgres: insert onboarding.step: %w", err)
	}
	return nil
}
