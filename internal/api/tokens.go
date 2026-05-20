package httpapi

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/syntaqx/brexit/internal/platform/authn"
	"github.com/syntaqx/brexit/internal/platform/ids"
)

// ---- DTOs ----

type tokenDTO struct {
	ID            string     `json:"id"`
	Label         string     `json:"label"`
	CustomerScope string     `json:"customer_scope,omitempty"`
	CreatedAt     time.Time  `json:"created_at"`
	LastUsedAt    *time.Time `json:"last_used_at,omitempty"`
}

type issuedTokenDTO struct {
	tokenDTO
	Plaintext string `json:"plaintext" doc:"Returned exactly once. Cannot be recovered."`
}

type createTokenInput struct {
	Body struct {
		Label         string `json:"label" minLength:"1" maxLength:"120" doc:"Human-readable identifier (e.g. 'CI bot', 'iPhone')"`
		CustomerScope string `json:"customer_scope,omitempty" doc:"Optional ID of a single customer to scope the token to. Must be a customer the principal has access to."`
	}
}

type listTokensOutput struct {
	Body struct {
		Tokens []tokenDTO `json:"tokens"`
	}
}

type createTokenOutput struct {
	Body struct {
		Token issuedTokenDTO `json:"token"`
	}
}

type revokeTokenInput struct {
	ID string `path:"id"`
}

func registerTokens(api huma.API, d Deps) {
	// Routes are always registered so they appear in OpenAPI; the
	// handlers return 503 if the deps required for token issuance are
	// not wired (e.g. local unit tests, the OpenAPI dump tool).
	issuer, _ := d.Authenticator.(authn.Issuer)

	huma.Register(api, huma.Operation{
		OperationID: "listMyTokens",
		Method:      http.MethodGet,
		Path:        "/v1/me/tokens",
		Summary:     "List the caller's active API tokens",
		Tags:        []string{"meta"},
	}, func(ctx context.Context, _ *struct{}) (*listTokensOutput, error) {
		if d.DB == nil {
			return nil, huma.Error503ServiceUnavailable("token issuance not configured")
		}
		p, err := requirePrincipal(ctx)
		if err != nil {
			return nil, err
		}
		tokens, err := listTokens(ctx, d.DB, p)
		if err != nil {
			return nil, huma.Error500InternalServerError(err.Error())
		}
		out := &listTokensOutput{}
		out.Body.Tokens = tokens
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID:   "createMyToken",
		Method:        http.MethodPost,
		Path:          "/v1/me/tokens",
		Summary:       "Mint a new API token for the caller",
		Description:   "The plaintext token is returned exactly once. Store it immediately - it cannot be recovered.",
		Tags:          []string{"meta"},
		DefaultStatus: http.StatusCreated,
	}, func(ctx context.Context, in *createTokenInput) (*createTokenOutput, error) {
		if issuer == nil {
			return nil, huma.Error503ServiceUnavailable("token issuance not configured")
		}
		p, err := requirePrincipal(ctx)
		if err != nil {
			return nil, err
		}
		req := authn.IssueTokenRequest{Label: in.Body.Label}
		switch {
		case p.IsOperator():
			req.OperatorID = p.OperatorID
		default:
			req.UserID = p.UserID
		}
		if in.Body.CustomerScope != "" {
			scope := ids.CustomerID(in.Body.CustomerScope)
			if !p.IsOperator() && !principalHasCustomer(p, scope) {
				return nil, huma.Error403Forbidden("principal has no access to that customer")
			}
			req.CustomerScope = scope
		} else if p.CustomerScope != "" {
			// Tokens issued from a scoped session inherit the scope.
			req.CustomerScope = p.CustomerScope
		}
		issued, err := issuer.Issue(ctx, req)
		if err != nil {
			return nil, huma.Error500InternalServerError(err.Error())
		}
		out := &createTokenOutput{}
		out.Body.Token = issuedTokenDTO{
			tokenDTO: tokenDTO{
				ID:            issued.ID,
				Label:         issued.Label,
				CustomerScope: string(req.CustomerScope),
				CreatedAt:     issued.CreatedAt,
			},
			Plaintext: issued.Plaintext,
		}
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID:   "revokeMyToken",
		Method:        http.MethodDelete,
		Path:          "/v1/me/tokens/{id}",
		Summary:       "Revoke one of the caller's API tokens",
		Tags:          []string{"meta"},
		DefaultStatus: http.StatusNoContent,
	}, func(ctx context.Context, in *revokeTokenInput) (*struct{}, error) {
		if issuer == nil || d.DB == nil {
			return nil, huma.Error503ServiceUnavailable("token issuance not configured")
		}
		p, err := requirePrincipal(ctx)
		if err != nil {
			return nil, err
		}
		owns, err := tokenBelongsTo(ctx, d.DB, in.ID, p)
		if err != nil {
			return nil, huma.Error500InternalServerError(err.Error())
		}
		if !owns {
			return nil, huma.Error404NotFound("token not found")
		}
		if err := issuer.Revoke(ctx, in.ID); err != nil {
			return nil, huma.Error500InternalServerError(err.Error())
		}
		return nil, nil
	})
}

func principalHasCustomer(p *authn.Principal, cid ids.CustomerID) bool {
	for _, m := range p.Memberships {
		if m.CustomerID == cid {
			return true
		}
	}
	return false
}

func listTokens(ctx context.Context, db *pgxpool.Pool, p *authn.Principal) ([]tokenDTO, error) {
	var (
		rows pgx.Rows
		err  error
	)
	switch {
	case p.IsOperator():
		rows, err = db.Query(ctx, `
			SELECT id, label, COALESCE(customer_scope,''), created_at, last_used_at
			FROM api_tokens
			WHERE operator_id = $1 AND revoked_at IS NULL
			ORDER BY created_at DESC
		`, string(p.OperatorID))
	default:
		rows, err = db.Query(ctx, `
			SELECT id, label, COALESCE(customer_scope,''), created_at, last_used_at
			FROM api_tokens
			WHERE user_id = $1 AND revoked_at IS NULL
			ORDER BY created_at DESC
		`, string(p.UserID))
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []tokenDTO{}
	for rows.Next() {
		var (
			t          tokenDTO
			lastUsedAt *time.Time
		)
		if err := rows.Scan(&t.ID, &t.Label, &t.CustomerScope, &t.CreatedAt, &lastUsedAt); err != nil {
			return nil, err
		}
		t.LastUsedAt = lastUsedAt
		out = append(out, t)
	}
	return out, rows.Err()
}

func tokenBelongsTo(ctx context.Context, db *pgxpool.Pool, tokenID string, p *authn.Principal) (bool, error) {
	var (
		userID, operatorID *string
	)
	err := db.QueryRow(ctx, `
		SELECT user_id, operator_id FROM api_tokens
		WHERE id = $1 AND revoked_at IS NULL
	`, tokenID).Scan(&userID, &operatorID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return false, nil
		}
		return false, err
	}
	if p.IsOperator() && operatorID != nil && *operatorID == string(p.OperatorID) {
		return true, nil
	}
	if !p.IsOperator() && userID != nil && *userID == string(p.UserID) {
		return true, nil
	}
	return false, nil
}
