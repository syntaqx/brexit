// Package local stubs sso.Provider with a developer-friendly fixture
// flow. AuthorizationURL returns the redirect URI directly with a
// code parameter so any local browser flow that hits the provider
// lands back on the app immediately.
//
// The code shape selects the impersonated identity:
//   - "local-dev"        → returns DevEmail (back-compat default).
//   - "local:<email>"    → returns a synthetic SSO user with that
//     email. The downstream exchange in
//     internal/api/auth.go is lookup-only, so
//     the email must match a seeded user or
//     operator row or the request is rejected
//     ("signups disabled"). This is how the
//     login UI presents a picker of demo
//     accounts (Acme owner, Hilltop owner,
//     Sudo admin, …) - each entry submits a
//     different code without ever sending a
//     password through the model.
package local

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"time"

	"github.com/syntaqx/brexit/internal/ports/sso"
)

type Adapter struct {
	email string
}

var _ sso.Provider = (*Adapter)(nil)

func New(devEmail string) *Adapter {
	if devEmail == "" {
		devEmail = "dev@local.brexit"
	}
	return &Adapter{email: devEmail}
}

func (a *Adapter) AuthorizationURL(ctx context.Context, state, redirectURI string) (string, error) {
	u, err := url.Parse(redirectURI)
	if err != nil {
		return "", err
	}
	q := u.Query()
	q.Set("code", "local-dev")
	q.Set("state", state)
	u.RawQuery = q.Encode()
	return u.String(), nil
}

func (a *Adapter) ExchangeCode(ctx context.Context, code, redirectURI string) (*sso.Session, error) {
	email, ok := resolveCode(code, a.email)
	if !ok {
		return nil, errors.Join(sso.ErrInvalidCode,
			errors.New(`local sso accepts code="local-dev" or code="local:<email>"`))
	}
	user := sso.User{
		ProviderUserID: "local:" + email,
		Email:          email,
		EmailVerified:  true,
		FirstName:      "Local",
		LastName:       "Developer",
	}
	return &sso.Session{
		AccessToken:  "local-dev-access",
		RefreshToken: "local-dev-refresh",
		ExpiresAt:    time.Now().Add(24 * time.Hour),
		User:         user,
	}, nil
}

func (a *Adapter) GetUser(ctx context.Context, accessToken string) (*sso.User, error) {
	return &sso.User{
		ProviderUserID: "local:" + a.email,
		Email:          a.email,
		EmailVerified:  true,
		FirstName:      "Local",
		LastName:       "Developer",
	}, nil
}

// resolveCode maps the developer-friendly code shapes to an email.
// Returns ok=false for any other input so callers can surface a
// clear invalid-code error.
func resolveCode(code, fallback string) (string, bool) {
	switch {
	case code == "local-dev":
		return fallback, true
	case strings.HasPrefix(code, "local:"):
		email := strings.TrimSpace(strings.TrimPrefix(code, "local:"))
		if email == "" || !strings.Contains(email, "@") {
			return "", false
		}
		return strings.ToLower(email), true
	default:
		return "", false
	}
}
