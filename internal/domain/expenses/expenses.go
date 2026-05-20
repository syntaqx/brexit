// Package expenses owns the employee-submitted expense record. Each
// expense optionally references a ledger transaction (the card auth
// that produced it) and a receipt key in the object store. Approval
// chaining is handled by the approvals domain - expenses persist only
// the approval_id reference.
package expenses

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/syntaqx/brexit/internal/platform/clock"
	"github.com/syntaqx/brexit/internal/platform/ids"
	"github.com/syntaqx/brexit/internal/platform/money"
)

// Status is the expense lifecycle.
type Status string

const (
	StatusSubmitted    Status = "submitted"
	StatusNeedsReceipt Status = "needs_receipt"
	StatusApproved     Status = "approved"
	StatusRejected     Status = "rejected"
	StatusReimbursed   Status = "reimbursed"
)

// Expense is the persisted record.
type Expense struct {
	ID               ids.ExpenseID
	CustomerID       ids.CustomerID
	LegalEntityID    ids.LegalEntityID
	SubmittedBy      string
	Amount           money.Money
	MerchantName     string
	MerchantMCC      string
	OccurredAt       time.Time
	Description      string
	Category         string
	ReceiptObjectKey string
	TransactionID    string
	Status           Status
	ApprovalID       string
	CreatedAt        time.Time
}

// CreateRequest input.
type CreateRequest struct {
	CustomerID       ids.CustomerID
	LegalEntityID    ids.LegalEntityID
	SubmittedBy      string
	Amount           money.Money
	MerchantName     string
	MerchantMCC      string
	OccurredAt       time.Time
	Description      string
	Category         string
	ReceiptObjectKey string
	TransactionID    string
}

// ErrNotFound for Get.
var ErrNotFound = errors.New("expenses: not found")

// Store persistence.
type Store struct {
	pool  *pgxpool.Pool
	clock clock.Clock
}

// NewStore returns a Store.
func NewStore(pool *pgxpool.Pool, clk clock.Clock) *Store {
	if clk == nil {
		clk = clock.System{}
	}
	return &Store{pool: pool, clock: clk}
}

// Create persists a new submitted expense (or needs_receipt if no
// receipt was supplied).
func (s *Store) Create(ctx context.Context, req CreateRequest) (*Expense, error) {
	status := StatusSubmitted
	if req.ReceiptObjectKey == "" {
		status = StatusNeedsReceipt
	}
	e := &Expense{
		ID: ids.NewExpenseID(), CustomerID: req.CustomerID, LegalEntityID: req.LegalEntityID,
		SubmittedBy:  req.SubmittedBy,
		Amount:       req.Amount,
		MerchantName: req.MerchantName, MerchantMCC: req.MerchantMCC,
		OccurredAt:  req.OccurredAt,
		Description: req.Description, Category: req.Category,
		ReceiptObjectKey: req.ReceiptObjectKey, TransactionID: req.TransactionID,
		Status: status, CreatedAt: s.clock.Now(),
	}
	const q = `
		INSERT INTO expenses (id, customer_id, legal_entity_id, submitted_by,
			amount_minor, currency, merchant_name, merchant_mcc, occurred_at,
			description, category, receipt_object_key, transaction_id, status, created_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15)
	`
	if _, err := s.pool.Exec(ctx, q,
		string(e.ID), string(e.CustomerID), string(e.LegalEntityID), e.SubmittedBy,
		e.Amount.Minor(), string(e.Amount.Currency()),
		e.MerchantName, e.MerchantMCC, e.OccurredAt,
		e.Description, e.Category, e.ReceiptObjectKey, e.TransactionID,
		string(e.Status), e.CreatedAt,
	); err != nil {
		return nil, fmt.Errorf("expenses: create: %w", err)
	}
	return e, nil
}

// Get returns an expense by ID.
func (s *Store) Get(ctx context.Context, id ids.ExpenseID) (*Expense, error) {
	const q = `
		SELECT id, customer_id, legal_entity_id, submitted_by, amount_minor, currency,
		       merchant_name, merchant_mcc, occurred_at, description, category,
		       receipt_object_key, transaction_id, status, approval_id, created_at
		  FROM expenses WHERE id = $1
	`
	e := &Expense{}
	var amount int64
	var cur string
	err := s.pool.QueryRow(ctx, q, string(id)).Scan(
		&e.ID, &e.CustomerID, &e.LegalEntityID, &e.SubmittedBy, &amount, &cur,
		&e.MerchantName, &e.MerchantMCC, &e.OccurredAt, &e.Description, &e.Category,
		&e.ReceiptObjectKey, &e.TransactionID, &e.Status, &e.ApprovalID, &e.CreatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("expenses: get: %w", err)
	}
	e.Amount = money.New(amount, money.Currency(cur))
	return e, nil
}

// ListByEntity returns expenses for the entity, newest first.
func (s *Store) ListByEntity(ctx context.Context, entityID ids.LegalEntityID, limit int) ([]Expense, error) {
	if limit <= 0 {
		limit = 50
	}
	const q = `
		SELECT id, customer_id, legal_entity_id, submitted_by, amount_minor, currency,
		       merchant_name, merchant_mcc, occurred_at, description, category,
		       receipt_object_key, transaction_id, status, approval_id, created_at
		  FROM expenses WHERE legal_entity_id = $1
		 ORDER BY created_at DESC LIMIT $2
	`
	rows, err := s.pool.Query(ctx, q, string(entityID), limit)
	if err != nil {
		return nil, fmt.Errorf("expenses: list: %w", err)
	}
	defer rows.Close()
	var out []Expense
	for rows.Next() {
		var e Expense
		var amount int64
		var cur string
		if err := rows.Scan(&e.ID, &e.CustomerID, &e.LegalEntityID, &e.SubmittedBy, &amount, &cur,
			&e.MerchantName, &e.MerchantMCC, &e.OccurredAt, &e.Description, &e.Category,
			&e.ReceiptObjectKey, &e.TransactionID, &e.Status, &e.ApprovalID, &e.CreatedAt); err != nil {
			return nil, fmt.Errorf("expenses: scan: %w", err)
		}
		e.Amount = money.New(amount, money.Currency(cur))
		out = append(out, e)
	}
	return out, rows.Err()
}

// SetStatus updates the lifecycle. Used after approval, reimbursement, etc.
func (s *Store) SetStatus(ctx context.Context, id ids.ExpenseID, status Status, approvalID string) error {
	_, err := s.pool.Exec(ctx,
		`UPDATE expenses SET status = $2, approval_id = COALESCE(NULLIF($3,''), approval_id) WHERE id = $1`,
		string(id), string(status), approvalID)
	if err != nil {
		return fmt.Errorf("expenses: set status: %w", err)
	}
	return nil
}
