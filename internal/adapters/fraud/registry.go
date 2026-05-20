package fraudadapters

import (
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"

	fraudlocal "github.com/syntaqx/brexit/internal/adapters/fraud/local"
	"github.com/syntaqx/brexit/internal/platform/clock"
	"github.com/syntaqx/brexit/internal/ports/fraud"
)

type AdapterID string

const (
	AdapterLocal AdapterID = "local"
)

type Registry struct {
	adapters map[AdapterID]fraud.Scorer
}

type Deps struct {
	DB    *pgxpool.Pool
	Clock clock.Clock
}

func New(deps Deps) *Registry {
	r := &Registry{adapters: make(map[AdapterID]fraud.Scorer)}
	r.adapters[AdapterLocal] = fraudlocal.New(deps.DB, deps.Clock)
	return r
}

func (r *Registry) Get(id AdapterID) (fraud.Scorer, bool) {
	a, ok := r.adapters[id]
	return a, ok
}

func (r *Registry) Must(id AdapterID) fraud.Scorer {
	a, ok := r.Get(id)
	if !ok {
		panic(fmt.Sprintf("fraud: adapter %q not registered", id))
	}
	return a
}
