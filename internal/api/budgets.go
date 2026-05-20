package httpapi

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/syntaqx/brexit/internal/domain/budgets"
	"github.com/syntaqx/brexit/internal/platform/ids"
	"github.com/syntaqx/brexit/internal/platform/money"
)

type budgetDTO struct {
	ID            string    `json:"id"`
	LegalEntityID string    `json:"legal_entity_id"`
	Name          string    `json:"name"`
	Period        string    `json:"period"`
	LimitMinor    int64     `json:"limit_minor"`
	Currency      string    `json:"currency"`
	Category      string    `json:"category,omitempty"`
	OwnerID       string    `json:"owner_id,omitempty"`
	Active        bool      `json:"active"`
	CreatedAt     time.Time `json:"created_at"`
}

func toBudgetDTO(b *budgets.Budget) budgetDTO {
	return budgetDTO{
		ID: string(b.ID), LegalEntityID: string(b.LegalEntityID), Name: b.Name,
		Period: string(b.Period), LimitMinor: b.Limit.Minor(),
		Currency: string(b.Limit.Currency()), Category: b.Category, OwnerID: b.OwnerID,
		Active: b.Active, CreatedAt: b.CreatedAt,
	}
}

type createBudgetInput struct {
	Body struct {
		LegalEntityID string `json:"legal_entity_id"`
		Name          string `json:"name"`
		Period        string `json:"period" enum:"monthly,quarterly,yearly,rolling_30d"`
		LimitMinor    int64  `json:"limit_minor" minimum:"1"`
		Currency      string `json:"currency,omitempty" default:"USD"`
		Category      string `json:"category,omitempty"`
		OwnerID       string `json:"owner_id,omitempty"`
	}
}

type budgetOutput struct {
	Body struct {
		Budget budgetDTO `json:"budget"`
	}
}

type budgetByIDInput struct {
	ID string `path:"id"`
}

type listBudgetsInput struct {
	LegalEntityID string `query:"legal_entity_id" doc:"Optional when X-Brexit-Entity header is set or principal has a single entity."`
}

type listBudgetsOutput struct {
	Body struct {
		Budgets []budgetDTO `json:"budgets"`
	}
}

func registerBudgets(api huma.API, d Deps) {
	if d.Budgets == nil {
		return
	}
	huma.Register(api, huma.Operation{
		OperationID: "createBudget",
		Method:      http.MethodPost,
		Path:        "/v1/budgets",
		Summary:     "Create a spend budget",
		Tags:        []string{"budgets"},
	}, func(ctx context.Context, in *createBudgetInput) (*budgetOutput, error) {
		eid, err := resolveEntityFromInput(ctx, in.Body.LegalEntityID)
		if err != nil {
			return nil, err
		}
		cur := money.Currency(in.Body.Currency)
		if cur == "" {
			cur = money.USD
		}
		b, err := d.Budgets.Create(ctx, budgets.CreateRequest{
			LegalEntityID: eid,
			Name:          in.Body.Name,
			Period:        budgets.Period(in.Body.Period),
			Limit:         money.New(in.Body.LimitMinor, cur),
			Category:      in.Body.Category,
			OwnerID:       in.Body.OwnerID,
		})
		if err != nil {
			return nil, huma.Error500InternalServerError("create budget: " + err.Error())
		}
		out := &budgetOutput{}
		out.Body.Budget = toBudgetDTO(b)
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "getBudget",
		Method:      http.MethodGet,
		Path:        "/v1/budgets/{id}",
		Summary:     "Fetch a budget",
		Tags:        []string{"budgets"},
	}, func(ctx context.Context, in *budgetByIDInput) (*budgetOutput, error) {
		p, err := requirePrincipal(ctx)
		if err != nil {
			return nil, err
		}
		b, err := d.Budgets.Get(ctx, ids.BudgetID(in.ID))
		if err != nil {
			if errors.Is(err, budgets.ErrNotFound) {
				return nil, huma.Error404NotFound("budget not found")
			}
			return nil, huma.Error500InternalServerError("get budget: " + err.Error())
		}
		if err := assertEntityAccess(p, b.LegalEntityID); err != nil {
			return nil, err
		}
		out := &budgetOutput{}
		out.Body.Budget = toBudgetDTO(b)
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "listBudgets",
		Method:      http.MethodGet,
		Path:        "/v1/budgets",
		Summary:     "List active budgets for a legal entity",
		Tags:        []string{"budgets"},
	}, func(ctx context.Context, in *listBudgetsInput) (*listBudgetsOutput, error) {
		eid, err := resolveEntityFromInput(ctx, in.LegalEntityID)
		if err != nil {
			return nil, err
		}
		bs, err := d.Budgets.ListByEntity(ctx, eid)
		if err != nil {
			return nil, huma.Error500InternalServerError("list budgets: " + err.Error())
		}
		out := &listBudgetsOutput{}
		out.Body.Budgets = make([]budgetDTO, len(bs))
		for i := range bs {
			out.Body.Budgets[i] = toBudgetDTO(&bs[i])
		}
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "deactivateBudget",
		Method:      http.MethodDelete,
		Path:        "/v1/budgets/{id}",
		Summary:     "Deactivate a budget",
		Tags:        []string{"budgets"},
	}, func(ctx context.Context, in *budgetByIDInput) (*struct{}, error) {
		p, err := requirePrincipal(ctx)
		if err != nil {
			return nil, err
		}
		b, err := d.Budgets.Get(ctx, ids.BudgetID(in.ID))
		if err != nil {
			if errors.Is(err, budgets.ErrNotFound) {
				return nil, huma.Error404NotFound("budget not found")
			}
			return nil, huma.Error500InternalServerError("get budget: " + err.Error())
		}
		if err := assertEntityAccess(p, b.LegalEntityID); err != nil {
			return nil, err
		}
		if err := d.Budgets.Deactivate(ctx, ids.BudgetID(in.ID)); err != nil {
			return nil, huma.Error500InternalServerError("deactivate budget: " + err.Error())
		}
		return nil, nil
	})
}
