package httpapi

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/syntaqx/brexit/internal/platform/ids"
	"github.com/syntaqx/brexit/internal/platform/money"
	"github.com/syntaqx/brexit/internal/ports/banking"
)

// ---- DTOs ----

type bankAccountDTO struct {
	ID            string    `json:"id"`
	LegalEntityID string    `json:"legal_entity_id"`
	Status        string    `json:"status"`
	RoutingNumber string    `json:"routing_number,omitempty"`
	AccountNumber string    `json:"account_number,omitempty"`
	Currency      string    `json:"currency"`
	Nickname      string    `json:"nickname,omitempty"`
	CreatedAt     time.Time `json:"created_at"`
}

func toBankAccountDTO(a *banking.Account) bankAccountDTO {
	return bankAccountDTO{
		ID:            string(a.ID),
		LegalEntityID: string(a.LegalEntityID),
		Status:        string(a.Status),
		RoutingNumber: a.RoutingNumber,
		AccountNumber: a.AccountNumber,
		Currency:      string(a.Currency),
		Nickname:      a.Nickname,
		CreatedAt:     a.CreatedAt,
	}
}

type transferDTO struct {
	ID                string     `json:"id"`
	AccountID         string     `json:"account_id"`
	Direction         string     `json:"direction"`
	AmountMinor       int64      `json:"amount_minor"`
	Currency          string     `json:"currency"`
	Status            string     `json:"status"`
	CounterpartyName  string     `json:"counterparty_name,omitempty"`
	CounterpartyRoute string     `json:"counterparty_routing,omitempty"`
	CounterpartyAcct  string     `json:"counterparty_account,omitempty"`
	Memo              string     `json:"memo,omitempty"`
	ExternalRef       string     `json:"external_ref,omitempty"`
	CreatedAt         time.Time  `json:"created_at"`
	SettledAt         *time.Time `json:"settled_at,omitempty"`
}

func toTransferDTO(t *banking.Transfer) transferDTO {
	return transferDTO{
		ID:                string(t.ID),
		AccountID:         string(t.AccountID),
		Direction:         t.Direction,
		AmountMinor:       t.Amount.Minor(),
		Currency:          string(t.Amount.Currency()),
		Status:            string(t.Status),
		CounterpartyName:  t.CounterpartyName,
		CounterpartyRoute: t.CounterpartyRoute,
		CounterpartyAcct:  t.CounterpartyAcct,
		Memo:              t.Memo,
		ExternalRef:       t.ExternalRef,
		CreatedAt:         t.CreatedAt,
		SettledAt:         t.SettledAt,
	}
}

// ---- inputs ----

type openAccountInput struct {
	Body struct {
		LegalEntityID string `json:"legal_entity_id,omitempty" doc:"Optional when X-Brexit-Entity header is set or the principal has exactly one entity."`
		Currency      string `json:"currency,omitempty" default:"USD"`
		Nickname      string `json:"nickname,omitempty"`
	}
}

type bankAccountOutput struct {
	Body struct {
		Account bankAccountDTO `json:"account"`
	}
}

type listBankAccountsInput struct {
	LegalEntityID string `query:"legal_entity_id" doc:"Optional when X-Brexit-Entity header is set or the principal has exactly one entity."`
}

type listBankAccountsOutput struct {
	Body struct {
		Accounts []bankAccountDTO `json:"accounts"`
	}
}

type bankAccountByIDInput struct {
	ID string `path:"id"`
}

type initiateTransferInput struct {
	Body struct {
		AccountID         string `json:"account_id"`
		Direction         string `json:"direction" enum:"debit,credit"`
		AmountMinor       int64  `json:"amount_minor" minimum:"1"`
		Currency          string `json:"currency,omitempty" default:"USD"`
		CounterpartyName  string `json:"counterparty_name,omitempty"`
		CounterpartyRoute string `json:"counterparty_routing,omitempty"`
		CounterpartyAcct  string `json:"counterparty_account,omitempty"`
		Memo              string `json:"memo,omitempty"`
		ExternalRef       string `json:"external_ref,omitempty"`
	}
}

type transferOutput struct {
	Body struct {
		Transfer transferDTO `json:"transfer"`
	}
}

type transferByIDInput struct {
	ID string `path:"id"`
}

type listTransfersInput struct {
	AccountID string `query:"account_id" required:"true"`
	Limit     int    `query:"limit" minimum:"1" maximum:"500"`
}

type listTransfersOutput struct {
	Body struct {
		Transfers []transferDTO `json:"transfers"`
	}
}

// ---- registration ----

func registerBanking(api huma.API, d Deps) {
	huma.Register(api, huma.Operation{
		OperationID: "openBankAccount",
		Method:      http.MethodPost,
		Path:        "/v1/banking/accounts",
		Summary:     "Open a Brexit business bank account",
		Tags:        []string{"banking"},
	}, func(ctx context.Context, in *openAccountInput) (*bankAccountOutput, error) {
		entityID, _, err := requireEntity(ctx, in.Body.LegalEntityID)
		if err != nil {
			return nil, err
		}
		rails := d.Router.BankingRails(ctx, nil)
		currency := money.Currency(in.Body.Currency)
		if currency == "" {
			currency = money.USD
		}
		acc, err := rails.OpenAccount(ctx, banking.OpenAccountRequest{
			LegalEntityID: entityID,
			Currency:      currency,
			Nickname:      in.Body.Nickname,
		})
		if err != nil {
			return nil, huma.Error400BadRequest("open account: " + err.Error())
		}
		out := &bankAccountOutput{}
		out.Body.Account = toBankAccountDTO(acc)
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "listBankAccounts",
		Method:      http.MethodGet,
		Path:        "/v1/banking/accounts",
		Summary:     "List bank accounts for a legal entity",
		Tags:        []string{"banking"},
	}, func(ctx context.Context, in *listBankAccountsInput) (*listBankAccountsOutput, error) {
		entityID, _, err := requireEntity(ctx, in.LegalEntityID)
		if err != nil {
			return nil, err
		}
		rails := d.Router.BankingRails(ctx, nil)
		accs, err := rails.ListAccounts(ctx, entityID)
		if err != nil {
			return nil, huma.Error500InternalServerError("list accounts: " + err.Error())
		}
		out := &listBankAccountsOutput{}
		out.Body.Accounts = make([]bankAccountDTO, len(accs))
		for i := range accs {
			out.Body.Accounts[i] = toBankAccountDTO(&accs[i])
		}
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "getBankAccount",
		Method:      http.MethodGet,
		Path:        "/v1/banking/accounts/{id}",
		Summary:     "Fetch a bank account",
		Tags:        []string{"banking"},
	}, func(ctx context.Context, in *bankAccountByIDInput) (*bankAccountOutput, error) {
		p, err := requirePrincipal(ctx)
		if err != nil {
			return nil, err
		}
		rails := d.Router.BankingRails(ctx, nil)
		acc, err := rails.GetAccount(ctx, ids.BankAccountID(in.ID))
		if err != nil {
			if errors.Is(err, banking.ErrNotFound) {
				return nil, huma.Error404NotFound("bank account not found")
			}
			return nil, huma.Error500InternalServerError("get account: " + err.Error())
		}
		if err := assertEntityAccess(p, acc.LegalEntityID); err != nil {
			return nil, err
		}
		out := &bankAccountOutput{}
		out.Body.Account = toBankAccountDTO(acc)
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "initiateTransfer",
		Method:      http.MethodPost,
		Path:        "/v1/banking/transfers",
		Summary:     "Initiate an ACH or wire transfer",
		Tags:        []string{"banking"},
	}, func(ctx context.Context, in *initiateTransferInput) (*transferOutput, error) {
		p, err := requirePrincipal(ctx)
		if err != nil {
			return nil, err
		}
		rails := d.Router.BankingRails(ctx, nil)
		acc, err := rails.GetAccount(ctx, ids.BankAccountID(in.Body.AccountID))
		if err != nil {
			if errors.Is(err, banking.ErrNotFound) {
				return nil, huma.Error404NotFound("bank account not found")
			}
			return nil, huma.Error500InternalServerError("get account: " + err.Error())
		}
		if err := assertEntityAccess(p, acc.LegalEntityID); err != nil {
			return nil, err
		}
		currency := money.Currency(in.Body.Currency)
		if currency == "" {
			currency = money.USD
		}
		t, err := rails.InitiateTransfer(ctx, banking.InitiateTransferRequest{
			AccountID:         ids.BankAccountID(in.Body.AccountID),
			Direction:         in.Body.Direction,
			Amount:            money.New(in.Body.AmountMinor, currency),
			CounterpartyName:  in.Body.CounterpartyName,
			CounterpartyRoute: in.Body.CounterpartyRoute,
			CounterpartyAcct:  in.Body.CounterpartyAcct,
			Memo:              in.Body.Memo,
			ExternalRef:       in.Body.ExternalRef,
		})
		if err != nil {
			return nil, huma.Error400BadRequest("initiate transfer: " + err.Error())
		}
		out := &transferOutput{}
		out.Body.Transfer = toTransferDTO(t)
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "getTransfer",
		Method:      http.MethodGet,
		Path:        "/v1/banking/transfers/{id}",
		Summary:     "Fetch a transfer",
		Tags:        []string{"banking"},
	}, func(ctx context.Context, in *transferByIDInput) (*transferOutput, error) {
		p, err := requirePrincipal(ctx)
		if err != nil {
			return nil, err
		}
		rails := d.Router.BankingRails(ctx, nil)
		t, err := rails.GetTransfer(ctx, ids.TransferID(in.ID))
		if err != nil {
			if errors.Is(err, banking.ErrNotFound) {
				return nil, huma.Error404NotFound("transfer not found")
			}
			return nil, huma.Error500InternalServerError("get transfer: " + err.Error())
		}
		// Walk through the owning account to verify access.
		acc, err := rails.GetAccount(ctx, t.AccountID)
		if err == nil {
			if aerr := assertEntityAccess(p, acc.LegalEntityID); aerr != nil {
				return nil, aerr
			}
		}
		out := &transferOutput{}
		out.Body.Transfer = toTransferDTO(t)
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "listTransfers",
		Method:      http.MethodGet,
		Path:        "/v1/banking/transfers",
		Summary:     "List transfers for an account",
		Tags:        []string{"banking"},
	}, func(ctx context.Context, in *listTransfersInput) (*listTransfersOutput, error) {
		p, err := requirePrincipal(ctx)
		if err != nil {
			return nil, err
		}
		rails := d.Router.BankingRails(ctx, nil)
		acc, err := rails.GetAccount(ctx, ids.BankAccountID(in.AccountID))
		if err != nil {
			if errors.Is(err, banking.ErrNotFound) {
				return nil, huma.Error404NotFound("bank account not found")
			}
			return nil, huma.Error500InternalServerError("get account: " + err.Error())
		}
		if err := assertEntityAccess(p, acc.LegalEntityID); err != nil {
			return nil, err
		}
		limit := in.Limit
		if limit == 0 {
			limit = 50
		}
		ts, err := rails.ListTransfers(ctx, ids.BankAccountID(in.AccountID), limit)
		if err != nil {
			return nil, huma.Error500InternalServerError("list transfers: " + err.Error())
		}
		out := &listTransfersOutput{}
		out.Body.Transfers = make([]transferDTO, len(ts))
		for i := range ts {
			out.Body.Transfers[i] = toTransferDTO(&ts[i])
		}
		return out, nil
	})
}
