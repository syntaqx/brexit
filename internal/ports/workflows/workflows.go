// Package workflows is the capability port for durable, async work:
// scheduled jobs, retries, periodic crons, and state-machine workflows
// (onboarding, bill payment, card issuance, disputes, etc.).
//
// The architecture deliberately does NOT mandate Temporal. The default
// adapter is `postgres`, which uses River
// (https://riverqueue.com) on top of the existing brexit-pg cluster.
// This keeps the operational footprint to one database for the
// prototype and the full path to mid-market scale, with no monthly
// SaaS cost. A `temporal` adapter is left as a documented stub
// (`internal/adapters/workflows/temporal/`) for the day a specific
// workflow or customer demands the workflow-as-code authoring model
// or the Temporal UI/visibility tooling.
//
// Per Brexit's capability-port pattern, swapping any single workflow
// to Temporal is a per-customer (or per-workflow) config flip -
// domain code never imports either implementation directly.
package workflows

import (
	"context"
	"errors"
	"time"
)

// Kind identifies which workflow/job type to run. Each concrete worker
// declares its own Kind constant in the domain that owns it
// (e.g. workflows/bill_payment, workflows/onboarding).
type Kind string

// RunID is the engine's identifier for an enqueued job or workflow run.
// For the River adapter this is the River job ID rendered as a string;
// for the Temporal adapter (when added) it would be the workflow ID.
type RunID string

// Engine is the workflow capability port. Implementations are
// expected to be safe for concurrent use.
type Engine interface {
	// Enqueue schedules a one-shot job. The payload is opaque to the
	// engine - workers decode it. ScheduledAt may be in the past
	// (interpreted as "run now").
	Enqueue(ctx context.Context, kind Kind, payload []byte, opts EnqueueOptions) (RunID, error)

	// SchedulePeriodic registers a cron-style recurring job that the
	// engine fires on the given interval. Returns an error if a
	// schedule with the same kind+name already exists.
	SchedulePeriodic(ctx context.Context, kind Kind, name string, interval time.Duration, payload []byte) error

	// Cancel cancels an enqueued or in-flight run. Best-effort: a job
	// already executing may complete normally before cancellation
	// takes effect.
	Cancel(ctx context.Context, runID RunID, reason string) error
}

// EnqueueOptions controls per-enqueue behavior. Zero value is valid
// and means "run now, default queue, no uniqueness, default retry."
type EnqueueOptions struct {
	// Queue routes the job to a named pool (e.g. "default", "ocr",
	// "rails"). Empty string means the default queue.
	Queue string

	// ScheduledAt defers execution until the given time. Zero
	// means "run now."
	ScheduledAt time.Time

	// MaxAttempts overrides the engine default. Zero means use the
	// engine default (typically 25 with exponential backoff for
	// River).
	MaxAttempts int

	// UniqueKey, when non-empty, deduplicates against any other job
	// with the same kind+UniqueKey that is currently pending or
	// running. Use for at-most-once enqueue semantics (e.g.
	// "credit_monitoring:cus_abc:2026-05-19").
	UniqueKey string
}

// ErrNotFound is returned when a RunID does not exist in the engine.
var ErrNotFound = errors.New("workflows: run not found")
