package httpapi

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/syntaqx/brexit/internal/domain/onboarding"
	"github.com/syntaqx/brexit/internal/platform/ids"
)

// ---- DTO ----

type applicationOutcomeDTO struct {
	Step     string    `json:"step,omitempty"`
	Decision string    `json:"decision"`
	Reason   string    `json:"reason,omitempty"`
	VendorID string    `json:"vendor_id,omitempty"`
	At       time.Time `json:"at"`
}

type applicationDTO struct {
	ID               string                  `json:"id"`
	CustomerID       string                  `json:"customer_id"`
	LegalEntityID    string                  `json:"legal_entity_id,omitempty"`
	PrimaryUserID    string                  `json:"primary_user_id,omitempty"`
	Status           string                  `json:"status"`
	CurrentStep      string                  `json:"current_step,omitempty"`
	StepOutcomes     []applicationOutcomeDTO `json:"step_outcomes"`
	CreditLimitMinor int64                   `json:"credit_limit_minor,omitempty"`
	CreditCurrency   string                  `json:"credit_currency,omitempty"`
	DeclineReason    string                  `json:"decline_reason,omitempty"`
	CreatedAt        time.Time               `json:"created_at"`
	UpdatedAt        time.Time               `json:"updated_at"`
}

func toApplicationDTO(a *onboarding.Application) applicationDTO {
	outcomes := make([]applicationOutcomeDTO, 0, len(a.StepOutcomes))
	for _, o := range a.StepOutcomes {
		outcomes = append(outcomes, applicationOutcomeDTO{
			Step:     string(o.Step),
			Decision: string(o.Decision),
			Reason:   o.Reason,
			VendorID: o.VendorID,
			At:       o.At,
		})
	}
	return applicationDTO{
		ID:               string(a.ID),
		CustomerID:       string(a.CustomerID),
		LegalEntityID:    string(a.LegalEntityID),
		PrimaryUserID:    string(a.PrimaryUserID),
		Status:           string(a.Status),
		CurrentStep:      string(a.CurrentStep),
		StepOutcomes:     outcomes,
		CreditLimitMinor: a.CreditLimitMinor,
		CreditCurrency:   a.CreditCurrency,
		DeclineReason:    a.DeclineReason,
		CreatedAt:        a.CreatedAt,
		UpdatedAt:        a.UpdatedAt,
	}
}

// ---- inputs ----

type createApplicationInput struct {
	Body struct {
		CustomerID    string `json:"customer_id,omitempty" doc:"Defaults to the principal's customer scope."`
		LegalEntityID string `json:"legal_entity_id,omitempty" doc:"Owning legal entity. Falls back to the scoped entity."`
		PrimaryUserID string `json:"primary_user_id,omitempty" doc:"Defaults to the authenticated user."`
	}
}

type applicationOutput struct {
	Body struct {
		Application applicationDTO `json:"application"`
	}
}

type listApplicationsInput struct {
	CustomerID string `query:"customer_id" doc:"Operator-only: list across this customer. Customers see their own."`
	Status     string `query:"status" enum:"created,kyc,kyb,bank_link,underwrite,provision,provisioned,review,declined"`
	Limit      int    `query:"limit" minimum:"1" maximum:"500"`
}

type listApplicationsOutput struct {
	Body struct {
		Applications []applicationDTO `json:"applications"`
	}
}

type applicationByIDInput struct {
	ID string `path:"id"`
}

type resumeApplicationInput struct {
	ID   string `path:"id"`
	Body struct {
		Step   string `json:"step" enum:"kyc,kyb,bank_link,underwrite,provision" doc:"Step to re-enqueue from."`
		Reason string `json:"reason,omitempty"`
	}
}

type declineApplicationInput struct {
	ID   string `path:"id"`
	Body struct {
		Reason string `json:"reason"`
	}
}

// ---- registration ----

func registerApplications(api huma.API, d Deps) {
	if d.Onboarding == nil {
		return
	}

	huma.Register(api, huma.Operation{
		OperationID: "createApplication",
		Method:      http.MethodPost,
		Path:        "/v1/applications",
		Summary:     "Create an onboarding application and enqueue the first saga step",
		Tags:        []string{"applications"},
	}, func(ctx context.Context, in *createApplicationInput) (*applicationOutput, error) {
		p, err := requirePrincipal(ctx)
		if err != nil {
			return nil, err
		}
		cid, err := resolveCustomerFromInput(ctx, in.Body.CustomerID)
		if err != nil {
			return nil, err
		}
		// Entity is optional at create time: an applicant may not have
		// formed the legal entity yet. If provided, verify access.
		var eid ids.LegalEntityID
		if in.Body.LegalEntityID != "" {
			eid, err = resolveEntityFromInput(ctx, in.Body.LegalEntityID)
			if err != nil {
				return nil, err
			}
		}
		// Default primary user to the caller for non-operator
		// principals. Operators may name a user explicitly.
		primary := ids.UserID(in.Body.PrimaryUserID)
		if primary == "" && !p.IsOperator() {
			primary = p.UserID
		}
		app, err := d.Onboarding.Create(ctx, cid, eid, primary)
		if err != nil {
			return nil, huma.Error500InternalServerError("create application: " + err.Error())
		}
		// Kick off the saga. The KYC step always runs first; failure
		// to enqueue surfaces as 500 because we'd be returning a row
		// that will never advance - better to fail loudly than to
		// leave a stranded application.
		if d.OnboardingEngine != nil {
			if err := d.OnboardingEngine.InsertOnboardingStep(ctx, onboarding.StepArgs{
				ApplicationID: string(app.ID),
				Step:          string(onboarding.StepKYC),
			}); err != nil {
				return nil, huma.Error500InternalServerError("enqueue first step: " + err.Error())
			}
		}
		out := &applicationOutput{}
		out.Body.Application = toApplicationDTO(app)
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "listApplications",
		Method:      http.MethodGet,
		Path:        "/v1/applications",
		Summary:     "List applications",
		Tags:        []string{"applications"},
	}, func(ctx context.Context, in *listApplicationsInput) (*listApplicationsOutput, error) {
		p, err := requirePrincipal(ctx)
		if err != nil {
			return nil, err
		}
		filter := onboarding.ListFilter{
			Status: onboarding.Status(in.Status),
			Limit:  in.Limit,
		}
		// Non-operators are always scoped to their customer.
		if !p.IsOperator() {
			cid, err := resolveCustomerFromInput(ctx, in.CustomerID)
			if err != nil {
				return nil, err
			}
			filter.CustomerID = cid
		} else if in.CustomerID != "" {
			filter.CustomerID = ids.CustomerID(in.CustomerID)
		}
		list, err := d.Onboarding.List(ctx, filter)
		if err != nil {
			return nil, huma.Error500InternalServerError(err.Error())
		}
		out := &listApplicationsOutput{}
		out.Body.Applications = make([]applicationDTO, 0, len(list))
		for i := range list {
			out.Body.Applications = append(out.Body.Applications, toApplicationDTO(&list[i]))
		}
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "getApplication",
		Method:      http.MethodGet,
		Path:        "/v1/applications/{id}",
		Summary:     "Fetch an application",
		Tags:        []string{"applications"},
	}, func(ctx context.Context, in *applicationByIDInput) (*applicationOutput, error) {
		p, err := requirePrincipal(ctx)
		if err != nil {
			return nil, err
		}
		app, err := d.Onboarding.Get(ctx, ids.ApplicationID(in.ID))
		if err != nil {
			if errors.Is(err, onboarding.ErrNotFound) {
				return nil, huma.Error404NotFound("application not found")
			}
			return nil, huma.Error500InternalServerError(err.Error())
		}
		if err := assertCustomerAccess(p, app.CustomerID); err != nil {
			return nil, err
		}
		out := &applicationOutput{}
		out.Body.Application = toApplicationDTO(app)
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "resumeApplication",
		Method:      http.MethodPost,
		Path:        "/v1/applications/{id}/resume",
		Summary:     "Operator: re-enqueue the saga from a given step",
		Description: "Records an operator outcome, clears decline/review state, and enqueues the chosen step.",
		Tags:        []string{"applications"},
	}, func(ctx context.Context, in *resumeApplicationInput) (*applicationOutput, error) {
		p, err := requireOperator(ctx, "ops")
		if err != nil {
			return nil, err
		}
		step := onboarding.Step(in.Body.Step)
		if step == "" {
			return nil, huma.Error400BadRequest("step is required")
		}
		appID := ids.ApplicationID(in.ID)
		// Make sure it exists first; gives a clean 404 vs a 500 from
		// the UPDATE no-op'ing.
		if _, err := d.Onboarding.Get(ctx, appID); err != nil {
			if errors.Is(err, onboarding.ErrNotFound) {
				return nil, huma.Error404NotFound("application not found")
			}
			return nil, huma.Error500InternalServerError(err.Error())
		}
		if err := d.Onboarding.ResumeAt(ctx, appID, step, string(p.OperatorID), in.Body.Reason); err != nil {
			return nil, huma.Error500InternalServerError(err.Error())
		}
		if d.OnboardingEngine != nil {
			if err := d.OnboardingEngine.InsertOnboardingStep(ctx, onboarding.StepArgs{
				ApplicationID: string(appID),
				Step:          string(step),
			}); err != nil {
				return nil, huma.Error500InternalServerError("enqueue resumed step: " + err.Error())
			}
		}
		app, err := d.Onboarding.Get(ctx, appID)
		if err != nil {
			return nil, huma.Error500InternalServerError(err.Error())
		}
		out := &applicationOutput{}
		out.Body.Application = toApplicationDTO(app)
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "declineApplication",
		Method:      http.MethodPost,
		Path:        "/v1/applications/{id}/decline",
		Summary:     "Operator: terminally decline an application",
		Tags:        []string{"applications"},
	}, func(ctx context.Context, in *declineApplicationInput) (*applicationOutput, error) {
		p, err := requireOperator(ctx, "ops")
		if err != nil {
			return nil, err
		}
		appID := ids.ApplicationID(in.ID)
		if _, err := d.Onboarding.Get(ctx, appID); err != nil {
			if errors.Is(err, onboarding.ErrNotFound) {
				return nil, huma.Error404NotFound("application not found")
			}
			return nil, huma.Error500InternalServerError(err.Error())
		}
		if in.Body.Reason == "" {
			return nil, huma.Error400BadRequest("reason is required")
		}
		if err := d.Onboarding.Decline(ctx, appID, string(p.OperatorID), in.Body.Reason); err != nil {
			return nil, huma.Error500InternalServerError(err.Error())
		}
		app, err := d.Onboarding.Get(ctx, appID)
		if err != nil {
			return nil, huma.Error500InternalServerError(err.Error())
		}
		out := &applicationOutput{}
		out.Body.Application = toApplicationDTO(app)
		return out, nil
	})
}
