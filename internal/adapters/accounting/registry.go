// Package accounting wires the local + QBO adapters into a single
// registry. The QBO adapter is constructed even without credentials at
// startup because OAuth tokens flow per-Connection, not per-adapter;
// what `QBO_CLIENT_ID` / `QBO_CLIENT_SECRET` gate is the cmd/api
// connection-management surface that drives the OAuth handshake.
package accounting

import (
	"github.com/jackc/pgx/v5/pgxpool"

	acctlocal "github.com/syntaqx/brexit/internal/adapters/accounting/local"
	acctqbo "github.com/syntaqx/brexit/internal/adapters/accounting/qbo"
	"github.com/syntaqx/brexit/internal/ports/accounting"
)

type AdapterID string

const (
	AdapterLocal         AdapterID = "local"
	AdapterQBOSandbox    AdapterID = "qbo-sandbox"
	AdapterQBOProduction AdapterID = "qbo-production"
)

type Deps struct {
	DB *pgxpool.Pool
}

type Registry struct{ a map[AdapterID]accounting.Sync }

func (r *Registry) Get(id AdapterID) (accounting.Sync, bool) {
	v, ok := r.a[id]
	return v, ok
}

func (r *Registry) Must(id AdapterID) accounting.Sync {
	v, ok := r.Get(id)
	if !ok {
		panic("accounting: no adapter registered for " + string(id))
	}
	return v
}

func New(deps Deps) *Registry {
	return &Registry{a: map[AdapterID]accounting.Sync{
		AdapterLocal:         acctlocal.New(deps.DB),
		AdapterQBOSandbox:    acctqbo.New(acctqbo.TierSandbox),
		AdapterQBOProduction: acctqbo.New(acctqbo.TierProduction),
	}}
}
