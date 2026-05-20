package httpapi

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/syntaqx/brexit/internal/domain/audit"
	"github.com/syntaqx/brexit/internal/domain/crm"
	"github.com/syntaqx/brexit/internal/platform/ids"
)

// CRM HTTP surface: all operator-only. Powers Sudo /crm/* and the
// CRM-flavored tabs on the customer profile.

type companyRecordDTO struct {
	CustomerID       string         `json:"customer_id"`
	LifecycleStage   string         `json:"lifecycle_stage"`
	HealthScore      *int           `json:"health_score,omitempty"`
	HealthScoreAt    *time.Time     `json:"health_score_at,omitempty"`
	NPSScore         *int           `json:"nps_score,omitempty"`
	LastQBRAt        *time.Time     `json:"last_qbr_at,omitempty"`
	NextQBRAt        *time.Time     `json:"next_qbr_at,omitempty"`
	ChurnRiskFactors []string       `json:"churn_risk_factors,omitempty"`
	CustomFields     map[string]any `json:"custom_fields,omitempty"`
	UpdatedAt        time.Time      `json:"updated_at"`
}

func toCompanyDTO(c crm.CompanyRecord) companyRecordDTO {
	return companyRecordDTO{
		CustomerID: string(c.CustomerID), LifecycleStage: c.LifecycleStage,
		HealthScore: c.HealthScore, HealthScoreAt: c.HealthScoreAt,
		NPSScore: c.NPSScore, LastQBRAt: c.LastQBRAt, NextQBRAt: c.NextQBRAt,
		ChurnRiskFactors: c.ChurnRiskFactors, CustomFields: c.CustomFields,
		UpdatedAt: c.UpdatedAt,
	}
}

type contactDTO struct {
	ID              string         `json:"id"`
	CustomerID      string         `json:"customer_id,omitempty"`
	Email           string         `json:"email"`
	FirstName       string         `json:"first_name,omitempty"`
	LastName        string         `json:"last_name,omitempty"`
	Title           string         `json:"title,omitempty"`
	Phone           string         `json:"phone,omitempty"`
	IsPrimary       bool           `json:"is_primary"`
	IsDecisionMaker bool           `json:"is_decision_maker"`
	Source          string         `json:"source,omitempty"`
	OwnerID         string         `json:"owner_id,omitempty"`
	CustomFields    map[string]any `json:"custom_fields,omitempty"`
	CreatedAt       time.Time      `json:"created_at"`
	UpdatedAt       time.Time      `json:"updated_at"`
}

func toContactDTO(c crm.Contact) contactDTO {
	return contactDTO{
		ID: string(c.ID), CustomerID: string(c.CustomerID), Email: c.Email,
		FirstName: c.FirstName, LastName: c.LastName, Title: c.Title, Phone: c.Phone,
		IsPrimary: c.IsPrimary, IsDecisionMaker: c.IsDecisionMaker,
		Source: c.Source, OwnerID: string(c.OwnerID),
		CustomFields: c.CustomFields, CreatedAt: c.CreatedAt, UpdatedAt: c.UpdatedAt,
	}
}

type activityDTO struct {
	ID          string         `json:"id"`
	CustomerID  string         `json:"customer_id,omitempty"`
	ContactID   string         `json:"contact_id,omitempty"`
	OperatorID  string         `json:"operator_id"`
	Type        string         `json:"type"`
	Direction   string         `json:"direction,omitempty"`
	Subject     string         `json:"subject,omitempty"`
	Body        string         `json:"body,omitempty"`
	Outcome     string         `json:"outcome,omitempty"`
	ScheduledAt *time.Time     `json:"scheduled_at,omitempty"`
	CompletedAt *time.Time     `json:"completed_at,omitempty"`
	Metadata    map[string]any `json:"metadata,omitempty"`
	CreatedAt   time.Time      `json:"created_at"`
}

func toActivityDTO(a crm.Activity) activityDTO {
	return activityDTO{
		ID: string(a.ID), CustomerID: string(a.CustomerID), ContactID: string(a.ContactID),
		OperatorID: string(a.OperatorID), Type: a.Type, Direction: a.Direction,
		Subject: a.Subject, Body: a.Body, Outcome: a.Outcome,
		ScheduledAt: a.ScheduledAt, CompletedAt: a.CompletedAt,
		Metadata: a.Metadata, CreatedAt: a.CreatedAt,
	}
}

type pipelineStageDTO struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Category string `json:"category"`
	Position int    `json:"position"`
	IsWon    bool   `json:"is_won"`
	IsLost   bool   `json:"is_lost"`
}

func registerCRM(api huma.API, d Deps) {
	if d.CRM == nil {
		return
	}

	// ---- companies ----

	huma.Register(api, huma.Operation{
		OperationID: "getCRMCompany",
		Method:      http.MethodGet,
		Path:        "/v1/crm/companies/{id}",
		Summary:     "Get CRM company record",
		Tags:        []string{"crm"},
	}, func(ctx context.Context, in *struct {
		ID string `path:"id"`
	}) (*struct {
		Body struct {
			Company companyRecordDTO `json:"company"`
		}
	}, error) {
		if _, err := requireOperator(ctx, ""); err != nil {
			return nil, err
		}
		c, err := d.CRM.GetCompany(ctx, ids.CustomerID(in.ID))
		if errors.Is(err, crm.ErrNotFound) {
			return nil, huma.Error404NotFound("company not found")
		}
		if err != nil {
			return nil, huma.Error500InternalServerError(err.Error())
		}
		out := &struct {
			Body struct {
				Company companyRecordDTO `json:"company"`
			}
		}{}
		out.Body.Company = toCompanyDTO(*c)
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "upsertCRMCompany",
		Method:      http.MethodPut,
		Path:        "/v1/crm/companies/{id}",
		Summary:     "Upsert CRM company record",
		Tags:        []string{"crm"},
	}, func(ctx context.Context, in *struct {
		ID   string `path:"id"`
		Body struct {
			LifecycleStage   string         `json:"lifecycle_stage,omitempty"`
			HealthScore      *int           `json:"health_score,omitempty"`
			NPSScore         *int           `json:"nps_score,omitempty"`
			LastQBRAt        *time.Time     `json:"last_qbr_at,omitempty"`
			NextQBRAt        *time.Time     `json:"next_qbr_at,omitempty"`
			ChurnRiskFactors []string       `json:"churn_risk_factors,omitempty"`
			CustomFields     map[string]any `json:"custom_fields,omitempty"`
		}
	}) (*struct {
		Body struct {
			Company companyRecordDTO `json:"company"`
		}
	}, error) {
		op, err := requireOperator(ctx, "crm")
		if err != nil {
			return nil, err
		}
		now := time.Now().UTC()
		c := crm.CompanyRecord{
			CustomerID: ids.CustomerID(in.ID), LifecycleStage: in.Body.LifecycleStage,
			HealthScore: in.Body.HealthScore, NPSScore: in.Body.NPSScore,
			LastQBRAt: in.Body.LastQBRAt, NextQBRAt: in.Body.NextQBRAt,
			ChurnRiskFactors: in.Body.ChurnRiskFactors, CustomFields: in.Body.CustomFields,
		}
		if in.Body.HealthScore != nil {
			c.HealthScoreAt = &now
		}
		if err := d.CRM.UpsertCompany(ctx, c); err != nil {
			return nil, huma.Error500InternalServerError(err.Error())
		}
		if d.AuditStore != nil {
			_, _ = d.AuditStore.Write(ctx, audit.Event{
				ActorType: audit.ActorOperator, ActorID: string(op.OperatorID),
				CustomerID:  ids.CustomerID(in.ID),
				SubjectType: "company_record", SubjectID: in.ID,
				EventType: "crm.company.upserted",
			})
		}
		fresh, err := d.CRM.GetCompany(ctx, ids.CustomerID(in.ID))
		if err != nil {
			return nil, huma.Error500InternalServerError(err.Error())
		}
		out := &struct {
			Body struct {
				Company companyRecordDTO `json:"company"`
			}
		}{}
		out.Body.Company = toCompanyDTO(*fresh)
		return out, nil
	})

	// ---- contacts ----

	huma.Register(api, huma.Operation{
		OperationID: "listCRMContacts",
		Method:      http.MethodGet,
		Path:        "/v1/crm/contacts",
		Summary:     "List CRM contacts",
		Tags:        []string{"crm"},
	}, func(ctx context.Context, in *struct {
		CustomerID string `query:"customer_id"`
		Limit      int    `query:"limit" minimum:"1" maximum:"500"`
	}) (*struct {
		Body struct {
			Contacts []contactDTO `json:"contacts"`
		}
	}, error) {
		if _, err := requireOperator(ctx, ""); err != nil {
			return nil, err
		}
		list, err := d.CRM.ListContacts(ctx, ids.CustomerID(in.CustomerID), in.Limit)
		if err != nil {
			return nil, huma.Error500InternalServerError(err.Error())
		}
		out := &struct {
			Body struct {
				Contacts []contactDTO `json:"contacts"`
			}
		}{}
		out.Body.Contacts = make([]contactDTO, 0, len(list))
		for _, c := range list {
			out.Body.Contacts = append(out.Body.Contacts, toContactDTO(c))
		}
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID:   "createCRMContact",
		Method:        http.MethodPost,
		Path:          "/v1/crm/contacts",
		Summary:       "Create a CRM contact",
		Tags:          []string{"crm"},
		DefaultStatus: http.StatusCreated,
	}, func(ctx context.Context, in *struct {
		Body struct {
			CustomerID      string         `json:"customer_id,omitempty"`
			Email           string         `json:"email" minLength:"3"`
			FirstName       string         `json:"first_name,omitempty"`
			LastName        string         `json:"last_name,omitempty"`
			Title           string         `json:"title,omitempty"`
			Phone           string         `json:"phone,omitempty"`
			IsPrimary       bool           `json:"is_primary,omitempty"`
			IsDecisionMaker bool           `json:"is_decision_maker,omitempty"`
			Source          string         `json:"source,omitempty"`
			CustomFields    map[string]any `json:"custom_fields,omitempty"`
		}
	}) (*struct {
		Body struct {
			Contact contactDTO `json:"contact"`
		}
	}, error) {
		op, err := requireOperator(ctx, "crm")
		if err != nil {
			return nil, err
		}
		c, err := d.CRM.CreateContact(ctx, crm.Contact{
			CustomerID: ids.CustomerID(in.Body.CustomerID), Email: in.Body.Email,
			FirstName: in.Body.FirstName, LastName: in.Body.LastName,
			Title: in.Body.Title, Phone: in.Body.Phone,
			IsPrimary: in.Body.IsPrimary, IsDecisionMaker: in.Body.IsDecisionMaker,
			Source: in.Body.Source, OwnerID: op.OperatorID,
			CustomFields: in.Body.CustomFields,
		})
		if err != nil {
			return nil, huma.Error400BadRequest(err.Error())
		}
		out := &struct {
			Body struct {
				Contact contactDTO `json:"contact"`
			}
		}{}
		out.Body.Contact = toContactDTO(*c)
		return out, nil
	})

	// ---- activities ----

	huma.Register(api, huma.Operation{
		OperationID: "listCRMActivities",
		Method:      http.MethodGet,
		Path:        "/v1/crm/activities",
		Summary:     "List CRM activities",
		Tags:        []string{"crm"},
	}, func(ctx context.Context, in *struct {
		CustomerID string `query:"customer_id"`
		Limit      int    `query:"limit" minimum:"1" maximum:"500"`
	}) (*struct {
		Body struct {
			Activities []activityDTO `json:"activities"`
		}
	}, error) {
		if _, err := requireOperator(ctx, ""); err != nil {
			return nil, err
		}
		list, err := d.CRM.ListActivities(ctx, ids.CustomerID(in.CustomerID), in.Limit)
		if err != nil {
			return nil, huma.Error500InternalServerError(err.Error())
		}
		out := &struct {
			Body struct {
				Activities []activityDTO `json:"activities"`
			}
		}{}
		out.Body.Activities = make([]activityDTO, 0, len(list))
		for _, a := range list {
			out.Body.Activities = append(out.Body.Activities, toActivityDTO(a))
		}
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID:   "logCRMActivity",
		Method:        http.MethodPost,
		Path:          "/v1/crm/activities",
		Summary:       "Log a CRM activity",
		Tags:          []string{"crm"},
		DefaultStatus: http.StatusCreated,
	}, func(ctx context.Context, in *struct {
		Body struct {
			CustomerID  string         `json:"customer_id,omitempty"`
			ContactID   string         `json:"contact_id,omitempty"`
			Type        string         `json:"type" minLength:"1"`
			Direction   string         `json:"direction,omitempty"`
			Subject     string         `json:"subject,omitempty"`
			Body        string         `json:"body,omitempty"`
			Outcome     string         `json:"outcome,omitempty"`
			ScheduledAt *time.Time     `json:"scheduled_at,omitempty"`
			CompletedAt *time.Time     `json:"completed_at,omitempty"`
			Metadata    map[string]any `json:"metadata,omitempty"`
		}
	}) (*struct {
		Body struct {
			Activity activityDTO `json:"activity"`
		}
	}, error) {
		op, err := requireOperator(ctx, "crm")
		if err != nil {
			return nil, err
		}
		a, err := d.CRM.LogActivity(ctx, crm.Activity{
			CustomerID: ids.CustomerID(in.Body.CustomerID),
			ContactID:  ids.ContactID(in.Body.ContactID),
			OperatorID: op.OperatorID, Type: in.Body.Type,
			Direction: in.Body.Direction, Subject: in.Body.Subject,
			Body: in.Body.Body, Outcome: in.Body.Outcome,
			ScheduledAt: in.Body.ScheduledAt, CompletedAt: in.Body.CompletedAt,
			Metadata: in.Body.Metadata,
		})
		if err != nil {
			return nil, huma.Error400BadRequest(err.Error())
		}
		out := &struct {
			Body struct {
				Activity activityDTO `json:"activity"`
			}
		}{}
		out.Body.Activity = toActivityDTO(*a)
		return out, nil
	})

	// ---- pipeline ----

	huma.Register(api, huma.Operation{
		OperationID: "listPipelineStages",
		Method:      http.MethodGet,
		Path:        "/v1/crm/pipeline/stages",
		Summary:     "List pipeline stages",
		Tags:        []string{"crm"},
	}, func(ctx context.Context, _ *struct{}) (*struct {
		Body struct {
			Stages []pipelineStageDTO `json:"stages"`
		}
	}, error) {
		if _, err := requireOperator(ctx, ""); err != nil {
			return nil, err
		}
		list, err := d.CRM.ListStages(ctx)
		if err != nil {
			return nil, huma.Error500InternalServerError(err.Error())
		}
		out := &struct {
			Body struct {
				Stages []pipelineStageDTO `json:"stages"`
			}
		}{}
		out.Body.Stages = make([]pipelineStageDTO, 0, len(list))
		for _, s := range list {
			out.Body.Stages = append(out.Body.Stages, pipelineStageDTO{
				ID: s.ID, Name: s.Name, Category: s.Category,
				Position: s.Position, IsWon: s.IsWon, IsLost: s.IsLost,
			})
		}
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID:   "movePipelineStage",
		Method:        http.MethodPost,
		Path:          "/v1/crm/pipeline/transitions",
		Summary:       "Record a pipeline transition",
		Tags:          []string{"crm"},
		DefaultStatus: http.StatusCreated,
	}, func(ctx context.Context, in *struct {
		Body struct {
			CustomerID  string `json:"customer_id" minLength:"1"`
			FromStageID string `json:"from_stage_id,omitempty"`
			ToStageID   string `json:"to_stage_id" minLength:"1"`
			Reason      string `json:"reason,omitempty"`
		}
	}) (*struct {
		Body struct {
			TransitionID string    `json:"transition_id"`
			OccurredAt   time.Time `json:"occurred_at"`
		}
	}, error) {
		op, err := requireOperator(ctx, "crm")
		if err != nil {
			return nil, err
		}
		t, err := d.CRM.MoveStage(ctx, crm.PipelineTransition{
			CustomerID:  ids.CustomerID(in.Body.CustomerID),
			FromStageID: in.Body.FromStageID, ToStageID: in.Body.ToStageID,
			OperatorID: op.OperatorID, Reason: in.Body.Reason,
		})
		if err != nil {
			return nil, huma.Error400BadRequest(err.Error())
		}
		if d.AuditStore != nil {
			_, _ = d.AuditStore.Write(ctx, audit.Event{
				ActorType: audit.ActorOperator, ActorID: string(op.OperatorID),
				CustomerID:  ids.CustomerID(in.Body.CustomerID),
				SubjectType: "pipeline_transition", SubjectID: string(t.ID),
				EventType: "crm.pipeline.moved",
				Payload:   map[string]any{"from": in.Body.FromStageID, "to": in.Body.ToStageID, "reason": in.Body.Reason},
			})
		}
		out := &struct {
			Body struct {
				TransitionID string    `json:"transition_id"`
				OccurredAt   time.Time `json:"occurred_at"`
			}
		}{}
		out.Body.TransitionID = string(t.ID)
		out.Body.OccurredAt = t.OccurredAt
		return out, nil
	})
}
