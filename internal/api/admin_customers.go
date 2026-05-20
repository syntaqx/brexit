package httpapi

import (
	"context"
	"net/http"
	"strconv"
	"strings"

	"github.com/danielgtaylor/huma/v2"
)

// Operator-facing customer browse + profile endpoints. The Sudo
// console uses these for the customer list landing (no search
// required) and the per-customer profile bridge.
//
// Both are operator-only. Role gating is intentionally loose here -
// any active operator can read; mutating endpoints (impersonate,
// adapter switch, role edits) live under more-restrictive role gates
// elsewhere.

// ---- GET /v1/admin/customers ---------------------------------------

type adminCustomerRow struct {
	ID             string `json:"id"`
	LegalName      string `json:"legal_name"`
	PrimaryDomain  string `json:"primary_domain,omitempty"`
	LifecycleStage string `json:"lifecycle_stage"`
	HealthScore    *int   `json:"health_score,omitempty"`
	EntityCount    int    `json:"entity_count"`
	UserCount      int    `json:"user_count"`
	OpenCases      int    `json:"open_cases"`
	CreatedAt      string `json:"created_at,omitempty"`
}

type adminCustomersListInput struct {
	Stage string `query:"stage" doc:"Optional lifecycle_stage filter (e.g. active, churned, trial)"`
	Q     string `query:"q" doc:"Optional substring filter on legal_name or primary_domain"`
	Limit int    `query:"limit" minimum:"1" maximum:"500"`
}

type adminCustomersListOutput struct {
	Body struct {
		Customers []adminCustomerRow `json:"customers"`
		Total     int                `json:"total"`
	}
}

// ---- GET /v1/admin/customers/{id} ----------------------------------

type adminCustomerProfileInput struct {
	ID string `path:"id"`
}

type adminEntityRow struct {
	ID         string `json:"id"`
	LegalName  string `json:"legal_name"`
	DBA        string `json:"dba,omitempty"`
	Country    string `json:"country"`
	EntityType string `json:"entity_type"`
	IsPrimary  bool   `json:"is_primary"`
	CardCount  int    `json:"card_count"`
}

type adminMemberRow struct {
	UserID       string `json:"user_id"`
	Email        string `json:"email"`
	Name         string `json:"name,omitempty"`
	CustomerRole string `json:"customer_role"`
	Status       string `json:"status"`
}

type adminCaseRow struct {
	ID        string `json:"id"`
	Subject   string `json:"subject"`
	Status    string `json:"status"`
	Priority  string `json:"priority"`
	CreatedAt string `json:"created_at"`
}

type adminCustomerProfileOutput struct {
	Body struct {
		Customer struct {
			ID             string `json:"id"`
			LegalName      string `json:"legal_name"`
			PrimaryDomain  string `json:"primary_domain,omitempty"`
			LifecycleStage string `json:"lifecycle_stage"`
			HealthScore    *int   `json:"health_score,omitempty"`
			CreditLimit    *int64 `json:"credit_limit_minor,omitempty"`
			CreditCurrency string `json:"credit_currency,omitempty"`
			CreatedAt      string `json:"created_at,omitempty"`
		} `json:"customer"`
		Entities []adminEntityRow `json:"entities"`
		Members  []adminMemberRow `json:"members"`
		Cases    []adminCaseRow   `json:"cases"`
		Counts   struct {
			Cards            int `json:"cards"`
			OpenCases        int `json:"open_cases"`
			PendingApprovals int `json:"pending_approvals"`
			Applications     int `json:"applications"`
		} `json:"counts"`
	}
}

func registerAdminCustomers(api huma.API, d Deps) {
	huma.Register(api, huma.Operation{
		OperationID: "adminListCustomers",
		Method:      http.MethodGet,
		Path:        "/v1/admin/customers",
		Summary:     "List customers (operator browse)",
		Description: "Operator-only. Paginated list of all customers with lifecycle stage, " +
			"health score, entity/user/open-case counts. Powers the Sudo customer landing.",
		Tags: []string{"admin"},
	}, func(ctx context.Context, in *adminCustomersListInput) (*adminCustomersListOutput, error) {
		if _, err := requireOperator(ctx, ""); err != nil {
			return nil, err
		}
		if d.DB == nil {
			return nil, huma.Error503ServiceUnavailable("db not configured")
		}
		limit := in.Limit
		if limit <= 0 {
			limit = 50
		}

		// Build a single query with optional filters. We avoid a
		// dynamic IN clause; both filters reduce to simple ILIKE /
		// equality predicates.
		args := []any{limit}
		where := []string{"1=1"}
		if s := strings.TrimSpace(in.Stage); s != "" {
			args = append(args, s)
			where = append(where, "c.lifecycle_stage = $"+strconv.Itoa(len(args)))
		}
		if q := strings.TrimSpace(in.Q); q != "" {
			args = append(args, "%"+strings.ToLower(q)+"%")
			where = append(where, "(lower(c.legal_name) LIKE $"+strconv.Itoa(len(args))+
				" OR lower(COALESCE(c.primary_domain,'')) LIKE $"+strconv.Itoa(len(args))+")")
		}
		sql := `
			SELECT c.id, c.legal_name, COALESCE(c.primary_domain,''),
			       c.lifecycle_stage, c.health_score,
			       COALESCE((SELECT count(*) FROM legal_entities le WHERE le.customer_id = c.id AND le.status='active'),0) AS ent_count,
			       COALESCE((SELECT count(*) FROM memberships m WHERE m.customer_id = c.id AND m.status='active'),0) AS user_count,
			       COALESCE((SELECT count(*) FROM cases ca WHERE ca.customer_id = c.id AND ca.status IN ('open','pending')),0) AS open_cases,
			       to_char(c.created_at AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS"Z"')
			  FROM customers c
			 WHERE ` + strings.Join(where, " AND ") + `
			 ORDER BY c.legal_name
			 LIMIT $1`

		rows, err := d.DB.Query(ctx, sql, args...)
		if err != nil {
			return nil, huma.Error500InternalServerError(err.Error())
		}
		defer rows.Close()
		out := &adminCustomersListOutput{}
		out.Body.Customers = []adminCustomerRow{}
		for rows.Next() {
			var r adminCustomerRow
			if err := rows.Scan(&r.ID, &r.LegalName, &r.PrimaryDomain,
				&r.LifecycleStage, &r.HealthScore,
				&r.EntityCount, &r.UserCount, &r.OpenCases, &r.CreatedAt); err != nil {
				return nil, huma.Error500InternalServerError(err.Error())
			}
			out.Body.Customers = append(out.Body.Customers, r)
		}
		out.Body.Total = len(out.Body.Customers)
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "adminGetCustomer",
		Method:      http.MethodGet,
		Path:        "/v1/admin/customers/{id}",
		Summary:     "Customer profile bridge",
		Description: "Operator-only. Full profile for a single customer: entities, members, " +
			"open cases, and key counts. One round-trip behind the Sudo profile page.",
		Tags: []string{"admin"},
	}, func(ctx context.Context, in *adminCustomerProfileInput) (*adminCustomerProfileOutput, error) {
		if _, err := requireOperator(ctx, ""); err != nil {
			return nil, err
		}
		if d.DB == nil {
			return nil, huma.Error503ServiceUnavailable("db not configured")
		}

		out := &adminCustomerProfileOutput{}
		err := d.DB.QueryRow(ctx, `
			SELECT id, legal_name, COALESCE(primary_domain,''), lifecycle_stage,
			       health_score, credit_limit_minor, COALESCE(credit_currency,''),
			       to_char(created_at AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS"Z"')
			  FROM customers WHERE id = $1
		`, in.ID).Scan(
			&out.Body.Customer.ID, &out.Body.Customer.LegalName,
			&out.Body.Customer.PrimaryDomain, &out.Body.Customer.LifecycleStage,
			&out.Body.Customer.HealthScore, &out.Body.Customer.CreditLimit,
			&out.Body.Customer.CreditCurrency, &out.Body.Customer.CreatedAt,
		)
		if err != nil {
			return nil, huma.Error404NotFound("customer not found")
		}

		// Entities.
		out.Body.Entities = []adminEntityRow{}
		if rows, err := d.DB.Query(ctx, `
			SELECT le.id, le.legal_name, COALESCE(le.dba,''), le.country, le.entity_type, le.is_primary,
			       COALESCE((SELECT count(*) FROM local.cards c WHERE c.legal_entity_id = le.id),0)
			  FROM legal_entities le
			 WHERE le.customer_id = $1 AND le.status='active'
			 ORDER BY le.is_primary DESC, le.legal_name
		`, in.ID); err == nil {
			for rows.Next() {
				var e adminEntityRow
				if err := rows.Scan(&e.ID, &e.LegalName, &e.DBA, &e.Country, &e.EntityType, &e.IsPrimary, &e.CardCount); err == nil {
					out.Body.Entities = append(out.Body.Entities, e)
					out.Body.Counts.Cards += e.CardCount
				}
			}
			rows.Close()
		}

		// Members.
		out.Body.Members = []adminMemberRow{}
		if rows, err := d.DB.Query(ctx, `
			SELECT u.id, u.email,
			       COALESCE(NULLIF(TRIM(u.first_name||' '||u.last_name),''),''),
			       m.customer_role, m.status
			  FROM memberships m
			  JOIN users u ON u.id = m.user_id
			 WHERE m.customer_id = $1
			 ORDER BY m.customer_role, u.email
		`, in.ID); err == nil {
			for rows.Next() {
				var m adminMemberRow
				if err := rows.Scan(&m.UserID, &m.Email, &m.Name, &m.CustomerRole, &m.Status); err == nil {
					out.Body.Members = append(out.Body.Members, m)
				}
			}
			rows.Close()
		}

		// Cases.
		out.Body.Cases = []adminCaseRow{}
		if rows, err := d.DB.Query(ctx, `
			SELECT id, subject, status, priority,
			       to_char(created_at AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS"Z"')
			  FROM cases
			 WHERE customer_id = $1
			 ORDER BY (status IN ('open','pending')) DESC, created_at DESC
			 LIMIT 25
		`, in.ID); err == nil {
			for rows.Next() {
				var c adminCaseRow
				if err := rows.Scan(&c.ID, &c.Subject, &c.Status, &c.Priority, &c.CreatedAt); err == nil {
					out.Body.Cases = append(out.Body.Cases, c)
					if c.Status == "open" || c.Status == "pending" {
						out.Body.Counts.OpenCases++
					}
				}
			}
			rows.Close()
		}

		_ = d.DB.QueryRow(ctx, `SELECT count(*) FROM approval_requests WHERE customer_id=$1 AND status='pending'`, in.ID).
			Scan(&out.Body.Counts.PendingApprovals)
		_ = d.DB.QueryRow(ctx, `SELECT count(*) FROM applications WHERE customer_id=$1`, in.ID).
			Scan(&out.Body.Counts.Applications)

		return out, nil
	})
}

// (No local itoa: strconv.Itoa is used directly for placeholder
// generation in the customer-list query.)
