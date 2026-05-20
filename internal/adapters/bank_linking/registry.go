package bank_linking

import (
	"github.com/jackc/pgx/v5/pgxpool"

	bankinglinkinglocal "github.com/syntaqx/brexit/internal/adapters/bank_linking/local"
	bankinglinkingplaid "github.com/syntaqx/brexit/internal/adapters/bank_linking/plaid"
	"github.com/syntaqx/brexit/internal/platform/clock"
	"github.com/syntaqx/brexit/internal/platform/vendormap"
	"github.com/syntaqx/brexit/internal/ports/bank_linking"
)

type AdapterID string

const (
	AdapterLocal           AdapterID = "local"
	AdapterPlaidSandbox    AdapterID = "plaid-sandbox"
	AdapterPlaidProduction AdapterID = "plaid-production"
)

type Deps struct {
	DB                    *pgxpool.Pool
	Clock                 clock.Clock
	VendorMap             *vendormap.Store
	PlaidClientID         string
	PlaidSandboxSecret    string
	PlaidProductionSecret string
}

type Registry struct {
	adapters map[AdapterID]bank_linking.Linker
}

func New(deps Deps) *Registry {
	r := &Registry{adapters: make(map[AdapterID]bank_linking.Linker)}
	r.adapters[AdapterLocal] = bankinglinkinglocal.New(deps.DB, deps.Clock)
	if deps.PlaidClientID != "" && deps.PlaidSandboxSecret != "" {
		r.adapters[AdapterPlaidSandbox] = bankinglinkingplaid.NewSandbox(deps.PlaidClientID, deps.PlaidSandboxSecret, deps.VendorMap)
	}
	if deps.PlaidClientID != "" && deps.PlaidProductionSecret != "" {
		r.adapters[AdapterPlaidProduction] = bankinglinkingplaid.NewProduction(deps.PlaidClientID, deps.PlaidProductionSecret, deps.VendorMap)
	}
	return r
}

func (r *Registry) Get(id AdapterID) (bank_linking.Linker, bool) {
	a, ok := r.adapters[id]
	return a, ok
}

func (r *Registry) Must(id AdapterID) bank_linking.Linker {
	a, ok := r.Get(id)
	if !ok {
		panic("bank_linking: no adapter registered for " + string(id))
	}
	return a
}
