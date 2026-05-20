package httpapi

import (
	"context"
	"errors"

	"github.com/danielgtaylor/huma/v2"

	"github.com/syntaqx/brexit/internal/platform/authn"
	"github.com/syntaqx/brexit/internal/platform/ids"
	"github.com/syntaqx/brexit/internal/platform/tenancy"
	"github.com/syntaqx/brexit/internal/ports/cards"
)

// assertCardAccess checks the principal is allowed to read or mutate
// the given card. Operators are always allowed (audited separately).
// Users must have access to the owning legal entity per §5.3.
func assertCardAccess(p *authn.Principal, c *cards.Card) error {
	return assertEntityAccess(p, c.LegalEntityID)
}

// assertEntityAccess returns a huma 404 if the principal cannot reach
// the given legal entity. 404 (not 403) per §3 to avoid an enumeration
// oracle. Operators always pass.
func assertEntityAccess(p *authn.Principal, entityID ids.LegalEntityID) error {
	if p == nil {
		return huma.Error401Unauthorized("authentication required")
	}
	if p.IsOperator() {
		return nil
	}
	for _, m := range p.Memberships {
		if p.CustomerScope != "" && m.CustomerID != p.CustomerScope {
			continue
		}
		ents, all := tenancy.AccessibleEntities(p, &m)
		if all {
			return nil
		}
		for _, e := range ents {
			if e == entityID {
				return nil
			}
		}
	}
	return huma.Error404NotFound("resource not found")
}

// assertCustomerAccess returns a huma 404 if the principal cannot
// reach the given customer.
func assertCustomerAccess(p *authn.Principal, cid ids.CustomerID) error {
	if p == nil {
		return huma.Error401Unauthorized("authentication required")
	}
	if p.IsOperator() {
		return nil
	}
	if p.CustomerScope != "" && p.CustomerScope != cid {
		return huma.Error404NotFound("resource not found")
	}
	for _, m := range p.Memberships {
		if m.CustomerID == cid {
			return nil
		}
	}
	return huma.Error404NotFound("resource not found")
}

// requirePrincipal returns the authenticated principal or a 401 huma
// error suitable for direct return from a handler. Handlers that
// require auth must call this before doing anything else.
func requirePrincipal(ctx context.Context) (*authn.Principal, error) {
	p, err := tenancy.MustPrincipal(ctx)
	if err != nil {
		return nil, huma.Error401Unauthorized("authentication required")
	}
	return p, nil
}

// requireEntity returns the legal entity the request is scoped to, or
// a huma error mappable to the right HTTP status. requestedEntity may
// be empty in which case the principal's sole-entity case is honored
// (single-membership users with one entity_access row), otherwise we
// fall through to ErrEntityMissing.
//
// Resolution chain:
//
//  1. Token-scoped customer (Principal.CustomerScope) → use it.
//  2. X-Brexit-Customer header (set in middleware → Scope) → use it.
//  3. Principal has exactly one membership → use it.
//
// Then verify the requested entity belongs to that customer per the
// §5.3 role rules.
func requireEntity(ctx context.Context, requestedEntity string) (ids.LegalEntityID, ids.CustomerID, error) {
	p, err := requirePrincipal(ctx)
	if err != nil {
		return "", "", err
	}
	scope := tenancy.ScopeFrom(ctx)
	customerID := scope.CustomerID
	membership := scope.Membership
	if customerID == "" {
		cid, m, rerr := tenancy.ResolveCustomer(p, "")
		if rerr != nil {
			return "", "", mapTenancyErr(rerr)
		}
		customerID, membership = cid, m
	}
	// Fall back to the scoped entity (set by the X-Brexit-Entity
	// header in tenancy middleware) when the caller didn't pass an
	// explicit query/body field.
	if requestedEntity == "" && scope.LegalEntityID != "" {
		requestedEntity = string(scope.LegalEntityID)
	}
	eid, rerr := tenancy.ResolveEntity(p, membership, requestedEntity)
	if rerr != nil {
		return "", "", mapTenancyErr(rerr)
	}
	return eid, customerID, nil
}

// requireCustomer returns just the customer scope, no entity. Useful
// for endpoints scoped at customer level (e.g. rewards balance).
func requireCustomer(ctx context.Context) (ids.CustomerID, *authn.Membership, error) {
	p, err := requirePrincipal(ctx)
	if err != nil {
		return "", nil, err
	}
	scope := tenancy.ScopeFrom(ctx)
	if scope.CustomerID != "" {
		return scope.CustomerID, scope.Membership, nil
	}
	cid, m, rerr := tenancy.ResolveCustomer(p, "")
	if rerr != nil {
		return "", nil, mapTenancyErr(rerr)
	}
	return cid, m, nil
}

// resolveCustomerFromInput picks the right customer for a request that
// may carry an explicit customer_id in its input. If provided, the
// principal must have access; if absent, falls back to requireCustomer.
// Operators may pass any customer ID through.
func resolveCustomerFromInput(ctx context.Context, provided string) (ids.CustomerID, error) {
	p, err := requirePrincipal(ctx)
	if err != nil {
		return "", err
	}
	if provided != "" {
		cid := ids.CustomerID(provided)
		if err := assertCustomerAccess(p, cid); err != nil {
			return "", err
		}
		return cid, nil
	}
	cid, _, err := requireCustomer(ctx)
	return cid, err
}

// resolveEntityFromInput is the entity equivalent: explicit ID is
// authorized; absent ID falls back to requireEntity (which uses the
// scope or sole-membership inference).
func resolveEntityFromInput(ctx context.Context, provided string) (ids.LegalEntityID, error) {
	p, err := requirePrincipal(ctx)
	if err != nil {
		return "", err
	}
	if provided != "" {
		eid := ids.LegalEntityID(provided)
		if err := assertEntityAccess(p, eid); err != nil {
			return "", err
		}
		return eid, nil
	}
	eid, _, err := requireEntity(ctx, "")
	return eid, err
}

// requireOperator returns the authenticated operator principal, or a
// 404 (not 403, per OWASP A07: avoid revealing that a route exists at
// all to non-operators). If a role is provided, the operator must
// hold it; pass "" to accept any active operator. `admin` is implicit
// and satisfies any non-empty role check.
func requireOperator(ctx context.Context, role string) (*authn.Principal, error) {
	p, err := tenancy.MustPrincipal(ctx)
	if err != nil {
		return nil, huma.Error404NotFound("not found")
	}
	if !p.IsOperator() {
		return nil, huma.Error404NotFound("not found")
	}
	if role == "" {
		return p, nil
	}
	for _, r := range p.OperatorRoles {
		if r == role || r == "admin" {
			return p, nil
		}
	}
	return nil, huma.Error404NotFound("not found")
}

// requireOperatorAny is the multi-role variant. The operator must hold
// at least one of `roles` (or be `admin`). 404 on miss, same as
// requireOperator. Calling with no roles is equivalent to "any
// authenticated operator".
func requireOperatorAny(ctx context.Context, roles ...string) (*authn.Principal, error) {
	p, err := tenancy.MustPrincipal(ctx)
	if err != nil {
		return nil, huma.Error404NotFound("not found")
	}
	if !p.IsOperator() {
		return nil, huma.Error404NotFound("not found")
	}
	if len(roles) == 0 {
		return p, nil
	}
	for _, have := range p.OperatorRoles {
		if have == "admin" {
			return p, nil
		}
		for _, want := range roles {
			if have == want {
				return p, nil
			}
		}
	}
	return nil, huma.Error404NotFound("not found")
}

func mapTenancyErr(err error) error {
	switch {
	case errors.Is(err, tenancy.ErrUnauthenticated):
		return huma.Error401Unauthorized("authentication required")
	case errors.Is(err, tenancy.ErrCustomerMissing), errors.Is(err, tenancy.ErrEntityMissing):
		return huma.Error400BadRequest(err.Error())
	case errors.Is(err, tenancy.ErrCustomerForbidden), errors.Is(err, tenancy.ErrEntityForbidden):
		return huma.Error403Forbidden(err.Error())
	}
	return huma.Error500InternalServerError(err.Error())
}
