// Package approvals owns the request/approval lifecycle for spend and
// other multi-party-authorized actions. The store here is the read model
// every adapter (local in-process today, Temporal-backed later) writes
// to. The approvals capability is in-house;
// no vendor abstraction.
//
// The local adapter is the store itself: a pending request waits in
// `approval_requests` and external systems (the customer app, an
// operator UI, or eventually a Temporal workflow) decide it. When the
// Temporal adapter lands it will still project decisions back to this
// table so the operator console keeps a single read model.
package approvals

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/syntaqx/brexit/internal/platform/clock"
	"github.com/syntaqx/brexit/internal/platform/ids"
	"github.com/syntaqx/brexit/internal/platform/money"
)

// Kind classifies what's being approved.
type Kind string

const (
	KindSpend        Kind = "spend"
	KindBill         Kind = "bill"
	KindVendorChange Kind = "vendor_change"
	KindLimitChange  Kind = "limit_change"
)

// Status is the lifecycle state.
type Status string

const (
	StatusPending  Status = "pending"
	StatusApproved Status = "approved"
	StatusDenied   Status = "denied"
	StatusExpired  Status = "expired"
)

// Request is the in-memory representation of an approval row.
type Request struct {
	ID            ids.ApprovalID
	CustomerID    ids.CustomerID
	LegalEntityID ids.LegalEntityID
	Kind          Kind
	SubjectID     string
	RequestedBy   string
	Amount        money.Money
	Note          string
	Status        Status
	DecidedBy     string
	DecidedAt     *time.Time
	Reason        string
	ExpiresAt     *time.Time
	CreatedAt     time.Time
}

// CreateRequest is the input to Store.Create.
type CreateRequest struct {
	CustomerID    ids.CustomerID
	LegalEntityID ids.LegalEntityID
	Kind          Kind
	SubjectID     string
	RequestedBy   string
	Amount        money.Money
	Note          string
	ExpiresIn     time.Duration // optional; 0 = no expiry
}

// DecideRequest is the input to Store.Decide.
type DecideRequest struct {
	ID        ids.ApprovalID
	Approve   bool
	DecidedBy string
	Reason    string
}

// ErrNotFound is returned when an approval ID doesn't exist.
var ErrNotFound = errors.New("approvals: not found")

// ErrAlreadyDecided is returned when Decide is called on a non-pending
// request. Idempotent retries against the same decision get the existing
// row back, not this error.
var ErrAlreadyDecided = errors.New("approvals: already decided")

// Store is the Postgres-backed approval read model.
type Store struct {
	pool   *pgxpool.Pool
	clock  clock.Clock
	engine Engine // optional; nil = no durable expiry scheduling
}

// NewStore returns a Store backed by the given pool.
func NewStore(pool *pgxpool.Pool, clk clock.Clock) *Store {
	if clk == nil {
		clk = clock.System{}
	}
	return &Store{pool: pool, clock: clk}
}

// Create persists a new pending approval request.
func (s *Store) Create(ctx context.Context, req CreateRequest) (*Request, error) {
	now := s.clock.Now()
	var expires *time.Time
	if req.ExpiresIn > 0 {
		e := now.Add(req.ExpiresIn)
		expires = &e
	}
	r := &Request{
		ID:            ids.NewApprovalID(),
		CustomerID:    req.CustomerID,
		LegalEntityID: req.LegalEntityID,
		Kind:          req.Kind,
		SubjectID:     req.SubjectID,
		RequestedBy:   req.RequestedBy,
		Amount:        req.Amount,
		Note:          req.Note,
		Status:        StatusPending,
		ExpiresAt:     expires,
		CreatedAt:     now,
	}
	const q = `
		INSERT INTO approval_requests
			(id, customer_id, legal_entity_id, kind, subject_id, requested_by,
			 amount_minor, currency, note, status, expires_at, created_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)
	`
	_, err := s.pool.Exec(ctx, q,
		string(r.ID), string(r.CustomerID), string(r.LegalEntityID),
		string(r.Kind), r.SubjectID, r.RequestedBy,
		r.Amount.Minor(), string(r.Amount.Currency()), r.Note, string(r.Status),
		r.ExpiresAt, r.CreatedAt,
	)
	if err != nil {
		return nil, fmt.Errorf("approvals: create: %w", err)
	}
	// Schedule the durable expiry job when an engine is attached.
	// Failure to schedule does NOT fail Create: the row exists, an
	// operator can still expire it manually, and a sweep job can
	// clean up any rows that lost their timer. This trades a small
	// reliability hole for a much simpler hot path on Create.
	if s.engine != nil && r.ExpiresAt != nil {
		if err := s.engine.InsertExpire(ctx, r.ID, *r.ExpiresAt); err != nil {
			slog.WarnContext(ctx, "approvals: schedule expiry failed",
				"approval_id", r.ID, "err", err)
		}
	}
	return r, nil
}

// Get returns a request by ID.
func (s *Store) Get(ctx context.Context, id ids.ApprovalID) (*Request, error) {
	const q = `
		SELECT id, customer_id, legal_entity_id, kind, subject_id, requested_by,
		       amount_minor, currency, note, status, decided_by, decided_at,
		       reason, expires_at, created_at
		  FROM approval_requests WHERE id = $1
	`
	r := &Request{}
	var amount int64
	var currency string
	err := s.pool.QueryRow(ctx, q, string(id)).Scan(
		&r.ID, &r.CustomerID, &r.LegalEntityID, &r.Kind, &r.SubjectID, &r.RequestedBy,
		&amount, &currency, &r.Note, &r.Status, &r.DecidedBy, &r.DecidedAt,
		&r.Reason, &r.ExpiresAt, &r.CreatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("approvals: get: %w", err)
	}
	r.Amount = money.New(amount, money.Currency(currency))
	return r, nil
}

// ListPending returns pending approvals for a customer, newest first.
func (s *Store) ListPending(ctx context.Context, customerID ids.CustomerID, limit int) ([]Request, error) {
	if limit <= 0 {
		limit = 50
	}
	const q = `
		SELECT id, customer_id, legal_entity_id, kind, subject_id, requested_by,
		       amount_minor, currency, note, status, decided_by, decided_at,
		       reason, expires_at, created_at
		  FROM approval_requests
		 WHERE customer_id = $1 AND status = 'pending'
		 ORDER BY created_at DESC LIMIT $2
	`
	rows, err := s.pool.Query(ctx, q, string(customerID), limit)
	if err != nil {
		return nil, fmt.Errorf("approvals: list pending: %w", err)
	}
	defer rows.Close()
	var out []Request
	for rows.Next() {
		var r Request
		var amount int64
		var currency string
		if err := rows.Scan(
			&r.ID, &r.CustomerID, &r.LegalEntityID, &r.Kind, &r.SubjectID, &r.RequestedBy,
			&amount, &currency, &r.Note, &r.Status, &r.DecidedBy, &r.DecidedAt,
			&r.Reason, &r.ExpiresAt, &r.CreatedAt,
		); err != nil {
			return nil, fmt.Errorf("approvals: scan: %w", err)
		}
		r.Amount = money.New(amount, money.Currency(currency))
		out = append(out, r)
	}
	return out, rows.Err()
}

// Decide moves a pending request to approved or denied.
func (s *Store) Decide(ctx context.Context, req DecideRequest) (*Request, error) {
	status := StatusDenied
	if req.Approve {
		status = StatusApproved
	}
	now := s.clock.Now()
	const q = `
		UPDATE approval_requests
		   SET status = $2, decided_by = $3, decided_at = $4, reason = $5
		 WHERE id = $1 AND status = 'pending'
	`
	tag, err := s.pool.Exec(ctx, q, string(req.ID), string(status), req.DecidedBy, now, req.Reason)
	if err != nil {
		return nil, fmt.Errorf("approvals: decide: %w", err)
	}
	if tag.RowsAffected() == 0 {
		existing, getErr := s.Get(ctx, req.ID)
		if getErr != nil {
			return nil, getErr
		}
		if existing.Status != StatusPending {
			return existing, ErrAlreadyDecided
		}
		return nil, ErrNotFound
	}
	return s.Get(ctx, req.ID)
}
