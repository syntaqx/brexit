// Package identity exposes three sub-registries - one each for KYC
// (individual), KYB (business), and sanctions screening - because the
// real-world vendors (Persona, Middesk, ComplyAdvantage) are typically
// contracted independently and selected per-customer for cost or
// jurisdictional reasons.
package identity

import (
	"github.com/jackc/pgx/v5/pgxpool"

	identitylocal "github.com/syntaqx/brexit/internal/adapters/identity/local"
	identitypersona "github.com/syntaqx/brexit/internal/adapters/identity/persona"
	"github.com/syntaqx/brexit/internal/platform/clock"
	"github.com/syntaqx/brexit/internal/platform/vendormap"
	"github.com/syntaqx/brexit/internal/ports/identity"
)

type AdapterID string

const (
	AdapterLocal AdapterID = "local"

	// Individual (KYC).
	AdapterPersonaSandbox    AdapterID = "persona-sandbox"
	AdapterPersonaProduction AdapterID = "persona-production"

	// Business (KYB).
	AdapterMiddeskSandbox    AdapterID = "middesk-sandbox"
	AdapterMiddeskProduction AdapterID = "middesk-production"

	// Watchlist.
	AdapterComplyAdvantageProduction AdapterID = "complyadvantage-production"
)

type Deps struct {
	DB                           *pgxpool.Pool
	Clock                        clock.Clock
	VendorMap                    *vendormap.Store
	PersonaSandboxKey            string
	PersonaProductionKey         string
	MiddeskSandboxKey            string
	MiddeskProductionKey         string
	ComplyAdvantageProductionKey string
}

// Registries bundles the three identity registries so the router can
// expose them uniformly.
type Registries struct {
	Individual *IndividualRegistry
	Business   *BusinessRegistry
	Watchlist  *WatchlistRegistry
}

func New(deps Deps) *Registries {
	ind := &IndividualRegistry{a: map[AdapterID]identity.IndividualVerifier{
		AdapterLocal: identitylocal.NewIndividual(deps.DB, deps.Clock),
	}}
	if deps.PersonaSandboxKey != "" {
		ind.a[AdapterPersonaSandbox] = identitypersona.NewSandbox(deps.PersonaSandboxKey, deps.VendorMap)
	}
	if deps.PersonaProductionKey != "" {
		ind.a[AdapterPersonaProduction] = identitypersona.NewProduction(deps.PersonaProductionKey, deps.VendorMap)
	}
	biz := &BusinessRegistry{a: map[AdapterID]identity.BusinessVerifier{
		AdapterLocal: identitylocal.NewBusiness(deps.DB, deps.Clock),
	}}
	wl := &WatchlistRegistry{a: map[AdapterID]identity.WatchlistScreener{
		AdapterLocal: identitylocal.NewWatchlist(),
	}}
	return &Registries{Individual: ind, Business: biz, Watchlist: wl}
}

type IndividualRegistry struct {
	a map[AdapterID]identity.IndividualVerifier
}

func (r *IndividualRegistry) Get(id AdapterID) (identity.IndividualVerifier, bool) {
	v, ok := r.a[id]
	return v, ok
}
func (r *IndividualRegistry) Must(id AdapterID) identity.IndividualVerifier {
	v, ok := r.Get(id)
	if !ok {
		panic("identity.individual: no adapter registered for " + string(id))
	}
	return v
}

type BusinessRegistry struct {
	a map[AdapterID]identity.BusinessVerifier
}

func (r *BusinessRegistry) Get(id AdapterID) (identity.BusinessVerifier, bool) {
	v, ok := r.a[id]
	return v, ok
}
func (r *BusinessRegistry) Must(id AdapterID) identity.BusinessVerifier {
	v, ok := r.Get(id)
	if !ok {
		panic("identity.business: no adapter registered for " + string(id))
	}
	return v
}

type WatchlistRegistry struct {
	a map[AdapterID]identity.WatchlistScreener
}

func (r *WatchlistRegistry) Get(id AdapterID) (identity.WatchlistScreener, bool) {
	v, ok := r.a[id]
	return v, ok
}
func (r *WatchlistRegistry) Must(id AdapterID) identity.WatchlistScreener {
	v, ok := r.Get(id)
	if !ok {
		panic("identity.watchlist: no adapter registered for " + string(id))
	}
	return v
}
