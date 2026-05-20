// Package sso is the capability port for single sign-on. The customer
// app and Sudo each have their own WorkOS environment; we expose a
// single Provider interface and parameterize the environment in the
// adapter constructor so the cmd/api router can return the right one
// per principal.
package sso

import (
	"context"
	"errors"
	"time"
)

// User is the canonical sso-side user descriptor returned after a
// successful authentication. The domain mapping into Brexit's
// internal users / operators tables happens upstream.
type User struct {
	ProviderUserID string
	Email          string
	EmailVerified  bool
	FirstName      string
	LastName       string
	OrganizationID string
	Raw            map[string]any
}

// Session is what ExchangeCode returns - opaque tokens plus expiry.
// Refresh handling lives in the adapter.
type Session struct {
	AccessToken  string
	RefreshToken string
	ExpiresAt    time.Time
	User         User
}

// Provider is the port. AuthorizationURL builds the redirect-to URL
// for the browser; ExchangeCode trades the OAuth code for a session;
// GetUser hydrates a user from an access token.
type Provider interface {
	AuthorizationURL(ctx context.Context, state, redirectURI string) (string, error)
	ExchangeCode(ctx context.Context, code, redirectURI string) (*Session, error)
	GetUser(ctx context.Context, accessToken string) (*User, error)
}

// ErrInvalidCode is returned when ExchangeCode receives a bad code.
var ErrInvalidCode = errors.New("sso: invalid code")
