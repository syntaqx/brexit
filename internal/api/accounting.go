package httpapi

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	qboadapter "github.com/syntaqx/brexit/internal/adapters/accounting/qbo"
	accountingdomain "github.com/syntaqx/brexit/internal/domain/accounting"
	"github.com/syntaqx/brexit/internal/platform/ids"
	"github.com/syntaqx/brexit/internal/ports/accounting"
)

// ---- DTOs ----

type accountingConnectionDTO struct {
	CustomerID string    `json:"customer_id"`
	Vendor     string    `json:"vendor"`
	RealmID    string    `json:"realm_id"`
	ExpiresAt  time.Time `json:"expires_at"`
}

func toConnectionDTO(c accounting.Connection) accountingConnectionDTO {
	return accountingConnectionDTO{
		CustomerID: c.CustomerID,
		Vendor:     c.Vendor,
		RealmID:    c.RealmID,
		ExpiresAt:  c.ExpiresAt,
	}
}

type accountingAccountDTO struct {
	ExternalID  string `json:"external_id"`
	Name        string `json:"name"`
	AccountType string `json:"account_type"`
	SubType     string `json:"sub_type,omitempty"`
	Currency    string `json:"currency,omitempty"`
	Active      bool   `json:"active"`
}

// ---- inputs / outputs ----

type listConnectionsInput struct {
	CustomerID string `query:"customer_id" doc:"Optional when X-Brexit-Customer header is set or principal has a single customer."`
}

type listConnectionsOutput struct {
	Body struct {
		Connections []accountingConnectionDTO `json:"connections"`
	}
}

type oauthURLInput struct {
	Body struct {
		CustomerID string `json:"customer_id"`
	}
}

type oauthURLOutput struct {
	Body struct {
		URL   string `json:"url"`
		State string `json:"state"`
	}
}

type oauthCallbackInput struct {
	Code    string `query:"code" required:"true"`
	RealmID string `query:"realmId" required:"true"`
	State   string `query:"state"`
	// CustomerID is passed back from the front-end via the state token
	// in real deployments; here we accept it directly to keep the
	// playground simple.
	CustomerID string `query:"customer_id" required:"true"`
}

type oauthCallbackOutput struct {
	Body struct {
		Connection accountingConnectionDTO `json:"connection"`
	}
}

type deleteConnectionInput struct {
	CustomerID string `path:"customer_id"`
	Vendor     string `path:"vendor"`
	RealmID    string `path:"realm_id"`
}

type deleteConnectionOutput struct {
	Body struct {
		OK bool `json:"ok"`
	}
}

type pingConnectionInput struct {
	CustomerID string `query:"customer_id" doc:"Optional when X-Brexit-Customer header is set or principal has a single customer."`
}

type pingConnectionOutput struct {
	Body struct {
		OK bool `json:"ok"`
	}
}

type listAccountsInput struct {
	CustomerID string `query:"customer_id" doc:"Optional when X-Brexit-Customer header is set or principal has a single customer."`
}

type listAccountsOutput struct {
	Body struct {
		Accounts []accountingAccountDTO `json:"accounts"`
	}
}

// ---- registration ----

func registerAccounting(api huma.API, d Deps) {
	huma.Register(api, huma.Operation{
		OperationID: "listAccountingConnections",
		Method:      http.MethodGet,
		Path:        "/v1/accounting/connections",
		Summary:     "List active accounting connections for a customer",
		Tags:        []string{"accounting"},
	}, func(ctx context.Context, in *listConnectionsInput) (*listConnectionsOutput, error) {
		if d.AccountingStore == nil {
			return nil, huma.Error503ServiceUnavailable("accounting store not configured")
		}
		cid, err := resolveCustomerFromInput(ctx, in.CustomerID)
		if err != nil {
			return nil, err
		}
		conns, err := d.AccountingStore.List(ctx, string(cid))
		if err != nil {
			return nil, huma.Error500InternalServerError("list", err)
		}
		out := &listConnectionsOutput{}
		out.Body.Connections = make([]accountingConnectionDTO, 0, len(conns))
		for _, c := range conns {
			out.Body.Connections = append(out.Body.Connections, toConnectionDTO(c))
		}
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "qboOAuthURL",
		Method:      http.MethodPost,
		Path:        "/v1/accounting/qbo/oauth/url",
		Summary:     "Build the Intuit OAuth consent URL for QuickBooks Online",
		Tags:        []string{"accounting"},
	}, func(ctx context.Context, in *oauthURLInput) (*oauthURLOutput, error) {
		if d.QBOOAuth == nil {
			return nil, huma.Error503ServiceUnavailable("QBO OAuth not configured")
		}
		if _, err := resolveCustomerFromInput(ctx, in.Body.CustomerID); err != nil {
			return nil, err
		}
		state, err := randomState()
		if err != nil {
			return nil, huma.Error500InternalServerError("state", err)
		}
		out := &oauthURLOutput{}
		out.Body.URL = d.QBOOAuth.AuthorizationURL(state)
		out.Body.State = state
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "qboOAuthCallback",
		Method:      http.MethodGet,
		Path:        "/v1/accounting/qbo/oauth/callback",
		Summary:     "Exchange the Intuit auth code for tokens and persist the connection",
		Tags:        []string{"accounting"},
	}, func(ctx context.Context, in *oauthCallbackInput) (*oauthCallbackOutput, error) {
		if d.QBOOAuth == nil || d.AccountingStore == nil {
			return nil, huma.Error503ServiceUnavailable("QBO OAuth not configured")
		}
		cid, err := resolveCustomerFromInput(ctx, in.CustomerID)
		if err != nil {
			return nil, err
		}
		conn, err := d.QBOOAuth.ExchangeCode(ctx, string(cid), in.Code, in.RealmID)
		if err != nil {
			return nil, huma.Error502BadGateway("intuit", err)
		}
		if err := d.AccountingStore.Upsert(ctx, conn); err != nil {
			return nil, huma.Error500InternalServerError("upsert", err)
		}
		out := &oauthCallbackOutput{}
		out.Body.Connection = toConnectionDTO(conn)
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "deleteAccountingConnection",
		Method:      http.MethodDelete,
		Path:        "/v1/accounting/connections/{customer_id}/{vendor}/{realm_id}",
		Summary:     "Revoke a stored accounting connection",
		Tags:        []string{"accounting"},
	}, func(ctx context.Context, in *deleteConnectionInput) (*deleteConnectionOutput, error) {
		if d.AccountingStore == nil {
			return nil, huma.Error503ServiceUnavailable("accounting store not configured")
		}
		if _, err := resolveCustomerFromInput(ctx, in.CustomerID); err != nil {
			return nil, err
		}
		if err := d.AccountingStore.Delete(ctx, in.CustomerID, in.Vendor, in.RealmID); err != nil {
			return nil, huma.Error500InternalServerError("delete", err)
		}
		out := &deleteConnectionOutput{}
		out.Body.OK = true
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "pingAccounting",
		Method:      http.MethodPost,
		Path:        "/v1/accounting/ping",
		Summary:     "Ping the active accounting connection for a customer",
		Tags:        []string{"accounting"},
	}, func(ctx context.Context, in *pingConnectionInput) (*pingConnectionOutput, error) {
		cid, err := resolveCustomerFromInput(ctx, in.CustomerID)
		if err != nil {
			return nil, err
		}
		conn, sync, err := resolveAccounting(ctx, d, string(cid))
		if err != nil {
			return nil, err
		}
		if err := sync.Ping(ctx, *conn); err != nil {
			return nil, huma.Error502BadGateway("ping", err)
		}
		out := &pingConnectionOutput{}
		out.Body.OK = true
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "listAccountingAccounts",
		Method:      http.MethodGet,
		Path:        "/v1/accounting/accounts",
		Summary:     "List chart-of-accounts entries from the connected GL",
		Tags:        []string{"accounting"},
	}, func(ctx context.Context, in *listAccountsInput) (*listAccountsOutput, error) {
		cid, err := resolveCustomerFromInput(ctx, in.CustomerID)
		if err != nil {
			return nil, err
		}
		conn, sync, err := resolveAccounting(ctx, d, string(cid))
		if err != nil {
			return nil, err
		}
		accts, err := sync.ListAccounts(ctx, *conn)
		if err != nil {
			return nil, huma.Error502BadGateway("list_accounts", err)
		}
		out := &listAccountsOutput{}
		out.Body.Accounts = make([]accountingAccountDTO, 0, len(accts))
		for _, a := range accts {
			out.Body.Accounts = append(out.Body.Accounts, accountingAccountDTO{
				ExternalID: a.ExternalID, Name: a.Name,
				AccountType: a.AccountType, SubType: a.SubType,
				Currency: a.Currency, Active: a.Active,
			})
		}
		return out, nil
	})
}

func resolveAccounting(ctx context.Context, d Deps, customerID string) (*accounting.Connection, accounting.Sync, error) {
	if d.AccountingStore == nil {
		return nil, nil, huma.Error503ServiceUnavailable("accounting store not configured")
	}
	// Routers select adapter by capability; "qbo" is currently the
	// only non-local vendor. The store's Get is vendor-scoped.
	conn, err := d.AccountingStore.Get(ctx, customerID, "qbo")
	if err != nil {
		if errors.Is(err, accountingdomain.ErrNotFound) {
			return nil, nil, huma.Error404NotFound("no accounting connection for customer")
		}
		return nil, nil, huma.Error500InternalServerError("load", err)
	}
	cid := ids.CustomerID(customerID)
	sync := d.Router.AccountingSync(ctx, &cid)
	return conn, sync, nil
}

func randomState() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// Compile-time hint that the QBO OAuth client implements the domain
// refresher interface.
var _ accountingdomain.Refresher = (*qboadapter.OAuthClient)(nil)
