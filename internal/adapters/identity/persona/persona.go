// Package persona implements identity.IndividualVerifier against the
// Persona API (sandbox and production). Persona issues an Inquiry
// resource; Brexit consumes its terminal status via the
// `inquiry.completed` webhook. This adapter covers Start (creating an
// inquiry on demand) and Get (reading current state); webhook ingestion
// lives in cmd/webhooks and reuses the same wire types.
package persona

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/syntaqx/brexit/internal/platform/ids"
	"github.com/syntaqx/brexit/internal/platform/vendormap"
	"github.com/syntaqx/brexit/internal/ports/identity"
)

type Adapter struct {
	baseURL string
	apiKey  string
	http    *http.Client
	vmap    *vendormap.Store
}

var _ identity.IndividualVerifier = (*Adapter)(nil)

func NewSandbox(apiKey string, vmap *vendormap.Store) *Adapter {
	return &Adapter{baseURL: "https://withpersona.com/api/v1", apiKey: apiKey, http: &http.Client{Timeout: 10 * time.Second}, vmap: vmap}
}

func NewProduction(apiKey string, vmap *vendormap.Store) *Adapter {
	return &Adapter{baseURL: "https://withpersona.com/api/v1", apiKey: apiKey, http: &http.Client{Timeout: 10 * time.Second}, vmap: vmap}
}

type personaInquiry struct {
	Data struct {
		ID         string `json:"id"`
		Attributes struct {
			Status        string     `json:"status"`
			ReferenceID   string     `json:"reference-id"`
			DeclineReason string     `json:"decline-reason"`
			CompletedAt   *time.Time `json:"completed-at"`
			CreatedAt     time.Time  `json:"created-at"`
		} `json:"attributes"`
	} `json:"data"`
}

func (a *Adapter) Start(ctx context.Context, req identity.StartIndividualRequest) (*identity.IndividualInquiry, error) {
	body := map[string]any{
		"data": map[string]any{
			"attributes": map[string]any{
				"inquiry-template-id": "itmpl_default",
				"reference-id":        string(req.UserID),
				"name-first":          req.FirstName,
				"name-last":           req.LastName,
				"email-address":       req.Email,
				"birthdate":           req.DateOfBirth,
				"country-code":        req.Country,
			},
		},
	}
	var resp personaInquiry
	if err := a.do(ctx, http.MethodPost, "/inquiries", body, &resp); err != nil {
		return nil, err
	}
	inq := inquiryFromPersona(&resp, req.UserID)
	if a.vmap != nil && inq.ExternalID != "" {
		_ = a.vmap.Put(ctx, vendormap.Entry{
			Capability: "identity.individual",
			Vendor:     "persona",
			BrexitID:   string(inq.ID),
			VendorID:   inq.ExternalID,
			Metadata: map[string]any{
				"user_id":    string(req.UserID),
				"reference":  resp.Data.Attributes.ReferenceID,
				"status":     resp.Data.Attributes.Status,
				"created_at": resp.Data.Attributes.CreatedAt,
			},
		})
	}
	return inq, nil
}

func (a *Adapter) Get(ctx context.Context, id ids.KYCInquiryID) (*identity.IndividualInquiry, error) {
	// Resolve the Brexit ID to the Persona inquiry ID via vendormap when
	// available; fall back to using the supplied id directly so callers
	// passing through external IDs continue to work.
	path := "/inquiries/" + string(id)
	if a.vmap != nil {
		if vid, err := a.vmap.VendorIDFor(ctx, "identity.individual", "persona", string(id)); err == nil && vid != "" {
			path = "/inquiries/" + vid
		}
	}
	var resp personaInquiry
	if err := a.do(ctx, http.MethodGet, path, nil, &resp); err != nil {
		return nil, err
	}
	return inquiryFromPersona(&resp, ids.UserID(resp.Data.Attributes.ReferenceID)), nil
}

func inquiryFromPersona(p *personaInquiry, userID ids.UserID) *identity.IndividualInquiry {
	return &identity.IndividualInquiry{
		ID:          ids.NewKYCInquiryID(),
		ExternalID:  p.Data.ID,
		UserID:      userID,
		Result:      resultFromStatus(p.Data.Attributes.Status),
		Reason:      p.Data.Attributes.DeclineReason,
		CompletedAt: p.Data.Attributes.CompletedAt,
		CreatedAt:   p.Data.Attributes.CreatedAt,
	}
}

func resultFromStatus(s string) identity.Result {
	switch strings.ToLower(s) {
	case "approved", "completed":
		return identity.ResultApproved
	case "declined", "failed":
		return identity.ResultDeclined
	case "needs-review":
		return identity.ResultReview
	}
	return identity.ResultPending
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
	req.Header.Set("Persona-Version", "2023-01-05")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := a.http.Do(req)
	if err != nil {
		return fmt.Errorf("persona: %s %s: %w", method, path, err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 400 {
		return fmt.Errorf("persona: http %d %s: %s", resp.StatusCode, path, string(raw))
	}
	if out == nil || len(raw) == 0 {
		return nil
	}
	return json.Unmarshal(raw, out)
}
