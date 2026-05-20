package httpapi

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/syntaqx/brexit/internal/domain/authdecisions"
	cardsdomain "github.com/syntaqx/brexit/internal/domain/cards"
	"github.com/syntaqx/brexit/internal/domain/ledger"
	"github.com/syntaqx/brexit/internal/platform/ids"
	"github.com/syntaqx/brexit/internal/platform/money"
	"github.com/syntaqx/brexit/internal/ports/cards"
)

// ---- input/output types ----

type createCardInput struct {
	Body struct {
		CardholderID     string `json:"cardholder_id" doc:"Cardholder user ID (usr_...)" example:"usr_01h..."`
		LegalEntityID    string `json:"legal_entity_id,omitempty" doc:"Owning legal entity (ent_...). Optional when X-Brexit-Entity header is set or the principal has exactly one entity."`
		FundingAccountID string `json:"funding_account_id,omitempty" doc:"Ledger account to spend against. Auto-provisioned if omitted."`
		Type             string `json:"type" enum:"virtual,physical"`
		LimitMinor       int64  `json:"limit_minor" minimum:"100" doc:"Spend limit in minor units of currency"`
		LimitCurrency    string `json:"limit_currency" doc:"ISO 4217 (or BXP)" default:"USD"`
		Nickname         string `json:"nickname,omitempty"`
	}
}

type cardOutput struct {
	Body struct {
		Card cardDTO `json:"card"`
	}
}

type listCardsInput struct {
	LegalEntityID string `query:"legal_entity_id" doc:"Optional when X-Brexit-Entity header is set or the principal has exactly one entity."`
	Status        string `query:"status" enum:"active,frozen,terminated"`
}

type listCardsOutput struct {
	Body struct {
		Cards []cardDTO `json:"cards"`
	}
}

type cardByIDInput struct {
	ID string `path:"id"`
}

type updateCardInput struct {
	ID   string `path:"id"`
	Body struct {
		Status        *string `json:"status,omitempty" enum:"active,frozen,terminated"`
		LimitMinor    *int64  `json:"limit_minor,omitempty"`
		LimitCurrency *string `json:"limit_currency,omitempty"`
		Nickname      *string `json:"nickname,omitempty"`
	}
}

type terminateCardInput struct {
	ID   string `path:"id"`
	Body struct {
		Reason string `json:"reason,omitempty"`
	}
}

// ---- registration ----

func registerCards(api huma.API, d Deps) {
	huma.Register(api, huma.Operation{
		OperationID: "createCard",
		Method:      http.MethodPost,
		Path:        "/v1/cards",
		Summary:     "Issue a card",
		Tags:        []string{"cards"},
	}, func(ctx context.Context, in *createCardInput) (*cardOutput, error) {
		entityID, _, err := requireEntity(ctx, in.Body.LegalEntityID)
		if err != nil {
			return nil, err
		}
		issuer := d.Router.CardIssuer(ctx, nil)
		currency := money.Currency(in.Body.LimitCurrency)
		if currency == "" {
			currency = money.USD
		}
		fundingID := ids.AccountID(in.Body.FundingAccountID)
		if fundingID == "" {
			if d.Ledger == nil {
				return nil, huma.Error500InternalServerError("ledger not configured; cannot auto-provision funding account")
			}
			acc, err := d.Ledger.CreateAccount(ctx, ledger.CreateAccountRequest{
				LegalEntityID: entityID,
				Type:          ledger.AccountAsset,
				Currency:      currency,
				Name:          "card funding: " + in.Body.Nickname,
			})
			if err != nil {
				return nil, huma.Error400BadRequest("provision funding account: " + err.Error())
			}
			fundingID = acc.ID
		}
		card, err := issuer.CreateCard(ctx, cards.CreateCardRequest{
			CardholderID:     ids.UserID(in.Body.CardholderID),
			LegalEntityID:    entityID,
			FundingAccountID: fundingID,
			Type:             cards.CardType(in.Body.Type),
			Limit:            money.New(in.Body.LimitMinor, currency),
			Nickname:         in.Body.Nickname,
		})
		if err != nil {
			return nil, huma.Error400BadRequest(err.Error())
		}
		// Enqueue the post-issue saga (welcome notification + future
		// audit/reconciliation steps). Best-effort: a failure to
		// enqueue logs and returns success, since the card itself has
		// been issued and a missing welcome email is recoverable.
		if d.CardsSaga != nil {
			email := lookupCardholderEmail(ctx, d, card.CardholderID)
			_ = d.CardsSaga.InsertCardIssued(ctx, cardsdomain.IssuedArgsFor(
				card.ID, card.CardholderID, card.LegalEntityID,
				email, card.Last4, card.Nickname,
			))
		}
		out := &cardOutput{}
		out.Body.Card = toDTO(card)
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "listCards",
		Method:      http.MethodGet,
		Path:        "/v1/cards",
		Summary:     "List cards for a legal entity",
		Tags:        []string{"cards"},
	}, func(ctx context.Context, in *listCardsInput) (*listCardsOutput, error) {
		entityID, _, err := requireEntity(ctx, in.LegalEntityID)
		if err != nil {
			return nil, err
		}
		issuer := d.Router.CardIssuer(ctx, nil)
		var status *cards.CardStatus
		if in.Status != "" {
			s := cards.CardStatus(in.Status)
			status = &s
		}
		list, err := issuer.ListCards(ctx, entityID, status)
		if err != nil {
			return nil, huma.Error500InternalServerError(err.Error())
		}
		out := &listCardsOutput{}
		out.Body.Cards = make([]cardDTO, 0, len(list))
		for i := range list {
			out.Body.Cards = append(out.Body.Cards, toDTO(&list[i]))
		}
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "getCard",
		Method:      http.MethodGet,
		Path:        "/v1/cards/{id}",
		Summary:     "Fetch a card",
		Tags:        []string{"cards"},
	}, func(ctx context.Context, in *cardByIDInput) (*cardOutput, error) {
		p, err := requirePrincipal(ctx)
		if err != nil {
			return nil, err
		}
		issuer := d.Router.CardIssuer(ctx, nil)
		card, err := issuer.GetCard(ctx, ids.CardID(in.ID))
		if err != nil {
			if errors.Is(err, cards.ErrNotFound) {
				return nil, huma.Error404NotFound("card not found")
			}
			return nil, huma.Error500InternalServerError(err.Error())
		}
		if err := assertCardAccess(p, card); err != nil {
			return nil, err
		}
		out := &cardOutput{}
		out.Body.Card = toDTO(card)
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "updateCard",
		Method:      http.MethodPatch,
		Path:        "/v1/cards/{id}",
		Summary:     "Update a card",
		Tags:        []string{"cards"},
	}, func(ctx context.Context, in *updateCardInput) (*cardOutput, error) {
		p, err := requirePrincipal(ctx)
		if err != nil {
			return nil, err
		}
		issuer := d.Router.CardIssuer(ctx, nil)
		existing, err := issuer.GetCard(ctx, ids.CardID(in.ID))
		if err != nil {
			if errors.Is(err, cards.ErrNotFound) {
				return nil, huma.Error404NotFound("card not found")
			}
			return nil, huma.Error500InternalServerError(err.Error())
		}
		if err := assertCardAccess(p, existing); err != nil {
			return nil, err
		}
		req := cards.UpdateCardRequest{Nickname: in.Body.Nickname}
		if in.Body.Status != nil {
			s := cards.CardStatus(*in.Body.Status)
			req.Status = &s
		}
		if in.Body.LimitMinor != nil {
			currency := money.USD
			if in.Body.LimitCurrency != nil && *in.Body.LimitCurrency != "" {
				currency = money.Currency(*in.Body.LimitCurrency)
			}
			m := money.New(*in.Body.LimitMinor, currency)
			req.Limit = &m
		}
		card, err := issuer.UpdateCard(ctx, ids.CardID(in.ID), req)
		if err != nil {
			if errors.Is(err, cards.ErrNotFound) {
				return nil, huma.Error404NotFound("card not found")
			}
			return nil, huma.Error500InternalServerError(err.Error())
		}
		out := &cardOutput{}
		out.Body.Card = toDTO(card)
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID:   "terminateCard",
		Method:        http.MethodPost,
		Path:          "/v1/cards/{id}/terminate",
		Summary:       "Permanently terminate a card",
		Tags:          []string{"cards"},
		DefaultStatus: http.StatusNoContent,
	}, func(ctx context.Context, in *terminateCardInput) (*struct{}, error) {
		p, err := requirePrincipal(ctx)
		if err != nil {
			return nil, err
		}
		issuer := d.Router.CardIssuer(ctx, nil)
		existing, err := issuer.GetCard(ctx, ids.CardID(in.ID))
		if err != nil {
			if errors.Is(err, cards.ErrNotFound) {
				return nil, huma.Error404NotFound("card not found")
			}
			return nil, huma.Error500InternalServerError(err.Error())
		}
		if err := assertCardAccess(p, existing); err != nil {
			return nil, err
		}
		if err := issuer.Terminate(ctx, ids.CardID(in.ID), in.Body.Reason); err != nil {
			if errors.Is(err, cards.ErrNotFound) {
				return nil, huma.Error404NotFound("card not found")
			}
			return nil, huma.Error500InternalServerError(err.Error())
		}
		return nil, nil
	})

	// Cardholder-scoped decisions feed. Same data source as
	// /v1/fraud/decisions but scoped to a card the principal can
	// reach (so cardholders can see their own activity without
	// operator privileges).
	huma.Register(api, huma.Operation{
		OperationID: "listCardDecisions",
		Method:      http.MethodGet,
		Path:        "/v1/cards/{id}/decisions",
		Summary:     "List authorization decisions for a card",
		Description: "Returns approvals and declines on this card, newest first. Available to anyone who can see the card.",
		Tags:        []string{"cards"},
	}, func(ctx context.Context, in *listCardDecisionsInput) (*listCardDecisionsOutput, error) {
		p, err := requirePrincipal(ctx)
		if err != nil {
			return nil, err
		}
		if d.AuthDecisions == nil {
			return nil, huma.Error503ServiceUnavailable("auth_decisions store not configured")
		}
		issuer := d.Router.CardIssuer(ctx, nil)
		card, err := issuer.GetCard(ctx, ids.CardID(in.ID))
		if err != nil {
			if errors.Is(err, cards.ErrNotFound) {
				return nil, huma.Error404NotFound("card not found")
			}
			return nil, huma.Error500InternalServerError(err.Error())
		}
		if err := assertCardAccess(p, card); err != nil {
			return nil, err
		}
		f := authdecisions.ListFilter{
			CardID:   ids.CardID(in.ID),
			Decision: in.Decision,
			Limit:    in.Limit,
		}
		if in.Since != "" {
			t, err := time.Parse(time.RFC3339, in.Since)
			if err != nil {
				return nil, huma.Error400BadRequest("since: " + err.Error())
			}
			f.Since = t
		}
		decisions, err := d.AuthDecisions.List(ctx, f)
		if err != nil {
			return nil, huma.Error500InternalServerError(err.Error())
		}
		out := &listCardDecisionsOutput{}
		out.Body.Decisions = make([]authDecisionDTO, 0, len(decisions))
		for _, dec := range decisions {
			out.Body.Decisions = append(out.Body.Decisions, toDecisionDTO(dec))
		}
		return out, nil
	})
}

type listCardDecisionsInput struct {
	ID       string `path:"id"`
	Decision string `query:"decision" enum:",approve,decline"`
	Since    string `query:"since" doc:"RFC 3339 timestamp."`
	Limit    int    `query:"limit" minimum:"1" maximum:"500"`
}

type listCardDecisionsOutput struct {
	Body struct {
		Decisions []authDecisionDTO `json:"decisions"`
	}
}

// lookupCardholderEmail resolves the cardholder's email so the
// post-issue saga can address the welcome notification. Returns the
// empty string on any failure - the worker treats that as "skip" and
// logs the gap rather than blocking card issuance on a side-channel.
func lookupCardholderEmail(ctx context.Context, d Deps, userID ids.UserID) string {
	if d.DB == nil || userID == "" {
		return ""
	}
	var email string
	if err := d.DB.QueryRow(ctx,
		`SELECT email FROM users WHERE id = $1`, string(userID),
	).Scan(&email); err != nil {
		return ""
	}
	return email
}
