// Package local implements the cards.Issuer port against Brexit's
// Postgres-backed local simulation. It issues fake but Luhn-valid PANs from
// a test BIN range and persists card state in the local.cards table.
//
// This adapter has feature parity with the Lithic adapter for everything
// Brexit's domain code cares about. State survives process restarts.
package local

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/syntaqx/brexit/internal/platform/clock"
	"github.com/syntaqx/brexit/internal/platform/ids"
	"github.com/syntaqx/brexit/internal/platform/money"
	"github.com/syntaqx/brexit/internal/ports/cards"
)

// Adapter implements cards.Issuer using Postgres-backed simulated state.
type Adapter struct {
	db    *pgxpool.Pool
	clock clock.Clock
}

// Compile-time assertion that we satisfy the port.
var _ cards.Issuer = (*Adapter)(nil)

// New constructs the local cards adapter.
func New(db *pgxpool.Pool, c clock.Clock) *Adapter {
	if c == nil {
		c = clock.System{}
	}
	return &Adapter{db: db, clock: c}
}

const testBIN = "499999" // unassigned test BIN range; not a real issuer

// CreateCard mints a Luhn-valid test PAN, persists the card row, and
// returns the adapter-agnostic Card representation.
func (a *Adapter) CreateCard(ctx context.Context, req cards.CreateCardRequest) (*cards.Card, error) {
	if req.Type == "" {
		return nil, errors.New("cards/local: type required")
	}
	if req.CardholderID == "" {
		return nil, errors.New("cards/local: cardholder required")
	}
	pan, last4 := generatePAN(testBIN)
	id := ids.NewCardID()
	external := "lcl_card_" + randomHex(8)
	now := a.clock.Now()
	currency := req.Limit.Currency()
	if currency == "" {
		currency = money.USD
	}

	_, err := a.db.Exec(ctx, `
        INSERT INTO local.cards (
            id, external_id, cardholder_id, legal_entity_id, type, status,
            pan_encrypted, last4, brand, limit_minor, limit_currency, nickname,
            funding_account_id, created_at
        ) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,NULLIF($13,''),$14)
    `,
		string(id), external, string(req.CardholderID), string(req.LegalEntityID),
		string(req.Type), string(cards.CardStatusActive),
		// PAN is stored as a hex-encoded byte string. A real adapter would
		// encrypt at rest; the simulation just keeps it opaque on read.
		[]byte(pan),
		last4, "visa", req.Limit.Minor(), string(currency), req.Nickname,
		string(req.FundingAccountID), now,
	)
	if err != nil {
		return nil, fmt.Errorf("cards/local: insert: %w", err)
	}
	return &cards.Card{
		ID:               id,
		ExternalID:       external,
		CardholderID:     req.CardholderID,
		LegalEntityID:    req.LegalEntityID,
		FundingAccountID: req.FundingAccountID,
		Type:             req.Type,
		Status:           cards.CardStatusActive,
		Last4:            last4,
		Brand:            "visa",
		LimitMinor:       req.Limit.Minor(),
		LimitCurrency:    currency,
		Nickname:         req.Nickname,
		CreatedAt:        now,
	}, nil
}

// GetCard fetches a card by ID.
func (a *Adapter) GetCard(ctx context.Context, id ids.CardID) (*cards.Card, error) {
	row := a.db.QueryRow(ctx, selectCardSQL+" WHERE id = $1", string(id))
	return scanCard(row)
}

// GetCardByExternalID fetches a card by its adapter-side token.
func (a *Adapter) GetCardByExternalID(ctx context.Context, externalID string) (*cards.Card, error) {
	row := a.db.QueryRow(ctx, selectCardSQL+" WHERE external_id = $1", externalID)
	return scanCard(row)
}

// ListCards returns cards for a legal entity, optionally filtered by status.
func (a *Adapter) ListCards(ctx context.Context, entityID ids.LegalEntityID, status *cards.CardStatus) ([]cards.Card, error) {
	var (
		rows pgx.Rows
		err  error
	)
	if status == nil {
		rows, err = a.db.Query(ctx, selectCardSQL+" WHERE legal_entity_id = $1 ORDER BY created_at DESC", string(entityID))
	} else {
		rows, err = a.db.Query(ctx, selectCardSQL+" WHERE legal_entity_id = $1 AND status = $2 ORDER BY created_at DESC", string(entityID), string(*status))
	}
	if err != nil {
		return nil, fmt.Errorf("cards/local: list: %w", err)
	}
	defer rows.Close()
	var out []cards.Card
	for rows.Next() {
		c, err := scanCard(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *c)
	}
	return out, rows.Err()
}

// UpdateCard applies the non-nil fields of req.
func (a *Adapter) UpdateCard(ctx context.Context, id ids.CardID, req cards.UpdateCardRequest) (*cards.Card, error) {
	// COALESCE keeps existing values when the caller passes nil.
	var (
		status   any = nil
		limit    any = nil
		currency any = nil
		nickname any = nil
	)
	if req.Status != nil {
		status = string(*req.Status)
	}
	if req.Limit != nil {
		limit = req.Limit.Minor()
		currency = string(req.Limit.Currency())
	}
	if req.Nickname != nil {
		nickname = *req.Nickname
	}
	tag, err := a.db.Exec(ctx, `
        UPDATE local.cards
        SET status         = COALESCE($2, status),
            limit_minor    = COALESCE($3, limit_minor),
            limit_currency = COALESCE($4, limit_currency),
            nickname       = COALESCE($5, nickname)
        WHERE id = $1
    `, string(id), status, limit, currency, nickname)
	if err != nil {
		return nil, fmt.Errorf("cards/local: update: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return nil, cards.ErrNotFound
	}
	return a.GetCard(ctx, id)
}

// Terminate marks a card terminated.
func (a *Adapter) Terminate(ctx context.Context, id ids.CardID, _ string) error {
	tag, err := a.db.Exec(ctx, `
        UPDATE local.cards SET status = $2 WHERE id = $1 AND status <> $2
    `, string(id), string(cards.CardStatusTerminated))
	if err != nil {
		return fmt.Errorf("cards/local: terminate: %w", err)
	}
	if tag.RowsAffected() == 0 {
		// Could be unknown or already terminated; treat the former as error.
		if _, getErr := a.GetCard(ctx, id); getErr != nil {
			return getErr
		}
	}
	return nil
}

const selectCardSQL = `
    SELECT id, external_id, cardholder_id, legal_entity_id, type, status,
           last4, brand, limit_minor, limit_currency, nickname,
           coalesce(funding_account_id, ''), created_at
      FROM local.cards`

// scanCard supports both pgx.Row and pgx.Rows via the Scanner interface.
type scanner interface {
	Scan(dest ...any) error
}

func scanCard(s scanner) (*cards.Card, error) {
	var (
		c        cards.Card
		idStr    string
		holder   string
		entity   string
		typeStr  string
		status   string
		currency string
		funding  string
	)
	if err := s.Scan(
		&idStr, &c.ExternalID, &holder, &entity, &typeStr, &status,
		&c.Last4, &c.Brand, &c.LimitMinor, &currency, &c.Nickname,
		&funding, &c.CreatedAt,
	); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, cards.ErrNotFound
		}
		return nil, fmt.Errorf("cards/local: scan: %w", err)
	}
	c.ID = ids.CardID(idStr)
	c.CardholderID = ids.UserID(holder)
	c.LegalEntityID = ids.LegalEntityID(entity)
	c.Type = cards.CardType(typeStr)
	c.Status = cards.CardStatus(status)
	c.LimitCurrency = money.Currency(currency)
	c.FundingAccountID = ids.AccountID(funding)
	return &c, nil
}

// generatePAN returns a Luhn-valid card number with the given BIN prefix and
// 16 total digits, plus the trailing four digits for display.
func generatePAN(bin string) (pan, last4 string) {
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		panic(fmt.Errorf("cards/local: rng: %w", err))
	}
	digits := make([]byte, 0, 16)
	digits = append(digits, bin...)
	for len(digits) < 15 {
		// Deterministic remap of random bytes to 0-9 keeps PAN uniform.
		digits = append(digits, '0'+(buf[len(digits)]%10))
	}
	digits = append(digits, '0'+luhnCheckDigit(digits))
	pan = string(digits)
	last4 = pan[len(pan)-4:]
	return pan, last4
}

// luhnCheckDigit computes the trailing Luhn digit for the given prefix.
func luhnCheckDigit(prefix []byte) byte {
	sum := 0
	// Walk the prefix right-to-left, doubling every second digit.
	double := true
	for i := len(prefix) - 1; i >= 0; i-- {
		d := int(prefix[i] - '0')
		if double {
			d *= 2
			if d > 9 {
				d -= 9
			}
		}
		sum += d
		double = !double
	}
	return byte((10 - (sum % 10)) % 10)
}

func randomHex(nBytes int) string {
	b := make([]byte, nBytes)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}
