package httpapi

import (
	"context"
	"errors"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/syntaqx/brexit/internal/domain/ledger"
	"github.com/syntaqx/brexit/internal/platform/ids"
)

type getBalanceInput struct {
	ID string `path:"id" doc:"Ledger account ID (acc_…)."`
}

type getBalanceOutput struct {
	Body struct {
		AccountID      string `json:"account_id"`
		Currency       string `json:"currency"`
		PostedMinor    int64  `json:"posted_minor"`
		HoldMinor      int64  `json:"hold_minor"`
		AvailableMinor int64  `json:"available_minor"`
	}
}

func registerLedger(api huma.API, d Deps) {
	if d.Ledger == nil {
		return
	}
	huma.Register(api, huma.Operation{
		OperationID: "getLedgerBalance",
		Method:      http.MethodGet,
		Path:        "/v1/ledger/accounts/{id}/balance",
		Summary:     "Read a ledger account's posted + hold balances",
		Tags:        []string{"ledger"},
	}, func(ctx context.Context, in *getBalanceInput) (*getBalanceOutput, error) {
		bal, err := d.Ledger.GetBalance(ctx, ids.AccountID(in.ID))
		if err != nil {
			if errors.Is(err, ledger.ErrAccountNotFound) {
				return nil, huma.Error404NotFound("account not found")
			}
			return nil, huma.Error500InternalServerError(err.Error())
		}
		out := &getBalanceOutput{}
		out.Body.AccountID = string(bal.AccountID)
		out.Body.Currency = string(bal.Currency)
		out.Body.PostedMinor = bal.Posted.Minor()
		out.Body.HoldMinor = bal.Hold.Minor()
		out.Body.AvailableMinor = bal.Available.Minor()
		return out, nil
	})
}
