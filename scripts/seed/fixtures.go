// fixtures.go adds the demo accounts beyond the original Acme tenant so
// the UI has variety: Hilltop / Lattice / Globex / Northwind customers
// from the playground scenarios, plus four Sudo operators (admin /
// ops / crm / viewer). All
// inserts are idempotent.
//
// Signups are disabled in the auth path, so every account anyone signs
// in as must come from this file or upsertDemoTenant. The local SSO
// adapter accepts code="local:<email>" so the login UI can present a
// picker of the emails below; the lookup-only auth handler then mints
// a session bearer for the matched row.

package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/syntaqx/brexit/internal/platform/authn"
	"github.com/syntaqx/brexit/internal/platform/ids"
)

// customerFixture is the seed definition for one demo customer + its
// primary legal entity + the users granted access to it.
type customerFixture struct {
	Domain         string
	LegalName      string
	EntityName     string
	EntityType     string // 'corp', 'llc', 'ltd', 'sole_prop'
	Country        string // ISO 3166-1 alpha-2
	LifecycleStage string // pipeline_stages.name (e.g. "won", "qualified")
	Users          []userFixture
}

type userFixture struct {
	Email        string
	FirstName    string
	LastName     string
	CustomerRole string // owner / admin / manager / employee / bookkeeper
	EntityRole   string // admin / manager / cardholder / accountant / viewer
}

type operatorFixture struct {
	Email string
	Name  string
	Roles []string // e.g. ["admin"], ["viewer"], ["fraud_ops"]
}

// extraCustomers are the four demo customers beyond Acme (which is
// seeded by upsertDemoTenant). Roles deliberately vary so the UI can
// demonstrate per-role access patterns.
var extraCustomers = []customerFixture{
	{
		Domain:         "hilltop-coffee.example",
		LegalName:      "Hilltop Coffee Co.",
		EntityName:     "Hilltop Coffee Co.",
		EntityType:     "llc",
		Country:        "US",
		LifecycleStage: "won",
		Users: []userFixture{
			{Email: "demo+hilltop-owner@brexit.dev", FirstName: "Mara", LastName: "Hill", CustomerRole: "owner", EntityRole: "admin"},
			{Email: "demo+hilltop-staff@brexit.dev", FirstName: "Theo", LastName: "Brewer", CustomerRole: "employee", EntityRole: "cardholder"},
		},
	},
	{
		Domain:         "lattice-ai.example",
		LegalName:      "Lattice AI Labs, Inc.",
		EntityName:     "Lattice AI Labs, Inc.",
		EntityType:     "corp",
		Country:        "US",
		LifecycleStage: "won",
		Users: []userFixture{
			{Email: "demo+lattice-owner@brexit.dev", FirstName: "Priya", LastName: "Rao", CustomerRole: "owner", EntityRole: "admin"},
			{Email: "demo+lattice-manager@brexit.dev", FirstName: "Sam", LastName: "Okafor", CustomerRole: "manager", EntityRole: "manager"},
			{Email: "demo+lattice-bookkeeper@brexit.dev", FirstName: "Avery", LastName: "Chen", CustomerRole: "bookkeeper", EntityRole: "accountant"},
		},
	},
	{
		Domain:         "globex-holdings.example",
		LegalName:      "Globex Holdings",
		EntityName:     "Globex Holdings",
		EntityType:     "corp",
		Country:        "US",
		LifecycleStage: "underwriting",
		Users: []userFixture{
			{Email: "demo+globex-owner@brexit.dev", FirstName: "Hank", LastName: "Scorpio", CustomerRole: "owner", EntityRole: "admin"},
		},
	},
	{
		Domain:         "northwind-trading.example",
		LegalName:      "Northwind Trading Co.",
		EntityName:     "Northwind Trading Co.",
		EntityType:     "corp",
		Country:        "US",
		LifecycleStage: "won",
		Users: []userFixture{
			{Email: "demo+northwind-owner@brexit.dev", FirstName: "Rita", LastName: "Vasquez", CustomerRole: "owner", EntityRole: "admin"},
		},
	},
}

// operators are the Sudo identities. Four distinct roles are seeded
// so the role-gated nav and per-action permission checks can be
// demonstrated end-to-end:
//
//   - admin   - full access; impersonation, adapter switching, all queues
//   - ops     - money-movement queues (fraud, disputes, applications,
//     adapter overrides) but no CRM editing
//   - crm     - pipeline, customers, contacts, cases, activities, notes;
//     no fraud / adapter / impersonation surfaces
//   - viewer  - read-only across everything; no mutating actions
var operators = []operatorFixture{
	{Email: "ops+admin@brexit.dev", Name: "Ops Admin", Roles: []string{"admin"}},
	{Email: "ops+ops@brexit.dev", Name: "Ops Specialist", Roles: []string{"ops"}},
	{Email: "ops+crm@brexit.dev", Name: "CRM Specialist", Roles: []string{"crm"}},
	{Email: "ops+viewer@brexit.dev", Name: "Ops Viewer", Roles: []string{"viewer"}},
}

// seedExtraTenants runs after the Acme path and inserts the additional
// customers + operators above. Idempotent: returns the per-user tokens
// that were minted on this run (existing tokens are not re-issued).
func seedExtraTenants(ctx context.Context, pool *pgxpool.Pool, log *slog.Logger) ([]string, error) {
	var lines []string

	for _, fx := range extraCustomers {
		cid, eid, err := upsertCustomerFromFixture(ctx, pool, fx)
		if err != nil {
			return nil, fmt.Errorf("upsert customer %s: %w", fx.Domain, err)
		}
		log.Info("demo customer ready",
			"domain", fx.Domain, "customer", cid, "entity", eid,
			"users", len(fx.Users))

		for _, u := range fx.Users {
			uid, err := upsertUserFromFixture(ctx, pool, u)
			if err != nil {
				return nil, fmt.Errorf("upsert user %s: %w", u.Email, err)
			}
			if err := ensureMembershipFromFixture(ctx, pool, cid, eid, uid, u); err != nil {
				return nil, fmt.Errorf("membership %s: %w", u.Email, err)
			}
			tok, minted, err := ensureUserToken(ctx, pool, cid, uid, "demo seed token")
			if err != nil {
				return nil, fmt.Errorf("token %s: %w", u.Email, err)
			}
			if minted {
				lines = append(lines, fmt.Sprintf("%-44s  customer=%s  role=%s  token=%s",
					u.Email, fx.Domain, u.CustomerRole, tok))
			} else {
				lines = append(lines, fmt.Sprintf("%-44s  customer=%s  role=%s  token=(already issued)",
					u.Email, fx.Domain, u.CustomerRole))
			}
		}
	}

	for _, op := range operators {
		opID, err := upsertOperatorFromFixture(ctx, pool, op)
		if err != nil {
			return nil, fmt.Errorf("upsert operator %s: %w", op.Email, err)
		}
		log.Info("demo operator ready",
			"email", op.Email, "operator", opID, "roles", strings.Join(op.Roles, ","))
		lines = append(lines, fmt.Sprintf("%-44s  sudo operator           roles=%s  login=POST /v1/auth/sso/exchange surface=sudo code=local:%s",
			op.Email, strings.Join(op.Roles, ","), op.Email))
	}

	return lines, nil
}

func upsertCustomerFromFixture(ctx context.Context, pool *pgxpool.Pool, fx customerFixture) (ids.CustomerID, ids.LegalEntityID, error) {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return "", "", err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	// customer
	var cid string
	err = tx.QueryRow(ctx,
		`SELECT id FROM customers WHERE primary_domain = $1`, fx.Domain,
	).Scan(&cid)
	if errors.Is(err, pgx.ErrNoRows) {
		cid = string(ids.NewCustomerID())
		stage := fx.LifecycleStage
		if stage == "" {
			stage = "active"
		}
		if _, err := tx.Exec(ctx, `
            INSERT INTO customers (id, legal_name, primary_domain, lifecycle_stage)
            VALUES ($1, $2, $3, $4)
        `, cid, fx.LegalName, fx.Domain, stage); err != nil {
			return "", "", err
		}
	} else if err != nil {
		return "", "", err
	}

	// primary entity
	var eid string
	err = tx.QueryRow(ctx,
		`SELECT id FROM legal_entities WHERE customer_id = $1 AND is_primary = true`, cid,
	).Scan(&eid)
	if errors.Is(err, pgx.ErrNoRows) {
		eid = string(ids.NewLegalEntityID())
		entityType := fx.EntityType
		if entityType == "" {
			entityType = "corp"
		}
		country := fx.Country
		if country == "" {
			country = "US"
		}
		if _, err := tx.Exec(ctx, `
            INSERT INTO legal_entities (
                id, customer_id, legal_name, entity_type, country, is_primary, status
            ) VALUES ($1, $2, $3, $4, $5, true, 'active')
        `, eid, cid, fx.EntityName, entityType, country); err != nil {
			return "", "", err
		}
	} else if err != nil {
		return "", "", err
	}

	if err := tx.Commit(ctx); err != nil {
		return "", "", err
	}
	return ids.CustomerID(cid), ids.LegalEntityID(eid), nil
}

func upsertUserFromFixture(ctx context.Context, pool *pgxpool.Pool, u userFixture) (ids.UserID, error) {
	var id string
	err := pool.QueryRow(ctx,
		`SELECT id FROM users WHERE lower(email) = lower($1)`, u.Email,
	).Scan(&id)
	if err == nil {
		return ids.UserID(id), nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return "", err
	}
	id = string(ids.NewUserID())
	_, err = pool.Exec(ctx, `
        INSERT INTO users (id, email, first_name, last_name)
        VALUES ($1, $2, NULLIF($3,''), NULLIF($4,''))
    `, id, u.Email, u.FirstName, u.LastName)
	return ids.UserID(id), err
}

func ensureMembershipFromFixture(ctx context.Context, pool *pgxpool.Pool, cid ids.CustomerID, eid ids.LegalEntityID, uid ids.UserID, u userFixture) error {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var membershipID string
	err = tx.QueryRow(ctx,
		`SELECT id FROM memberships WHERE customer_id = $1 AND user_id = $2`,
		string(cid), string(uid),
	).Scan(&membershipID)
	if errors.Is(err, pgx.ErrNoRows) {
		membershipID = string(ids.NewMembershipID())
		role := u.CustomerRole
		if role == "" {
			role = "employee"
		}
		if _, err := tx.Exec(ctx, `
            INSERT INTO memberships (id, customer_id, user_id, customer_role, status, accepted_at)
            VALUES ($1, $2, $3, $4, 'active', now())
        `, membershipID, string(cid), string(uid), role); err != nil {
			return err
		}
	} else if err != nil {
		return err
	}

	entityRole := u.EntityRole
	if entityRole == "" {
		entityRole = "cardholder"
	}
	if _, err := tx.Exec(ctx, `
        INSERT INTO entity_access (id, membership_id, legal_entity_id, entity_role)
        VALUES ($1, $2, $3, $4)
        ON CONFLICT (membership_id, legal_entity_id) DO NOTHING
    `, string(ids.NewEntityAccessID()), membershipID, string(eid), entityRole); err != nil {
		return err
	}

	return tx.Commit(ctx)
}

func upsertOperatorFromFixture(ctx context.Context, pool *pgxpool.Pool, op operatorFixture) (ids.OperatorID, error) {
	var id string
	err := pool.QueryRow(ctx,
		`SELECT id FROM operators WHERE lower(email) = lower($1)`, op.Email,
	).Scan(&id)
	if err == nil {
		// keep existing row but make sure roles/active stay current
		_, err = pool.Exec(ctx, `
            UPDATE operators SET roles = $2, active = true, name = $3 WHERE id = $1
        `, id, op.Roles, op.Name)
		return ids.OperatorID(id), err
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return "", err
	}
	id = string(ids.NewOperatorID())
	_, err = pool.Exec(ctx, `
        INSERT INTO operators (id, email, name, roles, active)
        VALUES ($1, $2, $3, $4, true)
    `, id, op.Email, op.Name, op.Roles)
	return ids.OperatorID(id), err
}

// ensureUserToken is the per-user variant of ensureDemoToken: the
// token is customer-scoped so it can only act on the given customer,
// and the label is shared across users so re-seed runs are idempotent.
func ensureUserToken(ctx context.Context, pool *pgxpool.Pool, cid ids.CustomerID, uid ids.UserID, label string) (string, bool, error) {
	var existing string
	err := pool.QueryRow(ctx, `
        SELECT id FROM api_tokens
        WHERE user_id = $1 AND label = $2 AND revoked_at IS NULL
        LIMIT 1
    `, string(uid), label).Scan(&existing)
	if err == nil {
		return "", false, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return "", false, err
	}

	plaintext, err := authn.GenerateToken()
	if err != nil {
		return "", false, err
	}
	tokenID := "tok_" + plaintext[:12]
	hash := authn.HashToken(plaintext)
	if _, err := pool.Exec(ctx, `
        INSERT INTO api_tokens (id, token_hash, user_id, customer_scope, label)
        VALUES ($1, $2, $3, $4, $5)
    `, tokenID, hash, string(uid), string(cid), label); err != nil {
		return "", false, err
	}
	return plaintext, true, nil
}
