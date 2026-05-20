package local

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/syntaqx/brexit/internal/platform/ids"
	"github.com/syntaqx/brexit/internal/ports/enrichment"
)

// Merchant is the in-house merchant enricher. It runs a two-step
// pipeline against the merchants + merchant_aliases tables:
//
//  1. Normalize the descriptor (lower-case, collapse whitespace).
//  2. Exact alias hit on the normalized form → confidence 1.0.
//  3. Prefix alias hit (`alias LIKE descriptor || '%'`) → 0.85.
//  4. Substring containment (`descriptor ILIKE '%alias%'` or vice
//     versa) → 0.7.
//
// Trigram similarity from pg_trgm would slot in as step 5 but the
// extension is optional in Neon shared-tier deployments, so we keep
// the local matcher to plain SQL. Operators can confirm a low-
// confidence match via Sudo /ops/enrichment which inserts a new
// alias row with source='operator'.
type Merchant struct {
	pool *pgxpool.Pool
	// confidenceFloor below which Enrich returns ErrNoMatch.
	confidenceFloor float64
}

var _ enrichment.MerchantEnricher = (*Merchant)(nil)

// NewMerchant constructs a Merchant enricher. confidenceFloor defaults
// to 0.7 when <= 0.
func NewMerchant(pool *pgxpool.Pool, confidenceFloor float64) *Merchant {
	if confidenceFloor <= 0 {
		confidenceFloor = 0.7
	}
	return &Merchant{pool: pool, confidenceFloor: confidenceFloor}
}

// Enrich resolves a raw descriptor to a canonical merchant. Returns
// ErrNoMatch when nothing crosses the confidence floor (zero result
// + error; callers should treat the descriptor as un-enriched).
func (m *Merchant) Enrich(ctx context.Context, descriptor string) (*enrichment.MerchantMatch, error) {
	desc := normalize(descriptor)
	if desc == "" {
		return nil, enrichment.ErrNoMatch
	}

	// Exact alias.
	if match, err := m.lookupAlias(ctx, desc, "= $1", "alias_exact", 1.0); err == nil {
		return match, nil
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}

	// Prefix alias.
	if match, err := m.lookupAlias(ctx, desc+"%", "LIKE $1", "alias_prefix", 0.85); err == nil {
		return match, nil
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}

	// Substring containment (descriptor contains a known alias).
	if match, err := m.lookupContains(ctx, desc, 0.7); err == nil {
		return match, nil
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}

	return nil, enrichment.ErrNoMatch
}

// SeedMerchant inserts a canonical merchant. Used by operators via
// /v1/merchants and by scripts/seed.
func (m *Merchant) SeedMerchant(ctx context.Context, name, category, mcc, country string, risk int) (string, error) {
	if name == "" {
		return "", errors.New("merchant: name required")
	}
	id := string(ids.NewMerchantID())
	_, err := m.pool.Exec(ctx, `
		INSERT INTO merchants (id, canonical_name, category, primary_mcc, country, risk_score)
		VALUES ($1, $2, NULLIF($3,''), NULLIF($4,''), NULLIF($5,''), $6)
	`, id, name, category, mcc, country, risk)
	if err != nil {
		return "", fmt.Errorf("merchant: insert: %w", err)
	}
	return id, nil
}

// AddAlias learns a new alias for an existing merchant.
func (m *Merchant) AddAlias(ctx context.Context, merchantID, descriptor, source string) error {
	if merchantID == "" || descriptor == "" {
		return errors.New("merchant: merchant_id and descriptor required")
	}
	if source == "" {
		source = "operator"
	}
	_, err := m.pool.Exec(ctx, `
		INSERT INTO merchant_aliases (merchant_id, descriptor, source)
		VALUES ($1, $2, $3)
		ON CONFLICT (descriptor) DO NOTHING
	`, merchantID, normalize(descriptor), source)
	if err != nil {
		return fmt.Errorf("merchant: add alias: %w", err)
	}
	return nil
}

func (m *Merchant) lookupAlias(ctx context.Context, arg, op, source string, confidence float64) (*enrichment.MerchantMatch, error) {
	row := m.pool.QueryRow(ctx, `
		SELECT a.merchant_id, m.canonical_name, COALESCE(m.category,''),
		       COALESCE(m.primary_mcc,''), COALESCE(m.country,''),
		       COALESCE(m.risk_score,0)
		FROM merchant_aliases a
		JOIN merchants m ON m.id = a.merchant_id
		WHERE a.descriptor `+op+`
		ORDER BY LENGTH(a.descriptor) DESC
		LIMIT 1
	`, arg)
	return scanMatch(row, source, confidence)
}

func (m *Merchant) lookupContains(ctx context.Context, desc string, confidence float64) (*enrichment.MerchantMatch, error) {
	row := m.pool.QueryRow(ctx, `
		SELECT a.merchant_id, m.canonical_name, COALESCE(m.category,''),
		       COALESCE(m.primary_mcc,''), COALESCE(m.country,''),
		       COALESCE(m.risk_score,0)
		FROM merchant_aliases a
		JOIN merchants m ON m.id = a.merchant_id
		WHERE position(a.descriptor in $1) > 0
		ORDER BY LENGTH(a.descriptor) DESC
		LIMIT 1
	`, desc)
	return scanMatch(row, "alias_contains", confidence)
}

func scanMatch(row pgx.Row, source string, confidence float64) (*enrichment.MerchantMatch, error) {
	m := &enrichment.MerchantMatch{Source: source, Confidence: confidence}
	if err := row.Scan(&m.MerchantID, &m.CanonicalName, &m.Category,
		&m.PrimaryMCC, &m.Country, &m.RiskScore); err != nil {
		return nil, err
	}
	return m, nil
}

// normalize collapses whitespace and lower-cases the descriptor. Vendor
// descriptors arrive in a wide variety of mangled forms (e.g.
// "SQ *BLUE BOTTLE COFFEE  SAN" or "WHOLEFDS BWY 10100"); we strip
// down to the alphanumeric+space core for matching.
func normalize(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	var b strings.Builder
	b.Grow(len(s))
	lastSpace := true
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
			lastSpace = false
		case r == ' ' || r == '\t' || r == '*' || r == '-':
			if !lastSpace {
				b.WriteByte(' ')
				lastSpace = true
			}
		}
	}
	return strings.TrimSpace(b.String())
}
