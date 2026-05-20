package httpapi

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/syntaqx/brexit/internal/platform/authn"
	"github.com/syntaqx/brexit/internal/platform/ids"
)

// This file holds aggregate / list endpoints that span multiple
// domains: the customer dashboard, the unified transaction history,
// and the /me/summary header-badge counts. Each is a thin SQL
// projection over already-existing tables - no new state.

// ---- /v1/me/summary -------------------------------------------------

type meSummaryOutput struct {
	Body struct {
		PendingApprovals     int `json:"pending_approvals"`
		UnreadNotifications  int `json:"unread_notifications"`
		OpenCases            int `json:"open_cases"`
		UntriagedDeclines    int `json:"untriaged_declines,omitempty"`
		PendingApplications  int `json:"pending_applications,omitempty"`
		EnrichmentReviewSize int `json:"enrichment_review_size,omitempty"`
	}
}

func registerMeSummary(api huma.API, d Deps) {
	huma.Register(api, huma.Operation{
		OperationID: "getMySummary",
		Method:      http.MethodGet,
		Path:        "/v1/me/summary",
		Summary:     "Counts for header badges (approvals, notifications, cases, ...)",
		Description: "Cheap aggregate to drive the bell + sidebar badges without N polling calls.",
		Tags:        []string{"meta"},
	}, func(ctx context.Context, _ *struct{}) (*meSummaryOutput, error) {
		p, err := requirePrincipal(ctx)
		if err != nil {
			return nil, err
		}
		out := &meSummaryOutput{}

		// Notifications (works for both users and operators).
		if d.Inbox != nil {
			if n, err := d.Inbox.UnreadCount(ctx, p.UserID, p.OperatorID); err == nil {
				out.Body.UnreadNotifications = n
			}
		}

		if p.IsOperator() {
			// Operator: queue-style counters.
			if d.DB != nil {
				_ = d.DB.QueryRow(ctx, `SELECT count(*) FROM cases WHERE status IN ('open','pending')`).Scan(&out.Body.OpenCases)
				_ = d.DB.QueryRow(ctx, `SELECT count(*) FROM applications WHERE status NOT IN ('provisioned','declined')`).Scan(&out.Body.PendingApplications)
				_ = d.DB.QueryRow(ctx, `SELECT count(*) FROM approval_requests WHERE status='pending'`).Scan(&out.Body.PendingApprovals)
				_ = d.DB.QueryRow(ctx, `SELECT count(*) FROM auth_decisions WHERE decision='decline' AND review_state IS NULL`).Scan(&out.Body.UntriagedDeclines)
			}
			return out, nil
		}

		// User: scoped to the principal's customer(s).
		customerIDs := principalCustomerIDs(p)
		if len(customerIDs) == 0 {
			return out, nil
		}
		if d.Approvals != nil {
			// ListPending is per-customer; sum across all of the
			// principal's memberships.
			total := 0
			for _, cid := range customerIDs {
				if list, err := d.Approvals.ListPending(ctx, cid, 200); err == nil {
					total += len(list)
				}
			}
			out.Body.PendingApprovals = total
		}
		if d.DB != nil {
			_ = d.DB.QueryRow(ctx, `
				SELECT count(*) FROM cases
				WHERE customer_id = ANY($1::text[]) AND status IN ('open','pending')
			`, stringifyCustomerIDs(customerIDs)).Scan(&out.Body.OpenCases)
		}
		return out, nil
	})
}

// ---- /v1/dashboard --------------------------------------------------

type dashboardEntityDTO struct {
	LegalEntityID string `json:"legal_entity_id"`
	LegalName     string `json:"legal_name"`
	DBA           string `json:"dba,omitempty"`
	Country       string `json:"country"`
	IsPrimary     bool   `json:"is_primary"`
	CardCount     int    `json:"card_count"`
	PostedMinor   int64  `json:"posted_minor"`
	HoldMinor     int64  `json:"hold_minor"`
	Currency      string `json:"currency,omitempty"`
}

type dashboardCustomerDTO struct {
	CustomerID     string               `json:"customer_id"`
	LegalName      string               `json:"legal_name"`
	LifecycleStage string               `json:"lifecycle_stage"`
	Entities       []dashboardEntityDTO `json:"entities"`
}

type dashboardRecentDTO struct {
	Kind          string    `json:"kind"` // 'expense' | 'bill' | 'transaction'
	ID            string    `json:"id"`
	LegalEntityID string    `json:"legal_entity_id"`
	OccurredAt    time.Time `json:"occurred_at"`
	AmountMinor   int64     `json:"amount_minor"`
	Currency      string    `json:"currency"`
	Counterparty  string    `json:"counterparty,omitempty"`
	Status        string    `json:"status,omitempty"`
}

type dashboardOutput struct {
	Body struct {
		Customer            dashboardCustomerDTO `json:"customer"`
		PendingApprovals    int                  `json:"pending_approvals"`
		UnreadNotifications int                  `json:"unread_notifications"`
		OpenCases           int                  `json:"open_cases"`
		Recent              []dashboardRecentDTO `json:"recent"`
	}
}

func registerDashboard(api huma.API, d Deps) {
	huma.Register(api, huma.Operation{
		OperationID: "getDashboard",
		Method:      http.MethodGet,
		Path:        "/v1/dashboard",
		Summary:     "Aggregate customer dashboard",
		Description: "One call that returns per-entity balances + card counts, pending approvals, " +
			"unread notifications, open cases, and the 10 most recent expenses/bills/transactions. " +
			"Eliminates the dashboard waterfall.",
		Tags: []string{"meta"},
	}, func(ctx context.Context, _ *struct{}) (*dashboardOutput, error) {
		p, err := requirePrincipal(ctx)
		if err != nil {
			return nil, err
		}
		if d.DB == nil {
			return nil, huma.Error503ServiceUnavailable("db not configured")
		}
		customerID, _, err := requireCustomer(ctx)
		if err != nil {
			return nil, err
		}

		out := &dashboardOutput{}

		// Customer header.
		var legalName, lifecycle string
		err = d.DB.QueryRow(ctx, `
			SELECT legal_name, lifecycle_stage FROM customers WHERE id = $1
		`, string(customerID)).Scan(&legalName, &lifecycle)
		if err != nil {
			return nil, huma.Error404NotFound("customer not found")
		}
		out.Body.Customer.CustomerID = string(customerID)
		out.Body.Customer.LegalName = legalName
		out.Body.Customer.LifecycleStage = lifecycle

		// Entities + per-entity card count + balances (sum across
		// USD-typed asset/liability accounts is good enough for a
		// dashboard; the ledger module owns precise per-currency
		// roll-ups).
		rows, err := d.DB.Query(ctx, `
			SELECT le.id, le.legal_name, COALESCE(le.dba,''), le.country, le.is_primary,
			       COALESCE((SELECT count(*) FROM local.cards c WHERE c.legal_entity_id = le.id), 0) AS card_count,
			       COALESCE((SELECT sum(posted_minor) FROM ledger_account_balances b
			                 JOIN ledger_accounts a ON a.id = b.account_id
			                 WHERE a.legal_entity_id = le.id), 0) AS posted_minor,
			       COALESCE((SELECT sum(hold_minor) FROM ledger_account_balances b
			                 JOIN ledger_accounts a ON a.id = b.account_id
			                 WHERE a.legal_entity_id = le.id), 0) AS hold_minor,
			       COALESCE((SELECT b.currency FROM ledger_account_balances b
			                 JOIN ledger_accounts a ON a.id = b.account_id
			                 WHERE a.legal_entity_id = le.id LIMIT 1), 'USD') AS currency
			FROM legal_entities le
			WHERE le.customer_id = $1 AND le.status = 'active'
			ORDER BY le.is_primary DESC, le.legal_name
		`, string(customerID))
		if err != nil {
			return nil, huma.Error500InternalServerError(err.Error())
		}
		defer rows.Close()
		accessibleEntities := make(map[ids.LegalEntityID]bool)
		for rows.Next() {
			var e dashboardEntityDTO
			if err := rows.Scan(&e.LegalEntityID, &e.LegalName, &e.DBA, &e.Country, &e.IsPrimary,
				&e.CardCount, &e.PostedMinor, &e.HoldMinor, &e.Currency); err != nil {
				return nil, huma.Error500InternalServerError(err.Error())
			}
			eid := ids.LegalEntityID(e.LegalEntityID)
			if err := assertEntityAccess(p, eid); err != nil {
				continue // hide entities the user can't see
			}
			accessibleEntities[eid] = true
			out.Body.Customer.Entities = append(out.Body.Customer.Entities, e)
		}
		if err := rows.Err(); err != nil {
			return nil, huma.Error500InternalServerError(err.Error())
		}

		// Pending approvals (customer-scoped).
		if d.Approvals != nil {
			if list, err := d.Approvals.ListPending(ctx, customerID, 200); err == nil {
				out.Body.PendingApprovals = len(list)
			}
		}

		// Unread notifications (principal-scoped).
		if d.Inbox != nil {
			if n, err := d.Inbox.UnreadCount(ctx, p.UserID, p.OperatorID); err == nil {
				out.Body.UnreadNotifications = n
			}
		}

		// Open cases (customer-scoped).
		_ = d.DB.QueryRow(ctx, `
			SELECT count(*) FROM cases
			WHERE customer_id = $1 AND status IN ('open','pending')
		`, string(customerID)).Scan(&out.Body.OpenCases)

		// Recent activity: 10 most recent expenses + bills + ledger
		// transactions across the principal's accessible entities,
		// unioned and sorted by occurred_at desc.
		entityList := make([]string, 0, len(accessibleEntities))
		for eid := range accessibleEntities {
			entityList = append(entityList, string(eid))
		}
		if len(entityList) > 0 {
			recent, err := loadRecentActivity(ctx, d, entityList, 10)
			if err == nil {
				out.Body.Recent = recent
			}
		}
		return out, nil
	})
}

func loadRecentActivity(ctx context.Context, d Deps, entityIDs []string, limit int) ([]dashboardRecentDTO, error) {
	rows, err := d.DB.Query(ctx, `
		SELECT 'expense' AS kind, id, legal_entity_id, occurred_at,
		       amount_minor, currency,
		       COALESCE(merchant_name,'') AS counterparty, status
		  FROM expenses
		 WHERE legal_entity_id = ANY($1::text[])
		UNION ALL
		SELECT 'bill' AS kind, id, legal_entity_id,
		       COALESCE(scheduled_pay_at, due_at, issued_at, created_at) AS occurred_at,
		       amount_minor, currency,
		       COALESCE(NULLIF(invoice_number,''), vendor_id, '') AS counterparty,
		       status
		  FROM bills
		 WHERE legal_entity_id = ANY($1::text[])
		UNION ALL
		SELECT 'transaction' AS kind, t.id, t.legal_entity_id,
		       COALESCE(t.posted_at, t.occurred_at, t.created_at) AS occurred_at,
		       COALESCE((SELECT max(amount_minor) FROM ledger_entries e WHERE e.transaction_id = t.id), 0) AS amount_minor,
		       COALESCE((SELECT max(currency) FROM ledger_entries e WHERE e.transaction_id = t.id), '') AS currency,
		       COALESCE(t.memo,'') AS counterparty,
		       t.status
		  FROM ledger_transactions t
		 WHERE t.legal_entity_id = ANY($1::text[]) AND t.status != 'voided'
		UNION ALL
		-- Auth decisions surface holds (the playground simulate-auth
		-- path stops at PlaceHold; without this union the dashboard
		-- has no signal that simulated card activity ever happened).
		SELECT 'auth' AS kind, id::text, legal_entity_id, decided_at AS occurred_at,
		       amount_minor, currency,
		       COALESCE(merchant_name,'') AS counterparty,
		       CASE WHEN decision = 'approve' THEN 'pending' ELSE 'declined' END AS status
		  FROM auth_decisions
		 WHERE legal_entity_id = ANY($1::text[])
		ORDER BY occurred_at DESC
		LIMIT $2`, entityIDs, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]dashboardRecentDTO, 0, limit)
	for rows.Next() {
		var r dashboardRecentDTO
		if err := rows.Scan(&r.Kind, &r.ID, &r.LegalEntityID, &r.OccurredAt,
			&r.AmountMinor, &r.Currency, &r.Counterparty, &r.Status); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// ---- /v1/transactions -----------------------------------------------

type transactionListItemDTO struct {
	Kind          string    `json:"kind"`
	ID            string    `json:"id"`
	LegalEntityID string    `json:"legal_entity_id"`
	OccurredAt    time.Time `json:"occurred_at"`
	AmountMinor   int64     `json:"amount_minor"`
	Currency      string    `json:"currency"`
	Counterparty  string    `json:"counterparty,omitempty"`
	Status        string    `json:"status,omitempty"`
	Type          string    `json:"type,omitempty"`
	Memo          string    `json:"memo,omitempty"`
	ExternalRef   string    `json:"external_ref,omitempty"`
}

type listTransactionsInput struct {
	LegalEntityID string `query:"legal_entity_id"`
	Kind          string `query:"kind" enum:",transaction,auth,expense,bill"`
	Since         string `query:"since" doc:"RFC 3339 timestamp"`
	Until         string `query:"until" doc:"RFC 3339 timestamp"`
	Limit         int    `query:"limit" minimum:"1" maximum:"500"`
}

type listTransactionsOutput struct {
	Body struct {
		Transactions []transactionListItemDTO `json:"transactions"`
	}
}

func registerTransactions(api huma.API, d Deps) {
	huma.Register(api, huma.Operation{
		OperationID: "listTransactions",
		Method:      http.MethodGet,
		Path:        "/v1/transactions",
		Summary:     "Unified transaction history across cards, transfers, expenses and bills",
		Description: "Returns ledger transactions, expenses and bills unioned together, newest first. " +
			"Filterable by legal_entity_id, kind (transaction|expense|bill), and date range.",
		Tags: []string{"transactions"},
	}, func(ctx context.Context, in *listTransactionsInput) (*listTransactionsOutput, error) {
		p, err := requirePrincipal(ctx)
		if err != nil {
			return nil, err
		}
		if d.DB == nil {
			return nil, huma.Error503ServiceUnavailable("db not configured")
		}
		limit := in.Limit
		if limit <= 0 {
			limit = 100
		}

		// Resolve the entity scope. If the caller passed
		// legal_entity_id, validate access; otherwise enumerate every
		// entity the principal can see for the current customer.
		var entityList []string
		if in.LegalEntityID != "" {
			eid := ids.LegalEntityID(in.LegalEntityID)
			if err := assertEntityAccess(p, eid); err != nil {
				return nil, err
			}
			entityList = []string{in.LegalEntityID}
		} else {
			customerID, _, err := requireCustomer(ctx)
			if err != nil {
				return nil, err
			}
			rows, err := d.DB.Query(ctx, `
				SELECT id FROM legal_entities WHERE customer_id = $1 AND status = 'active'
			`, string(customerID))
			if err != nil {
				return nil, huma.Error500InternalServerError(err.Error())
			}
			for rows.Next() {
				var id string
				if err := rows.Scan(&id); err != nil {
					rows.Close()
					return nil, huma.Error500InternalServerError(err.Error())
				}
				if err := assertEntityAccess(p, ids.LegalEntityID(id)); err == nil {
					entityList = append(entityList, id)
				}
			}
			rows.Close()
		}
		if len(entityList) == 0 {
			out := &listTransactionsOutput{}
			out.Body.Transactions = []transactionListItemDTO{}
			return out, nil
		}

		var since, until time.Time
		if in.Since != "" {
			t, err := time.Parse(time.RFC3339, in.Since)
			if err != nil {
				return nil, huma.Error400BadRequest("since: " + err.Error())
			}
			since = t
		}
		if in.Until != "" {
			t, err := time.Parse(time.RFC3339, in.Until)
			if err != nil {
				return nil, huma.Error400BadRequest("until: " + err.Error())
			}
			until = t
		}

		rows, err := queryUnifiedTransactions(ctx, d, entityList, in.Kind, since, until, limit)
		if err != nil {
			return nil, huma.Error500InternalServerError(err.Error())
		}
		out := &listTransactionsOutput{}
		out.Body.Transactions = rows
		return out, nil
	})
}

func queryUnifiedTransactions(
	ctx context.Context,
	d Deps,
	entityIDs []string,
	kind string,
	since, until time.Time,
	limit int,
) ([]transactionListItemDTO, error) {
	// Build the UNION dynamically so callers can scope to a single
	// kind without paying for the other UNION branches.
	wantTxn := kind == "" || kind == "transaction"
	wantAuth := kind == "" || kind == "auth"
	wantExpense := kind == "" || kind == "expense"
	wantBill := kind == "" || kind == "bill"

	parts := []string{}
	args := []any{entityIDs}
	argIdx := 1 // $1 is entityIDs

	bindTime := func(t time.Time) string {
		argIdx++
		args = append(args, t)
		return "$" + strconv.Itoa(argIdx)
	}

	if wantTxn {
		clause := `(t.legal_entity_id = ANY($1::text[]) AND t.status != 'voided')`
		if !since.IsZero() {
			clause += ` AND COALESCE(t.posted_at, t.occurred_at, t.created_at) >= ` + bindTime(since)
		}
		if !until.IsZero() {
			clause += ` AND COALESCE(t.posted_at, t.occurred_at, t.created_at) < ` + bindTime(until)
		}
		parts = append(parts, `
			SELECT 'transaction' AS kind, t.id, t.legal_entity_id,
			       COALESCE(t.posted_at, t.occurred_at, t.created_at) AS occurred_at,
			       COALESCE((SELECT max(amount_minor) FROM ledger_entries e WHERE e.transaction_id = t.id), 0) AS amount_minor,
			       COALESCE((SELECT max(currency)     FROM ledger_entries e WHERE e.transaction_id = t.id), '') AS currency,
			       COALESCE(t.memo,'') AS counterparty,
			       t.status, t.type AS row_type, COALESCE(t.memo,'') AS memo,
			       COALESCE(t.external_ref,'') AS external_ref
			  FROM ledger_transactions t
			 WHERE `+clause)
	}
	if wantExpense {
		clause := `(legal_entity_id = ANY($1::text[]))`
		if !since.IsZero() {
			clause += ` AND occurred_at >= ` + bindTime(since)
		}
		if !until.IsZero() {
			clause += ` AND occurred_at < ` + bindTime(until)
		}
		parts = append(parts, `
			SELECT 'expense' AS kind, id, legal_entity_id, occurred_at,
			       amount_minor, currency,
			       COALESCE(merchant_name,'') AS counterparty,
			       status, '' AS row_type, COALESCE(description,'') AS memo, '' AS external_ref
			  FROM expenses
			 WHERE `+clause)
	}
	if wantAuth {
		// auth_decisions is the durable hot-path log written by the
		// engine after every approve/decline. Surfacing it here is
		// what makes simulated card activity show up in the
		// customer's transactions feed - the ledger PlaceHold path
		// doesn't post a ledger_transaction row until capture, which
		// the prototype doesn't simulate.
		clause := `(legal_entity_id = ANY($1::text[]))`
		if !since.IsZero() {
			clause += ` AND decided_at >= ` + bindTime(since)
		}
		if !until.IsZero() {
			clause += ` AND decided_at < ` + bindTime(until)
		}
		parts = append(parts, `
			SELECT 'auth' AS kind, id::text, legal_entity_id, decided_at,
			       amount_minor, currency,
			       COALESCE(merchant_name,'') AS counterparty,
			       CASE WHEN decision = 'approve' THEN 'pending' ELSE 'declined' END AS status,
			       'card_auth' AS row_type,
			       COALESCE(decline_reason,'') AS memo,
			       COALESCE(external_ref,'') AS external_ref
			  FROM auth_decisions
			 WHERE `+clause)
	}
	if wantBill {
		clause := `(legal_entity_id = ANY($1::text[]))`
		if !since.IsZero() {
			clause += ` AND COALESCE(scheduled_pay_at, due_at, issued_at, created_at) >= ` + bindTime(since)
		}
		if !until.IsZero() {
			clause += ` AND COALESCE(scheduled_pay_at, due_at, issued_at, created_at) < ` + bindTime(until)
		}
		parts = append(parts, `
			SELECT 'bill' AS kind, id, legal_entity_id,
			       COALESCE(scheduled_pay_at, due_at, issued_at, created_at) AS occurred_at,
			       amount_minor, currency,
			       COALESCE(invoice_number, vendor_id, '') AS counterparty,
			       status, '' AS row_type, COALESCE(description,'') AS memo, '' AS external_ref
			  FROM bills
			 WHERE `+clause)
	}
	if len(parts) == 0 {
		return []transactionListItemDTO{}, nil
	}
	argIdx++
	args = append(args, limit)
	query := strings.Join(parts, "\nUNION ALL\n") + "\nORDER BY occurred_at DESC LIMIT $" + strconv.Itoa(argIdx)

	pgRows, err := d.DB.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer pgRows.Close()
	out := make([]transactionListItemDTO, 0, limit)
	for pgRows.Next() {
		var (
			row     transactionListItemDTO
			rowType string
		)
		if err := pgRows.Scan(&row.Kind, &row.ID, &row.LegalEntityID, &row.OccurredAt,
			&row.AmountMinor, &row.Currency, &row.Counterparty,
			&row.Status, &rowType, &row.Memo, &row.ExternalRef); err != nil {
			return nil, err
		}
		row.Type = rowType
		out = append(out, row)
	}
	return out, pgRows.Err()
}

// ---- helpers --------------------------------------------------------

func principalCustomerIDs(p *authn.Principal) []ids.CustomerID {
	out := make([]ids.CustomerID, 0, len(p.Memberships))
	for _, m := range p.Memberships {
		if p.CustomerScope != "" && m.CustomerID != p.CustomerScope {
			continue
		}
		out = append(out, m.CustomerID)
	}
	return out
}

func stringifyCustomerIDs(in []ids.CustomerID) []string {
	out := make([]string, 0, len(in))
	for _, id := range in {
		out = append(out, string(id))
	}
	return out
}
