package cardsadapters

import (
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/syntaqx/brexit/internal/adapters/cards/lithic"
	"github.com/syntaqx/brexit/internal/adapters/cards/local"
	"github.com/syntaqx/brexit/internal/platform/clock"
	"github.com/syntaqx/brexit/internal/platform/config"
	"github.com/syntaqx/brexit/internal/ports/cards"
)

// AdapterID is the canonical string identifier for a card-issuing adapter.
type AdapterID string

const (
	AdapterLocal            AdapterID = "local"
	AdapterLithicSandbox    AdapterID = "lithic-sandbox"
	AdapterLithicProduction AdapterID = "lithic-production"
)

// Registry holds every constructed cards adapter keyed by adapter ID.
type Registry struct {
	adapters map[AdapterID]cards.Issuer
}

// Deps is what the registry needs to construct adapters.
type Deps struct {
	DB    *pgxpool.Pool
	Clock clock.Clock
	Creds config.VendorCredentials
}

// New constructs all card adapters whose dependencies are satisfied. The
// local adapter is always available; vendor adapters appear only when their
// credentials are present.
func New(deps Deps) *Registry {
	r := &Registry{adapters: make(map[AdapterID]cards.Issuer)}
	r.adapters[AdapterLocal] = local.New(deps.DB, deps.Clock)
	if deps.Creds.LithicSandboxAPIKey != "" {
		r.adapters[AdapterLithicSandbox] = lithic.NewSandbox(deps.Creds.LithicSandboxAPIKey)
	}
	if deps.Creds.LithicProductionAPIKey != "" {
		r.adapters[AdapterLithicProduction] = lithic.NewProduction(deps.Creds.LithicProductionAPIKey)
	}
	return r
}

// Get returns the adapter for id or false.
func (r *Registry) Get(id AdapterID) (cards.Issuer, bool) {
	a, ok := r.adapters[id]
	return a, ok
}

// Must returns the adapter or panics with a helpful message.
func (r *Registry) Must(id AdapterID) cards.Issuer {
	a, ok := r.Get(id)
	if !ok {
		panic(fmt.Sprintf("cards: adapter %q not registered (check credentials and config)", id))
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
