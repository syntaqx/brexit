package httpapi

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/syntaqx/brexit/internal/domain/audit"
	"github.com/syntaqx/brexit/internal/platform/authn"
	"github.com/syntaqx/brexit/internal/platform/ids"
)

// Operator impersonation: an operator mints a bearer token scoped to
// the target customer. The token's principal remains the operator
// (audit trail stays intact) but the AdapterRouter and tenancy layer
// observe the requested CustomerScope. The whole flow - start and
// stop - is recorded to audit_events.
//
// This is the standard pattern for Sudo's "view as" feature in §14.

type impersonateStartInput struct {
	CustomerID string `path:"customer_id"`
	Body       struct {
		Reason string `json:"reason" minLength:"3" doc:"Free-text reason recorded to the audit log."`
		Label  string `json:"label,omitempty"`
	}
}

type impersonateTokenDTO struct {
	TokenID    string `json:"token_id"`
	Plaintext  string `json:"plaintext"`
	CustomerID string `json:"customer_id"`
	Label      string `json:"label"`
}

type impersonateStartOutput struct {
	Body struct {
		Token impersonateTokenDTO `json:"token"`
	}
}

type impersonateStopInput struct {
	TokenID string `path:"token_id"`
}

func registerImpersonation(api huma.API, d Deps) {
	issuer, _ := d.Authenticator.(authn.Issuer)

	huma.Register(api, huma.Operation{
		OperationID:   "startImpersonation",
		Method:        http.MethodPost,
		Path:          "/v1/admin/impersonate/{customer_id}",
		Summary:       "Mint an operator token scoped to a customer (Sudo 'view as')",
		Description:   "Operator-only. The returned token is owned by the operator but pinned to the named customer. Every request made with it is auditable through the customer's events.",
		Tags:          []string{"admin"},
		DefaultStatus: http.StatusCreated,
	}, func(ctx context.Context, in *impersonateStartInput) (*impersonateStartOutput, error) {
		p, err := requireOperator(ctx, "admin")
		if err != nil {
			return nil, err
		}
		if issuer == nil {
			return nil, huma.Error503ServiceUnavailable("token issuance not configured")
		}
		if d.DB == nil {
			return nil, huma.Error503ServiceUnavailable("db not configured")
		}
		var exists bool
		if err := d.DB.QueryRow(ctx, `SELECT true FROM customers WHERE id=$1`, in.CustomerID).Scan(&exists); err != nil {
			return nil, huma.Error404NotFound("customer not found")
		}
		cid := ids.CustomerID(in.CustomerID)
		label := in.Body.Label
		if label == "" {
			label = "impersonation:" + in.CustomerID
		}
		issued, err := issuer.Issue(ctx, authn.IssueTokenRequest{
			OperatorID:    p.OperatorID,
			CustomerScope: cid,
			Label:         label,
		})
		if err != nil {
			return nil, huma.Error500InternalServerError(err.Error())
		}
		if d.AuditStore != nil {
			_, _ = d.AuditStore.Write(ctx, audit.Event{
				ActorType:   audit.ActorOperator,
				ActorID:     string(p.OperatorID),
				SubjectType: "customer",
				SubjectID:   in.CustomerID,
				EventType:   "operator.impersonation.start",
				Payload: map[string]any{
					"token_id": issued.ID,
					"reason":   in.Body.Reason,
				},
			})
		}
		out := &impersonateStartOutput{}
		out.Body.Token = impersonateTokenDTO{
			TokenID:    issued.ID,
			Plaintext:  issued.Plaintext,
			CustomerID: in.CustomerID,
			Label:      label,
		}
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID:   "stopImpersonation",
		Method:        http.MethodDelete,
		Path:          "/v1/admin/impersonate/{token_id}",
		Summary:       "Revoke an impersonation token",
		Tags:          []string{"admin"},
		DefaultStatus: http.StatusNoContent,
	}, func(ctx context.Context, in *impersonateStopInput) (*struct{}, error) {
		p, err := requireOperator(ctx, "admin")
		if err != nil {
			return nil, err
		}
		if issuer == nil {
			return nil, huma.Error503ServiceUnavailable("token issuance not configured")
		}
		// Look up the token so the audit row references the right
		// customer even after revocation.
		var customerScope string
		if d.DB != nil {
			_ = d.DB.QueryRow(ctx, `
				SELECT COALESCE(customer_scope,'') FROM api_tokens WHERE id=$1
			`, in.TokenID).Scan(&customerScope)
		}
		if err := issuer.Revoke(ctx, in.TokenID); err != nil {
			return nil, huma.Error500InternalServerError(err.Error())
		}
		if d.AuditStore != nil {
			_, _ = d.AuditStore.Write(ctx, audit.Event{
				ActorType:   audit.ActorOperator,
				ActorID:     string(p.OperatorID),
				SubjectType: "customer",
				SubjectID:   customerScope,
				EventType:   "operator.impersonation.stop",
				Payload:     map[string]any{"token_id": in.TokenID},
			})
		}
		_ = context.Canceled // keep ctx import
		return nil, nil
	})
}
