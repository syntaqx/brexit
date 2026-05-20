// Package hris wires the HRIS adapter registry. Production targets
// (Merge.dev, Finch) live behind the same Connector interface and slot
// in here when contracts are signed.
package hris

import (
	hrislocal "github.com/syntaqx/brexit/internal/adapters/hris/local"
	"github.com/syntaqx/brexit/internal/ports/hris"
)

type AdapterID string

const (
	AdapterLocal AdapterID = "local"
)

type Deps struct{}

type Registry struct{ a map[AdapterID]hris.Connector }

func (r *Registry) Get(id AdapterID) (hris.Connector, bool) {
	v, ok := r.a[id]
	return v, ok
}

func (r *Registry) Must(id AdapterID) hris.Connector {
	v, ok := r.Get(id)
	if !ok {
		panic("hris: no adapter registered for " + string(id))
	}
	return v
}

func New(_ Deps) *Registry {
	return &Registry{a: map[AdapterID]hris.Connector{
		AdapterLocal: hrislocal.New(),
	}}
}
