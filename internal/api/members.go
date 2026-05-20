package httpapi

import (
	"context"
	"net/http"
	"strings"

	"github.com/danielgtaylor/huma/v2"
)

// Customer-facing team / member list. Mirrors the operator-side
// admin endpoints but is scoped to the caller's own customer via
// requireCustomer + standard RLS. Used by the customer app's
// /app/members page.

type memberRow struct {
	UserID       string `json:"user_id"`
	Email        string `json:"email"`
	Name         string `json:"name,omitempty"`
	CustomerRole string `json:"customer_role"`
	Status       string `json:"status"`
	AcceptedAt   string `json:"accepted_at,omitempty"`
	Entities     int    `json:"entities"`
}

type listMembersOutput struct {
	Body struct {
		Members []memberRow `json:"members"`
	}
}

type inviteMemberInput struct {
	Body struct {
		Email string `json:"email" format:"email"`
		Role  string `json:"role" enum:"owner,admin,manager,employee,bookkeeper"`
	}
}

type inviteMemberOutput struct {
	Body struct {
		Status string `json:"status"`
		Email  string `json:"email"`
		Role   string `json:"role"`
	}
}

func registerMembers(api huma.API, d Deps) {
	huma.Register(api, huma.Operation{
		OperationID: "listMembers",
		Method:      http.MethodGet,
		Path:        "/v1/members",
		Summary:     "List members of the current customer",
		Description: "Returns every membership at the caller's customer with " +
			"role and status. Used by the customer-facing Team page.",
		Tags: []string{"members"},
	}, func(ctx context.Context, _ *struct{}) (*listMembersOutput, error) {
		customerID, _, err := requireCustomer(ctx)
		if err != nil {
			return nil, err
		}
		if d.DB == nil {
			return nil, huma.Error503ServiceUnavailable("db not configured")
		}
		rows, err := d.DB.Query(ctx, `
			SELECT u.id, u.email,
			       COALESCE(NULLIF(TRIM(u.first_name||' '||u.last_name),''),''),
			       m.customer_role, m.status,
			       to_char(m.accepted_at AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS"Z"'),
			       COALESCE((SELECT count(*) FROM entity_access ea WHERE ea.membership_id = m.id),0)
			  FROM memberships m
			  JOIN users u ON u.id = m.user_id
			 WHERE m.customer_id = $1
			 ORDER BY m.customer_role, u.email
		`, string(customerID))
		if err != nil {
			return nil, huma.Error500InternalServerError(err.Error())
		}
		defer rows.Close()
		out := &listMembersOutput{}
		out.Body.Members = []memberRow{}
		for rows.Next() {
			var m memberRow
			var accepted *string
			if err := rows.Scan(&m.UserID, &m.Email, &m.Name, &m.CustomerRole, &m.Status, &accepted, &m.Entities); err != nil {
				return nil, huma.Error500InternalServerError(err.Error())
			}
			if accepted != nil {
				m.AcceptedAt = *accepted
			}
			out.Body.Members = append(out.Body.Members, m)
		}
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "inviteMember",
		Method:      http.MethodPost,
		Path:        "/v1/members/invite",
		Summary:     "Invite a new member (stub)",
		Description: "Prototype stub. Logs an audit_events row and returns " +
			"queued; in production this would mint a WorkOS invite, send " +
			"the welcome email via Resend, and create a pending membership.",
		Tags: []string{"members"},
	}, func(ctx context.Context, in *inviteMemberInput) (*inviteMemberOutput, error) {
		customerID, _, err := requireCustomer(ctx)
		if err != nil {
			return nil, err
		}
		email := strings.TrimSpace(strings.ToLower(in.Body.Email))
		if email == "" {
			return nil, huma.Error400BadRequest("email is required")
		}
		if d.DB != nil {
			// Best-effort audit. Failure here doesn't block the
			// (mock) invite - we want the demo to feel responsive.
			_, _ = d.DB.Exec(ctx, `
				INSERT INTO audit_events (actor_type, customer_id, subject_type, subject_id, event_type, payload)
				VALUES ('user', $1, 'membership', $2, 'member.invite_requested',
				        jsonb_build_object('email', $2, 'role', $3))
			`, string(customerID), email, in.Body.Role)
		}
		out := &inviteMemberOutput{}
		out.Body.Status = "queued"
		out.Body.Email = email
		out.Body.Role = in.Body.Role
		return out, nil
	})
}
