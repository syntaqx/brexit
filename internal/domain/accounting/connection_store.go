// Package accounting owns persistence and OAuth lifecycle for the
// per-customer connections that back the accounting capability. The
// adapter packages (qbo, local) stay stateless and connection-scoped;
// this domain layer is what loads, refreshes, and persists the
// `accounting_connections` rows on their behalf.
package accounting

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/syntaqx/brexit/internal/platform/clock"
	"github.com/syntaqx/brexit/internal/ports/accounting"
)

// ErrNotFound is returned when no connection exists for the requested
// (customer, vendor, realm) tuple.
var ErrNotFound = errors.New("accounting: connection not found")

// Refresher knows how to swap an expiring access token for a fresh
// one. Each vendor (currently just qbo) implements it; the store
// dispatches by Connection.Vendor.
type Refresher interface {
	Refresh(ctx context.Context, conn accounting.Connection) (accounting.Connection, error)
}

// ConnectionStore wraps `accounting_connections` with the OAuth
// lifecycle hooks the cmd/api connection-management endpoints need.
type ConnectionStore struct {
	db         *pgxpool.Pool
	clk        clock.Clock
	refreshers map[string]Refresher // keyed by vendor (e.g. "qbo")
}

func NewConnectionStore(db *pgxpool.Pool, clk clock.Clock) *ConnectionStore {
	return &ConnectionStore{db: db, clk: clk, refreshers: map[string]Refresher{}}
}

// RegisterRefresher associates a vendor with its OAuth refresh
// implementation. Safe to call once per vendor at startup.
func (s *ConnectionStore) RegisterRefresher(vendor string, r Refresher) {
	s.refreshers[vendor] = r
}

// Upsert inserts or updates a connection. The (customer_id, vendor,
// realm_id) tuple is the natural key; status is reset to 'active' on
// every upsert so a re-authed connection comes back online.
func (s *ConnectionStore) Upsert(ctx context.Context, conn accounting.Connection) error {
	extra, err := json.Marshal(conn.Extra)
	if err != nil {
		return err
	}
	if conn.Extra == nil {
		extra = []byte("{}")
	}
	_, err = s.db.Exec(ctx, `
		INSERT INTO accounting_connections (
			customer_id, vendor, realm_id, access_token, refresh_token,
			expires_at, extra, status, updated_at
		) VALUES ($1,$2,$3,$4,$5,$6,$7,'active', now())
		ON CONFLICT (customer_id, vendor, realm_id) DO UPDATE
		SET access_token = EXCLUDED.access_token,
		    refresh_token = EXCLUDED.refresh_token,
		    expires_at    = EXCLUDED.expires_at,
		    extra         = EXCLUDED.extra,
		    status        = 'active',
		    updated_at    = now()
	`, conn.CustomerID, conn.Vendor, conn.RealmID,
		conn.AccessToken, conn.RefreshToken, conn.ExpiresAt, extra)
	return err
}

// Get returns the active connection for (customerID, vendor),
// transparently refreshing the access token when it's within the
// `refreshSkew` window of expiry.
const refreshSkew = 60 * time.Second

func (s *ConnectionStore) Get(ctx context.Context, customerID, vendor string) (*accounting.Connection, error) {
	conn, err := s.load(ctx, customerID, vendor)
	if err != nil {
		return nil, err
	}
	if conn.AccessToken == "" || !s.expired(*conn) {
		return conn, nil
	}
	r, ok := s.refreshers[vendor]
	if !ok {
		return conn, nil // no refresher registered; caller deals with it
	}
	refreshed, err := r.Refresh(ctx, *conn)
	if err != nil {
		_ = s.MarkInvalid(ctx, customerID, vendor, conn.RealmID, err.Error())
		return nil, fmt.Errorf("accounting: refresh: %w", err)
	}
	if err := s.Upsert(ctx, refreshed); err != nil {
		return nil, err
	}
	return &refreshed, nil
}

// List returns every connection for a customer (across vendors).
func (s *ConnectionStore) List(ctx context.Context, customerID string) ([]accounting.Connection, error) {
	rows, err := s.db.Query(ctx, `
		SELECT customer_id, vendor, realm_id, access_token, refresh_token,
		       expires_at, extra
		  FROM accounting_connections
		 WHERE customer_id = $1 AND status = 'active'
		 ORDER BY updated_at DESC
	`, customerID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []accounting.Connection
	for rows.Next() {
		var c accounting.Connection
		var extra []byte
		if err := rows.Scan(&c.CustomerID, &c.Vendor, &c.RealmID,
			&c.AccessToken, &c.RefreshToken, &c.ExpiresAt, &extra); err != nil {
			return nil, err
		}
		if len(extra) > 0 {
			_ = json.Unmarshal(extra, &c.Extra)
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// Delete soft-deletes a connection by setting status='revoked'. The
// row stays for audit; subsequent OAuth handshakes re-activate it via
// Upsert.
func (s *ConnectionStore) Delete(ctx context.Context, customerID, vendor, realmID string) error {
	_, err := s.db.Exec(ctx, `
		UPDATE accounting_connections
		   SET status = 'revoked', updated_at = now()
		 WHERE customer_id = $1 AND vendor = $2 AND realm_id = $3
	`, customerID, vendor, realmID)
	return err
}

// MarkInvalid flips status to 'invalid' (e.g. on refresh failure) and
// records the reason in extra.refresh_error.
func (s *ConnectionStore) MarkInvalid(ctx context.Context, customerID, vendor, realmID, reason string) error {
	_, err := s.db.Exec(ctx, `
		UPDATE accounting_connections
		   SET status = 'invalid',
		       extra  = COALESCE(extra, '{}'::jsonb) || jsonb_build_object('refresh_error', $4::text),
		       updated_at = now()
		 WHERE customer_id = $1 AND vendor = $2 AND realm_id = $3
	`, customerID, vendor, realmID, reason)
	return err
}

func (s *ConnectionStore) load(ctx context.Context, customerID, vendor string) (*accounting.Connection, error) {
	var c accounting.Connection
	var extra []byte
	err := s.db.QueryRow(ctx, `
		SELECT customer_id, vendor, realm_id, access_token, refresh_token,
		       expires_at, extra
		  FROM accounting_connections
		 WHERE customer_id = $1 AND vendor = $2 AND status = 'active'
		 ORDER BY updated_at DESC
		 LIMIT 1
	`, customerID, vendor).Scan(
		&c.CustomerID, &c.Vendor, &c.RealmID,
		&c.AccessToken, &c.RefreshToken, &c.ExpiresAt, &extra,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if len(extra) > 0 {
		_ = json.Unmarshal(extra, &c.Extra)
	}
	return &c, nil
}

func (s *ConnectionStore) expired(c accounting.Connection) bool {
	return c.ExpiresAt.Before(s.clk.Now().Add(refreshSkew))
}
