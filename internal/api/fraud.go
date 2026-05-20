package httpapi

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/syntaqx/brexit/internal/domain/audit"
	"github.com/syntaqx/brexit/internal/domain/authdecisions"
	"github.com/syntaqx/brexit/internal/platform/ids"
)

// Fraud queue: operator-only views over auth_decisions. Sudo's
// /ops/fraud reads from here; the cards UI reads per-card via the
// same store with a card_id filter.

type authDecisionDTO struct {
	ID              int64      `json:"id"`
	DecidedAt       time.Time  `json:"decided_at"`
	CardID          string     `json:"card_id,omitempty"`
	CardExternalID  string     `json:"card_external_id"`
	CardholderID    string     `json:"cardholder_id,omitempty"`
	LegalEntityID   string     `json:"legal_entity_id,omitempty"`
	CustomerID      string     `json:"customer_id,omitempty"`
	AmountMinor     int64      `json:"amount_minor"`
	Currency        string     `json:"currency"`
	MerchantName    string     `json:"merchant_name,omitempty"`
	MerchantMCC     string     `json:"merchant_mcc,omitempty"`
	MerchantCountry string     `json:"merchant_country,omitempty"`
	Decision        string     `json:"decision"`
	DeclineReason   string     `json:"decline_reason,omitempty"`
	PolicyMatch     string     `json:"policy_match,omitempty"`
	FraudScore      int        `json:"fraud_score,omitempty"`
	HoldID          string     `json:"hold_id,omitempty"`
	LatencyMicros   int64      `json:"latency_micros"`
	ExternalRef     string     `json:"external_ref,omitempty"`
	Idempotent      bool       `json:"idempotent,omitempty"`
	ReviewState     string     `json:"review_state,omitempty"`
	ReviewedBy      string     `json:"reviewed_by,omitempty"`
	ReviewedAt      *time.Time `json:"reviewed_at,omitempty"`
}

func toDecisionDTO(d authdecisions.Decision) authDecisionDTO {
	return authDecisionDTO{
		ID: d.ID, DecidedAt: d.DecidedAt, CardID: string(d.CardID),
		CardExternalID: d.CardExternalID, CardholderID: string(d.CardholderID),
		LegalEntityID: string(d.LegalEntityID), CustomerID: string(d.CustomerID),
		AmountMinor: d.AmountMinor, Currency: d.Currency,
		MerchantName: d.MerchantName, MerchantMCC: d.MerchantMCC,
		MerchantCountry: d.MerchantCountry, Decision: d.Decision,
		DeclineReason: d.DeclineReason, PolicyMatch: d.PolicyMatch,
		FraudScore: d.FraudScore, HoldID: string(d.HoldID),
		LatencyMicros: d.LatencyUS, ExternalRef: d.ExternalRef,
		Idempotent: d.Idempotent, ReviewState: d.ReviewState,
		ReviewedBy: string(d.ReviewedBy), ReviewedAt: d.ReviewedAt,
	}
}

type listAuthDecisionsInput struct {
	Decision   string `query:"decision" enum:",approve,decline"`
	MinScore   int    `query:"min_score" minimum:"0" maximum:"100"`
	CustomerID string `query:"customer_id"`
	CardID     string `query:"card_id"`
	Untriaged  bool   `query:"untriaged" doc:"Only declines without a review_state."`
	Since      string `query:"since" doc:"RFC 3339 timestamp."`
	Limit      int    `query:"limit" minimum:"1" maximum:"500"`
}

type listAuthDecisionsOutput struct {
	Body struct {
		Decisions []authDecisionDTO `json:"decisions"`
	}
}

type getAuthDecisionInput struct {
	ID int64 `path:"id"`
}

type authDecisionOutput struct {
	Body struct {
		Decision authDecisionDTO `json:"decision"`
	}
}

type reviewAuthDecisionInput struct {
	ID   int64 `path:"id"`
	Body struct {
		State string `json:"state" enum:"confirmed_fraud,false_positive,dismissed"`
	}
}

func registerFraud(api huma.API, d Deps) {
	huma.Register(api, huma.Operation{
		OperationID: "listAuthDecisions",
		Method:      http.MethodGet,
		Path:        "/v1/fraud/decisions",
		Summary:     "List authorization decisions (operator-only)",
		Description: "Powers Sudo's /ops/fraud queue and per-card transaction history. Newest-first.",
		Tags:        []string{"fraud"},
	}, func(ctx context.Context, in *listAuthDecisionsInput) (*listAuthDecisionsOutput, error) {
		if _, err := requireOperator(ctx, ""); err != nil {
			return nil, err
		}
		if d.AuthDecisions == nil {
			return nil, huma.Error503ServiceUnavailable("auth_decisions store not configured")
		}
		f := authdecisions.ListFilter{
			Decision:   in.Decision,
			MinScore:   in.MinScore,
			CustomerID: ids.CustomerID(in.CustomerID),
			CardID:     ids.CardID(in.CardID),
			Untriaged:  in.Untriaged,
			Limit:      in.Limit,
		}
		if in.Since != "" {
			t, err := time.Parse(time.RFC3339, in.Since)
			if err != nil {
				return nil, huma.Error400BadRequest("since: " + err.Error())
			}
			f.Since = t
		}
		decisions, err := d.AuthDecisions.List(ctx, f)
		if err != nil {
			return nil, huma.Error500InternalServerError(err.Error())
		}
		out := &listAuthDecisionsOutput{}
		out.Body.Decisions = make([]authDecisionDTO, 0, len(decisions))
		for _, dec := range decisions {
			out.Body.Decisions = append(out.Body.Decisions, toDecisionDTO(dec))
		}
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "getAuthDecision",
		Method:      http.MethodGet,
		Path:        "/v1/fraud/decisions/{id}",
		Summary:     "Get a single authorization decision",
		Tags:        []string{"fraud"},
	}, func(ctx context.Context, in *getAuthDecisionInput) (*authDecisionOutput, error) {
		if _, err := requireOperator(ctx, ""); err != nil {
			return nil, err
		}
		if d.AuthDecisions == nil {
			return nil, huma.Error503ServiceUnavailable("auth_decisions store not configured")
		}
		dec, err := d.AuthDecisions.Get(ctx, in.ID)
		if errors.Is(err, authdecisions.ErrNotFound) {
			return nil, huma.Error404NotFound("decision not found")
		}
		if err != nil {
			return nil, huma.Error500InternalServerError(err.Error())
		}
		out := &authDecisionOutput{}
		out.Body.Decision = toDecisionDTO(*dec)
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "reviewAuthDecision",
		Method:      http.MethodPost,
		Path:        "/v1/fraud/decisions/{id}/review",
		Summary:     "Operator triage of a decision",
		Description: "Marks a decision as confirmed_fraud / false_positive / dismissed. Recorded in audit_events.",
		Tags:        []string{"fraud"},
	}, func(ctx context.Context, in *reviewAuthDecisionInput) (*authDecisionOutput, error) {
		p, err := requireOperator(ctx, "ops")
		if err != nil {
			return nil, err
		}
		if d.AuthDecisions == nil {
			return nil, huma.Error503ServiceUnavailable("auth_decisions store not configured")
		}
		if err := d.AuthDecisions.SetReview(ctx, in.ID, in.Body.State, p.OperatorID); err != nil {
			return nil, huma.Error500InternalServerError(err.Error())
		}
		dec, err := d.AuthDecisions.Get(ctx, in.ID)
		if err != nil {
			return nil, huma.Error500InternalServerError(err.Error())
		}
		if d.AuditStore != nil {
			_, _ = d.AuditStore.Write(ctx, audit.Event{
				ActorType:   audit.ActorOperator,
				ActorID:     string(p.OperatorID),
				CustomerID:  dec.CustomerID,
				SubjectType: "auth_decision",
				SubjectID:   itoa(in.ID),
				EventType:   "fraud.decision.reviewed",
				Payload:     map[string]any{"state": in.Body.State},
			})
		}
		out := &authDecisionOutput{}
		out.Body.Decision = toDecisionDTO(*dec)
		return out, nil
	})
}

// itoa avoids the strconv import in this file.
func itoa(i int64) string {
	// minimum-allocation fast path good enough for non-negative ids.
	if i == 0 {
		return "0"
	}
	var buf [20]byte
	n := len(buf)
	for i > 0 {
		n--
		buf[n] = byte('0' + i%10)
		i /= 10
	}
	return string(buf[n:])
}
