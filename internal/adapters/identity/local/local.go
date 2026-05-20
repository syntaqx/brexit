// Package local simulates Persona (KYC), Middesk (KYB), and an OFAC-
// shaped watchlist screener. The three identity capabilities have
// separate interfaces in the port, so this package exposes three small
// adapter structs that share the same Postgres pool but compose
// independently into their respective registries.
package local

import (
	"context"
	"errors"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/syntaqx/brexit/internal/platform/clock"
	"github.com/syntaqx/brexit/internal/platform/ids"
	"github.com/syntaqx/brexit/internal/ports/identity"
)

// ---- IndividualAdapter (KYC) ----

type IndividualAdapter struct {
	db    *pgxpool.Pool
	clock clock.Clock
}

var _ identity.IndividualVerifier = (*IndividualAdapter)(nil)

func NewIndividual(db *pgxpool.Pool, clk clock.Clock) *IndividualAdapter {
	if clk == nil {
		clk = clock.System{}
	}
	return &IndividualAdapter{db: db, clock: clk}
}

func (a *IndividualAdapter) Start(ctx context.Context, req identity.StartIndividualRequest) (*identity.IndividualInquiry, error) {
	if req.UserID == "" {
		return nil, errors.New("identity/local: user_id is required")
	}
	now := a.clock.Now()
	inq := &identity.IndividualInquiry{
		ID:         ids.NewKYCInquiryID(),
		ExternalID: "lcl_inq_" + strings.ToLower(string(ids.NewKYCInquiryID())),
		UserID:     req.UserID,
		Result:     decideIndividual(req),
		CreatedAt:  now,
	}
	if inq.Result != identity.ResultPending {
		inq.CompletedAt = &now
	}
	// Postgres column is `documents text[] NOT NULL DEFAULT '{}'`; pgx
	// marshals a nil slice to SQL NULL, which violates the constraint.
	// Normalize to an empty slice so the default never bites us.
	if inq.Documents == nil {
		inq.Documents = []string{}
	}
	_, err := a.db.Exec(ctx, `
        INSERT INTO local.kyc_individual (
            id, external_id, user_id, email, first_name, last_name,
            date_of_birth, address, country, result, reason, documents, created_at, completed_at
        ) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14)
    `, string(inq.ID), inq.ExternalID, string(inq.UserID),
		req.Email, req.FirstName, req.LastName, req.DateOfBirth, req.Address, req.Country,
		string(inq.Result), inq.Reason, inq.Documents, inq.CreatedAt, inq.CompletedAt)
	if err != nil {
		return nil, err
	}
	return inq, nil
}

func (a *IndividualAdapter) Get(ctx context.Context, id ids.KYCInquiryID) (*identity.IndividualInquiry, error) {
	row := a.db.QueryRow(ctx, `
        SELECT id, external_id, user_id, result, reason, documents, created_at, completed_at
          FROM local.kyc_individual WHERE id = $1`, string(id))
	var (
		inq    identity.IndividualInquiry
		result string
		docs   []string
	)
	if err := row.Scan(&inq.ID, &inq.ExternalID, &inq.UserID, &result, &inq.Reason,
		&docs, &inq.CreatedAt, &inq.CompletedAt); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, identity.ErrNotFound
		}
		return nil, err
	}
	inq.Result = identity.Result(result)
	inq.Documents = docs
	return &inq, nil
}

// ---- BusinessAdapter (KYB) ----

type BusinessAdapter struct {
	db    *pgxpool.Pool
	clock clock.Clock
}

var _ identity.BusinessVerifier = (*BusinessAdapter)(nil)

func NewBusiness(db *pgxpool.Pool, clk clock.Clock) *BusinessAdapter {
	if clk == nil {
		clk = clock.System{}
	}
	return &BusinessAdapter{db: db, clock: clk}
}

func (a *BusinessAdapter) Start(ctx context.Context, req identity.StartBusinessRequest) (*identity.BusinessInquiry, error) {
	if req.EntityID == "" {
		return nil, errors.New("identity/local: entity_id is required")
	}
	now := a.clock.Now()
	inq := &identity.BusinessInquiry{
		ID:         ids.NewKYCInquiryID(),
		ExternalID: "lcl_biz_" + strings.ToLower(string(ids.NewKYCInquiryID())),
		EntityID:   req.EntityID,
		Result:     decideBusiness(req),
		CreatedAt:  now,
	}
	if inq.Result != identity.ResultPending {
		inq.CompletedAt = &now
	}
	_, err := a.db.Exec(ctx, `
        INSERT INTO local.kyc_business (
            id, external_id, legal_entity_id, legal_name, tax_id, state_of_formation,
            country, entity_type, result, reason, created_at, completed_at
        ) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)
    `, string(inq.ID), inq.ExternalID, string(inq.EntityID),
		req.LegalName, req.TaxID, req.StateOfFormation, req.Country, req.EntityType,
		string(inq.Result), inq.Reason, inq.CreatedAt, inq.CompletedAt)
	if err != nil {
		return nil, err
	}
	return inq, nil
}

func (a *BusinessAdapter) Get(ctx context.Context, id ids.KYCInquiryID) (*identity.BusinessInquiry, error) {
	row := a.db.QueryRow(ctx, `
        SELECT id, external_id, legal_entity_id, result, reason, created_at, completed_at
          FROM local.kyc_business WHERE id = $1`, string(id))
	var (
		inq    identity.BusinessInquiry
		result string
	)
	if err := row.Scan(&inq.ID, &inq.ExternalID, &inq.EntityID, &result, &inq.Reason,
		&inq.CreatedAt, &inq.CompletedAt); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, identity.ErrNotFound
		}
		return nil, err
	}
	inq.Result = identity.Result(result)
	return &inq, nil
}

// ---- WatchlistAdapter (OFAC) ----

type WatchlistAdapter struct{}

var _ identity.WatchlistScreener = (*WatchlistAdapter)(nil)

func NewWatchlist() *WatchlistAdapter { return &WatchlistAdapter{} }

func (a *WatchlistAdapter) Screen(_ context.Context, name, country string) ([]identity.WatchlistHit, error) {
	hits := []identity.WatchlistHit{}
	lname := strings.ToLower(name)
	if strings.Contains(lname, "sanctioned") || strings.Contains(lname, "ofac") {
		hits = append(hits, identity.WatchlistHit{
			List: "OFAC SDN", Name: name, Score: 92,
			Detail: "name token match",
		})
	}
	switch strings.ToUpper(country) {
	case "IR", "KP", "SY", "CU", "RU":
		hits = append(hits, identity.WatchlistHit{
			List: "OFAC Comprehensive Sanctions", Name: name, Score: 100,
			Detail: "country embargo",
		})
	}
	return hits, nil
}

// ---- decision heuristics ----

func decideIndividual(req identity.StartIndividualRequest) identity.Result {
	switch strings.ToLower(req.FirstName) {
	case "deny", "declined":
		return identity.ResultDeclined
	case "review", "pending":
		return identity.ResultReview
	}
	return identity.ResultApproved
}

func decideBusiness(req identity.StartBusinessRequest) identity.Result {
	switch strings.ToLower(req.LegalName) {
	case "deny llc", "declined inc":
		return identity.ResultDeclined
	}
	if strings.TrimSpace(req.TaxID) == "" {
		return identity.ResultReview
	}
	return identity.ResultApproved
}
