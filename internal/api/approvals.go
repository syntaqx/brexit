package httpapi

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/syntaqx/brexit/internal/domain/approvals"
	"github.com/syntaqx/brexit/internal/platform/ids"
	"github.com/syntaqx/brexit/internal/platform/money"
)

// ---- DTO ----

type approvalDTO struct {
	ID            string     `json:"id"`
	CustomerID    string     `json:"customer_id"`
	LegalEntityID string     `json:"legal_entity_id"`
	Kind          string     `json:"kind"`
	SubjectID     string     `json:"subject_id,omitempty"`
	RequestedBy   string     `json:"requested_by,omitempty"`
	AmountMinor   int64      `json:"amount_minor"`
	Currency      string     `json:"currency"`
	Note          string     `json:"note,omitempty"`
	Status        string     `json:"status"`
	DecidedBy     string     `json:"decided_by,omitempty"`
	DecidedAt     *time.Time `json:"decided_at,omitempty"`
	Reason        string     `json:"reason,omitempty"`
	ExpiresAt     *time.Time `json:"expires_at,omitempty"`
	CreatedAt     time.Time  `json:"created_at"`
}

func toApprovalDTO(r *approvals.Request) approvalDTO {
	return approvalDTO{
		ID: string(r.ID), CustomerID: string(r.CustomerID), LegalEntityID: string(r.LegalEntityID),
		Kind: string(r.Kind), SubjectID: r.SubjectID, RequestedBy: r.RequestedBy,
		AmountMinor: r.Amount.Minor(), Currency: string(r.Amount.Currency()),
		Note: r.Note, Status: string(r.Status), DecidedBy: r.DecidedBy, DecidedAt: r.DecidedAt,
		Reason: r.Reason, ExpiresAt: r.ExpiresAt, CreatedAt: r.CreatedAt,
	}
}

// ---- inputs ----

type createApprovalInput struct {
	Body struct {
		CustomerID    string `json:"customer_id"`
		LegalEntityID string `json:"legal_entity_id"`
		Kind          string `json:"kind" enum:"spend,bill,vendor_change,limit_change"`
		SubjectID     string `json:"subject_id,omitempty"`
		RequestedBy   string `json:"requested_by,omitempty"`
		AmountMinor   int64  `json:"amount_minor" minimum:"0"`
		Currency      string `json:"currency,omitempty" default:"USD"`
		Note          string `json:"note,omitempty"`
		ExpiresInSec  int    `json:"expires_in_seconds,omitempty" minimum:"0"`
	}
}

type approvalOutput struct {
	Body struct {
		Approval approvalDTO `json:"approval"`
	}
}

type approvalByIDInput struct {
	ID string `path:"id"`
}

type listApprovalsInput struct {
	CustomerID string `query:"customer_id" doc:"Optional when X-Brexit-Customer header is set or principal has a single customer."`
	Limit      int    `query:"limit" minimum:"1" maximum:"500"`
}

type listApprovalsOutput struct {
	Body struct {
		Approvals []approvalDTO `json:"approvals"`
	}
}

type decideApprovalInput struct {
	ID   string `path:"id"`
	Body struct {
		Approve   bool   `json:"approve"`
		DecidedBy string `json:"decided_by,omitempty"`
		Reason    string `json:"reason,omitempty"`
	}
}

func registerApprovals(api huma.API, d Deps) {
	if d.Approvals == nil {
		return
	}
	huma.Register(api, huma.Operation{
		OperationID: "createApproval",
		Method:      http.MethodPost,
		Path:        "/v1/approvals",
		Summary:     "Create a pending approval request",
		Tags:        []string{"approvals"},
	}, func(ctx context.Context, in *createApprovalInput) (*approvalOutput, error) {
		cid, err := resolveCustomerFromInput(ctx, in.Body.CustomerID)
		if err != nil {
			return nil, err
		}
		eid, err := resolveEntityFromInput(ctx, in.Body.LegalEntityID)
		if err != nil {
			return nil, err
		}
		cur := money.Currency(in.Body.Currency)
		if cur == "" {
			cur = money.USD
		}
		r, err := d.Approvals.Create(ctx, approvals.CreateRequest{
			CustomerID:    cid,
			LegalEntityID: eid,
			Kind:          approvals.Kind(in.Body.Kind),
			SubjectID:     in.Body.SubjectID,
			RequestedBy:   in.Body.RequestedBy,
			Amount:        money.New(in.Body.AmountMinor, cur),
			Note:          in.Body.Note,
			ExpiresIn:     time.Duration(in.Body.ExpiresInSec) * time.Second,
		})
		if err != nil {
			return nil, huma.Error500InternalServerError("create approval: " + err.Error())
		}
		out := &approvalOutput{}
		out.Body.Approval = toApprovalDTO(r)
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "getApproval",
		Method:      http.MethodGet,
		Path:        "/v1/approvals/{id}",
		Summary:     "Fetch an approval",
		Tags:        []string{"approvals"},
	}, func(ctx context.Context, in *approvalByIDInput) (*approvalOutput, error) {
		p, err := requirePrincipal(ctx)
		if err != nil {
			return nil, err
		}
		r, err := d.Approvals.Get(ctx, ids.ApprovalID(in.ID))
		if err != nil {
			if errors.Is(err, approvals.ErrNotFound) {
				return nil, huma.Error404NotFound("approval not found")
			}
			return nil, huma.Error500InternalServerError("get approval: " + err.Error())
		}
		if err := assertCustomerAccess(p, r.CustomerID); err != nil {
			return nil, err
		}
		out := &approvalOutput{}
		out.Body.Approval = toApprovalDTO(r)
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "listPendingApprovals",
		Method:      http.MethodGet,
		Path:        "/v1/approvals",
		Summary:     "List pending approvals for a customer",
		Tags:        []string{"approvals"},
	}, func(ctx context.Context, in *listApprovalsInput) (*listApprovalsOutput, error) {
		cid, err := resolveCustomerFromInput(ctx, in.CustomerID)
		if err != nil {
			return nil, err
		}
		rs, err := d.Approvals.ListPending(ctx, cid, in.Limit)
		if err != nil {
			return nil, huma.Error500InternalServerError("list approvals: " + err.Error())
		}
		out := &listApprovalsOutput{}
		out.Body.Approvals = make([]approvalDTO, len(rs))
		for i := range rs {
			out.Body.Approvals[i] = toApprovalDTO(&rs[i])
		}
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "decideApproval",
		Method:      http.MethodPost,
		Path:        "/v1/approvals/{id}/decision",
		Summary:     "Approve or deny a pending request",
		Tags:        []string{"approvals"},
	}, func(ctx context.Context, in *decideApprovalInput) (*approvalOutput, error) {
		p, err := requirePrincipal(ctx)
		if err != nil {
			return nil, err
		}
		existing, err := d.Approvals.Get(ctx, ids.ApprovalID(in.ID))
		if err != nil {
			if errors.Is(err, approvals.ErrNotFound) {
				return nil, huma.Error404NotFound("approval not found")
			}
			return nil, huma.Error500InternalServerError("get approval: " + err.Error())
		}
		if err := assertCustomerAccess(p, existing.CustomerID); err != nil {
			return nil, err
		}
		r, err := d.Approvals.Decide(ctx, approvals.DecideRequest{
			ID:        ids.ApprovalID(in.ID),
			Approve:   in.Body.Approve,
			DecidedBy: in.Body.DecidedBy,
			Reason:    in.Body.Reason,
		})
		if err != nil {
			if errors.Is(err, approvals.ErrNotFound) {
				return nil, huma.Error404NotFound("approval not found")
			}
			if errors.Is(err, approvals.ErrAlreadyDecided) {
				return nil, huma.Error409Conflict("approval already decided")
			}
			return nil, huma.Error500InternalServerError("decide approval: " + err.Error())
		}
		out := &approvalOutput{}
		out.Body.Approval = toApprovalDTO(r)
		return out, nil
	})
}
