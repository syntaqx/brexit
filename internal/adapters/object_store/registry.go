// Package object_store assembles the Store registry. Local writes to
// ./local-storage/; R2 talks Cloudflare R2 over its S3-compatible API
// once R2_ACCESS_KEY_ID + R2_SECRET_ACCESS_KEY are present.
package object_store

import (
	objlocal "github.com/syntaqx/brexit/internal/adapters/object_store/local"
	objr2 "github.com/syntaqx/brexit/internal/adapters/object_store/r2"
	"github.com/syntaqx/brexit/internal/ports/object_store"
)

type AdapterID string

const (
	AdapterLocal        AdapterID = "local"
	AdapterR2Production AdapterID = "r2-production"
)

type Deps struct {
	LocalRoot         string
	R2AccountID       string
	R2AccessKeyID     string
	R2SecretAccessKey string
	R2Endpoint        string
}

type Registry struct {
	a map[AdapterID]object_store.Store
}

func (r *Registry) Get(id AdapterID) (object_store.Store, bool) {
	v, ok := r.a[id]
	return v, ok
}

func (r *Registry) Must(id AdapterID) object_store.Store {
	v, ok := r.Get(id)
	if !ok {
		panic("object_store: no adapter registered for " + string(id))
	}
	return v
}

func New(deps Deps) *Registry {
	r := &Registry{a: map[AdapterID]object_store.Store{
		AdapterLocal: objlocal.New(deps.LocalRoot),
	}}
	if deps.R2AccessKeyID != "" && deps.R2SecretAccessKey != "" {
		r.a[AdapterR2Production] = objr2.New(deps.R2AccountID, deps.R2AccessKeyID, deps.R2SecretAccessKey, deps.R2Endpoint)
	}
	return r
}
