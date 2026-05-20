package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/syntaqx/brexit/internal/platform/ids"
	"github.com/syntaqx/brexit/internal/ports/cards"
)

// The admin endpoints in this file are intended for local development and
// CI demos. They drive the real production code path - auth_engine via
// the webhooks process - but with a synthetic payload originated by the
// API. In production the inbound webhook arrives from Lithic; here we
// originate it ourselves to keep the playground self-contained.

type simulateAuthInput struct {
	ID   string `path:"id" doc:"Brexit card ID (crd_…) whose external token to send."`
	Body struct {
		AmountMinor int64  `json:"amount_minor" minimum:"1" doc:"Auth amount in minor units."`
		Currency    string `json:"currency,omitempty" doc:"ISO 4217. Defaults to the card's limit currency."`
		ExternalRef string `json:"external_ref,omitempty" doc:"Vendor auth token; defaults to a generated one."`
		Merchant    struct {
			Name    string `json:"name,omitempty"`
			MCC     string `json:"mcc,omitempty"`
			Country string `json:"country,omitempty"`
		} `json:"merchant,omitempty"`
	}
}

type simulateAuthOutput struct {
	Body struct {
		Result        string `json:"result"`
		DeclineReason string `json:"decline_reason,omitempty"`
		HoldID        string `json:"hold_id,omitempty"`
		LatencyMicros int64  `json:"latency_micros"`
		FraudScore    int    `json:"fraud_score,omitempty"`
		PolicyMatch   string `json:"policy_match,omitempty"`
		Idempotent    bool   `json:"idempotent,omitempty"`
	}
}

func registerAdmin(api huma.API, d Deps) {
	huma.Register(api, huma.Operation{
		OperationID: "simulateCardAuth",
		Method:      http.MethodPost,
		Path:        "/v1/admin/local/cards/{id}/simulate-auth",
		Summary:     "Simulate a card authorization (local dev only)",
		Description: "Resolves the card's external token, POSTs a Lithic-shaped " +
			"authorization payload to the webhooks process, and returns the decision. " +
			"Exercises the full hot path: webhooks → auth_engine → ledger hold.",
		Tags: []string{"admin"},
	}, func(ctx context.Context, in *simulateAuthInput) (*simulateAuthOutput, error) {
		if d.WebhooksURL == "" {
			return nil, huma.Error500InternalServerError("admin: WebhooksURL not configured")
		}
		issuer := d.Router.CardIssuer(ctx, nil)
		card, err := issuer.GetCard(ctx, ids.CardID(in.ID))
		if err != nil {
			if errors.Is(err, cards.ErrNotFound) {
				return nil, huma.Error404NotFound("card not found")
			}
			return nil, huma.Error500InternalServerError(err.Error())
		}

		currency := in.Body.Currency
		if currency == "" {
			currency = string(card.LimitCurrency)
		}
		externalRef := in.Body.ExternalRef
		if externalRef == "" {
			externalRef = "sim_" + time.Now().UTC().Format("20060102T150405.000000000")
		}

		payload := map[string]any{
			"card_token":   card.ExternalID,
			"amount":       in.Body.AmountMinor,
			"currency":     currency,
			"external_ref": externalRef,
			"merchant": map[string]string{
				"name":    in.Body.Merchant.Name,
				"mcc":     in.Body.Merchant.MCC,
				"country": in.Body.Merchant.Country,
			},
		}
		buf, _ := json.Marshal(payload)

		// Build the request with the inbound context so cancellations
		// propagate, and a tight client timeout - production hot-path
		// budgets are even tighter, but 3s is generous for local CI.
		req, err := http.NewRequestWithContext(ctx, http.MethodPost,
			d.WebhooksURL+"/v1/webhooks/lithic/authorization", bytes.NewReader(buf))
		if err != nil {
			return nil, huma.Error500InternalServerError(err.Error())
		}
		req.Header.Set("Content-Type", "application/json")

		client := &http.Client{Timeout: 3 * time.Second}
		resp, err := client.Do(req)
		if err != nil {
			return nil, huma.Error502BadGateway("webhooks call failed: " + err.Error())
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		if resp.StatusCode != http.StatusOK {
			return nil, huma.Error502BadGateway(fmt.Sprintf(
				"webhooks returned %d: %s", resp.StatusCode, string(body)))
		}

		var decoded struct {
			Result        string `json:"result"`
			DeclineReason string `json:"decline_reason"`
			HoldID        string `json:"hold_id"`
			LatencyMicros int64  `json:"latency_micros"`
			FraudScore    int    `json:"fraud_score"`
			PolicyMatch   string `json:"policy_match"`
			Idempotent    bool   `json:"idempotent"`
		}
		if err := json.Unmarshal(body, &decoded); err != nil {
			return nil, huma.Error502BadGateway("malformed webhook response: " + err.Error())
		}
		out := &simulateAuthOutput{}
		out.Body.Result = decoded.Result
		out.Body.DeclineReason = decoded.DeclineReason
		out.Body.HoldID = decoded.HoldID
		out.Body.LatencyMicros = decoded.LatencyMicros
		out.Body.FraudScore = decoded.FraudScore
		out.Body.PolicyMatch = decoded.PolicyMatch
		out.Body.Idempotent = decoded.Idempotent
		return out, nil
	})

	// Generic mock-event injector. Operator-only. Lets Sudo's
	// /ops/mocks page POST any vendor-shaped payload to any webhook
	// route on the webhooks binary, exercising the full event
	// pipeline. The route is restricted to /v1/webhooks/... so a
	// caller cannot use this to hit arbitrary outbound URLs.
	huma.Register(api, huma.Operation{
		OperationID: "injectMockEvent",
		Method:      http.MethodPost,
		Path:        "/v1/admin/local/inject-event",
		Summary:     "Inject a vendor-shaped event into the webhooks pipeline (operator-only)",
		Description: "Operator-only. Forwards `payload` to the named webhook route on the webhooks binary. Use this to drive demos that exercise the post-webhook code path without touching the vendor sandbox.",
		Tags:        []string{"admin"},
	}, func(ctx context.Context, in *injectEventInput) (*injectEventOutput, error) {
		if _, err := requireOperator(ctx, ""); err != nil {
			return nil, err
		}
		if d.WebhooksURL == "" {
			return nil, huma.Error500InternalServerError("admin: WebhooksURL not configured")
		}
		route := in.Body.Route
		if !startsWithAny(route, "/v1/webhooks/") {
			return nil, huma.Error400BadRequest("route must be under /v1/webhooks/")
		}
		buf, err := json.Marshal(in.Body.Payload)
		if err != nil {
			return nil, huma.Error400BadRequest("payload: " + err.Error())
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost,
			d.WebhooksURL+route, bytes.NewReader(buf))
		if err != nil {
			return nil, huma.Error500InternalServerError(err.Error())
		}
		req.Header.Set("Content-Type", "application/json")
		client := &http.Client{Timeout: 5 * time.Second}
		resp, err := client.Do(req)
		if err != nil {
			return nil, huma.Error502BadGateway("webhooks call failed: " + err.Error())
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		out := &injectEventOutput{}
		out.Body.Status = resp.StatusCode
		out.Body.Response = string(body)
		return out, nil
	})
}

type injectEventInput struct {
	Body struct {
		Route   string         `json:"route" doc:"Path on the webhooks binary, e.g. /v1/webhooks/plaid/transactions"`
		Payload map[string]any `json:"payload" doc:"Arbitrary JSON forwarded verbatim."`
	}
}

type injectEventOutput struct {
	Body struct {
		Status   int    `json:"status"`
		Response string `json:"response"`
	}
}

func startsWithAny(s string, prefixes ...string) bool {
	for _, p := range prefixes {
		if len(s) >= len(p) && s[:len(p)] == p {
			return true
		}
	}
	return false
}
