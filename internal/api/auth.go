package httpapi

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/jackc/pgx/v5"

	"github.com/syntaqx/brexit/internal/platform/authn"
	"github.com/syntaqx/brexit/internal/platform/ids"
	"github.com/syntaqx/brexit/internal/ports/sso"
)

// Auth endpoints sit in front of the customer + Sudo sign-in flows.
// The two surfaces share one provider port (sso.Provider) and are
// differentiated by the `surface` field on each request: "customers"
// for the customer app at app.brexit.dev, "sudo" for the operator
// console at sudo.brexit.dev. The frontend selects the surface based
// on its host before issuing the request.
//
// For the prototype, all surfaces resolve to the same configured SSO
// adapter via the Router (customer-scope-free); the local adapter
// accepts code="local-dev" and returns a hardcoded fixture so the
// playground works without WorkOS credentials. When two distinct
// providers land (customers vs sudo WorkOS environments) the Router
// will gain a per-surface registry; the HTTP surface here does not
// need to change.

type ssoStartInput struct {
	Body struct {
		Surface     string `json:"surface" enum:"customers,sudo" doc:"Which sign-in surface to start. Selects the SSO environment."`
		State       string `json:"state,omitempty" doc:"Opaque CSRF/round-trip state. Echoed back on callback."`
		RedirectURI string `json:"redirect_uri" doc:"Where the IdP should send the user back."`
	}
}

type ssoStartOutput struct {
	Body struct {
		AuthorizationURL string `json:"authorization_url"`
	}
}

type ssoExchangeInput struct {
	Body struct {
		Surface     string `json:"surface" enum:"customers,sudo"`
		Code        string `json:"code" minLength:"1"`
		RedirectURI string `json:"redirect_uri"`
		Label       string `json:"label,omitempty" doc:"Label for the minted bearer token. Defaults to the user-agent or 'web session'."`
	}
}

type ssoExchangeOutput struct {
	Body struct {
		Token     issuedTokenDTO   `json:"token"`
		Principal principalSummary `json:"principal"`
	}
}

type principalSummary struct {
	UserID     string   `json:"user_id,omitempty"`
	OperatorID string   `json:"operator_id,omitempty"`
	Email      string   `json:"email"`
	FirstName  string   `json:"first_name,omitempty"`
	LastName   string   `json:"last_name,omitempty"`
	Roles      []string `json:"roles,omitempty"`
	IsOperator bool     `json:"is_operator"`
}

func registerAuth(api huma.API, d Deps) {
	huma.Register(api, huma.Operation{
		OperationID: "ssoStart",
		Method:      http.MethodPost,
		Path:        "/v1/auth/sso/start",
		Summary:     "Begin an SSO authorization flow",
		Description: "Returns the IdP authorization URL the browser should redirect to.",
		Tags:        []string{"auth"},
	}, func(ctx context.Context, in *ssoStartInput) (*ssoStartOutput, error) {
		provider := d.Router.SSO(ctx, nil)
		if provider == nil {
			return nil, huma.Error503ServiceUnavailable("sso: not configured")
		}
		url, err := provider.AuthorizationURL(ctx, in.Body.State, in.Body.RedirectURI)
		if err != nil {
			return nil, huma.Error502BadGateway("sso start: " + err.Error())
		}
		out := &ssoStartOutput{}
		out.Body.AuthorizationURL = url
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID:   "ssoExchange",
		Method:        http.MethodPost,
		Path:          "/v1/auth/sso/exchange",
		Summary:       "Exchange an SSO code for a Brexit bearer token",
		Description:   "Trades the OAuth `code` for a session, finds or creates the matching user (or operator for the sudo surface), then mints a Brexit API token. The plaintext token is returned exactly once.",
		Tags:          []string{"auth"},
		DefaultStatus: http.StatusCreated,
	}, func(ctx context.Context, in *ssoExchangeInput) (*ssoExchangeOutput, error) {
		if d.DB == nil {
			return nil, huma.Error503ServiceUnavailable("auth: db not configured")
		}
		provider := d.Router.SSO(ctx, nil)
		if provider == nil {
			return nil, huma.Error503ServiceUnavailable("sso: not configured")
		}
		issuer, _ := d.Authenticator.(authn.Issuer)
		if issuer == nil {
			return nil, huma.Error503ServiceUnavailable("auth: token issuer not configured")
		}

		session, err := provider.ExchangeCode(ctx, in.Body.Code, in.Body.RedirectURI)
		if err != nil {
			if errors.Is(err, sso.ErrInvalidCode) {
				return nil, huma.Error400BadRequest("invalid code")
			}
			return nil, huma.Error502BadGateway("sso exchange: " + err.Error())
		}

		label := in.Body.Label
		if label == "" {
			label = "web session"
		}

		out := &ssoExchangeOutput{}
		req := authn.IssueTokenRequest{Label: label}
		summary := principalSummary{
			Email:     session.User.Email,
			FirstName: session.User.FirstName,
			LastName:  session.User.LastName,
		}

		surface := strings.ToLower(in.Body.Surface)
		switch surface {
		case "sudo":
			op, err := lookupOperator(ctx, d, session.User.Email)
			if err != nil {
				if errors.Is(err, errAccountNotFound) {
					return nil, huma.Error404NotFound("no operator account for this email; signups are disabled")
				}
				return nil, huma.Error500InternalServerError("operator lookup: " + err.Error())
			}
			req.OperatorID = op.ID
			summary.OperatorID = string(op.ID)
			summary.Email = op.Email
			summary.Roles = op.Roles
			summary.IsOperator = true
		default: // customers
			u, err := lookupUser(ctx, d, session.User.Email)
			if err != nil {
				if errors.Is(err, errAccountNotFound) {
					return nil, huma.Error404NotFound("no user account for this email; signups are disabled")
				}
				return nil, huma.Error500InternalServerError("user lookup: " + err.Error())
			}
			req.UserID = u.ID
			summary.UserID = string(u.ID)
			summary.Email = u.Email
			summary.FirstName = u.FirstName
			summary.LastName = u.LastName
		}

		issued, err := issuer.Issue(ctx, req)
		if err != nil {
			return nil, huma.Error500InternalServerError("token issue: " + err.Error())
		}

		out.Body.Token = issuedTokenDTO{
			tokenDTO: tokenDTO{
				ID:        issued.ID,
				Label:     issued.Label,
				CreatedAt: issued.CreatedAt,
			},
			Plaintext: issued.Plaintext,
		}
		out.Body.Principal = summary
		return out, nil
	})
}

// upsertedUser / upsertedOperator are the just-enough row shapes the
// auth flow needs after a successful SSO exchange. Sign-ups are
// disabled: the lookup helpers below return errAccountNotFound if
// no row exists, and the HTTP handler maps that to a 404. New users
// are provisioned through the seed script or the application saga
// (operator-initiated); they never appear by simply logging in.
type upsertedUser struct {
	ID        ids.UserID
	Email     string
	FirstName string
	LastName  string
	CreatedAt time.Time
}

type upsertedOperator struct {
	ID        ids.OperatorID
	Email     string
	Name      string
	Roles     []string
	CreatedAt time.Time
}

// errAccountNotFound is the sentinel that lookupUser / lookupOperator
// return when the SSO-resolved email has no matching row. The HTTP
// handler maps it to 404 with a "signups are disabled" message.
var errAccountNotFound = errors.New("account not found")

func lookupUser(ctx context.Context, d Deps, email string) (*upsertedUser, error) {
	if email == "" {
		return nil, fmt.Errorf("sso user missing email")
	}
	row := &upsertedUser{Email: email}
	err := d.DB.QueryRow(ctx, `
		SELECT id, email, COALESCE(first_name,''), COALESCE(last_name,''), created_at
		FROM users WHERE lower(email) = lower($1)
	`, email).Scan(&row.ID, &row.Email, &row.FirstName, &row.LastName, &row.CreatedAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, errAccountNotFound
		}
		return nil, err
	}
	return row, nil
}

func lookupOperator(ctx context.Context, d Deps, email string) (*upsertedOperator, error) {
	if email == "" {
		return nil, fmt.Errorf("sso user missing email")
	}
	row := &upsertedOperator{Email: email}
	err := d.DB.QueryRow(ctx, `
		SELECT id, email, name, roles, created_at
		FROM operators WHERE lower(email) = lower($1) AND active = true
	`, email).Scan(&row.ID, &row.Email, &row.Name, &row.Roles, &row.CreatedAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, errAccountNotFound
		}
		return nil, err
	}
	return row, nil
}
