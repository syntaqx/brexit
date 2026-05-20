// Package increase implements the banking.Rails port against the
// Increase BaaS API. Sandbox and production share code; only the base
// URL differs. The adapter stays intentionally small - Increase models
// accounts, ACH transfers, wires, and checks as separate resources, but
// the Brexit prototype currently exercises only account creation and
// ACH origination. Additional rails slot in by extending the switch in
// InitiateTransfer.
package increase

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/syntaqx/brexit/internal/platform/ids"
	"github.com/syntaqx/brexit/internal/platform/money"
	"github.com/syntaqx/brexit/internal/platform/vendormap"
	"github.com/syntaqx/brexit/internal/ports/banking"
)

type Adapter struct {
	baseURL string
	apiKey  string
	http    *http.Client
	vmap    *vendormap.Store
}

var _ banking.Rails = (*Adapter)(nil)

func NewSandbox(apiKey string, vmap *vendormap.Store) *Adapter {
	return &Adapter{baseURL: "https://sandbox.increase.com", apiKey: apiKey, http: &http.Client{Timeout: 10 * time.Second}, vmap: vmap}
}

func NewProduction(apiKey string, vmap *vendormap.Store) *Adapter {
	return &Adapter{baseURL: "https://api.increase.com", apiKey: apiKey, http: &http.Client{Timeout: 10 * time.Second}, vmap: vmap}
}

// ---- wire types (subset of Increase's actual schema) ----

type increaseAccount struct {
	ID            string    `json:"id"`
	Name          string    `json:"name"`
	Currency      string    `json:"currency"`
	Status        string    `json:"status"`
	RoutingNumber string    `json:"routing_number"`
	Created       time.Time `json:"created_at"`
}

type increaseACHTransfer struct {
	ID                  string    `json:"id"`
	AccountID           string    `json:"account_id"`
	Amount              int64     `json:"amount"`
	AccountNumber       string    `json:"account_number"`
	RoutingNumber       string    `json:"routing_number"`
	CounterpartyName    string    `json:"counterparty_name"`
	Status              string    `json:"status"`
	StatementDescriptor string    `json:"statement_descriptor"`
	Created             time.Time `json:"created_at"`
}

// ---- impl ----

func (a *Adapter) OpenAccount(ctx context.Context, req banking.OpenAccountRequest) (*banking.Account, error) {
	body := map[string]any{
		"name": req.Nickname,
	}
	var resp increaseAccount
	if err := a.do(ctx, http.MethodPost, "/accounts", body, &resp); err != nil {
		return nil, err
	}
	brexitID := ids.NewBankAccountID()
	if a.vmap != nil {
		_ = a.vmap.Put(ctx, vendormap.Entry{
			Capability: "banking", Vendor: "increase",
			BrexitID: string(brexitID), VendorID: resp.ID,
			Metadata: map[string]any{"legal_entity_id": string(req.LegalEntityID)},
		})
	}
	return &banking.Account{
		ID:            brexitID,
		ExternalID:    resp.ID,
		LegalEntityID: req.LegalEntityID,
		Status:        banking.AccountStatusOpen,
		RoutingNumber: resp.RoutingNumber,
		Currency:      money.Currency(resp.Currency),
		Nickname:      resp.Name,
		CreatedAt:     resp.Created,
	}, nil
}

func (a *Adapter) GetAccount(ctx context.Context, id ids.BankAccountID) (*banking.Account, error) {
	if a.vmap == nil {
		return nil, fmt.Errorf("increase: vendor id map not configured")
	}
	vendorID, err := a.vmap.VendorIDFor(ctx, "banking", "increase", string(id))
	if err != nil {
		if errors.Is(err, vendormap.ErrNotFound) {
			return nil, banking.ErrNotFound
		}
		return nil, err
	}
	var resp increaseAccount
	if err := a.do(ctx, http.MethodGet, "/accounts/"+vendorID, nil, &resp); err != nil {
		return nil, err
	}
	return &banking.Account{
		ID:            id,
		ExternalID:    resp.ID,
		Status:        banking.AccountStatus(resp.Status),
		RoutingNumber: resp.RoutingNumber,
		Currency:      money.Currency(resp.Currency),
		Nickname:      resp.Name,
		CreatedAt:     resp.Created,
	}, nil
}

func (a *Adapter) ListAccounts(ctx context.Context, entityID ids.LegalEntityID) ([]banking.Account, error) {
	if a.vmap == nil {
		return nil, nil
	}
	entries, err := a.vmap.ListByCapability(ctx, "banking", "increase")
	if err != nil {
		return nil, err
	}
	out := make([]banking.Account, 0, len(entries))
	for _, e := range entries {
		if meta, _ := e.Metadata["legal_entity_id"].(string); meta != "" && meta != string(entityID) {
			continue
		}
		acc, err := a.GetAccount(ctx, ids.BankAccountID(e.BrexitID))
		if err != nil {
			continue
		}
		acc.LegalEntityID = entityID
		out = append(out, *acc)
	}
	return out, nil
}

func (a *Adapter) InitiateTransfer(ctx context.Context, req banking.InitiateTransferRequest) (*banking.Transfer, error) {
	vendorAccountID := string(req.AccountID)
	if a.vmap != nil {
		if v, err := a.vmap.VendorIDFor(ctx, "banking", "increase", string(req.AccountID)); err == nil {
			vendorAccountID = v
		}
	}
	body := map[string]any{
		"account_id":           vendorAccountID,
		"amount":               req.Amount.Minor(),
		"account_number":       req.CounterpartyAcct,
		"routing_number":       req.CounterpartyRoute,
		"counterparty_name":    req.CounterpartyName,
		"statement_descriptor": req.Memo,
		"external_account_id":  req.ExternalRef,
	}
	var resp increaseACHTransfer
	if err := a.do(ctx, http.MethodPost, "/ach_transfers", body, &resp); err != nil {
		return nil, err
	}
	transferID := ids.NewTransferID()
	if a.vmap != nil {
		_ = a.vmap.Put(ctx, vendormap.Entry{
			Capability: "banking_transfer", Vendor: "increase",
			BrexitID: string(transferID), VendorID: resp.ID,
			Metadata: map[string]any{"account_id": string(req.AccountID)},
		})
	}
	return &banking.Transfer{
		ID:                transferID,
		ExternalID:        resp.ID,
		AccountID:         req.AccountID,
		Direction:         req.Direction,
		Amount:            req.Amount,
		Status:            banking.TransferStatus(resp.Status),
		CounterpartyName:  resp.CounterpartyName,
		CounterpartyRoute: resp.RoutingNumber,
		CounterpartyAcct:  resp.AccountNumber,
		Memo:              resp.StatementDescriptor,
		ExternalRef:       req.ExternalRef,
		CreatedAt:         resp.Created,
	}, nil
}

func (a *Adapter) GetTransfer(ctx context.Context, id ids.TransferID) (*banking.Transfer, error) {
	if a.vmap == nil {
		return nil, fmt.Errorf("increase: vendor id map not configured")
	}
	entry, err := a.vmap.Lookup(ctx, "banking_transfer", "increase", string(id))
	if err != nil {
		if errors.Is(err, vendormap.ErrNotFound) {
			return nil, banking.ErrNotFound
		}
		return nil, err
	}
	var resp increaseACHTransfer
	if err := a.do(ctx, http.MethodGet, "/ach_transfers/"+entry.VendorID, nil, &resp); err != nil {
		return nil, err
	}
	accID, _ := entry.Metadata["account_id"].(string)
	return &banking.Transfer{
		ID:                id,
		ExternalID:        resp.ID,
		AccountID:         ids.BankAccountID(accID),
		Amount:            money.New(resp.Amount, "USD"),
		Status:            banking.TransferStatus(resp.Status),
		CounterpartyName:  resp.CounterpartyName,
		CounterpartyRoute: resp.RoutingNumber,
		CounterpartyAcct:  resp.AccountNumber,
		Memo:              resp.StatementDescriptor,
		CreatedAt:         resp.Created,
	}, nil
}

func (a *Adapter) ListTransfers(ctx context.Context, accountID ids.BankAccountID, limit int) ([]banking.Transfer, error) {
	if a.vmap == nil {
		return nil, nil
	}
	entries, err := a.vmap.ListByCapability(ctx, "banking_transfer", "increase")
	if err != nil {
		return nil, err
	}
	out := make([]banking.Transfer, 0, len(entries))
	for _, e := range entries {
		if meta, _ := e.Metadata["account_id"].(string); meta != string(accountID) {
			continue
		}
		tr, err := a.GetTransfer(ctx, ids.TransferID(e.BrexitID))
		if err != nil {
			continue
		}
		out = append(out, *tr)
		if limit > 0 && len(out) >= limit {
			break
		}
	}
	return out, nil
}

func (a *Adapter) do(ctx context.Context, method, path string, body any, out any) error {
	var reader io.Reader
	if body != nil {
		buf, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reader = bytes.NewReader(buf)
	}
	req, err := http.NewRequestWithContext(ctx, method, a.baseURL+path, reader)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+a.apiKey)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := a.http.Do(req)
	if err != nil {
		return fmt.Errorf("increase: %s %s: %w", method, path, err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 400 {
		return fmt.Errorf("increase: http %d %s: %s", resp.StatusCode, path, string(raw))
	}
	if out == nil || len(raw) == 0 {
		return nil
	}
	return json.Unmarshal(raw, out)
}
