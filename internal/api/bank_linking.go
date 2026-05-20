package httpapi

import (
	"context"
	"errors"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/syntaqx/brexit/internal/platform/ids"
	"github.com/syntaqx/brexit/internal/ports/bank_linking"
)

// ---- DTOs ----

type linkTokenDTO struct {
	Token     string `json:"token"`
	ExpiresAt string `json:"expires_at"`
}

type linkedAccountDTO struct {
	ID              string `json:"id"`
	ExternalID      string `json:"external_id"`
	CustomerID      string `json:"customer_id"`
	InstitutionName string `json:"institution_name"`
	AccountName     string `json:"account_name"`
	AccountType     string `json:"account_type"`
	Mask            string `json:"mask"`
	Currency        string `json:"currency"`
	AvailableMinor  int64  `json:"available_minor"`
	CurrentMinor    int64  `json:"current_minor"`
	LinkedAt        string `json:"linked_at"`
}

func toLinkedAccountDTO(l bank_linking.LinkedAccount) linkedAccountDTO {
	return linkedAccountDTO{
		ID:              string(l.ID),
		ExternalID:      l.ExternalID,
		CustomerID:      string(l.CustomerID),
		InstitutionName: l.InstitutionName,
		AccountName:     l.AccountName,
		AccountType:     l.AccountType,
		Mask:            l.Mask,
		Currency:        string(l.Currency),
		AvailableMinor:  l.BalanceAvailable.Minor(),
		CurrentMinor:    l.BalanceCurrent.Minor(),
		LinkedAt:        l.LinkedAt.Format("2006-01-02T15:04:05Z07:00"),
	}
}

// ---- inputs / outputs ----

type createLinkTokenInput struct {
	Body struct {
		CustomerID    string `json:"customer_id" doc:"Customer the link is being created for"`
		LegalEntityID string `json:"legal_entity_id" doc:"Legal entity the account will fund"`
	}
}

type createLinkTokenOutput struct {
	Body struct {
		LinkToken linkTokenDTO `json:"link_token"`
	}
}

type exchangePublicTokenInput struct {
	Body struct {
		CustomerID  string `json:"customer_id"`
		PublicToken string `json:"public_token" doc:"Public token returned by the vendor's link UI"`
	}
}

type exchangePublicTokenOutput struct {
	Body struct {
		Accounts []linkedAccountDTO `json:"accounts"`
	}
}

type listLinksInput struct {
	CustomerID string `query:"customer_id" doc:"Optional when X-Brexit-Customer header is set or principal has a single customer."`
}

type listLinksOutput struct {
	Body struct {
		Links []linkedAccountDTO `json:"links"`
	}
}

type linkByIDInput struct {
	ID string `path:"id"`
}

type linkOutput struct {
	Body struct {
		Link linkedAccountDTO `json:"link"`
	}
}

type unlinkInput struct {
	ID string `path:"id"`
}

type unlinkOutput struct {
	Body struct {
		Unlinked bool `json:"unlinked"`
	}
}

// ---- registration ----

func registerBankLinking(api huma.API, d Deps) {
	huma.Register(api, huma.Operation{
		OperationID: "createBankLinkToken",
		Method:      http.MethodPost,
		Path:        "/v1/bank-linking/link-token",
		Summary:     "Create a short-lived link token for the vendor UI",
		Tags:        []string{"bank-linking"},
	}, func(ctx context.Context, in *createLinkTokenInput) (*createLinkTokenOutput, error) {
		cid, err := resolveCustomerFromInput(ctx, in.Body.CustomerID)
		if err != nil {
			return nil, err
		}
		eid, err := resolveEntityFromInput(ctx, in.Body.LegalEntityID)
		if err != nil {
			return nil, err
		}
		linker := d.Router.BankLinker(ctx, &cid)
		tok, err := linker.CreateLinkToken(ctx, bank_linking.CreateLinkTokenRequest{
			CustomerID:    cid,
			LegalEntityID: eid,
		})
		if err != nil {
			return nil, huma.Error400BadRequest(err.Error())
		}
		out := &createLinkTokenOutput{}
		out.Body.LinkToken = linkTokenDTO{
			Token:     tok.Token,
			ExpiresAt: tok.ExpiresAt.Format("2006-01-02T15:04:05Z07:00"),
		}
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "exchangePublicToken",
		Method:      http.MethodPost,
		Path:        "/v1/bank-linking/exchange",
		Summary:     "Exchange a public token for one or more linked accounts",
		Tags:        []string{"bank-linking"},
	}, func(ctx context.Context, in *exchangePublicTokenInput) (*exchangePublicTokenOutput, error) {
		cid, err := resolveCustomerFromInput(ctx, in.Body.CustomerID)
		if err != nil {
			return nil, err
		}
		linker := d.Router.BankLinker(ctx, &cid)
		accts, err := linker.ExchangePublicToken(ctx, bank_linking.ExchangePublicTokenRequest{
			CustomerID:  cid,
			PublicToken: in.Body.PublicToken,
		})
		if err != nil {
			return nil, huma.Error400BadRequest(err.Error())
		}
		out := &exchangePublicTokenOutput{}
		out.Body.Accounts = make([]linkedAccountDTO, 0, len(accts))
		for _, a := range accts {
			out.Body.Accounts = append(out.Body.Accounts, toLinkedAccountDTO(a))
		}
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "listBankLinks",
		Method:      http.MethodGet,
		Path:        "/v1/bank-linking/links",
		Summary:     "List linked accounts for a customer",
		Tags:        []string{"bank-linking"},
	}, func(ctx context.Context, in *listLinksInput) (*listLinksOutput, error) {
		cid, err := resolveCustomerFromInput(ctx, in.CustomerID)
		if err != nil {
			return nil, err
		}
		linker := d.Router.BankLinker(ctx, &cid)
		accts, err := linker.ListLinks(ctx, cid)
		if err != nil {
			return nil, huma.Error500InternalServerError(err.Error())
		}
		out := &listLinksOutput{}
		out.Body.Links = make([]linkedAccountDTO, 0, len(accts))
		for _, a := range accts {
			out.Body.Links = append(out.Body.Links, toLinkedAccountDTO(a))
		}
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "getBankLink",
		Method:      http.MethodGet,
		Path:        "/v1/bank-linking/links/{id}",
		Summary:     "Get a single linked account",
		Tags:        []string{"bank-linking"},
	}, func(ctx context.Context, in *linkByIDInput) (*linkOutput, error) {
		p, err := requirePrincipal(ctx)
		if err != nil {
			return nil, err
		}
		linker := d.Router.BankLinker(ctx, nil)
		l, err := linker.GetLink(ctx, ids.BankLinkID(in.ID))
		if err != nil {
			if errors.Is(err, bank_linking.ErrNotFound) {
				return nil, huma.Error404NotFound("link not found")
			}
			return nil, huma.Error500InternalServerError(err.Error())
		}
		if err := assertCustomerAccess(p, l.CustomerID); err != nil {
			return nil, err
		}
		out := &linkOutput{}
		out.Body.Link = toLinkedAccountDTO(*l)
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "refreshBankLink",
		Method:      http.MethodPost,
		Path:        "/v1/bank-linking/links/{id}/refresh",
		Summary:     "Refresh balance for a linked account",
		Tags:        []string{"bank-linking"},
	}, func(ctx context.Context, in *linkByIDInput) (*linkOutput, error) {
		p, err := requirePrincipal(ctx)
		if err != nil {
			return nil, err
		}
		linker := d.Router.BankLinker(ctx, nil)
		existing, err := linker.GetLink(ctx, ids.BankLinkID(in.ID))
		if err != nil {
			if errors.Is(err, bank_linking.ErrNotFound) {
				return nil, huma.Error404NotFound("link not found")
			}
			return nil, huma.Error500InternalServerError(err.Error())
		}
		if err := assertCustomerAccess(p, existing.CustomerID); err != nil {
			return nil, err
		}
		l, err := linker.RefreshBalance(ctx, ids.BankLinkID(in.ID))
		if err != nil {
			if errors.Is(err, bank_linking.ErrNotFound) {
				return nil, huma.Error404NotFound("link not found")
			}
			return nil, huma.Error500InternalServerError(err.Error())
		}
		out := &linkOutput{}
		out.Body.Link = toLinkedAccountDTO(*l)
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "unlinkBankAccount",
		Method:      http.MethodDelete,
		Path:        "/v1/bank-linking/links/{id}",
		Summary:     "Unlink a bank account",
		Tags:        []string{"bank-linking"},
	}, func(ctx context.Context, in *unlinkInput) (*unlinkOutput, error) {
		p, err := requirePrincipal(ctx)
		if err != nil {
			return nil, err
		}
		linker := d.Router.BankLinker(ctx, nil)
		existing, err := linker.GetLink(ctx, ids.BankLinkID(in.ID))
		if err != nil {
			if errors.Is(err, bank_linking.ErrNotFound) {
				return nil, huma.Error404NotFound("link not found")
			}
			return nil, huma.Error500InternalServerError(err.Error())
		}
		if err := assertCustomerAccess(p, existing.CustomerID); err != nil {
			return nil, err
		}
		if err := linker.Unlink(ctx, ids.BankLinkID(in.ID)); err != nil {
			if errors.Is(err, bank_linking.ErrNotFound) {
				return nil, huma.Error404NotFound("link not found")
			}
			return nil, huma.Error500InternalServerError(err.Error())
		}
		out := &unlinkOutput{}
		out.Body.Unlinked = true
		return out, nil
	})
}
