// Package banking exposes the per-capability Registry of bank-account
// rails. The local adapter is always registered. Real-vendor adapters
// (Increase sandbox/production) are registered only when credentials
// are present so a missing secret never causes a startup panic that's
// unrelated to the capability the operator was trying to configure.
package banking

import (
	"github.com/jackc/pgx/v5/pgxpool"

	bankingincrease "github.com/syntaqx/brexit/internal/adapters/banking/increase"
	bankinglocal "github.com/syntaqx/brexit/internal/adapters/banking/local"
	"github.com/syntaqx/brexit/internal/platform/clock"
	"github.com/syntaqx/brexit/internal/platform/vendormap"
	"github.com/syntaqx/brexit/internal/ports/banking"
)

type AdapterID string

const (
	AdapterLocal              AdapterID = "local"
	AdapterIncreaseSandbox    AdapterID = "increase-sandbox"
	AdapterIncreaseProduction AdapterID = "increase-production"
)

type Deps struct {
	DB                    *pgxpool.Pool
	Clock                 clock.Clock
	VendorMap             *vendormap.Store
	IncreaseSandboxKey    string
	IncreaseProductionKey string
}

type Registry struct {
	adapters map[AdapterID]banking.Rails
}

func New(deps Deps) *Registry {
	r := &Registry{adapters: make(map[AdapterID]banking.Rails)}
	r.adapters[AdapterLocal] = bankinglocal.New(deps.DB, deps.Clock)
	if deps.IncreaseSandboxKey != "" {
		r.adapters[AdapterIncreaseSandbox] = bankingincrease.NewSandbox(deps.IncreaseSandboxKey, deps.VendorMap)
	}
	if deps.IncreaseProductionKey != "" {
		r.adapters[AdapterIncreaseProduction] = bankingincrease.NewProduction(deps.IncreaseProductionKey, deps.VendorMap)
	}
	return r
}

func (r *Registry) Get(id AdapterID) (banking.Rails, bool) {
	a, ok := r.adapters[id]
	return a, ok
}

func (r *Registry) Must(id AdapterID) banking.Rails {
	a, ok := r.Get(id)
	if !ok {
		panic("banking: no adapter registered for " + string(id))
	}
	return a
}
