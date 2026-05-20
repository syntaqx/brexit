// Package workflowsadapters wires concrete workflows engines into a
// registry keyed by adapter ID. Same pattern as every other
// capability namespace under internal/adapters.
package workflowsadapters

import (
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"

	postgresadapter "github.com/syntaqx/brexit/internal/adapters/workflows/postgres"
	"github.com/syntaqx/brexit/internal/ports/workflows"
)

// AdapterID is the canonical string identifier for a workflows engine.
type AdapterID string

const (
	// AdapterLocal is the in-house, no-vendor implementation. For
	// workflows that's the River-on-Postgres adapter. Kept named
	// `local` to match every other capability registry so
	// BREXIT_DEFAULT_ADAPTER=local resolves cleanly across the
	// whole platform.
	AdapterLocal AdapterID = "local"

	// AdapterPostgres is an explicit alias for the River-on-Postgres
	// implementation. Functionally identical to AdapterLocal; kept
	// so operators who set BREXIT_WORKFLOWS=postgres explicitly
	// continue to work.
	AdapterPostgres AdapterID = "postgres"

	// AdapterTemporal is reserved for the future Temporal-backed
	// implementation; see internal/adapters/workflows/temporal/doc.go.
	AdapterTemporal AdapterID = "temporal"
)

// Registry holds every constructed workflows adapter keyed by adapter ID.
type Registry struct {
	adapters map[AdapterID]workflows.Engine
}

// Deps is what the registry needs to construct adapters.
type Deps struct {
	DB *pgxpool.Pool
}

// New constructs all workflows adapters whose dependencies are
// satisfied. Currently always returns the postgres adapter under
// both `local` and `postgres` IDs (it requires only the existing
// DB pool).
func New(deps Deps) *Registry {
	r := &Registry{adapters: make(map[AdapterID]workflows.Engine)}
	if deps.DB != nil {
		if a, err := postgresadapter.New(deps.DB); err == nil {
			r.adapters[AdapterPostgres] = a
			r.adapters[AdapterLocal] = a
		}
	}
	return r
}

// Get returns the adapter for id or false.
func (r *Registry) Get(id AdapterID) (workflows.Engine, bool) {
	a, ok := r.adapters[id]
	return a, ok
}

// Must returns the adapter or panics with a helpful message.
func (r *Registry) Must(id AdapterID) workflows.Engine {
	a, ok := r.Get(id)
	if !ok {
		panic(fmt.Sprintf("workflows: adapter %q not registered (available: 'local', 'postgres'; temporal adapter is a documented stub)", id))
	}
	return a
}

// IDs returns the set of registered adapter IDs.
func (r *Registry) IDs() []AdapterID {
	out := make([]AdapterID, 0, len(r.adapters))
	for id := range r.adapters {
		out = append(out, id)
	}
	return out
}
