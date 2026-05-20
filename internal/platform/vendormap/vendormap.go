// Package vendormap is a thin helper over the vendor_id_map table.
// Adapters that need to translate between Brexit IDs and vendor-issued
// IDs (Increase account_id, Plaid access_token, etc.) call Put on
// create and Lookup on read.
//
// The store is intentionally minimal: capability + vendor + brexit_id
// + vendor_id, plus an opaque metadata JSONB blob for adapter-specific
// extras (Plaid's `item_id` alongside `access_token`, for example).
package vendormap

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// ErrNotFound is returned when no mapping exists for the requested
// (capability, vendor, key) tuple.
var ErrNotFound = errors.New("vendormap: not found")

type Store struct{ db *pgxpool.Pool }

func New(db *pgxpool.Pool) *Store { return &Store{db: db} }

// Entry is one row in the mapping table.
type Entry struct {
	Capability string
	Vendor     string
	BrexitID   string
	VendorID   string
	Metadata   map[string]any
}

// Put upserts a Brexit↔vendor mapping. Existing rows for the same
// (capability, vendor, brexit_id) get their vendor_id + metadata
// refreshed; existing rows for the same vendor_id under a different
// brexit_id are an error (UNIQUE constraint).
func (s *Store) Put(ctx context.Context, e Entry) error {
	if e.Capability == "" || e.Vendor == "" || e.BrexitID == "" || e.VendorID == "" {
		return fmt.Errorf("vendormap: capability/vendor/brexit_id/vendor_id required")
	}
	meta, err := json.Marshal(e.Metadata)
	if err != nil {
		return err
	}
	if e.Metadata == nil {
		meta = []byte("{}")
	}
	_, err = s.db.Exec(ctx, `
		INSERT INTO vendor_id_map (capability, vendor, brexit_id, vendor_id, metadata)
		VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT (capability, vendor, brexit_id)
		DO UPDATE SET vendor_id = EXCLUDED.vendor_id, metadata = EXCLUDED.metadata
	`, e.Capability, e.Vendor, e.BrexitID, e.VendorID, meta)
	return err
}

// VendorIDFor returns the vendor_id for a given Brexit ID.
func (s *Store) VendorIDFor(ctx context.Context, capability, vendor, brexitID string) (string, error) {
	var v string
	err := s.db.QueryRow(ctx, `
		SELECT vendor_id FROM vendor_id_map
		WHERE capability = $1 AND vendor = $2 AND brexit_id = $3
	`, capability, vendor, brexitID).Scan(&v)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrNotFound
	}
	return v, err
}

// BrexitIDFor returns the Brexit ID for a vendor-issued ID.
func (s *Store) BrexitIDFor(ctx context.Context, capability, vendor, vendorID string) (string, error) {
	var v string
	err := s.db.QueryRow(ctx, `
		SELECT brexit_id FROM vendor_id_map
		WHERE capability = $1 AND vendor = $2 AND vendor_id = $3
	`, capability, vendor, vendorID).Scan(&v)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrNotFound
	}
	return v, err
}

// Lookup returns the full entry (including metadata) for a Brexit ID.
func (s *Store) Lookup(ctx context.Context, capability, vendor, brexitID string) (*Entry, error) {
	var (
		vendorID string
		meta     []byte
	)
	err := s.db.QueryRow(ctx, `
		SELECT vendor_id, metadata FROM vendor_id_map
		WHERE capability = $1 AND vendor = $2 AND brexit_id = $3
	`, capability, vendor, brexitID).Scan(&vendorID, &meta)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	e := &Entry{Capability: capability, Vendor: vendor, BrexitID: brexitID, VendorID: vendorID}
	if len(meta) > 0 {
		_ = json.Unmarshal(meta, &e.Metadata)
	}
	return e, nil
}

// ListByCapability returns every mapping for a given capability+vendor.
// Used by Increase/Plaid List methods to enumerate the Brexit IDs they
// know about for a given customer/entity.
func (s *Store) ListByCapability(ctx context.Context, capability, vendor string) ([]Entry, error) {
	rows, err := s.db.Query(ctx, `
		SELECT brexit_id, vendor_id, metadata FROM vendor_id_map
		WHERE capability = $1 AND vendor = $2
		ORDER BY created_at DESC
	`, capability, vendor)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Entry
	for rows.Next() {
		var (
			brexitID string
			vendorID string
			meta     []byte
		)
		if err := rows.Scan(&brexitID, &vendorID, &meta); err != nil {
			return nil, err
		}
		e := Entry{Capability: capability, Vendor: vendor, BrexitID: brexitID, VendorID: vendorID}
		if len(meta) > 0 {
			_ = json.Unmarshal(meta, &e.Metadata)
		}
		out = append(out, e)
	}
	return out, rows.Err()
}
