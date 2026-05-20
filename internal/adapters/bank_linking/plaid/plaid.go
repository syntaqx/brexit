// Package plaid implements the bank_linking.Linker port against the
// Plaid API. The same code targets sandbox
// (https://sandbox.plaid.com) and production
// (https://production.plaid.com); only base URL + secret differ.
//
// Plaid's auth model is "client_id + secret" pairs sent in the body of
// every call. Brexit's mapping between Plaid item/access_token and our
// BankLinkID would normally live in a `plaid_links` table; this stub
// implementation covers the endpoints' shape but leaves persistent ID
// mapping to a follow-up (the local adapter handles all in-prototype
// linking traffic today).
package plaid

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
	"github.com/syntaqx/brexit/internal/ports/bank_linking"
)

type Adapter struct {
	baseURL  string
	clientID string
	secret   string
	http     *http.Client
	vmap     *vendormap.Store
}

var _ bank_linking.Linker = (*Adapter)(nil)

func NewSandbox(clientID, secret string, vmap *vendormap.Store) *Adapter {
	return &Adapter{baseURL: "https://sandbox.plaid.com", clientID: clientID, secret: secret, http: &http.Client{Timeout: 10 * time.Second}, vmap: vmap}
}

func NewProduction(clientID, secret string, vmap *vendormap.Store) *Adapter {
	return &Adapter{baseURL: "https://production.plaid.com", clientID: clientID, secret: secret, http: &http.Client{Timeout: 10 * time.Second}, vmap: vmap}
}

type plaidLinkTokenResponse struct {
	LinkToken  string    `json:"link_token"`
	Expiration time.Time `json:"expiration"`
}

func (a *Adapter) CreateLinkToken(ctx context.Context, req bank_linking.CreateLinkTokenRequest) (*bank_linking.LinkToken, error) {
	body := map[string]any{
		"client_id":     a.clientID,
		"secret":        a.secret,
		"client_name":   "Brexit",
		"language":      "en",
		"country_codes": []string{"US"},
		"user":          map[string]any{"client_user_id": string(req.CustomerID)},
		"products":      []string{"transactions", "auth"},
		"webhook":       req.WebhookURL,
	}
	var resp plaidLinkTokenResponse
	if err := a.do(ctx, "/link/token/create", body, &resp); err != nil {
		return nil, err
	}
	return &bank_linking.LinkToken{Token: resp.LinkToken, ExpiresAt: resp.Expiration}, nil
}

type plaidExchangeResponse struct {
	AccessToken string `json:"access_token"`
	ItemID      string `json:"item_id"`
}

type plaidAccountsResponse struct {
	Accounts []struct {
		AccountID string `json:"account_id"`
		Name      string `json:"name"`
		Mask      string `json:"mask"`
		Subtype   string `json:"subtype"`
		Balances  struct {
			Available float64 `json:"available"`
			Current   float64 `json:"current"`
			Currency  string  `json:"iso_currency_code"`
		} `json:"balances"`
	} `json:"accounts"`
	Item struct {
		InstitutionID string `json:"institution_id"`
	} `json:"item"`
}

func (a *Adapter) ExchangePublicToken(ctx context.Context, req bank_linking.ExchangePublicTokenRequest) ([]bank_linking.LinkedAccount, error) {
	body := map[string]any{
		"client_id":    a.clientID,
		"secret":       a.secret,
		"public_token": req.PublicToken,
	}
	var ex plaidExchangeResponse
	if err := a.do(ctx, "/item/public_token/exchange", body, &ex); err != nil {
		return nil, err
	}
	var accs plaidAccountsResponse
	if err := a.do(ctx, "/accounts/get", map[string]any{
		"client_id":    a.clientID,
		"secret":       a.secret,
		"access_token": ex.AccessToken,
	}, &accs); err != nil {
		return nil, err
	}
	out := make([]bank_linking.LinkedAccount, 0, len(accs.Accounts))
	for _, ac := range accs.Accounts {
		cur := money.Currency(ac.Balances.Currency)
		if cur == "" {
			cur = "USD"
		}
		linkID := ids.NewBankLinkID()
		if a.vmap != nil {
			_ = a.vmap.Put(ctx, vendormap.Entry{
				Capability: "bank_linking", Vendor: "plaid",
				BrexitID: string(linkID), VendorID: ac.AccountID,
				Metadata: map[string]any{
					"access_token": ex.AccessToken,
					"item_id":      ex.ItemID,
					"customer_id":  string(req.CustomerID),
					"institution":  accs.Item.InstitutionID,
					"name":         ac.Name,
					"subtype":      ac.Subtype,
					"mask":         ac.Mask,
					"currency":     string(cur),
				},
			})
		}
		out = append(out, bank_linking.LinkedAccount{
			ID:               linkID,
			ExternalID:       ac.AccountID,
			CustomerID:       req.CustomerID,
			InstitutionName:  accs.Item.InstitutionID,
			AccountName:      ac.Name,
			AccountType:      ac.Subtype,
			Mask:             ac.Mask,
			Currency:         cur,
			BalanceAvailable: money.New(int64(ac.Balances.Available*100), cur),
			BalanceCurrent:   money.New(int64(ac.Balances.Current*100), cur),
			LinkedAt:         time.Now().UTC(),
		})
	}
	return out, nil
}

// accessTokenFor reads the Plaid access_token associated with a Brexit
// BankLinkID from the vendor_id_map metadata column.
func (a *Adapter) accessTokenFor(ctx context.Context, id ids.BankLinkID) (accessToken, accountID string, customerID ids.CustomerID, meta map[string]any, err error) {
	if a.vmap == nil {
		return "", "", "", nil, fmt.Errorf("plaid: vendor id map not configured")
	}
	e, err := a.vmap.Lookup(ctx, "bank_linking", "plaid", string(id))
	if err != nil {
		if errors.Is(err, vendormap.ErrNotFound) {
			return "", "", "", nil, bank_linking.ErrNotFound
		}
		return "", "", "", nil, err
	}
	token, _ := e.Metadata["access_token"].(string)
	if token == "" {
		return "", "", "", nil, fmt.Errorf("plaid: missing access_token for %s", id)
	}
	cust, _ := e.Metadata["customer_id"].(string)
	return token, e.VendorID, ids.CustomerID(cust), e.Metadata, nil
}

func (a *Adapter) GetLink(ctx context.Context, id ids.BankLinkID) (*bank_linking.LinkedAccount, error) {
	token, vendorAccountID, customerID, meta, err := a.accessTokenFor(ctx, id)
	if err != nil {
		return nil, err
	}
	var accs plaidAccountsResponse
	if err := a.do(ctx, "/accounts/get", map[string]any{
		"client_id": a.clientID, "secret": a.secret, "access_token": token,
	}, &accs); err != nil {
		return nil, err
	}
	for _, ac := range accs.Accounts {
		if ac.AccountID != vendorAccountID {
			continue
		}
		cur := money.Currency(ac.Balances.Currency)
		if cur == "" {
			cur = "USD"
		}
		inst, _ := meta["institution"].(string)
		return &bank_linking.LinkedAccount{
			ID:               id,
			ExternalID:       ac.AccountID,
			CustomerID:       customerID,
			InstitutionName:  inst,
			AccountName:      ac.Name,
			AccountType:      ac.Subtype,
			Mask:             ac.Mask,
			Currency:         cur,
			BalanceAvailable: money.New(int64(ac.Balances.Available*100), cur),
			BalanceCurrent:   money.New(int64(ac.Balances.Current*100), cur),
		}, nil
	}
	return nil, bank_linking.ErrNotFound
}

func (a *Adapter) ListLinks(ctx context.Context, customerID ids.CustomerID) ([]bank_linking.LinkedAccount, error) {
	if a.vmap == nil {
		return nil, nil
	}
	entries, err := a.vmap.ListByCapability(ctx, "bank_linking", "plaid")
	if err != nil {
		return nil, err
	}
	out := make([]bank_linking.LinkedAccount, 0, len(entries))
	for _, e := range entries {
		if c, _ := e.Metadata["customer_id"].(string); c != string(customerID) {
			continue
		}
		link, err := a.GetLink(ctx, ids.BankLinkID(e.BrexitID))
		if err != nil {
			continue
		}
		out = append(out, *link)
	}
	return out, nil
}

func (a *Adapter) RefreshBalance(ctx context.Context, id ids.BankLinkID) (*bank_linking.LinkedAccount, error) {
	return a.GetLink(ctx, id)
}

type plaidTransaction struct {
	TransactionID string   `json:"transaction_id"`
	AccountID     string   `json:"account_id"`
	Date          string   `json:"date"`
	Amount        float64  `json:"amount"`
	Currency      string   `json:"iso_currency_code"`
	Name          string   `json:"name"`
	MerchantName  string   `json:"merchant_name"`
	Category      []string `json:"category"`
	Pending       bool     `json:"pending"`
}

func (a *Adapter) ListTransactions(ctx context.Context, req bank_linking.ListTransactionsRequest) ([]bank_linking.Transaction, error) {
	token, vendorAccountID, _, _, err := a.accessTokenFor(ctx, req.LinkID)
	if err != nil {
		return nil, err
	}
	from := req.From
	if from.IsZero() {
		from = time.Now().AddDate(0, 0, -30)
	}
	to := req.To
	if to.IsZero() {
		to = time.Now()
	}
	body := map[string]any{
		"client_id":    a.clientID,
		"secret":       a.secret,
		"access_token": token,
		"start_date":   from.Format("2006-01-02"),
		"end_date":     to.Format("2006-01-02"),
		"options":      map[string]any{"account_ids": []string{vendorAccountID}, "count": req.Limit},
	}
	var resp struct {
		Transactions []plaidTransaction `json:"transactions"`
	}
	if err := a.do(ctx, "/transactions/get", body, &resp); err != nil {
		return nil, err
	}
	out := make([]bank_linking.Transaction, 0, len(resp.Transactions))
	for _, t := range resp.Transactions {
		cur := money.Currency(t.Currency)
		if cur == "" {
			cur = "USD"
		}
		occurred, _ := time.Parse("2006-01-02", t.Date)
		cat := ""
		if len(t.Category) > 0 {
			cat = t.Category[0]
		}
		out = append(out, bank_linking.Transaction{
			ExternalID:   t.TransactionID,
			LinkID:       req.LinkID,
			OccurredAt:   occurred,
			Amount:       money.New(int64(t.Amount*100), cur),
			Description:  t.Name,
			MerchantName: t.MerchantName,
			Category:     cat,
			Pending:      t.Pending,
		})
	}
	return out, nil
}

func (a *Adapter) Unlink(ctx context.Context, id ids.BankLinkID) error {
	token, _, _, _, err := a.accessTokenFor(ctx, id)
	if err != nil {
		return err
	}
	return a.do(ctx, "/item/remove", map[string]any{
		"client_id": a.clientID, "secret": a.secret, "access_token": token,
	}, nil)
}

func (a *Adapter) do(ctx context.Context, path string, body any, out any) error {
	buf, err := json.Marshal(body)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, a.baseURL+path, bytes.NewReader(buf))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	resp, err := a.http.Do(req)
	if err != nil {
		return fmt.Errorf("plaid: %s: %w", path, err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 400 {
		return fmt.Errorf("plaid: http %d %s: %s", resp.StatusCode, path, string(raw))
	}
	if out == nil || len(raw) == 0 {
		return nil
	}
	return json.Unmarshal(raw, out)
}
