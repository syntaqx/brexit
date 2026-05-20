package httpapi

import (
	"context"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/syntaqx/brexit/internal/domain/rewards"
)

type earnRuleDTO struct {
	ID            string    `json:"id"`
	CustomerID    string    `json:"customer_id"`
	Name          string    `json:"name"`
	Category      string    `json:"category,omitempty"`
	MultiplierBPS int       `json:"multiplier_bps"`
	Active        bool      `json:"active"`
	CreatedAt     time.Time `json:"created_at"`
}

func toEarnRuleDTO(r *rewards.EarnRule) earnRuleDTO {
	return earnRuleDTO{
		ID: r.ID, CustomerID: string(r.CustomerID), Name: r.Name,
		Category: r.Category, MultiplierBPS: r.MultiplierBPS,
		Active: r.Active, CreatedAt: r.CreatedAt,
	}
}

type rewardsLedgerDTO struct {
	ID         int64     `json:"id"`
	CustomerID string    `json:"customer_id"`
	DeltaBXP   int64     `json:"delta_bxp"`
	Reason     string    `json:"reason"`
	RelatedID  string    `json:"related_id,omitempty"`
	CreatedAt  time.Time `json:"created_at"`
}

func toRewardsLedgerDTO(l *rewards.LedgerEntry) rewardsLedgerDTO {
	return rewardsLedgerDTO{
		ID: l.ID, CustomerID: string(l.CustomerID),
		DeltaBXP: l.Delta.Minor(), Reason: l.Reason, RelatedID: l.RelatedID,
		CreatedAt: l.CreatedAt,
	}
}

type createEarnRuleInput struct {
	Body struct {
		CustomerID    string `json:"customer_id"`
		Name          string `json:"name"`
		Category      string `json:"category,omitempty"`
		MultiplierBPS int    `json:"multiplier_bps" minimum:"1"`
	}
}

type earnRuleOutput struct {
	Body struct {
		Rule earnRuleDTO `json:"rule"`
	}
}

type listEarnRulesInput struct {
	CustomerID string `query:"customer_id" doc:"Optional when token is customer-scoped or principal has a single membership."`
}

type listEarnRulesOutput struct {
	Body struct {
		Rules []earnRuleDTO `json:"rules"`
	}
}

type earnInput struct {
	Body struct {
		CustomerID    string `json:"customer_id"`
		AmountMinor   int64  `json:"amount_minor" minimum:"1"`
		Category      string `json:"category,omitempty"`
		TransactionID string `json:"transaction_id"`
	}
}

type redeemInput struct {
	Body struct {
		CustomerID string `json:"customer_id"`
		Points     int64  `json:"points" minimum:"1"`
		SKU        string `json:"sku"`
	}
}

type rewardsLedgerOutput struct {
	Body struct {
		Entry rewardsLedgerDTO `json:"entry"`
	}
}

type rewardsBalanceInput struct {
	CustomerID string `query:"customer_id" doc:"Optional when token is customer-scoped or principal has a single membership."`
}

type rewardsBalanceOutput struct {
	Body struct {
		CustomerID string `json:"customer_id"`
		BalanceBXP int64  `json:"balance_bxp"`
	}
}

type rewardsHistoryInput struct {
	CustomerID string `query:"customer_id" doc:"Optional when token is customer-scoped or principal has a single membership."`
	Limit      int    `query:"limit" minimum:"1" maximum:"500"`
}

type rewardsHistoryOutput struct {
	Body struct {
		Entries []rewardsLedgerDTO `json:"entries"`
	}
}

func registerRewards(api huma.API, d Deps) {
	if d.Rewards == nil {
		return
	}
	huma.Register(api, huma.Operation{
		OperationID: "createEarnRule",
		Method:      http.MethodPost,
		Path:        "/v1/rewards/earn-rules",
		Summary:     "Create a rewards earn rule",
		Tags:        []string{"rewards"},
	}, func(ctx context.Context, in *createEarnRuleInput) (*earnRuleOutput, error) {
		cid, err := resolveCustomerFromInput(ctx, in.Body.CustomerID)
		if err != nil {
			return nil, err
		}
		r, err := d.Rewards.CreateRule(ctx, cid,
			in.Body.Name, in.Body.Category, in.Body.MultiplierBPS)
		if err != nil {
			return nil, huma.Error500InternalServerError("create rule: " + err.Error())
		}
		out := &earnRuleOutput{}
		out.Body.Rule = toEarnRuleDTO(r)
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "listEarnRules",
		Method:      http.MethodGet,
		Path:        "/v1/rewards/earn-rules",
		Summary:     "List active earn rules",
		Tags:        []string{"rewards"},
	}, func(ctx context.Context, in *listEarnRulesInput) (*listEarnRulesOutput, error) {
		cid, err := resolveCustomerFromInput(ctx, in.CustomerID)
		if err != nil {
			return nil, err
		}
		rs, err := d.Rewards.ListRules(ctx, cid)
		if err != nil {
			return nil, huma.Error500InternalServerError("list rules: " + err.Error())
		}
		out := &listEarnRulesOutput{}
		out.Body.Rules = make([]earnRuleDTO, len(rs))
		for i := range rs {
			out.Body.Rules[i] = toEarnRuleDTO(&rs[i])
		}
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "earnRewards",
		Method:      http.MethodPost,
		Path:        "/v1/rewards/earn",
		Summary:     "Credit points for a settled transaction",
		Tags:        []string{"rewards"},
	}, func(ctx context.Context, in *earnInput) (*rewardsLedgerOutput, error) {
		cid, err := resolveCustomerFromInput(ctx, in.Body.CustomerID)
		if err != nil {
			return nil, err
		}
		l, err := d.Rewards.EarnForTransaction(ctx, cid,
			in.Body.AmountMinor, in.Body.Category, in.Body.TransactionID)
		if err != nil {
			return nil, huma.Error500InternalServerError("earn: " + err.Error())
		}
		out := &rewardsLedgerOutput{}
		out.Body.Entry = toRewardsLedgerDTO(l)
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "redeemRewards",
		Method:      http.MethodPost,
		Path:        "/v1/rewards/redeem",
		Summary:     "Debit points against a redemption SKU",
		Tags:        []string{"rewards"},
	}, func(ctx context.Context, in *redeemInput) (*rewardsLedgerOutput, error) {
		cid, err := resolveCustomerFromInput(ctx, in.Body.CustomerID)
		if err != nil {
			return nil, err
		}
		l, err := d.Rewards.Redeem(ctx, cid, in.Body.Points, in.Body.SKU)
		if err != nil {
			return nil, huma.Error400BadRequest("redeem: " + err.Error())
		}
		out := &rewardsLedgerOutput{}
		out.Body.Entry = toRewardsLedgerDTO(l)
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "getRewardsBalance",
		Method:      http.MethodGet,
		Path:        "/v1/rewards/balance",
		Summary:     "Fetch a customer's points balance",
		Tags:        []string{"rewards"},
	}, func(ctx context.Context, in *rewardsBalanceInput) (*rewardsBalanceOutput, error) {
		cid, err := resolveCustomerFromInput(ctx, in.CustomerID)
		if err != nil {
			return nil, err
		}
		bal, err := d.Rewards.Balance(ctx, cid)
		if err != nil {
			return nil, huma.Error500InternalServerError("balance: " + err.Error())
		}
		out := &rewardsBalanceOutput{}
		out.Body.CustomerID = string(cid)
		out.Body.BalanceBXP = bal.Minor()
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "listRewardsHistory",
		Method:      http.MethodGet,
		Path:        "/v1/rewards/history",
		Summary:     "List rewards ledger entries",
		Tags:        []string{"rewards"},
	}, func(ctx context.Context, in *rewardsHistoryInput) (*rewardsHistoryOutput, error) {
		cid, err := resolveCustomerFromInput(ctx, in.CustomerID)
		if err != nil {
			return nil, err
		}
		es, err := d.Rewards.ListLedger(ctx, cid, in.Limit)
		if err != nil {
			return nil, huma.Error500InternalServerError("history: " + err.Error())
		}
		out := &rewardsHistoryOutput{}
		out.Body.Entries = make([]rewardsLedgerDTO, len(es))
		for i := range es {
			out.Body.Entries[i] = toRewardsLedgerDTO(&es[i])
		}
		return out, nil
	})
}
