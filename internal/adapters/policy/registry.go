package policyadapters

import (
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	policylocal "github.com/syntaqx/brexit/internal/adapters/policy/local"
	"github.com/syntaqx/brexit/internal/platform/clock"
	"github.com/syntaqx/brexit/internal/ports/policy"
)

// AdapterID is the canonical identifier for a policy adapter.
type AdapterID string

const (
	// AdapterLocal is the in-house rules-as-data evaluator.
	AdapterLocal AdapterID = "local"
)

// Registry holds every constructed policy adapter keyed by ID.
type Registry struct {
	adapters map[AdapterID]policy.Engine
}

// Deps is what the registry needs to construct adapters.
type Deps struct {
	DB    *pgxpool.Pool
	Clock clock.Clock
	// CacheTTL controls the in-house adapter's L1 rule-set cache.
	// Pass 0 to disable (every Evaluate hits Postgres). Wired to the
	// global BREXIT_CACHE_DISABLED toggle from the hot-path binary.
	CacheTTL time.Duration
	// Budgets is the optional BudgetReader the in-house adapter
	// consults after rule evaluation. nil disables budget
	// enforcement entirely.
	Budgets policy.BudgetReader
}

// New constructs every adapter whose dependencies are satisfied.
func New(deps Deps) *Registry {
	r := &Registry{adapters: make(map[AdapterID]policy.Engine)}
	local := policylocal.New(deps.DB, deps.Clock, deps.CacheTTL)
	if deps.Budgets != nil {
		local.SetBudgetReader(deps.Budgets)
	}
	r.adapters[AdapterLocal] = local
	return r
}

// Get returns the adapter for id or false.
func (r *Registry) Get(id AdapterID) (policy.Engine, bool) {
	a, ok := r.adapters[id]
	return a, ok
}

// Must returns the adapter or panics with a helpful message.
func (r *Registry) Must(id AdapterID) policy.Engine {
	a, ok := r.Get(id)
	if !ok {
		panic(fmt.Sprintf("policy: adapter %q not registered", id))
	}
	return a
}
