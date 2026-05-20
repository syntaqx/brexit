// Package tenancy resolves the customer + legal-entity scope of a
// request from its authenticated principal, and exposes that scope to
// downstream handlers via context.
//
// The model: a user belongs to one or more
// customers (memberships) and may have per-entity grants under each
// membership. customer_role=owner|admin gets implicit admin on every
// entity unless explicitly downgraded.
//
// Operator principals bypass tenant scoping but every cross-tenant
// read should be logged to audit_events by the handler (we don't do
// the logging here so the handler can include domain-specific context;
// the bypass is observable via Principal.IsOperator()).
package tenancy

import (
	"context"
	"errors"
	"net/http"

	"github.com/syntaqx/brexit/internal/platform/authn"
	"github.com/syntaqx/brexit/internal/platform/ids"
)

// HeaderCustomer is the header clients use to nominate which of their
// customers the request applies to. Required for any endpoint that
// scopes by customer when the principal belongs to more than one.
const HeaderCustomer = "X-Brexit-Customer"

// HeaderEntity is the header clients use to nominate the legal entity
// within the chosen customer. Required for entity-scoped endpoints.
const HeaderEntity = "X-Brexit-Entity"

// Context errors. Handlers translate these into 401/403 at the API
// edge; deeper layers should never produce them.
var (
	ErrUnauthenticated   = errors.New("tenancy: no principal in context")
	ErrCustomerMissing   = errors.New("tenancy: customer scope required")
	ErrCustomerForbidden = errors.New("tenancy: principal has no membership in customer")
	ErrEntityMissing     = errors.New("tenancy: legal entity required")
	ErrEntityForbidden   = errors.New("tenancy: principal has no access to legal entity")
)

type ctxKey int

const (
	keyPrincipal ctxKey = iota + 1
	keyScope
)

// Scope is the resolved (customer, optional entity) the current request
// is operating against. Populated by the tenancy middleware.
type Scope struct {
	CustomerID    ids.CustomerID
	LegalEntityID ids.LegalEntityID
	Membership    *authn.Membership
}

// WithPrincipal stores p on the context. Used by the authn middleware
// and by tests.
func WithPrincipal(ctx context.Context, p *authn.Principal) context.Context {
	return context.WithValue(ctx, keyPrincipal, p)
}

// PrincipalFrom returns the principal on the context, or nil.
func PrincipalFrom(ctx context.Context) *authn.Principal {
	p, _ := ctx.Value(keyPrincipal).(*authn.Principal)
	return p
}

// MustPrincipal returns the principal on the context or ErrUnauthenticated.
func MustPrincipal(ctx context.Context) (*authn.Principal, error) {
	if p := PrincipalFrom(ctx); p != nil {
		return p, nil
	}
	return nil, ErrUnauthenticated
}

// WithScope stores s on the context.
func WithScope(ctx context.Context, s Scope) context.Context {
	return context.WithValue(ctx, keyScope, s)
}

// ScopeFrom returns the scope on the context, or the zero value.
func ScopeFrom(ctx context.Context) Scope {
	s, _ := ctx.Value(keyScope).(Scope)
	return s
}

// ResolveCustomer derives the customer scope for a request. Resolution
// order:
//
//  1. Token-scoped customer (Principal.CustomerScope), if non-empty.
//  2. X-Brexit-Customer header (if present and a membership exists).
//  3. The principal's only membership, if exactly one exists.
//
// Returns ErrCustomerMissing if the principal has multiple memberships
// and no nominated customer; ErrCustomerForbidden if the nominated
// customer is not in the principal's accessible set.
//
// Operator principals skip every check and use the header verbatim
// (the cross-tenant read is audited by the handler).
func ResolveCustomer(p *authn.Principal, headerCustomer string) (ids.CustomerID, *authn.Membership, error) {
	if p == nil {
		return "", nil, ErrUnauthenticated
	}
	if p.IsOperator() {
		if headerCustomer == "" {
			return "", nil, ErrCustomerMissing
		}
		return ids.CustomerID(headerCustomer), nil, nil
	}
	if p.CustomerScope != "" {
		m := p.Membership(p.CustomerScope)
		if m == nil {
			return "", nil, ErrCustomerForbidden
		}
		return p.CustomerScope, m, nil
	}
	if headerCustomer != "" {
		cid := ids.CustomerID(headerCustomer)
		m := p.Membership(cid)
		if m == nil {
			return "", nil, ErrCustomerForbidden
		}
		return cid, m, nil
	}
	if len(p.Memberships) == 1 {
		m := p.Memberships[0]
		return m.CustomerID, &m, nil
	}
	return "", nil, ErrCustomerMissing
}

// ResolveEntity narrows the scope to a specific legal entity. Operators
// pass through verbatim; users must have access via their membership.
//
// customer_role=owner|admin gets implicit admin on every entity (per
// §5.3); other roles require an explicit entity_access row.
func ResolveEntity(p *authn.Principal, m *authn.Membership, headerEntity string) (ids.LegalEntityID, error) {
	if headerEntity == "" {
		return "", ErrEntityMissing
	}
	eid := ids.LegalEntityID(headerEntity)
	if p == nil {
		return "", ErrUnauthenticated
	}
	if p.IsOperator() {
		return eid, nil
	}
	if m == nil {
		return "", ErrEntityForbidden
	}
	if isImplicitAdmin(m.CustomerRole) {
		return eid, nil
	}
	for _, ea := range m.Entities {
		if ea.LegalEntityID == eid {
			return eid, nil
		}
	}
	return "", ErrEntityForbidden
}

func isImplicitAdmin(role string) bool {
	return role == "owner" || role == "admin"
}

// AccessibleEntities returns the list of entity IDs the principal can
// read within the given membership. owner/admin reads "all" - callers
// must combine with a customer-scoped query of legal_entities. Returns
// (nil, true) in that case to signal "no filter".
func AccessibleEntities(p *authn.Principal, m *authn.Membership) (entities []ids.LegalEntityID, all bool) {
	if p == nil {
		return nil, false
	}
	if p.IsOperator() {
		return nil, true
	}
	if m == nil {
		return nil, false
	}
	if isImplicitAdmin(m.CustomerRole) {
		return nil, true
	}
	out := make([]ids.LegalEntityID, 0, len(m.Entities))
	for _, ea := range m.Entities {
		out = append(out, ea.LegalEntityID)
	}
	return out, false
}

// HTTPMiddleware authenticates the bearer token on the request,
// resolves the tenancy scope from the X-Brexit-Customer header (when
// present), and stores both on the context. Requests without a token
// fall through with no principal - handlers that require auth call
// MustPrincipal.
//
// SkipPaths is a set of exact path prefixes that bypass authentication
// entirely (typically /health and the local-only admin simulators).
func HTTPMiddleware(a authn.Authenticator, skipPrefixes ...string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			path := r.URL.Path
			for _, p := range skipPrefixes {
				if hasPrefix(path, p) {
					next.ServeHTTP(w, r)
					return
				}
			}

			token := extractBearer(r.Header.Get("Authorization"))
			if token == "" {
				// No token: pass through unauthenticated. The handler
				// is responsible for rejecting if it needs auth.
				next.ServeHTTP(w, r)
				return
			}

			p, err := a.Authenticate(r.Context(), token)
			if err != nil {
				http.Error(w, "invalid token", http.StatusUnauthorized)
				return
			}

			ctx := WithPrincipal(r.Context(), p)

			// Best-effort scope resolution: if the header is present
			// we resolve it now; if it errors we still set the
			// principal and let handlers surface the specific failure.
			if headerCustomer := r.Header.Get(HeaderCustomer); headerCustomer != "" || p.CustomerScope != "" || len(p.Memberships) == 1 {
				if cid, m, scopeErr := ResolveCustomer(p, headerCustomer); scopeErr == nil {
					s := Scope{CustomerID: cid, Membership: m}
					if hEntity := r.Header.Get(HeaderEntity); hEntity != "" {
						if eid, eerr := ResolveEntity(p, m, hEntity); eerr == nil {
							s.LegalEntityID = eid
						}
					}
					ctx = WithScope(ctx, s)
				}
			}

			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

func extractBearer(h string) string {
	const prefix = "Bearer "
	if len(h) < len(prefix) {
		return ""
	}
	if !equalFold(h[:len(prefix)], prefix) {
		return ""
	}
	return h[len(prefix):]
}

func equalFold(a, b string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := 0; i < len(a); i++ {
		ca, cb := a[i], b[i]
		if 'A' <= ca && ca <= 'Z' {
			ca += 'a' - 'A'
		}
		if 'A' <= cb && cb <= 'Z' {
			cb += 'a' - 'A'
		}
		if ca != cb {
			return false
		}
	}
	return true
}

func hasPrefix(s, p string) bool {
	return len(s) >= len(p) && s[:len(p)] == p
}
