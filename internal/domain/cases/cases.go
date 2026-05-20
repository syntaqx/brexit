// Package cases is the customer-support / case-management domain
// behind Sudo Ops' /ops/disputes and /cases/* surfaces and the
// customer app's "Get help" flows. Cases are owned by a customer
// and may reference a transaction, card, or other entity. Activity
// on a case lands in case_events.
package cases

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/syntaqx/brexit/internal/platform/ids"
)

// Status of a case.
type Status string

const (
	StatusOpen     Status = "open"
	StatusPending  Status = "pending"
	StatusResolved Status = "resolved"
	StatusClosed   Status = "closed"
)

// Priority of a case.
type Priority string

const (
	PriorityLow    Priority = "low"
	PriorityNormal Priority = "normal"
	PriorityHigh   Priority = "high"
	PriorityUrgent Priority = "urgent"
)

// ActorType for case_events.
type ActorType string

const (
	ActorOperator ActorType = "operator"
	ActorUser     ActorType = "user"
	ActorSystem   ActorType = "system"
)

// Case is the persisted case row.
type Case struct {
	ID                   ids.CaseID
	CustomerID           ids.CustomerID
	Subject              string
	Status               Status
	Priority             Priority
	Category             string
	AssignedTo           ids.OperatorID // empty when unassigned
	RelatedTransactionID ids.TransactionID
	RelatedCardID        ids.CardID
	SLAFirstResponseAt   *time.Time
	SLAResolvedAt        *time.Time
	CreatedAt            time.Time
	UpdatedAt            time.Time
	ClosedAt             *time.Time
}

// Event is one row in case_events.
type Event struct {
	ID        int64
	CaseID    ids.CaseID
	ActorType ActorType
	ActorID   string
	EventType string
	Body      string
	Metadata  map[string]any
	CreatedAt time.Time
}

// Store wraps the cases / case_events tables.
type Store struct{ pool *pgxpool.Pool }

// NewStore constructs a Store.
func NewStore(pool *pgxpool.Pool) *Store { return &Store{pool: pool} }

// ErrNotFound is returned for missing case lookups.
var ErrNotFound = errors.New("cases: not found")

// CreateRequest is the input to Store.Create.
type CreateRequest struct {
	CustomerID           ids.CustomerID
	Subject              string
	Priority             Priority
	Category             string
	RelatedTransactionID ids.TransactionID
	RelatedCardID        ids.CardID
}

// Create inserts a new case.
func (s *Store) Create(ctx context.Context, req CreateRequest) (*Case, error) {
	if req.Subject == "" {
		return nil, errors.New("cases: subject required")
	}
	if req.CustomerID == "" {
		return nil, errors.New("cases: customer required")
	}
	if req.Priority == "" {
		req.Priority = PriorityNormal
	}
	if req.Category == "" {
		req.Category = "general"
	}
	c := &Case{
		ID:                   ids.NewCaseID(),
		CustomerID:           req.CustomerID,
		Subject:              req.Subject,
		Status:               StatusOpen,
		Priority:             req.Priority,
		Category:             req.Category,
		RelatedTransactionID: req.RelatedTransactionID,
		RelatedCardID:        req.RelatedCardID,
	}
	err := s.pool.QueryRow(ctx, `
		INSERT INTO cases (id, customer_id, subject, status, priority, category,
		                   related_transaction_id, related_card_id)
		VALUES ($1, $2, $3, 'open', $4, $5, NULLIF($6,''), NULLIF($7,''))
		RETURNING created_at, updated_at
	`, string(c.ID), string(c.CustomerID), c.Subject, string(c.Priority), c.Category,
		string(c.RelatedTransactionID), string(c.RelatedCardID),
	).Scan(&c.CreatedAt, &c.UpdatedAt)
	if err != nil {
		return nil, fmt.Errorf("cases: insert: %w", err)
	}
	return c, nil
}

// Get loads a case by id.
func (s *Store) Get(ctx context.Context, id ids.CaseID) (*Case, error) {
	c := &Case{ID: id}
	var assigned, relTxn, relCard *string
	err := s.pool.QueryRow(ctx, `
		SELECT customer_id, subject, status, priority, category,
		       assigned_to, related_transaction_id, related_card_id,
		       sla_first_response_at, sla_resolved_at,
		       created_at, updated_at, closed_at
		FROM cases WHERE id = $1
	`, string(id)).Scan(
		&c.CustomerID, &c.Subject, &c.Status, &c.Priority, &c.Category,
		&assigned, &relTxn, &relCard,
		&c.SLAFirstResponseAt, &c.SLAResolvedAt,
		&c.CreatedAt, &c.UpdatedAt, &c.ClosedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("cases: get: %w", err)
	}
	if assigned != nil {
		c.AssignedTo = ids.OperatorID(*assigned)
	}
	if relTxn != nil {
		c.RelatedTransactionID = ids.TransactionID(*relTxn)
	}
	if relCard != nil {
		c.RelatedCardID = ids.CardID(*relCard)
	}
	return c, nil
}

// ListFilter narrows List results.
type ListFilter struct {
	CustomerID ids.CustomerID
	Status     Status
	AssignedTo ids.OperatorID
	Limit      int
}

// List returns matching cases newest-first.
func (s *Store) List(ctx context.Context, f ListFilter) ([]Case, error) {
	args := make([]any, 0, 4)
	where := ""
	add := func(col string, val string) {
		args = append(args, val)
		clause := fmt.Sprintf("%s = $%d", col, len(args))
		if where == "" {
			where = " WHERE " + clause
		} else {
			where += " AND " + clause
		}
	}
	if f.CustomerID != "" {
		add("customer_id", string(f.CustomerID))
	}
	if f.Status != "" {
		add("status", string(f.Status))
	}
	if f.AssignedTo != "" {
		add("assigned_to", string(f.AssignedTo))
	}
	limit := f.Limit
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	args = append(args, limit)
	q := `
		SELECT id, customer_id, subject, status, priority, category,
		       assigned_to, related_transaction_id, related_card_id,
		       sla_first_response_at, sla_resolved_at,
		       created_at, updated_at, closed_at
		FROM cases` + where + fmt.Sprintf(`
		ORDER BY created_at DESC LIMIT $%d`, len(args))
	rows, err := s.pool.Query(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("cases: list: %w", err)
	}
	defer rows.Close()
	out := make([]Case, 0, limit)
	for rows.Next() {
		var c Case
		var assigned, relTxn, relCard *string
		if err := rows.Scan(
			&c.ID, &c.CustomerID, &c.Subject, &c.Status, &c.Priority, &c.Category,
			&assigned, &relTxn, &relCard,
			&c.SLAFirstResponseAt, &c.SLAResolvedAt,
			&c.CreatedAt, &c.UpdatedAt, &c.ClosedAt,
		); err != nil {
			return nil, fmt.Errorf("cases: scan: %w", err)
		}
		if assigned != nil {
			c.AssignedTo = ids.OperatorID(*assigned)
		}
		if relTxn != nil {
			c.RelatedTransactionID = ids.TransactionID(*relTxn)
		}
		if relCard != nil {
			c.RelatedCardID = ids.CardID(*relCard)
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// UpdateStatusRequest mutates a case's status with optional close.
type UpdateStatusRequest struct {
	ID     ids.CaseID
	Status Status
}

// UpdateStatus changes a case's status and stamps closed_at when
// transitioning to closed.
func (s *Store) UpdateStatus(ctx context.Context, req UpdateStatusRequest) error {
	var closedAt any
	if req.Status == StatusClosed {
		closedAt = time.Now().UTC()
	}
	_, err := s.pool.Exec(ctx, `
		UPDATE cases SET status = $2,
		                 closed_at = COALESCE($3::timestamptz, closed_at),
		                 updated_at = now()
		WHERE id = $1
	`, string(req.ID), string(req.Status), closedAt)
	if err != nil {
		return fmt.Errorf("cases: update status: %w", err)
	}
	return nil
}

// Assign sets the operator owner. Pass "" to unassign.
func (s *Store) Assign(ctx context.Context, id ids.CaseID, op ids.OperatorID) error {
	var v any
	if op != "" {
		v = string(op)
	}
	_, err := s.pool.Exec(ctx,
		`UPDATE cases SET assigned_to = $2, updated_at = now() WHERE id = $1`,
		string(id), v)
	if err != nil {
		return fmt.Errorf("cases: assign: %w", err)
	}
	return nil
}

// AppendEvent records a comment, status change, or system event on
// the case.
func (s *Store) AppendEvent(ctx context.Context, ev Event) (*Event, error) {
	if ev.CaseID == "" || ev.EventType == "" || ev.ActorType == "" {
		return nil, errors.New("cases: case_id, event_type, actor_type required")
	}
	var metaBytes []byte
	if len(ev.Metadata) > 0 {
		b, err := json.Marshal(ev.Metadata)
		if err != nil {
			return nil, fmt.Errorf("cases: encode metadata: %w", err)
		}
		metaBytes = b
	}
	var actorID any
	if ev.ActorID != "" {
		actorID = ev.ActorID
	}
	err := s.pool.QueryRow(ctx, `
		INSERT INTO case_events (case_id, actor_type, actor_id, event_type, body, metadata)
		VALUES ($1, $2, $3, $4, NULLIF($5,''), $6)
		RETURNING id, created_at
	`, string(ev.CaseID), string(ev.ActorType), actorID, ev.EventType, ev.Body, metaBytes,
	).Scan(&ev.ID, &ev.CreatedAt)
	if err != nil {
		return nil, fmt.Errorf("cases: insert event: %w", err)
	}
	// Bump updated_at on the parent so list-by-recency works.
	_, _ = s.pool.Exec(ctx, `UPDATE cases SET updated_at = now() WHERE id = $1`, string(ev.CaseID))
	return &ev, nil
}

// ListEvents returns the timeline for a case in chronological order.
func (s *Store) ListEvents(ctx context.Context, id ids.CaseID) ([]Event, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, actor_type, COALESCE(actor_id,''), event_type,
		       COALESCE(body,''), metadata, created_at
		FROM case_events WHERE case_id = $1 ORDER BY created_at
	`, string(id))
	if err != nil {
		return nil, fmt.Errorf("cases: list events: %w", err)
	}
	defer rows.Close()
	var out []Event
	for rows.Next() {
		ev := Event{CaseID: id}
		var metaBytes []byte
		if err := rows.Scan(&ev.ID, &ev.ActorType, &ev.ActorID, &ev.EventType, &ev.Body, &metaBytes, &ev.CreatedAt); err != nil {
			return nil, fmt.Errorf("cases: scan event: %w", err)
		}
		if len(metaBytes) > 0 {
			_ = json.Unmarshal(metaBytes, &ev.Metadata)
		}
		out = append(out, ev)
	}
	return out, rows.Err()
}
