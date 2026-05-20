// Package vendors owns the spend-domain vendor records - the entities
// bills get paid to. Distinct from CRM contacts and from QBO accounting
// vendors (which sync separately via internal/domain/accounting).
package vendors

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/syntaqx/brexit/internal/platform/clock"
	"github.com/syntaqx/brexit/internal/platform/ids"
)

// PaymentMethod is how Brexit pays this vendor by default. Per-bill
// overrides are allowed.
type PaymentMethod string

const (
	MethodCheck       PaymentMethod = "check"
	MethodACH         PaymentMethod = "ach"
	MethodWire        PaymentMethod = "wire"
	MethodCard        PaymentMethod = "card"
	MethodVirtualCard PaymentMethod = "virtual_card"
)

// Vendor is the spend-domain vendor record.
type Vendor struct {
	ID               ids.VendorID
	CustomerID       ids.CustomerID
	LegalEntityID    ids.LegalEntityID
	Name             string
	Email            string
	PaymentMethod    PaymentMethod
	Routing          string
	AccountNumber    string
	DefaultGLAccount string
	Status           string
	CreatedAt        time.Time
}

// CreateRequest input.
type CreateRequest struct {
	CustomerID       ids.CustomerID
	LegalEntityID    ids.LegalEntityID
	Name             string
	Email            string
	PaymentMethod    PaymentMethod
	Routing          string
	AccountNumber    string
	DefaultGLAccount string
}

// ErrNotFound for Get.
var ErrNotFound = errors.New("vendors: not found")

// Store persistence layer.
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

// Create persists a new active vendor.
func (s *Store) Create(ctx context.Context, req CreateRequest) (*Vendor, error) {
	v := &Vendor{
		ID: ids.NewVendorID(), CustomerID: req.CustomerID, LegalEntityID: req.LegalEntityID,
		Name: req.Name, Email: req.Email, PaymentMethod: req.PaymentMethod,
		Routing: req.Routing, AccountNumber: req.AccountNumber,
		DefaultGLAccount: req.DefaultGLAccount,
		Status:           "active", CreatedAt: s.clock.Now(),
	}
	if v.PaymentMethod == "" {
		v.PaymentMethod = MethodCheck
	}
	const q = `
		INSERT INTO spend_vendors (id, customer_id, legal_entity_id, name, email,
			payment_method, routing, account_number, default_gl_account, status, created_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)
	`
	if _, err := s.pool.Exec(ctx, q,
		string(v.ID), string(v.CustomerID), string(v.LegalEntityID), v.Name, v.Email,
		string(v.PaymentMethod), v.Routing, v.AccountNumber, v.DefaultGLAccount,
		v.Status, v.CreatedAt,
	); err != nil {
		return nil, fmt.Errorf("vendors: create: %w", err)
	}
	return v, nil
}

// Get returns a vendor by ID.
func (s *Store) Get(ctx context.Context, id ids.VendorID) (*Vendor, error) {
	const q = `
		SELECT id, customer_id, legal_entity_id, name, email, payment_method,
		       routing, account_number, default_gl_account, status, created_at
		  FROM spend_vendors WHERE id = $1
	`
	v := &Vendor{}
	err := s.pool.QueryRow(ctx, q, string(id)).Scan(
		&v.ID, &v.CustomerID, &v.LegalEntityID, &v.Name, &v.Email, &v.PaymentMethod,
		&v.Routing, &v.AccountNumber, &v.DefaultGLAccount, &v.Status, &v.CreatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("vendors: get: %w", err)
	}
	return v, nil
}

// ListByEntity returns active vendors for the entity.
func (s *Store) ListByEntity(ctx context.Context, entityID ids.LegalEntityID) ([]Vendor, error) {
	const q = `
		SELECT id, customer_id, legal_entity_id, name, email, payment_method,
		       routing, account_number, default_gl_account, status, created_at
		  FROM spend_vendors WHERE legal_entity_id = $1 AND status = 'active'
		 ORDER BY created_at DESC
	`
	rows, err := s.pool.Query(ctx, q, string(entityID))
	if err != nil {
		return nil, fmt.Errorf("vendors: list: %w", err)
	}
	defer rows.Close()
	var out []Vendor
	for rows.Next() {
		var v Vendor
		if err := rows.Scan(&v.ID, &v.CustomerID, &v.LegalEntityID, &v.Name, &v.Email,
			&v.PaymentMethod, &v.Routing, &v.AccountNumber, &v.DefaultGLAccount,
			&v.Status, &v.CreatedAt); err != nil {
			return nil, fmt.Errorf("vendors: scan: %w", err)
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// Archive marks a vendor inactive.
func (s *Store) Archive(ctx context.Context, id ids.VendorID) error {
	_, err := s.pool.Exec(ctx, `UPDATE spend_vendors SET status = 'archived' WHERE id = $1`, string(id))
	if err != nil {
		return fmt.Errorf("vendors: archive: %w", err)
	}
	return nil
}
