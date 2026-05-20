// Package authn handles bearer-token authentication for the HTTP API.
//
// Two principal kinds exist:
//
//  1. User principals - end users of the customer app. Identified by
//     a row in the users table; carry a list of (customer, role) memberships
//     and per-customer (entity, role) grants. The same token may optionally
//     be scoped to one customer.
//  2. Operator principals - Brexit employees of the Sudo console.
//     Identified by a row in the operators table; carry a flat set of roles.
//
// Tokens are opaque random strings (32 bytes of base64url, ~256 bits). The
// plaintext is shown once at issuance and never persisted; only a SHA-256
// hash is stored in api_tokens. Lookup is O(1) on the hash column.
//
// This package is the boundary; per-request scoping (which customer is
// "current") is the tenancy package's job.
package authn

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/syntaqx/brexit/internal/platform/ids"
)

// ErrInvalidToken is returned when a presented token does not match any
// active row.
var ErrInvalidToken = errors.New("authn: invalid or revoked token")

// PrincipalKind discriminates user vs operator principals.
type PrincipalKind string

const (
	PrincipalUser     PrincipalKind = "user"
	PrincipalOperator PrincipalKind = "operator"
)

// Membership is one (customer, role) pair on a user principal.
type Membership struct {
	CustomerID   ids.CustomerID
	CustomerRole string
	Entities     []EntityAccess
}

// EntityAccess is one (entity, role) grant under a membership.
type EntityAccess struct {
	LegalEntityID ids.LegalEntityID
	EntityRole    string
}

// Principal is the resolved identity of an authenticated request.
//
// For user principals: UserID, Email, and Memberships are populated.
// CustomerScope is non-empty if the token was issued scoped to a single
// customer - in that case the tenancy layer narrows Memberships to that
// customer only.
//
// For operator principals: OperatorID, Email, and OperatorRoles are
// populated. Memberships is nil.
type Principal struct {
	Kind          PrincipalKind
	UserID        ids.UserID
	OperatorID    ids.OperatorID
	Email         string
	Memberships   []Membership
	OperatorRoles []string
	CustomerScope ids.CustomerID // optional token-level customer scope
	TokenID       string
}

// IsOperator reports whether p is an operator principal.
func (p *Principal) IsOperator() bool { return p != nil && p.Kind == PrincipalOperator }

// HasMembership reports whether p has any role on the given customer
// after applying any token-level scope.
func (p *Principal) HasMembership(customerID ids.CustomerID) bool {
	if p == nil || p.Kind != PrincipalUser {
		return false
	}
	if p.CustomerScope != "" && p.CustomerScope != customerID {
		return false
	}
	for _, m := range p.Memberships {
		if m.CustomerID == customerID {
			return true
		}
	}
	return false
}

// Membership returns the membership for the given customer, or nil if
// the principal has none (or is scoped to a different customer).
func (p *Principal) Membership(customerID ids.CustomerID) *Membership {
	if !p.HasMembership(customerID) {
		return nil
	}
	for i := range p.Memberships {
		if p.Memberships[i].CustomerID == customerID {
			return &p.Memberships[i]
		}
	}
	return nil
}

// Authenticator resolves a bearer token to a Principal.
type Authenticator interface {
	Authenticate(ctx context.Context, token string) (*Principal, error)
}

// HashToken returns the SHA-256 hash of a plaintext token. Exposed so
// the seed script and the (future) token-issuance API can compute the
// same value at insert time.
func HashToken(plaintext string) []byte {
	sum := sha256.Sum256([]byte(plaintext))
	return sum[:]
}

// GenerateToken returns a fresh URL-safe opaque token (~256 bits of
// entropy) suitable as a bearer credential. Callers must store only
// HashToken(t) and surface the plaintext exactly once.
func GenerateToken() (string, error) {
	var buf [32]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(buf[:]), nil
}

// IssueTokenRequest describes a token to mint. Exactly one of UserID
// or OperatorID must be set, enforced by the api_tokens CHECK constraint.
type IssueTokenRequest struct {
	UserID        ids.UserID
	OperatorID    ids.OperatorID
	CustomerScope ids.CustomerID // optional, narrows the token to one customer
	Label         string         // human-readable, e.g. "CI bot", "iPhone"
}

// IssuedToken is returned exactly once at mint time.
type IssuedToken struct {
	ID        string
	Plaintext string
	Label     string
	CreatedAt time.Time
}

// Issuer mints new bearer tokens.
type Issuer interface {
	Issue(ctx context.Context, req IssueTokenRequest) (*IssuedToken, error)
	Revoke(ctx context.Context, tokenID string) error
}

// Issue creates a new bearer token row. The plaintext is returned only
// on this call and is not recoverable thereafter.
func (a *PostgresAuthenticator) Issue(ctx context.Context, req IssueTokenRequest) (*IssuedToken, error) {
	if (req.UserID == "") == (req.OperatorID == "") {
		return nil, errors.New("authn.Issue: exactly one of UserID or OperatorID must be set")
	}
	if req.Label == "" {
		return nil, errors.New("authn.Issue: label is required")
	}
	plaintext, err := GenerateToken()
	if err != nil {
		return nil, err
	}
	id := "tok_" + plaintext[:12]
	hash := HashToken(plaintext)
	var (
		userID, operatorID, scope *string
	)
	if req.UserID != "" {
		s := string(req.UserID)
		userID = &s
	}
	if req.OperatorID != "" {
		s := string(req.OperatorID)
		operatorID = &s
	}
	if req.CustomerScope != "" {
		s := string(req.CustomerScope)
		scope = &s
	}
	var createdAt time.Time
	if err := a.pool.QueryRow(ctx, `
		INSERT INTO api_tokens (id, token_hash, user_id, operator_id, customer_scope, label)
		VALUES ($1, $2, $3, $4, $5, $6)
		RETURNING created_at
	`, id, hash, userID, operatorID, scope, req.Label).Scan(&createdAt); err != nil {
		return nil, err
	}
	return &IssuedToken{ID: id, Plaintext: plaintext, Label: req.Label, CreatedAt: createdAt}, nil
}

// Revoke marks a token revoked. Idempotent - revoking an already-revoked
// token is a no-op.
func (a *PostgresAuthenticator) Revoke(ctx context.Context, tokenID string) error {
	_, err := a.pool.Exec(ctx, `
		UPDATE api_tokens SET revoked_at = now()
		WHERE id = $1 AND revoked_at IS NULL
	`, tokenID)
	return err
}

// PostgresAuthenticator looks tokens up in the api_tokens table and
// hydrates the matching Principal in two follow-up queries
// (memberships + entity_access for users; nothing extra for operators).
//
// Total cost per request: 3 round-trips on a cold path, 0 on a warm
// path once the in-process cache lands. For now we hit Postgres every
// time - the authn path is not the latency-critical hot path; the
// webhook receiver does not run this middleware.
type PostgresAuthenticator struct {
	pool *pgxpool.Pool
}

// NewPostgres returns a Postgres-backed authenticator.
func NewPostgres(pool *pgxpool.Pool) *PostgresAuthenticator {
	return &PostgresAuthenticator{pool: pool}
}

// Authenticate resolves the supplied token to a Principal. On any
// non-system failure (token missing, revoked, malformed) it returns
// ErrInvalidToken so callers cannot distinguish unknown-token from
// revoked-token (per OWASP A07 - no enumeration oracles).
func (a *PostgresAuthenticator) Authenticate(ctx context.Context, token string) (*Principal, error) {
	if token == "" {
		return nil, ErrInvalidToken
	}
	hash := HashToken(token)

	var (
		tokenID     string
		userID      *string
		operatorID  *string
		customerScp *string
	)
	err := a.pool.QueryRow(ctx, `
		SELECT id, user_id, operator_id, customer_scope
		FROM api_tokens
		WHERE token_hash = $1 AND revoked_at IS NULL
	`, hash).Scan(&tokenID, &userID, &operatorID, &customerScp)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrInvalidToken
		}
		return nil, err
	}

	// Best-effort last_used_at refresh. Failures here are ignored - the
	// auth decision has already been made.
	go func(id string) {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_, _ = a.pool.Exec(ctx, `UPDATE api_tokens SET last_used_at = now() WHERE id = $1`, id)
	}(tokenID)

	p := &Principal{TokenID: tokenID}
	if customerScp != nil {
		p.CustomerScope = ids.CustomerID(*customerScp)
	}

	switch {
	case operatorID != nil:
		p.Kind = PrincipalOperator
		p.OperatorID = ids.OperatorID(*operatorID)
		if err := a.hydrateOperator(ctx, p); err != nil {
			return nil, err
		}
	case userID != nil:
		p.Kind = PrincipalUser
		p.UserID = ids.UserID(*userID)
		if err := a.hydrateUser(ctx, p); err != nil {
			return nil, err
		}
	default:
		// CHECK constraint prevents this, but be defensive.
		return nil, ErrInvalidToken
	}
	return p, nil
}

func (a *PostgresAuthenticator) hydrateOperator(ctx context.Context, p *Principal) error {
	if err := a.pool.QueryRow(ctx, `
		SELECT email, roles FROM operators WHERE id = $1 AND active = true
	`, string(p.OperatorID)).Scan(&p.Email, &p.OperatorRoles); err != nil {
		return err
	}

	// Impersonation: when an operator token carries a CustomerScope,
	// synthesize a single owner-equivalent Membership against the
	// scoped customer with every one of its legal entities attached as
	// implicit admin. This lets customer-side handlers (which iterate
	// Memberships to authorise the request) treat the operator as the
	// customer for the duration of the token's life, while the
	// audit trail still attributes every action to the operator via
	// OperatorID + audit_events. See internal/api/impersonation.go for
	// the token-issuing flow.
	if p.CustomerScope == "" {
		return nil
	}
	rows, err := a.pool.Query(ctx, `
		SELECT id FROM legal_entities
		WHERE customer_id = $1 AND COALESCE(status, 'active') = 'active'
		ORDER BY is_primary DESC, id
	`, string(p.CustomerScope))
	if err != nil {
		return err
	}
	defer rows.Close()
	m := Membership{CustomerID: p.CustomerScope, CustomerRole: "owner"}
	for rows.Next() {
		var eid string
		if err := rows.Scan(&eid); err != nil {
			return err
		}
		m.Entities = append(m.Entities, EntityAccess{
			LegalEntityID: ids.LegalEntityID(eid),
			EntityRole:    "admin",
		})
	}
	if err := rows.Err(); err != nil {
		return err
	}
	p.Memberships = append(p.Memberships, m)
	return nil
}

func (a *PostgresAuthenticator) hydrateUser(ctx context.Context, p *Principal) error {
	if err := a.pool.QueryRow(ctx, `
		SELECT email FROM users WHERE id = $1
	`, string(p.UserID)).Scan(&p.Email); err != nil {
		return err
	}

	rows, err := a.pool.Query(ctx, `
		SELECT m.id, m.customer_id, m.customer_role,
		       COALESCE(ea.legal_entity_id, ''), COALESCE(ea.entity_role, '')
		FROM memberships m
		LEFT JOIN entity_access ea ON ea.membership_id = m.id
		WHERE m.user_id = $1 AND m.status = 'active'
		ORDER BY m.customer_id, ea.legal_entity_id
	`, string(p.UserID))
	if err != nil {
		return err
	}
	defer rows.Close()

	byCustomer := make(map[ids.CustomerID]*Membership)
	var order []ids.CustomerID
	for rows.Next() {
		var (
			mID, customerID, customerRole string
			entityID, entityRole          string
		)
		if err := rows.Scan(&mID, &customerID, &customerRole, &entityID, &entityRole); err != nil {
			return err
		}
		cid := ids.CustomerID(customerID)
		m, ok := byCustomer[cid]
		if !ok {
			m = &Membership{CustomerID: cid, CustomerRole: customerRole}
			byCustomer[cid] = m
			order = append(order, cid)
		}
		if entityID != "" {
			m.Entities = append(m.Entities, EntityAccess{
				LegalEntityID: ids.LegalEntityID(entityID),
				EntityRole:    entityRole,
			})
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, cid := range order {
		// Apply token-level customer scope: drop any memberships that
		// don't match.
		if p.CustomerScope != "" && p.CustomerScope != cid {
			continue
		}
		p.Memberships = append(p.Memberships, *byCustomer[cid])
	}
	return nil
}
