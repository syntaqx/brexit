// Package lithic implements the cards.Issuer port against the Lithic
// card-issuing API. The same code targets both sandbox
// (https://sandbox.lithic.com/v1) and production
// (https://api.lithic.com/v1); only the base URL and API key differ.
//
// Brexit-specific state - the FundingAccountID and Brexit-side card ID
// - is stashed in Lithic's per-card `metadata` map so we don't need a
// secondary mapping table. ExternalID is the Lithic card token; ID is
// the Brexit card ID we mint at creation time. Retrieval by either is a
// single API call.
//
// This adapter is intentionally minimal - it covers the surface that
// the auth hot path and the customer card UI need. PAN reveal endpoints
// are out of scope for now; for production those require additional PCI
// handling that is documented in noop_strategy.md.
package lithic

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/syntaqx/brexit/internal/platform/ids"
	"github.com/syntaqx/brexit/internal/platform/money"
	"github.com/syntaqx/brexit/internal/ports/cards"
)

// Adapter is the Lithic-backed cards.Issuer implementation.
type Adapter struct {
	baseURL string
	apiKey  string
	http    *http.Client
}

var _ cards.Issuer = (*Adapter)(nil)

// NewSandbox returns an adapter pointed at the Lithic sandbox.
func NewSandbox(apiKey string) *Adapter {
	return &Adapter{
		baseURL: "https://sandbox.lithic.com/v1",
		apiKey:  apiKey,
		http:    &http.Client{Timeout: 10 * time.Second},
	}
}

// NewProduction returns an adapter pointed at Lithic production.
func NewProduction(apiKey string) *Adapter {
	return &Adapter{
		baseURL: "https://api.lithic.com/v1",
		apiKey:  apiKey,
		http:    &http.Client{Timeout: 10 * time.Second},
	}
}

// ---- wire types ----

type lithicCard struct {
	Token      string            `json:"token"`
	State      string            `json:"state"`
	Type       string            `json:"type"`
	LastFour   string            `json:"last_four"`
	Memo       string            `json:"memo"`
	SpendLimit int64             `json:"spend_limit"`
	Created    time.Time         `json:"created"`
	Metadata   map[string]string `json:"metadata"`
}

type lithicError struct {
	Status  int    `json:"-"`
	Message string `json:"message"`
}

func (e *lithicError) Error() string {
	return fmt.Sprintf("lithic: http %d: %s", e.Status, e.Message)
}

// ---- Issuer impl ----

func (a *Adapter) CreateCard(ctx context.Context, req cards.CreateCardRequest) (*cards.Card, error) {
	cardID := ids.NewCardID()
	body := map[string]any{
		"type":        strings.ToUpper(string(req.Type)),
		"state":       "OPEN",
		"spend_limit": req.Limit.Minor(),
		"memo":        req.Nickname,
		"metadata": map[string]string{
			"brexit_card_id":        string(cardID),
			"brexit_cardholder_id":  string(req.CardholderID),
			"brexit_legal_entity":   string(req.LegalEntityID),
			"brexit_funding_acct":   string(req.FundingAccountID),
			"brexit_limit_currency": string(req.Limit.Currency()),
		},
	}
	var resp lithicCard
	if err := a.do(ctx, http.MethodPost, "/cards", body, &resp); err != nil {
		return nil, err
	}
	return cardFromLithic(&resp, cardID, req.FundingAccountID, req.Limit.Currency()), nil
}

func (a *Adapter) GetCard(ctx context.Context, id ids.CardID) (*cards.Card, error) {
	// Lithic doesn't index by Brexit ID; list with metadata filter.
	// Sandbox-friendly fallback: list all and filter - bounded by our
	// card count which is small in the prototype.
	cs, err := a.listAll(ctx)
	if err != nil {
		return nil, err
	}
	for i := range cs {
		if cs[i].Metadata["brexit_card_id"] == string(id) {
			return a.toCard(&cs[i]), nil
		}
	}
	return nil, cardNotFound()
}

func (a *Adapter) GetCardByExternalID(ctx context.Context, externalID string) (*cards.Card, error) {
	var resp lithicCard
	if err := a.do(ctx, http.MethodGet, "/cards/"+externalID, nil, &resp); err != nil {
		return nil, err
	}
	return a.toCard(&resp), nil
}

func (a *Adapter) ListCards(ctx context.Context, entityID ids.LegalEntityID, status *cards.CardStatus) ([]cards.Card, error) {
	all, err := a.listAll(ctx)
	if err != nil {
		return nil, err
	}
	out := []cards.Card{}
	for i := range all {
		if all[i].Metadata["brexit_legal_entity"] != string(entityID) {
			continue
		}
		c := a.toCard(&all[i])
		if status != nil && c.Status != *status {
			continue
		}
		out = append(out, *c)
	}
	return out, nil
}

func (a *Adapter) UpdateCard(ctx context.Context, id ids.CardID, req cards.UpdateCardRequest) (*cards.Card, error) {
	cur, err := a.GetCard(ctx, id)
	if err != nil {
		return nil, err
	}
	patch := map[string]any{}
	if req.Status != nil {
		patch["state"] = lithicState(*req.Status)
	}
	if req.Limit != nil {
		patch["spend_limit"] = req.Limit.Minor()
	}
	if req.Nickname != nil {
		patch["memo"] = *req.Nickname
	}
	if len(patch) == 0 {
		return cur, nil
	}
	var resp lithicCard
	if err := a.do(ctx, http.MethodPatch, "/cards/"+cur.ExternalID, patch, &resp); err != nil {
		return nil, err
	}
	return a.toCard(&resp), nil
}

func (a *Adapter) Terminate(ctx context.Context, id ids.CardID, reason string) error {
	cur, err := a.GetCard(ctx, id)
	if err != nil {
		return err
	}
	patch := map[string]any{"state": "CLOSED"}
	return a.do(ctx, http.MethodPatch, "/cards/"+cur.ExternalID, patch, nil)
}

// ---- helpers ----

func (a *Adapter) listAll(ctx context.Context) ([]lithicCard, error) {
	var page struct {
		Data []lithicCard `json:"data"`
	}
	if err := a.do(ctx, http.MethodGet, "/cards?page_size=100", nil, &page); err != nil {
		return nil, err
	}
	return page.Data, nil
}

func (a *Adapter) toCard(lc *lithicCard) *cards.Card {
	cardID := ids.CardID(lc.Metadata["brexit_card_id"])
	if cardID == "" {
		// Card created outside Brexit; mint a synthetic one.
		cardID = ids.NewCardID()
	}
	currency := money.Currency(lc.Metadata["brexit_limit_currency"])
	if currency == "" {
		currency = "USD"
	}
	return cardFromLithic(lc, cardID, ids.AccountID(lc.Metadata["brexit_funding_acct"]), currency)
}

func cardFromLithic(lc *lithicCard, cardID ids.CardID, funding ids.AccountID, currency money.Currency) *cards.Card {
	return &cards.Card{
		ID:               cardID,
		ExternalID:       lc.Token,
		CardholderID:     ids.UserID(lc.Metadata["brexit_cardholder_id"]),
		LegalEntityID:    ids.LegalEntityID(lc.Metadata["brexit_legal_entity"]),
		FundingAccountID: funding,
		Type:             cardTypeFromLithic(lc.Type),
		Status:           statusFromLithic(lc.State),
		Last4:            lc.LastFour,
		Brand:            "visa", // Lithic primarily issues Visa in the prototype scope
		LimitMinor:       lc.SpendLimit,
		LimitCurrency:    currency,
		Nickname:         lc.Memo,
		CreatedAt:        lc.Created,
	}
}

func cardTypeFromLithic(t string) cards.CardType {
	if strings.EqualFold(t, "PHYSICAL") {
		return cards.CardTypePhysical
	}
	return cards.CardTypeVirtual
}

func statusFromLithic(s string) cards.CardStatus {
	switch strings.ToUpper(s) {
	case "OPEN":
		return cards.CardStatusActive
	case "PAUSED":
		return cards.CardStatusFrozen
	case "CLOSED":
		return cards.CardStatusTerminated
	}
	return cards.CardStatusFrozen
}

func lithicState(s cards.CardStatus) string {
	switch s {
	case cards.CardStatusActive:
		return "OPEN"
	case cards.CardStatusFrozen:
		return "PAUSED"
	case cards.CardStatusTerminated:
		return "CLOSED"
	}
	return "PAUSED"
}

func cardNotFound() error { return errors.New("lithic: card not found") }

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
	req.Header.Set("Authorization", a.apiKey)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := a.http.Do(req)
	if err != nil {
		return fmt.Errorf("lithic: %s %s: %w", method, path, err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 400 {
		return &lithicError{Status: resp.StatusCode, Message: string(raw)}
	}
	if out == nil || len(raw) == 0 {
		return nil
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return fmt.Errorf("lithic: decode %s %s: %w", method, path, err)
	}
	return nil
}
