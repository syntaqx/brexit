package httpapi

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/syntaqx/brexit/internal/platform/authn"
	"github.com/syntaqx/brexit/internal/platform/tenancy"
)

// ---- DTOs ----

type meMembershipDTO struct {
	CustomerID   string            `json:"customer_id"`
	CustomerRole string            `json:"customer_role"`
	Entities     []meEntityRoleDTO `json:"entities,omitempty"`
}

type meEntityRoleDTO struct {
	LegalEntityID string `json:"legal_entity_id"`
	EntityRole    string `json:"entity_role"`
}

type meOutput struct {
	Body struct {
		Kind          string            `json:"kind"`
		UserID        string            `json:"user_id,omitempty"`
		OperatorID    string            `json:"operator_id,omitempty"`
		Email         string            `json:"email"`
		Memberships   []meMembershipDTO `json:"memberships,omitempty"`
		OperatorRoles []string          `json:"operator_roles,omitempty"`
		CustomerScope string            `json:"customer_scope,omitempty"`
	}
}

func registerMe(api huma.API, _ Deps) {
	huma.Register(api, huma.Operation{
		OperationID: "getMe",
		Method:      http.MethodGet,
		Path:        "/v1/me",
		Summary:     "Return the authenticated principal",
		Description: "Resolves the bearer token to its Brexit principal. Useful for verifying " +
			"that a freshly issued token is wired up correctly and to discover the " +
			"customer + entity scopes a user can act on.",
		Tags: []string{"meta"},
	}, func(ctx context.Context, _ *struct{}) (*meOutput, error) {
		p, err := tenancy.MustPrincipal(ctx)
		if err != nil {
			return nil, huma.Error401Unauthorized("authentication required")
		}
		out := &meOutput{}
		out.Body.Kind = string(p.Kind)
		out.Body.Email = p.Email
		switch p.Kind {
		case authn.PrincipalUser:
			out.Body.UserID = string(p.UserID)
			if p.CustomerScope != "" {
				out.Body.CustomerScope = string(p.CustomerScope)
			}
			for _, m := range p.Memberships {
				dto := meMembershipDTO{
					CustomerID:   string(m.CustomerID),
					CustomerRole: m.CustomerRole,
				}
				for _, ea := range m.Entities {
					dto.Entities = append(dto.Entities, meEntityRoleDTO{
						LegalEntityID: string(ea.LegalEntityID),
						EntityRole:    ea.EntityRole,
					})
				}
				out.Body.Memberships = append(out.Body.Memberships, dto)
			}
		case authn.PrincipalOperator:
			out.Body.OperatorID = string(p.OperatorID)
			out.Body.OperatorRoles = p.OperatorRoles
		}
		return out, nil
	})
}
