package httpapi

import (
	"context"
	"net/http"
	"strings"

	"github.com/danielgtaylor/huma/v2"
)

// Global cross-entity search and queue-depth counters for the Sudo
// operator console. Both are operator-only and read-only.

// ---- /v1/admin/search?q= --------------------------------------------

type adminSearchInput struct {
	Q     string `query:"q" minLength:"2" doc:"Substring to look up across customers, entities, users, contacts, cards (last4), and cases."`
	Limit int    `query:"limit" minimum:"1" maximum:"100"`
}

type adminSearchHit struct {
	Type       string `json:"type"`
	ID         string `json:"id"`
	Label      string `json:"label"`
	Sublabel   string `json:"sublabel,omitempty"`
	CustomerID string `json:"customer_id,omitempty"`
	Href       string `json:"href"`
}

type adminSearchOutput struct {
	Body struct {
		Hits []adminSearchHit `json:"hits"`
	}
}

func registerAdminSearch(api huma.API, d Deps) {
	huma.Register(api, huma.Operation{
		OperationID: "adminSearch",
		Method:      http.MethodGet,
		Path:        "/v1/admin/search",
		Summary:     "Cross-entity operator search",
		Description: "Operator-only. Returns a flat hit list across customers, entities, users, cards (last4 exact match), cases, and contacts. Powers Sudo's ⌘K palette.",
		Tags:        []string{"admin"},
	}, func(ctx context.Context, in *adminSearchInput) (*adminSearchOutput, error) {
		if _, err := requireOperator(ctx, ""); err != nil {
			return nil, err
		}
		if d.DB == nil {
			return nil, huma.Error503ServiceUnavailable("db not configured")
		}
		limit := in.Limit
		if limit <= 0 {
			limit = 25
		}
		q := strings.TrimSpace(in.Q)
		like := "%" + strings.ToLower(q) + "%"
		out := &adminSearchOutput{}
		out.Body.Hits = []adminSearchHit{}

		// Customers.
		rows, err := d.DB.Query(ctx, `
			SELECT id, legal_name, COALESCE(primary_domain,'')
			  FROM customers
			 WHERE lower(legal_name) LIKE $1 OR lower(COALESCE(primary_domain,'')) LIKE $1
			 LIMIT $2
		`, like, limit)
		if err == nil {
			for rows.Next() {
				var h adminSearchHit
				h.Type = "customer"
				if err := rows.Scan(&h.ID, &h.Label, &h.Sublabel); err == nil {
					h.CustomerID = h.ID
					h.Href = "/customers/" + h.ID
					out.Body.Hits = append(out.Body.Hits, h)
				}
			}
			rows.Close()
		}

		// Legal entities.
		rows, err = d.DB.Query(ctx, `
			SELECT id, customer_id, legal_name, COALESCE(dba,'')
			  FROM legal_entities
			 WHERE lower(legal_name) LIKE $1 OR lower(COALESCE(dba,'')) LIKE $1
			 LIMIT $2
		`, like, limit)
		if err == nil {
			for rows.Next() {
				var h adminSearchHit
				h.Type = "legal_entity"
				if err := rows.Scan(&h.ID, &h.CustomerID, &h.Label, &h.Sublabel); err == nil {
					h.Href = "/customers/" + h.CustomerID + "/entities/" + h.ID
					out.Body.Hits = append(out.Body.Hits, h)
				}
			}
			rows.Close()
		}

		// Users.
		rows, err = d.DB.Query(ctx, `
			SELECT id, email, COALESCE(NULLIF(TRIM(first_name||' '||last_name), ''), email)
			  FROM users
			 WHERE lower(email) LIKE $1
			 LIMIT $2
		`, like, limit)
		if err == nil {
			for rows.Next() {
				var h adminSearchHit
				h.Type = "user"
				if err := rows.Scan(&h.ID, &h.Sublabel, &h.Label); err == nil {
					h.Href = "/users/" + h.ID
					out.Body.Hits = append(out.Body.Hits, h)
				}
			}
			rows.Close()
		}

		// Cases.
		rows, err = d.DB.Query(ctx, `
			SELECT id, customer_id, subject, status
			  FROM cases
			 WHERE lower(subject) LIKE $1
			 ORDER BY created_at DESC
			 LIMIT $2
		`, like, limit)
		if err == nil {
			for rows.Next() {
				var h adminSearchHit
				h.Type = "case"
				if err := rows.Scan(&h.ID, &h.CustomerID, &h.Label, &h.Sublabel); err == nil {
					h.Href = "/cases/" + h.ID
					out.Body.Hits = append(out.Body.Hits, h)
				}
			}
			rows.Close()
		}

		// Contacts.
		rows, err = d.DB.Query(ctx, `
			SELECT id, COALESCE(customer_id,''), email,
			       COALESCE(NULLIF(TRIM(first_name||' '||last_name), ''), email)
			  FROM contacts
			 WHERE lower(email) LIKE $1
			    OR lower(COALESCE(first_name||' '||last_name,'')) LIKE $1
			 LIMIT $2
		`, like, limit)
		if err == nil {
			for rows.Next() {
				var h adminSearchHit
				h.Type = "contact"
				if err := rows.Scan(&h.ID, &h.CustomerID, &h.Sublabel, &h.Label); err == nil {
					h.Href = "/contacts/" + h.ID
					out.Body.Hits = append(out.Body.Hits, h)
				}
			}
			rows.Close()
		}

		// Cards by last4 (exact match only - the digits are short
		// enough that a LIKE scan would be noisy).
		if len(q) == 4 && allDigits(q) {
			rows, err = d.DB.Query(ctx, `
				SELECT id, COALESCE(legal_entity_id,''), last4, COALESCE(nickname, type)
				  FROM local.cards
				 WHERE last4 = $1
				 LIMIT $2
			`, q, limit)
			if err == nil {
				for rows.Next() {
					var entityID string
					var h adminSearchHit
					h.Type = "card"
					if err := rows.Scan(&h.ID, &entityID, &h.Sublabel, &h.Label); err == nil {
						h.Href = "/cards/" + h.ID
						out.Body.Hits = append(out.Body.Hits, h)
					}
				}
				rows.Close()
			}
		}

		return out, nil
	})
}

func allDigits(s string) bool {
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// ---- /v1/admin/queues/summary ---------------------------------------

type adminQueueSummaryOutput struct {
	Body struct {
		PendingApplications int `json:"pending_applications"`
		PendingApprovals    int `json:"pending_approvals"`
		UntriagedDeclines   int `json:"untriaged_declines"`
		OpenCases           int `json:"open_cases"`
		OverdueCases        int `json:"overdue_cases"`
	}
}

func registerAdminQueues(api huma.API, d Deps) {
	huma.Register(api, huma.Operation{
		OperationID: "adminQueuesSummary",
		Method:      http.MethodGet,
		Path:        "/v1/admin/queues/summary",
		Summary:     "Operator queue depths",
		Description: "Operator-only. Returns the count of items waiting in each operator queue.",
		Tags:        []string{"admin"},
	}, func(ctx context.Context, _ *struct{}) (*adminQueueSummaryOutput, error) {
		if _, err := requireOperator(ctx, ""); err != nil {
			return nil, err
		}
		if d.DB == nil {
			return nil, huma.Error503ServiceUnavailable("db not configured")
		}
		out := &adminQueueSummaryOutput{}
		_ = d.DB.QueryRow(ctx, `SELECT count(*) FROM applications WHERE status NOT IN ('provisioned','declined')`).Scan(&out.Body.PendingApplications)
		_ = d.DB.QueryRow(ctx, `SELECT count(*) FROM approval_requests WHERE status='pending'`).Scan(&out.Body.PendingApprovals)
		_ = d.DB.QueryRow(ctx, `SELECT count(*) FROM auth_decisions WHERE decision='decline' AND review_state IS NULL`).Scan(&out.Body.UntriagedDeclines)
		_ = d.DB.QueryRow(ctx, `SELECT count(*) FROM cases WHERE status IN ('open','pending')`).Scan(&out.Body.OpenCases)
		_ = d.DB.QueryRow(ctx, `SELECT count(*) FROM cases WHERE status IN ('open','pending') AND sla_first_response_at IS NOT NULL AND sla_first_response_at < now()`).Scan(&out.Body.OverdueCases)
		_ = context.Canceled // keep ctx referenced
		return out, nil
	})
}
