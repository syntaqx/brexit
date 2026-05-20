// Package sso wires the two SSO environments (customers + sudo) into
// independent registries. Each environment has its own credential pair
// and lifecycle; the router resolves which environment to use based on
// whether the request is on the customer surface or the operator
// surface.
package sso

import (
	ssolocal "github.com/syntaqx/brexit/internal/adapters/sso/local"
	ssoworkos "github.com/syntaqx/brexit/internal/adapters/sso/workos"
	"github.com/syntaqx/brexit/internal/ports/sso"
)

type AdapterID string

const (
	AdapterLocal           AdapterID = "local"
	AdapterWorkOSCustomers AdapterID = "workos-customers"
	AdapterWorkOSSudo      AdapterID = "workos-sudo"
)

type Deps struct {
	DevEmail              string
	WorkOSCustomersAPIKey string
	WorkOSCustomersClient string
	WorkOSSudoAPIKey      string
	WorkOSSudoClient      string
}

type Registry struct{ a map[AdapterID]sso.Provider }

func (r *Registry) Get(id AdapterID) (sso.Provider, bool) {
	v, ok := r.a[id]
	return v, ok
}

func (r *Registry) Must(id AdapterID) sso.Provider {
	v, ok := r.Get(id)
	if !ok {
		panic("sso: no adapter registered for " + string(id))
	}
	return v
}

func New(deps Deps) *Registry {
	r := &Registry{a: map[AdapterID]sso.Provider{
		AdapterLocal: ssolocal.New(deps.DevEmail),
	}}
	if deps.WorkOSCustomersAPIKey != "" && deps.WorkOSCustomersClient != "" {
		r.a[AdapterWorkOSCustomers] = ssoworkos.New(deps.WorkOSCustomersAPIKey, deps.WorkOSCustomersClient)
	}
	if deps.WorkOSSudoAPIKey != "" && deps.WorkOSSudoClient != "" {
		r.a[AdapterWorkOSSudo] = ssoworkos.New(deps.WorkOSSudoAPIKey, deps.WorkOSSudoClient)
	}
	return r
}
