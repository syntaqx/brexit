// Package qbo implements accounting.Sync against QuickBooks Online.
// QBO uses OAuth2 with a realm-scoped access token; the access token
// expires after ~1 hour and must be refreshed using the refresh token.
// The adapter assumes the caller (the cmd/api connection-management
// layer) has already refreshed when needed - the Connection passed in
// is treated as currently valid. The adapter returns
// accounting.ErrConnectionInvalid when QBO answers 401 so the caller
// knows to refresh and retry.
//
// Endpoint base: https://sandbox-quickbooks.api.intuit.com (sandbox)
// or https://quickbooks.api.intuit.com (production).
package qbo

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/syntaqx/brexit/internal/ports/accounting"
)

// Tier picks sandbox vs production endpoints.
type Tier string

const (
	TierSandbox    Tier = "sandbox"
	TierProduction Tier = "production"
)

type Adapter struct {
	tier Tier
	http *http.Client
	base string
}

var _ accounting.Sync = (*Adapter)(nil)

func New(tier Tier) *Adapter {
	base := "https://sandbox-quickbooks.api.intuit.com"
	if tier == TierProduction {
		base = "https://quickbooks.api.intuit.com"
	}
	return &Adapter{
		tier: tier, base: base,
		http: &http.Client{Timeout: 20 * time.Second},
	}
}

// --- Journal entries ---

type qboLine struct {
	Description string        `json:"Description,omitempty"`
	Amount      float64       `json:"Amount"`
	DetailType  string        `json:"DetailType"`
	JEDetail    qboLineDetail `json:"JournalEntryLineDetail"`
}

type qboLineDetail struct {
	PostingType string  `json:"PostingType"` // "Debit" or "Credit"
	AccountRef  qboRef  `json:"AccountRef"`
	ClassRef    *qboRef `json:"ClassRef,omitempty"`
}

type qboRef struct {
	Value string `json:"value"`
	Name  string `json:"name,omitempty"`
}

type qboJournalEntry struct {
	TxnDate     string    `json:"TxnDate,omitempty"`
	DocNumber   string    `json:"DocNumber,omitempty"`
	PrivateNote string    `json:"PrivateNote,omitempty"`
	Line        []qboLine `json:"Line"`
}

type qboJEResponse struct {
	JournalEntry struct {
		ID string `json:"Id"`
	} `json:"JournalEntry"`
	Time string `json:"time"`
}

func (a *Adapter) SyncJournalEntry(ctx context.Context, conn accounting.Connection, entry accounting.JournalEntry) (*accounting.JournalSyncResult, error) {
	if err := validateBalanced(entry); err != nil {
		return nil, err
	}
	body := qboJournalEntry{
		TxnDate:     entry.Date.Format("2006-01-02"),
		DocNumber:   entry.Reference,
		PrivateNote: entry.Memo,
	}
	for _, l := range entry.Lines {
		ref := qboRef{Value: l.AccountExternalID, Name: l.AccountName}
		if l.DebitMinor > 0 {
			body.Line = append(body.Line, qboLine{
				Description: l.Description,
				Amount:      float64(l.DebitMinor) / 100.0,
				DetailType:  "JournalEntryLineDetail",
				JEDetail:    qboLineDetail{PostingType: "Debit", AccountRef: ref, ClassRef: classRef(l.Class)},
			})
		}
		if l.CreditMinor > 0 {
			body.Line = append(body.Line, qboLine{
				Description: l.Description,
				Amount:      float64(l.CreditMinor) / 100.0,
				DetailType:  "JournalEntryLineDetail",
				JEDetail:    qboLineDetail{PostingType: "Credit", AccountRef: ref, ClassRef: classRef(l.Class)},
			})
		}
	}
	url := fmt.Sprintf("%s/v3/company/%s/journalentry?minorversion=70", a.base, conn.RealmID)
	raw, err := a.postJSON(ctx, conn, url, body)
	if err != nil {
		return nil, err
	}
	var resp qboJEResponse
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil, fmt.Errorf("qbo: decode journal: %w", err)
	}
	return &accounting.JournalSyncResult{ExternalID: resp.JournalEntry.ID, SyncedAt: time.Now().UTC()}, nil
}

func classRef(class string) *qboRef {
	if class == "" {
		return nil
	}
	return &qboRef{Value: class}
}

// --- Vendors ---

type qboVendorRequest struct {
	DisplayName      string      `json:"DisplayName"`
	CompanyName      string      `json:"CompanyName,omitempty"`
	PrimaryEmailAddr *qboEmail   `json:"PrimaryEmailAddr,omitempty"`
	PrimaryPhone     *qboPhone   `json:"PrimaryPhone,omitempty"`
	TaxIdentifier    string      `json:"TaxIdentifier,omitempty"`
	BillAddr         *qboAddress `json:"BillAddr,omitempty"`
}

type qboEmail struct {
	Address string `json:"Address"`
}

type qboPhone struct {
	FreeFormNumber string `json:"FreeFormNumber"`
}

type qboAddress struct {
	Line1                  string `json:"Line1,omitempty"`
	Line2                  string `json:"Line2,omitempty"`
	City                   string `json:"City,omitempty"`
	CountrySubDivisionCode string `json:"CountrySubDivisionCode,omitempty"`
	PostalCode             string `json:"PostalCode,omitempty"`
	Country                string `json:"Country,omitempty"`
}

type qboVendorResponse struct {
	Vendor struct {
		ID string `json:"Id"`
	} `json:"Vendor"`
}

func (a *Adapter) SyncVendor(ctx context.Context, conn accounting.Connection, v accounting.Vendor) (*accounting.VendorSyncResult, error) {
	req := qboVendorRequest{
		DisplayName:   v.DisplayName,
		CompanyName:   v.DisplayName,
		TaxIdentifier: v.TaxID,
	}
	if v.Email != "" {
		req.PrimaryEmailAddr = &qboEmail{Address: v.Email}
	}
	if v.Phone != "" {
		req.PrimaryPhone = &qboPhone{FreeFormNumber: v.Phone}
	}
	if v.Address.Line1 != "" || v.Address.City != "" {
		req.BillAddr = &qboAddress{
			Line1: v.Address.Line1, Line2: v.Address.Line2, City: v.Address.City,
			CountrySubDivisionCode: v.Address.Region, PostalCode: v.Address.PostalCode,
			Country: v.Address.Country,
		}
	}
	url := fmt.Sprintf("%s/v3/company/%s/vendor?minorversion=70", a.base, conn.RealmID)
	raw, err := a.postJSON(ctx, conn, url, req)
	if err != nil {
		return nil, err
	}
	var resp qboVendorResponse
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil, fmt.Errorf("qbo: decode vendor: %w", err)
	}
	return &accounting.VendorSyncResult{ExternalID: resp.Vendor.ID, SyncedAt: time.Now().UTC()}, nil
}

// --- Chart of accounts ---

type qboAccountListResponse struct {
	QueryResponse struct {
		Account []struct {
			ID             string `json:"Id"`
			Name           string `json:"Name"`
			AccountType    string `json:"AccountType"`
			AccountSubType string `json:"AccountSubType"`
			CurrencyRef    qboRef `json:"CurrencyRef"`
			Active         bool   `json:"Active"`
		} `json:"Account"`
	} `json:"QueryResponse"`
}

func (a *Adapter) ListAccounts(ctx context.Context, conn accounting.Connection) ([]accounting.Account, error) {
	url := fmt.Sprintf("%s/v3/company/%s/query?query=%s&minorversion=70",
		a.base, conn.RealmID, "SELECT%20%2A%20FROM%20Account")
	raw, err := a.get(ctx, conn, url)
	if err != nil {
		return nil, err
	}
	var resp qboAccountListResponse
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil, fmt.Errorf("qbo: decode accounts: %w", err)
	}
	out := make([]accounting.Account, 0, len(resp.QueryResponse.Account))
	for _, a := range resp.QueryResponse.Account {
		out = append(out, accounting.Account{
			ExternalID: a.ID, Name: a.Name, AccountType: a.AccountType,
			SubType: a.AccountSubType, Currency: a.CurrencyRef.Value, Active: a.Active,
		})
	}
	return out, nil
}

func (a *Adapter) Ping(ctx context.Context, conn accounting.Connection) error {
	url := fmt.Sprintf("%s/v3/company/%s/companyinfo/%s?minorversion=70", a.base, conn.RealmID, conn.RealmID)
	_, err := a.get(ctx, conn, url)
	return err
}

// --- HTTP plumbing ---

func (a *Adapter) postJSON(ctx context.Context, conn accounting.Connection, url string, body any) ([]byte, error) {
	buf, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(buf))
	if err != nil {
		return nil, err
	}
	a.applyHeaders(req, conn)
	req.Header.Set("Content-Type", "application/json")
	return a.do(req)
}

func (a *Adapter) get(ctx context.Context, conn accounting.Connection, url string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	a.applyHeaders(req, conn)
	return a.do(req)
}

func (a *Adapter) applyHeaders(req *http.Request, conn accounting.Connection) {
	req.Header.Set("Authorization", "Bearer "+conn.AccessToken)
	req.Header.Set("Accept", "application/json")
}

func (a *Adapter) do(req *http.Request) ([]byte, error) {
	resp, err := a.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("qbo: http: %w", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode == http.StatusUnauthorized {
		return nil, fmt.Errorf("%w: qbo http 401: %s", accounting.ErrConnectionInvalid, string(raw))
	}
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("qbo: http %d: %s", resp.StatusCode, string(raw))
	}
	return raw, nil
}

func validateBalanced(e accounting.JournalEntry) error {
	if len(e.Lines) < 2 {
		return accounting.ErrUnbalanced
	}
	var debits, credits int64
	for _, l := range e.Lines {
		debits += l.DebitMinor
		credits += l.CreditMinor
	}
	if debits != credits {
		return accounting.ErrUnbalanced
	}
	return nil
}
