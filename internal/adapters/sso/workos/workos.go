// Package workos implements sso.Provider against WorkOS AuthKit. The
// platform runs two WorkOS environments (one for customers, one for
// operators) but they share the same wire protocol; the adapter
// distinguishes them only by API key + client ID at construction time.
package workos

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"

	"github.com/syntaqx/brexit/internal/ports/sso"
)

type Adapter struct {
	apiKey   string
	clientID string
	http     *http.Client
}

var _ sso.Provider = (*Adapter)(nil)

func New(apiKey, clientID string) *Adapter {
	return &Adapter{
		apiKey: apiKey, clientID: clientID,
		http: &http.Client{Timeout: 10 * time.Second},
	}
}

func (a *Adapter) AuthorizationURL(ctx context.Context, state, redirectURI string) (string, error) {
	q := url.Values{}
	q.Set("client_id", a.clientID)
	q.Set("redirect_uri", redirectURI)
	q.Set("response_type", "code")
	q.Set("state", state)
	q.Set("provider", "authkit")
	return "https://api.workos.com/user_management/authorize?" + q.Encode(), nil
}

type workosExchangeResponse struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	ExpiresIn    int    `json:"expires_in"`
	User         struct {
		ID            string `json:"id"`
		Email         string `json:"email"`
		EmailVerified bool   `json:"email_verified"`
		FirstName     string `json:"first_name"`
		LastName      string `json:"last_name"`
	} `json:"user"`
	OrganizationID string `json:"organization_id"`
}

func (a *Adapter) ExchangeCode(ctx context.Context, code, redirectURI string) (*sso.Session, error) {
	body := map[string]string{
		"client_id":     a.clientID,
		"client_secret": a.apiKey,
		"grant_type":    "authorization_code",
		"code":          code,
	}
	buf, _ := json.Marshal(body)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		"https://api.workos.com/user_management/authenticate", bytes.NewReader(buf))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := a.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("workos: exchange: %w", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode == http.StatusBadRequest || resp.StatusCode == http.StatusUnauthorized {
		return nil, errors.Join(sso.ErrInvalidCode, fmt.Errorf("workos http %d: %s", resp.StatusCode, string(raw)))
	}
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("workos: http %d: %s", resp.StatusCode, string(raw))
	}
	var out workosExchangeResponse
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("workos: decode: %w", err)
	}
	return &sso.Session{
		AccessToken:  out.AccessToken,
		RefreshToken: out.RefreshToken,
		ExpiresAt:    time.Now().Add(time.Duration(out.ExpiresIn) * time.Second),
		User: sso.User{
			ProviderUserID: out.User.ID,
			Email:          out.User.Email,
			EmailVerified:  out.User.EmailVerified,
			FirstName:      out.User.FirstName,
			LastName:       out.User.LastName,
			OrganizationID: out.OrganizationID,
		},
	}, nil
}

func (a *Adapter) GetUser(ctx context.Context, accessToken string) (*sso.User, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet,
		"https://api.workos.com/user_management/users/me", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+accessToken)
	resp, err := a.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("workos: get user: %w", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("workos: http %d: %s", resp.StatusCode, string(raw))
	}
	var u struct {
		ID            string `json:"id"`
		Email         string `json:"email"`
		EmailVerified bool   `json:"email_verified"`
		FirstName     string `json:"first_name"`
		LastName      string `json:"last_name"`
	}
	if err := json.Unmarshal(raw, &u); err != nil {
		return nil, fmt.Errorf("workos: decode user: %w", err)
	}
	return &sso.User{
		ProviderUserID: u.ID,
		Email:          u.Email,
		EmailVerified:  u.EmailVerified,
		FirstName:      u.FirstName,
		LastName:       u.LastName,
	}, nil
}
