package httpapi

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/syntaqx/brexit/internal/domain/cases"
	"github.com/syntaqx/brexit/internal/platform/ids"
)

// Cases: support ticket model. Customers can list / create cases on
// their own behalf; operators can list / create on any customer and
// own the assignment / status fields.

type caseDTO struct {
	ID                   string     `json:"id"`
	CustomerID           string     `json:"customer_id"`
	Subject              string     `json:"subject"`
	Status               string     `json:"status"`
	Priority             string     `json:"priority"`
	Category             string     `json:"category"`
	AssignedTo           string     `json:"assigned_to,omitempty"`
	RelatedTransactionID string     `json:"related_transaction_id,omitempty"`
	RelatedCardID        string     `json:"related_card_id,omitempty"`
	SLAFirstResponseAt   *time.Time `json:"sla_first_response_at,omitempty"`
	SLAResolvedAt        *time.Time `json:"sla_resolved_at,omitempty"`
	CreatedAt            time.Time  `json:"created_at"`
	UpdatedAt            time.Time  `json:"updated_at"`
	ClosedAt             *time.Time `json:"closed_at,omitempty"`
}

func toCaseDTO(c cases.Case) caseDTO {
	return caseDTO{
		ID: string(c.ID), CustomerID: string(c.CustomerID),
		Subject: c.Subject, Status: string(c.Status),
		Priority: string(c.Priority), Category: c.Category,
		AssignedTo:           string(c.AssignedTo),
		RelatedTransactionID: string(c.RelatedTransactionID),
		RelatedCardID:        string(c.RelatedCardID),
		SLAFirstResponseAt:   c.SLAFirstResponseAt,
		SLAResolvedAt:        c.SLAResolvedAt,
		CreatedAt:            c.CreatedAt,
		UpdatedAt:            c.UpdatedAt,
		ClosedAt:             c.ClosedAt,
	}
}

type caseEventDTO struct {
	ID        int64          `json:"id"`
	CaseID    string         `json:"case_id"`
	ActorType string         `json:"actor_type"`
	ActorID   string         `json:"actor_id,omitempty"`
	EventType string         `json:"event_type"`
	Body      string         `json:"body,omitempty"`
	Metadata  map[string]any `json:"metadata,omitempty"`
	CreatedAt time.Time      `json:"created_at"`
}

func toEventDTO(ev cases.Event) caseEventDTO {
	return caseEventDTO{
		ID: ev.ID, CaseID: string(ev.CaseID),
		ActorType: string(ev.ActorType), ActorID: ev.ActorID,
		EventType: ev.EventType, Body: ev.Body,
		Metadata: ev.Metadata, CreatedAt: ev.CreatedAt,
	}
}

type listCasesInput struct {
	CustomerID string `query:"customer_id"`
	Status     string `query:"status" enum:",open,pending,resolved,closed"`
	AssignedTo string `query:"assigned_to"`
	Limit      int    `query:"limit" minimum:"1" maximum:"500"`
}

type listCasesOutput struct {
	Body struct {
		Cases []caseDTO `json:"cases"`
	}
}

type getCaseInput struct {
	ID string `path:"id"`
}

type caseOutput struct {
	Body struct {
		Case caseDTO `json:"case"`
	}
}

type createCaseInput struct {
	Body struct {
		CustomerID           string `json:"customer_id" minLength:"1"`
		Subject              string `json:"subject" minLength:"1" maxLength:"200"`
		Priority             string `json:"priority,omitempty" enum:",low,normal,high,urgent"`
		Category             string `json:"category,omitempty"`
		RelatedTransactionID string `json:"related_transaction_id,omitempty"`
		RelatedCardID        string `json:"related_card_id,omitempty"`
	}
}

type updateCaseInput struct {
	ID   string `path:"id"`
	Body struct {
		Status     *string `json:"status,omitempty" enum:",open,pending,resolved,closed"`
		AssignedTo *string `json:"assigned_to,omitempty"`
	}
}

type appendCaseEventInput struct {
	ID   string `path:"id"`
	Body struct {
		EventType string         `json:"event_type" minLength:"1"`
		Body      string         `json:"body,omitempty"`
		Metadata  map[string]any `json:"metadata,omitempty"`
	}
}

type caseEventOutput struct {
	Body struct {
		Event caseEventDTO `json:"event"`
	}
}

type listCaseEventsOutput struct {
	Body struct {
		Events []caseEventDTO `json:"events"`
	}
}

func registerCases(api huma.API, d Deps) {
	if d.Cases == nil {
		return
	}

	huma.Register(api, huma.Operation{
		OperationID: "listCases",
		Method:      http.MethodGet,
		Path:        "/v1/cases",
		Summary:     "List support cases",
		Tags:        []string{"cases"},
	}, func(ctx context.Context, in *listCasesInput) (*listCasesOutput, error) {
		p, err := requirePrincipal(ctx)
		if err != nil {
			return nil, err
		}
		f := cases.ListFilter{
			Status:     cases.Status(in.Status),
			AssignedTo: ids.OperatorID(in.AssignedTo),
			Limit:      in.Limit,
		}
		customer := ids.CustomerID(in.CustomerID)
		if !p.IsOperator() {
			// Non-operators see only their own customer's cases.
			if p.CustomerScope == "" {
				if len(p.Memberships) == 0 {
					return &listCasesOutput{}, nil
				}
				customer = p.Memberships[0].CustomerID
			} else {
				customer = p.CustomerScope
			}
		}
		f.CustomerID = customer
		if customer != "" {
			if err := assertCustomerAccess(p, customer); err != nil {
				return nil, err
			}
		}
		list, err := d.Cases.List(ctx, f)
		if err != nil {
			return nil, huma.Error500InternalServerError(err.Error())
		}
		out := &listCasesOutput{}
		out.Body.Cases = make([]caseDTO, 0, len(list))
		for _, c := range list {
			out.Body.Cases = append(out.Body.Cases, toCaseDTO(c))
		}
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "getCase",
		Method:      http.MethodGet,
		Path:        "/v1/cases/{id}",
		Summary:     "Get one case",
		Tags:        []string{"cases"},
	}, func(ctx context.Context, in *getCaseInput) (*caseOutput, error) {
		p, err := requirePrincipal(ctx)
		if err != nil {
			return nil, err
		}
		c, err := d.Cases.Get(ctx, ids.CaseID(in.ID))
		if errors.Is(err, cases.ErrNotFound) {
			return nil, huma.Error404NotFound("case not found")
		}
		if err != nil {
			return nil, huma.Error500InternalServerError(err.Error())
		}
		if err := assertCustomerAccess(p, c.CustomerID); err != nil {
			return nil, err
		}
		out := &caseOutput{}
		out.Body.Case = toCaseDTO(*c)
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID:   "createCase",
		Method:        http.MethodPost,
		Path:          "/v1/cases",
		Summary:       "Open a new case",
		Tags:          []string{"cases"},
		DefaultStatus: http.StatusCreated,
	}, func(ctx context.Context, in *createCaseInput) (*caseOutput, error) {
		p, err := requirePrincipal(ctx)
		if err != nil {
			return nil, err
		}
		customer := ids.CustomerID(in.Body.CustomerID)
		if err := assertCustomerAccess(p, customer); err != nil {
			return nil, err
		}
		c, err := d.Cases.Create(ctx, cases.CreateRequest{
			CustomerID:           customer,
			Subject:              in.Body.Subject,
			Priority:             cases.Priority(in.Body.Priority),
			Category:             in.Body.Category,
			RelatedTransactionID: ids.TransactionID(in.Body.RelatedTransactionID),
			RelatedCardID:        ids.CardID(in.Body.RelatedCardID),
		})
		if err != nil {
			return nil, huma.Error400BadRequest(err.Error())
		}
		// Record the opening event for the timeline.
		actor := cases.ActorUser
		actorID := string(p.UserID)
		if p.IsOperator() {
			actor = cases.ActorOperator
			actorID = string(p.OperatorID)
		}
		_, _ = d.Cases.AppendEvent(ctx, cases.Event{
			CaseID: c.ID, ActorType: actor, ActorID: actorID,
			EventType: "case.opened", Body: in.Body.Subject,
		})
		out := &caseOutput{}
		out.Body.Case = toCaseDTO(*c)
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "updateCase",
		Method:      http.MethodPatch,
		Path:        "/v1/cases/{id}",
		Summary:     "Update case status / assignment",
		Description: "Operator-only.",
		Tags:        []string{"cases"},
	}, func(ctx context.Context, in *updateCaseInput) (*caseOutput, error) {
		op, err := requireOperatorAny(ctx, "ops", "crm")
		if err != nil {
			return nil, err
		}
		c, err := d.Cases.Get(ctx, ids.CaseID(in.ID))
		if errors.Is(err, cases.ErrNotFound) {
			return nil, huma.Error404NotFound("case not found")
		}
		if err != nil {
			return nil, huma.Error500InternalServerError(err.Error())
		}
		if in.Body.Status != nil {
			if err := d.Cases.UpdateStatus(ctx, cases.UpdateStatusRequest{
				ID: c.ID, Status: cases.Status(*in.Body.Status),
			}); err != nil {
				return nil, huma.Error500InternalServerError(err.Error())
			}
			_, _ = d.Cases.AppendEvent(ctx, cases.Event{
				CaseID: c.ID, ActorType: cases.ActorOperator, ActorID: string(op.OperatorID),
				EventType: "case.status_changed", Body: *in.Body.Status,
			})
		}
		if in.Body.AssignedTo != nil {
			if err := d.Cases.Assign(ctx, c.ID, ids.OperatorID(*in.Body.AssignedTo)); err != nil {
				return nil, huma.Error500InternalServerError(err.Error())
			}
			_, _ = d.Cases.AppendEvent(ctx, cases.Event{
				CaseID: c.ID, ActorType: cases.ActorOperator, ActorID: string(op.OperatorID),
				EventType: "case.assigned", Body: *in.Body.AssignedTo,
			})
		}
		c, err = d.Cases.Get(ctx, c.ID)
		if err != nil {
			return nil, huma.Error500InternalServerError(err.Error())
		}
		out := &caseOutput{}
		out.Body.Case = toCaseDTO(*c)
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "listCaseEvents",
		Method:      http.MethodGet,
		Path:        "/v1/cases/{id}/events",
		Summary:     "List events on a case",
		Tags:        []string{"cases"},
	}, func(ctx context.Context, in *getCaseInput) (*listCaseEventsOutput, error) {
		p, err := requirePrincipal(ctx)
		if err != nil {
			return nil, err
		}
		c, err := d.Cases.Get(ctx, ids.CaseID(in.ID))
		if errors.Is(err, cases.ErrNotFound) {
			return nil, huma.Error404NotFound("case not found")
		}
		if err != nil {
			return nil, huma.Error500InternalServerError(err.Error())
		}
		if err := assertCustomerAccess(p, c.CustomerID); err != nil {
			return nil, err
		}
		events, err := d.Cases.ListEvents(ctx, c.ID)
		if err != nil {
			return nil, huma.Error500InternalServerError(err.Error())
		}
		out := &listCaseEventsOutput{}
		out.Body.Events = make([]caseEventDTO, 0, len(events))
		for _, ev := range events {
			out.Body.Events = append(out.Body.Events, toEventDTO(ev))
		}
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID:   "appendCaseEvent",
		Method:        http.MethodPost,
		Path:          "/v1/cases/{id}/events",
		Summary:       "Append a comment / event to a case",
		Tags:          []string{"cases"},
		DefaultStatus: http.StatusCreated,
	}, func(ctx context.Context, in *appendCaseEventInput) (*caseEventOutput, error) {
		p, err := requirePrincipal(ctx)
		if err != nil {
			return nil, err
		}
		c, err := d.Cases.Get(ctx, ids.CaseID(in.ID))
		if errors.Is(err, cases.ErrNotFound) {
			return nil, huma.Error404NotFound("case not found")
		}
		if err != nil {
			return nil, huma.Error500InternalServerError(err.Error())
		}
		if err := assertCustomerAccess(p, c.CustomerID); err != nil {
			return nil, err
		}
		actor := cases.ActorUser
		actorID := string(p.UserID)
		if p.IsOperator() {
			actor = cases.ActorOperator
			actorID = string(p.OperatorID)
		}
		ev, err := d.Cases.AppendEvent(ctx, cases.Event{
			CaseID: c.ID, ActorType: actor, ActorID: actorID,
			EventType: in.Body.EventType, Body: in.Body.Body, Metadata: in.Body.Metadata,
		})
		if err != nil {
			return nil, huma.Error400BadRequest(err.Error())
		}
		out := &caseEventOutput{}
		out.Body.Event = toEventDTO(*ev)
		return out, nil
	})
}
