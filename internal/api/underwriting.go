package httpapi

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/syntaqx/brexit/internal/domain/underwriting"
	"github.com/syntaqx/brexit/internal/platform/ids"
	"github.com/syntaqx/brexit/internal/platform/money"
)

type underwritingDTO struct {
	ID                 string               `json:"id"`
	CustomerID         string               `json:"customer_id"`
	LegalEntityID      string               `json:"legal_entity_id"`
	Tier               string               `json:"tier"`
	ApprovedLimitMinor int64                `json:"approved_limit_minor"`
	Currency           string               `json:"currency"`
	Factors            underwriting.Factors `json:"factors"`
	Reasoning          string               `json:"reasoning"`
	DecidedAt          time.Time            `json:"decided_at"`
}

func toUnderwritingDTO(d *underwriting.Decision) underwritingDTO {
	return underwritingDTO{
		ID: string(d.ID), CustomerID: string(d.CustomerID), LegalEntityID: string(d.LegalEntityID),
		Tier: string(d.Tier), ApprovedLimitMinor: d.ApprovedLimitMinor,
		Currency: string(d.Currency), Factors: d.Factors, Reasoning: d.Reasoning,
		DecidedAt: d.DecidedAt,
	}
}

type decideUnderwritingInput struct {
	Body struct {
		CustomerID          string               `json:"customer_id"`
		LegalEntityID       string               `json:"legal_entity_id"`
		RequestedLimitMinor int64                `json:"requested_limit_minor" minimum:"0"`
		Currency            string               `json:"currency,omitempty" default:"USD"`
		Factors             underwriting.Factors `json:"factors"`
	}
}

type underwritingOutput struct {
	Body struct {
		Decision underwritingDTO `json:"decision"`
	}
}

type underwritingByIDInput struct {
	ID string `path:"id"`
}

type listUnderwritingInput struct {
	CustomerID string `query:"customer_id" doc:"Optional when token is customer-scoped or principal has a single membership."`
	Limit      int    `query:"limit" minimum:"1" maximum:"500"`
}

type listUnderwritingOutput struct {
	Body struct {
		Decisions []underwritingDTO `json:"decisions"`
	}
}

func registerUnderwriting(api huma.API, d Deps) {
	if d.Underwriting == nil {
		return
	}
	huma.Register(api, huma.Operation{
		OperationID: "decideUnderwriting",
		Method:      http.MethodPost,
		Path:        "/v1/underwriting/decisions",
		Summary:     "Run a credit underwriting decision",
		Tags:        []string{"underwriting"},
	}, func(ctx context.Context, in *decideUnderwritingInput) (*underwritingOutput, error) {
		cid, err := resolveCustomerFromInput(ctx, in.Body.CustomerID)
		if err != nil {
			return nil, err
		}
		eid, err := resolveEntityFromInput(ctx, in.Body.LegalEntityID)
		if err != nil {
			return nil, err
		}
		cur := money.Currency(in.Body.Currency)
		if cur == "" {
			cur = money.USD
		}
		dec, err := d.Underwriting.Decide(ctx, underwriting.Request{
			CustomerID:          cid,
			LegalEntityID:       eid,
			RequestedLimitMinor: in.Body.RequestedLimitMinor,
			Currency:            cur,
			Factors:             in.Body.Factors,
		})
		if err != nil {
			return nil, huma.Error500InternalServerError("decide underwriting: " + err.Error())
		}
		out := &underwritingOutput{}
		out.Body.Decision = toUnderwritingDTO(dec)
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "getUnderwritingDecision",
		Method:      http.MethodGet,
		Path:        "/v1/underwriting/decisions/{id}",
		Summary:     "Fetch a single underwriting decision",
		Tags:        []string{"underwriting"},
	}, func(ctx context.Context, in *underwritingByIDInput) (*underwritingOutput, error) {
		p, err := requirePrincipal(ctx)
		if err != nil {
			return nil, err
		}
		dec, err := d.Underwriting.Get(ctx, ids.UnderwritingID(in.ID))
		if err != nil {
			if errors.Is(err, underwriting.ErrNotFound) {
				return nil, huma.Error404NotFound("decision not found")
			}
			return nil, huma.Error500InternalServerError("get underwriting: " + err.Error())
		}
		if err := assertCustomerAccess(p, dec.CustomerID); err != nil {
			return nil, err
		}
		out := &underwritingOutput{}
		out.Body.Decision = toUnderwritingDTO(dec)
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "listUnderwritingDecisions",
		Method:      http.MethodGet,
		Path:        "/v1/underwriting/decisions",
		Summary:     "List underwriting decision history for a customer",
		Tags:        []string{"underwriting"},
	}, func(ctx context.Context, in *listUnderwritingInput) (*listUnderwritingOutput, error) {
		cid, err := resolveCustomerFromInput(ctx, in.CustomerID)
		if err != nil {
			return nil, err
		}
		ds, err := d.Underwriting.ListByCustomer(ctx, cid, in.Limit)
		if err != nil {
			return nil, huma.Error500InternalServerError("list underwriting: " + err.Error())
		}
		out := &listUnderwritingOutput{}
		out.Body.Decisions = make([]underwritingDTO, len(ds))
		for i := range ds {
			out.Body.Decisions[i] = toUnderwritingDTO(&ds[i])
		}
		return out, nil
	})
}
