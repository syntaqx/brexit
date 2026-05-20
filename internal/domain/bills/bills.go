// Package bills owns vendor bills end-to-end: intake (upload/email/api),
// OCR enrichment hand-off, approval gating, and scheduled payment. The
// intake side is in-house but pluggable; the payment side leans on the
// banking port for ACH/wire and is hand-rolled for check + virtual
// card. The bills capability is split across two
// ports (Intake, PaymentRails) - both are in-house for the prototype
// and modeled directly as a store here.
package bills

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

// Status is the bill lifecycle.
type Status string

const (
	StatusDraft           Status = "draft"
	StatusPendingApproval Status = "pending_approval"
	StatusScheduled       Status = "scheduled"
	StatusPaid            Status = "paid"
	StatusCancelled       Status = "cancelled"
)

// Source is how the bill arrived in the system.
type Source string

const (
	SourceUpload Source = "upload"
	SourceEmail  Source = "email"
	SourceAPI    Source = "api"
)

// Bill is the persisted record.
type Bill struct {
	ID                ids.BillID
	CustomerID        ids.CustomerID
	LegalEntityID     ids.LegalEntityID
	VendorID          string
	InvoiceNumber     string
	Amount            money.Money
	IssuedAt          *time.Time
	DueAt             *time.Time
	Description       string
	Source            Source
	DocumentObjectKey string
	Status            Status
	ApprovalID        string
	ScheduledPayAt    *time.Time
	PaidAt            *time.Time
	PaymentMethod     string
	PaymentReference  string
	CreatedAt         time.Time
}

// CreateRequest input.
type CreateRequest struct {
	CustomerID        ids.CustomerID
	LegalEntityID     ids.LegalEntityID
	VendorID          string
	InvoiceNumber     string
	Amount            money.Money
	IssuedAt          *time.Time
	DueAt             *time.Time
	Description       string
	Source            Source
	DocumentObjectKey string
}

// ErrNotFound for Get.
var ErrNotFound = errors.New("bills: not found")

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

// Create persists a new draft bill.
func (s *Store) Create(ctx context.Context, req CreateRequest) (*Bill, error) {
	b := &Bill{
		ID: ids.NewBillID(), CustomerID: req.CustomerID, LegalEntityID: req.LegalEntityID,
		VendorID: req.VendorID, InvoiceNumber: req.InvoiceNumber, Amount: req.Amount,
		IssuedAt: req.IssuedAt, DueAt: req.DueAt, Description: req.Description,
		Source: req.Source, DocumentObjectKey: req.DocumentObjectKey,
		Status: StatusDraft, CreatedAt: s.clock.Now(),
	}
	if b.Source == "" {
		b.Source = SourceUpload
	}
	const q = `
		INSERT INTO bills (id, customer_id, legal_entity_id, vendor_id, invoice_number,
			amount_minor, currency, issued_at, due_at, description, source,
			document_object_key, status, created_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14)
	`
	if _, err := s.pool.Exec(ctx, q,
		string(b.ID), string(b.CustomerID), string(b.LegalEntityID), b.VendorID, b.InvoiceNumber,
		b.Amount.Minor(), string(b.Amount.Currency()),
		b.IssuedAt, b.DueAt, b.Description, string(b.Source),
		b.DocumentObjectKey, string(b.Status), b.CreatedAt,
	); err != nil {
		return nil, fmt.Errorf("bills: create: %w", err)
	}
	return b, nil
}

// Get returns a bill by ID.
func (s *Store) Get(ctx context.Context, id ids.BillID) (*Bill, error) {
	const q = `
		SELECT id, customer_id, legal_entity_id, vendor_id, invoice_number,
		       amount_minor, currency, issued_at, due_at, description, source,
		       document_object_key, status, approval_id, scheduled_pay_at, paid_at,
		       payment_method, payment_reference, created_at
		  FROM bills WHERE id = $1
	`
	b := &Bill{}
	var amount int64
	var cur string
	err := s.pool.QueryRow(ctx, q, string(id)).Scan(
		&b.ID, &b.CustomerID, &b.LegalEntityID, &b.VendorID, &b.InvoiceNumber,
		&amount, &cur, &b.IssuedAt, &b.DueAt, &b.Description, &b.Source,
		&b.DocumentObjectKey, &b.Status, &b.ApprovalID, &b.ScheduledPayAt, &b.PaidAt,
		&b.PaymentMethod, &b.PaymentReference, &b.CreatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("bills: get: %w", err)
	}
	b.Amount = money.New(amount, money.Currency(cur))
	return b, nil
}

// ListByEntity returns bills for an entity, newest first.
func (s *Store) ListByEntity(ctx context.Context, entityID ids.LegalEntityID, limit int) ([]Bill, error) {
	if limit <= 0 {
		limit = 50
	}
	const q = `
		SELECT id, customer_id, legal_entity_id, vendor_id, invoice_number,
		       amount_minor, currency, issued_at, due_at, description, source,
		       document_object_key, status, approval_id, scheduled_pay_at, paid_at,
		       payment_method, payment_reference, created_at
		  FROM bills WHERE legal_entity_id = $1
		 ORDER BY created_at DESC LIMIT $2
	`
	rows, err := s.pool.Query(ctx, q, string(entityID), limit)
	if err != nil {
		return nil, fmt.Errorf("bills: list: %w", err)
	}
	defer rows.Close()
	var out []Bill
	for rows.Next() {
		var b Bill
		var amount int64
		var cur string
		if err := rows.Scan(&b.ID, &b.CustomerID, &b.LegalEntityID, &b.VendorID, &b.InvoiceNumber,
			&amount, &cur, &b.IssuedAt, &b.DueAt, &b.Description, &b.Source,
			&b.DocumentObjectKey, &b.Status, &b.ApprovalID, &b.ScheduledPayAt, &b.PaidAt,
			&b.PaymentMethod, &b.PaymentReference, &b.CreatedAt); err != nil {
			return nil, fmt.Errorf("bills: scan: %w", err)
		}
		b.Amount = money.New(amount, money.Currency(cur))
		out = append(out, b)
	}
	return out, rows.Err()
}

// Schedule transitions a draft (or pending_approval) bill to scheduled.
func (s *Store) Schedule(ctx context.Context, id ids.BillID, payAt time.Time, method string) error {
	_, err := s.pool.Exec(ctx,
		`UPDATE bills SET status = 'scheduled', scheduled_pay_at = $2, payment_method = $3
		  WHERE id = $1 AND status IN ('draft','pending_approval')`,
		string(id), payAt, method)
	if err != nil {
		return fmt.Errorf("bills: schedule: %w", err)
	}
	return nil
}

// MarkPaid records that the scheduled payment has executed.
func (s *Store) MarkPaid(ctx context.Context, id ids.BillID, reference string) error {
	_, err := s.pool.Exec(ctx,
		`UPDATE bills SET status = 'paid', paid_at = $2, payment_reference = $3
		  WHERE id = $1 AND status IN ('scheduled','draft','pending_approval')`,
		string(id), s.clock.Now(), reference)
	if err != nil {
		return fmt.Errorf("bills: mark paid: %w", err)
	}
	return nil
}

// Cancel a non-paid bill.
func (s *Store) Cancel(ctx context.Context, id ids.BillID) error {
	_, err := s.pool.Exec(ctx,
		`UPDATE bills SET status = 'cancelled' WHERE id = $1 AND status <> 'paid'`,
		string(id))
	if err != nil {
		return fmt.Errorf("bills: cancel: %w", err)
	}
	return nil
}
