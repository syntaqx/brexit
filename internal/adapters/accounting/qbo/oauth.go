package qbo

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/syntaqx/brexit/internal/platform/clock"
	"github.com/syntaqx/brexit/internal/ports/accounting"
)

// Intuit OAuth endpoints are shared across sandbox and production -
// only the QBO data API base differs by tier.
const (
	intuitAuthURL  = "https://appcenter.intuit.com/connect/oauth2"
	intuitTokenURL = "https://oauth.platform.intuit.com/oauth2/v1/tokens"
	intuitScope    = "com.intuit.quickbooks.accounting"
)

// OAuthClient handles the QBO authorization-code + refresh-token flows.
// One instance is created per-process from the QBO_CLIENT_ID +
// QBO_CLIENT_SECRET + QBO_REDIRECT_URI env vars.
type OAuthClient struct {
	clientID     string
	clientSecret string
	redirectURI  string
	clk          clock.Clock
	http         *http.Client
}

func NewOAuthClient(clientID, clientSecret, redirectURI string, clk clock.Clock) *OAuthClient {
	return &OAuthClient{
		clientID:     clientID,
		clientSecret: clientSecret,
		redirectURI:  redirectURI,
		clk:          clk,
		http:         &http.Client{Timeout: 15 * time.Second},
	}
}

// AuthorizationURL builds the Intuit consent URL the user is sent to.
// `state` is opaque to Intuit and echoed back to the callback; callers
// should put a random nonce in it and verify on return to defend
// against CSRF.
func (c *OAuthClient) AuthorizationURL(state string) string {
	q := url.Values{}
	q.Set("client_id", c.clientID)
	q.Set("redirect_uri", c.redirectURI)
	q.Set("response_type", "code")
	q.Set("scope", intuitScope)
	q.Set("state", state)
	return intuitAuthURL + "?" + q.Encode()
}

type tokenResponse struct {
	AccessToken      string `json:"access_token"`
	RefreshToken     string `json:"refresh_token"`
	TokenType        string `json:"token_type"`
	ExpiresIn        int    `json:"expires_in"`
	RefreshExpiresIn int    `json:"x_refresh_token_expires_in"`
}

// ExchangeCode trades the authorization-code returned via the OAuth
// callback (alongside `realmId`) for an access + refresh token pair.
// The returned Connection is ready to Upsert.
func (c *OAuthClient) ExchangeCode(ctx context.Context, customerID, code, realmID string) (accounting.Connection, error) {
	form := url.Values{}
	form.Set("grant_type", "authorization_code")
	form.Set("code", code)
	form.Set("redirect_uri", c.redirectURI)
	tok, err := c.postToken(ctx, form)
	if err != nil {
		return accounting.Connection{}, err
	}
	return accounting.Connection{
		CustomerID:   customerID,
		Vendor:       "qbo",
		RealmID:      realmID,
		AccessToken:  tok.AccessToken,
		RefreshToken: tok.RefreshToken,
		ExpiresAt:    c.clk.Now().Add(time.Duration(tok.ExpiresIn) * time.Second),
	}, nil
}

// Refresh implements accounting.Refresher.
func (c *OAuthClient) Refresh(ctx context.Context, conn accounting.Connection) (accounting.Connection, error) {
	if conn.RefreshToken == "" {
		return conn, fmt.Errorf("qbo: refresh: empty refresh_token")
	}
	form := url.Values{}
	form.Set("grant_type", "refresh_token")
	form.Set("refresh_token", conn.RefreshToken)
	tok, err := c.postToken(ctx, form)
	if err != nil {
		return conn, err
	}
	conn.AccessToken = tok.AccessToken
	if tok.RefreshToken != "" {
		conn.RefreshToken = tok.RefreshToken
	}
	conn.ExpiresAt = c.clk.Now().Add(time.Duration(tok.ExpiresIn) * time.Second)
	return conn, nil
}

func (c *OAuthClient) postToken(ctx context.Context, form url.Values) (*tokenResponse, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, intuitTokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	req.SetBasicAuth(c.clientID, c.clientSecret)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode/100 != 2 {
		return nil, fmt.Errorf("qbo: token endpoint %d: %s", resp.StatusCode, string(body))
	}
	var tok tokenResponse
	if err := json.Unmarshal(body, &tok); err != nil {
		return nil, fmt.Errorf("qbo: decode token response: %w", err)
	}
	if tok.AccessToken == "" {
		return nil, fmt.Errorf("qbo: token response missing access_token")
	}
	return &tok, nil
}
