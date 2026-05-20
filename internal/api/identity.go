package httpapi

import (
	"context"
	"errors"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/syntaqx/brexit/internal/platform/ids"
	"github.com/syntaqx/brexit/internal/ports/identity"
)

// ---- DTOs ----

type individualInquiryDTO struct {
	ID          string   `json:"id"`
	ExternalID  string   `json:"external_id"`
	UserID      string   `json:"user_id"`
	Result      string   `json:"result"`
	Reason      string   `json:"reason,omitempty"`
	Documents   []string `json:"documents,omitempty"`
	CreatedAt   string   `json:"created_at"`
	CompletedAt *string  `json:"completed_at,omitempty"`
}

func toIndividualInquiryDTO(i identity.IndividualInquiry) individualInquiryDTO {
	out := individualInquiryDTO{
		ID:         string(i.ID),
		ExternalID: i.ExternalID,
		UserID:     string(i.UserID),
		Result:     string(i.Result),
		Reason:     i.Reason,
		Documents:  i.Documents,
		CreatedAt:  i.CreatedAt.Format("2006-01-02T15:04:05Z07:00"),
	}
	if i.CompletedAt != nil {
		s := i.CompletedAt.Format("2006-01-02T15:04:05Z07:00")
		out.CompletedAt = &s
	}
	return out
}

type watchlistHitDTO struct {
	List   string `json:"list"`
	Name   string `json:"name"`
	Score  int    `json:"score"`
	Detail string `json:"detail,omitempty"`
}

// ---- inputs / outputs ----

type startKYCInput struct {
	Body struct {
		UserID      string `json:"user_id"`
		Email       string `json:"email"`
		FirstName   string `json:"first_name"`
		LastName    string `json:"last_name"`
		DateOfBirth string `json:"date_of_birth,omitempty" doc:"ISO 8601 date"`
		Address     string `json:"address,omitempty"`
		Country     string `json:"country" doc:"ISO 3166-1 alpha-2"`
	}
}

type kycOutput struct {
	Body struct {
		Inquiry individualInquiryDTO `json:"inquiry"`
	}
}

type getKYCInput struct {
	ID string `path:"id"`
}

type screenInput struct {
	Body struct {
		Name    string `json:"name"`
		Country string `json:"country,omitempty"`
	}
}

type screenOutput struct {
	Body struct {
		Hits []watchlistHitDTO `json:"hits"`
	}
}

// ---- registration ----

func registerIdentity(api huma.API, d Deps) {
	huma.Register(api, huma.Operation{
		OperationID: "startKYC",
		Method:      http.MethodPost,
		Path:        "/v1/identity/kyc",
		Summary:     "Start a KYC inquiry against an individual",
		Tags:        []string{"identity"},
	}, func(ctx context.Context, in *startKYCInput) (*kycOutput, error) {
		v := d.Router.IndividualVerifier(ctx, nil)
		inq, err := v.Start(ctx, identity.StartIndividualRequest{
			UserID:      ids.UserID(in.Body.UserID),
			Email:       in.Body.Email,
			FirstName:   in.Body.FirstName,
			LastName:    in.Body.LastName,
			DateOfBirth: in.Body.DateOfBirth,
			Address:     in.Body.Address,
			Country:     in.Body.Country,
		})
		if err != nil {
			return nil, huma.Error400BadRequest(err.Error())
		}
		out := &kycOutput{}
		out.Body.Inquiry = toIndividualInquiryDTO(*inq)
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "getKYCInquiry",
		Method:      http.MethodGet,
		Path:        "/v1/identity/kyc/{id}",
		Summary:     "Get a KYC inquiry",
		Tags:        []string{"identity"},
	}, func(ctx context.Context, in *getKYCInput) (*kycOutput, error) {
		v := d.Router.IndividualVerifier(ctx, nil)
		inq, err := v.Get(ctx, ids.KYCInquiryID(in.ID))
		if err != nil {
			if errors.Is(err, identity.ErrNotFound) {
				return nil, huma.Error404NotFound("inquiry not found")
			}
			return nil, huma.Error500InternalServerError(err.Error())
		}
		out := &kycOutput{}
		out.Body.Inquiry = toIndividualInquiryDTO(*inq)
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "screenWatchlist",
		Method:      http.MethodPost,
		Path:        "/v1/identity/screen",
		Summary:     "Screen a name against sanctions / PEP / adverse-media lists",
		Tags:        []string{"identity"},
	}, func(ctx context.Context, in *screenInput) (*screenOutput, error) {
		s := d.Router.WatchlistScreener(ctx, nil)
		hits, err := s.Screen(ctx, in.Body.Name, in.Body.Country)
		if err != nil {
			return nil, huma.Error500InternalServerError(err.Error())
		}
		out := &screenOutput{}
		out.Body.Hits = make([]watchlistHitDTO, 0, len(hits))
		for _, h := range hits {
			out.Body.Hits = append(out.Body.Hits, watchlistHitDTO{
				List: h.List, Name: h.Name, Score: h.Score, Detail: h.Detail,
			})
		}
		return out, nil
	})
}
