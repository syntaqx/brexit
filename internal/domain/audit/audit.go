// Package audit owns the append-only audit_events stream. Every
// cross-tenant operator read, every domain lifecycle transition, and
// every high-signal system action lands here so the operator console
// can render a complete timeline against any customer, entity, or
// subject (card, application, transaction, etc.).
//
// The store is intentionally thin: a single Write call that takes a
// fully-formed Event. Callers (workflow workers, API handlers, sudo
// handlers) build the event with the correct actor + subject context
// - this package doesn't try to be clever about inferring context
// from middleware. That makes the data model honest: what's in the
// row is what the caller asserted.
//
// Reads belong in the sudo console; no API surface here yet.
package audit

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/syntaqx/brexit/internal/platform/ids"
)

// ActorType classifies who performed the action.
type ActorType string

const (
	ActorOperator ActorType = "operator"
	ActorUser     ActorType = "user"
	ActorSystem   ActorType = "system"
)

// Event is an audit row in transit. Required fields: ActorType,
// SubjectType, SubjectID, EventType. Everything else is optional.
type Event struct {
	ActorType     ActorType
	ActorID       string // operator id / user id / worker name; may be empty for system
	CustomerID    ids.CustomerID
	LegalEntityID ids.LegalEntityID
	SubjectType   string // 'card', 'application', 'transaction', etc.
	SubjectID     string // string form of the subject id
	EventType     string // e.g. 'cards.issued'
	RequestID     string // optional, lets ops correlate to HTTP/webhook logs
	Payload       any    // marshaled to jsonb; nil → empty object
}

// Store writes events. Safe for concurrent use; the underlying insert
// is a single statement.
type Store struct {
	pool *pgxpool.Pool
}

// New constructs a Store. pool must be non-nil.
func New(pool *pgxpool.Pool) *Store {
	return &Store{pool: pool}
}

// Write appends an event. Returns the assigned id (positive on
// success; zero on failure). Empty ActorType, SubjectType, SubjectID,
// or EventType is a programmer error - the call returns an error
// rather than writing an unidentifiable row.
func (s *Store) Write(ctx context.Context, ev Event) (int64, error) {
	if ev.ActorType == "" || ev.SubjectType == "" || ev.SubjectID == "" || ev.EventType == "" {
		return 0, fmt.Errorf("audit: missing required field: actor_type=%q subject_type=%q subject_id=%q event_type=%q",
			ev.ActorType, ev.SubjectType, ev.SubjectID, ev.EventType)
	}
	payload := []byte("{}")
	if ev.Payload != nil {
		b, err := json.Marshal(ev.Payload)
		if err != nil {
			return 0, fmt.Errorf("audit: marshal payload: %w", err)
		}
		payload = b
	}

	var id int64
	err := s.pool.QueryRow(ctx, `
		INSERT INTO audit_events (
			actor_type, actor_id, customer_id, legal_entity_id,
			subject_type, subject_id, event_type, payload, request_id
		) VALUES ($1, NULLIF($2,''), NULLIF($3,''), NULLIF($4,''),
			$5, $6, $7, $8::jsonb, NULLIF($9,''))
		RETURNING id
	`, string(ev.ActorType), ev.ActorID,
		string(ev.CustomerID), string(ev.LegalEntityID),
		ev.SubjectType, ev.SubjectID, ev.EventType, payload, ev.RequestID,
	).Scan(&id)
	if err != nil {
		return 0, fmt.Errorf("audit: insert: %w", err)
	}
	return id, nil
}
