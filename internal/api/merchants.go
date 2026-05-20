package httpapi

import (
	"context"
	"errors"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/jackc/pgx/v5"

	"github.com/syntaqx/brexit/internal/adapters/enrichment/local"
	"github.com/syntaqx/brexit/internal/domain/audit"
	"github.com/syntaqx/brexit/internal/ports/enrichment"
)

// Merchant lookups + canonical-merchant management. Lookup is open to
// any authenticated principal (the customer app uses it to enrich
// transaction history). Create / alias mutations are operator-only -
// they shape the canonical merchant database that powers every other
// customer's enrichment.

type merchantMatchDTO struct {
	MerchantID    string  `json:"merchant_id"`
	CanonicalName string  `json:"canonical_name"`
	Category      string  `json:"category,omitempty"`
	PrimaryMCC    string  `json:"primary_mcc,omitempty"`
	Country       string  `json:"country,omitempty"`
	RiskScore     int     `json:"risk_score"`
	Confidence    float64 `json:"confidence"`
	Source        string  `json:"source"`
}

type merchantDTO struct {
	ID            string `json:"id"`
	CanonicalName string `json:"canonical_name"`
	Category      string `json:"category,omitempty"`
	PrimaryMCC    string `json:"primary_mcc,omitempty"`
	Country       string `json:"country,omitempty"`
	RiskScore     int    `json:"risk_score"`
}

func registerMerchants(api huma.API, d Deps) {
	huma.Register(api, huma.Operation{
		OperationID: "lookupMerchant",
		Method:      http.MethodPost,
		Path:        "/v1/merchants/lookup",
		Summary:     "Resolve a raw descriptor to a canonical merchant",
		Description: "Returns the best match from the in-house merchant database, or 404 when nothing crosses the confidence floor.",
		Tags:        []string{"merchants"},
	}, func(ctx context.Context, in *struct {
		Body struct {
			Descriptor string `json:"descriptor" minLength:"1"`
		}
	}) (*struct {
		Body struct {
			Match merchantMatchDTO `json:"match"`
		}
	}, error) {
		if _, err := requirePrincipal(ctx); err != nil {
			return nil, err
		}
		enricher := d.Router.MerchantEnricher(ctx, nil)
		if enricher == nil {
			return nil, huma.Error503ServiceUnavailable("enrichment.merchant: not configured")
		}
		match, err := enricher.Enrich(ctx, in.Body.Descriptor)
		if errors.Is(err, enrichment.ErrNoMatch) {
			return nil, huma.Error404NotFound("no merchant match")
		}
		if err != nil {
			return nil, huma.Error500InternalServerError(err.Error())
		}
		out := &struct {
			Body struct {
				Match merchantMatchDTO `json:"match"`
			}
		}{}
		out.Body.Match = merchantMatchDTO{
			MerchantID: match.MerchantID, CanonicalName: match.CanonicalName,
			Category: match.Category, PrimaryMCC: match.PrimaryMCC,
			Country: match.Country, RiskScore: match.RiskScore,
			Confidence: match.Confidence, Source: match.Source,
		}
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "getMerchant",
		Method:      http.MethodGet,
		Path:        "/v1/merchants/{id}",
		Summary:     "Get a canonical merchant by id",
		Tags:        []string{"merchants"},
	}, func(ctx context.Context, in *struct {
		ID string `path:"id"`
	}) (*struct {
		Body struct {
			Merchant merchantDTO `json:"merchant"`
		}
	}, error) {
		if _, err := requirePrincipal(ctx); err != nil {
			return nil, err
		}
		if d.DB == nil {
			return nil, huma.Error503ServiceUnavailable("db not configured")
		}
		m := merchantDTO{ID: in.ID}
		err := d.DB.QueryRow(ctx, `
			SELECT canonical_name, COALESCE(category,''), COALESCE(primary_mcc,''),
			       COALESCE(country,''), COALESCE(risk_score,0)
			FROM merchants WHERE id = $1
		`, in.ID).Scan(&m.CanonicalName, &m.Category, &m.PrimaryMCC, &m.Country, &m.RiskScore)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, huma.Error404NotFound("merchant not found")
		}
		if err != nil {
			return nil, huma.Error500InternalServerError(err.Error())
		}
		out := &struct {
			Body struct {
				Merchant merchantDTO `json:"merchant"`
			}
		}{}
		out.Body.Merchant = m
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID:   "createMerchant",
		Method:        http.MethodPost,
		Path:          "/v1/merchants",
		Summary:       "Create a canonical merchant (operator-only)",
		Description:   "Persists a new row in the canonical merchant database. Operators add rows via Sudo /ops/enrichment when low-confidence matches arrive.",
		Tags:          []string{"merchants"},
		DefaultStatus: http.StatusCreated,
	}, func(ctx context.Context, in *struct {
		Body struct {
			CanonicalName string `json:"canonical_name" minLength:"1"`
			Category      string `json:"category,omitempty"`
			PrimaryMCC    string `json:"primary_mcc,omitempty"`
			Country       string `json:"country,omitempty"`
			RiskScore     int    `json:"risk_score,omitempty" minimum:"0" maximum:"100"`
		}
	}) (*struct {
		Body struct {
			Merchant merchantDTO `json:"merchant"`
		}
	}, error) {
		op, err := requireOperator(ctx, "ops")
		if err != nil {
			return nil, err
		}
		seed, ok := requireSeedingMerchantEnricher(d)
		if !ok {
			return nil, huma.Error503ServiceUnavailable("merchant: local adapter required for seeding")
		}
		id, err := seed.SeedMerchant(ctx, in.Body.CanonicalName, in.Body.Category,
			in.Body.PrimaryMCC, in.Body.Country, in.Body.RiskScore)
		if err != nil {
			return nil, huma.Error400BadRequest(err.Error())
		}
		if d.AuditStore != nil {
			_, _ = d.AuditStore.Write(ctx, audit.Event{
				ActorType: audit.ActorOperator, ActorID: string(op.OperatorID),
				SubjectType: "merchant", SubjectID: id,
				EventType: "merchant.created",
				Payload: map[string]any{
					"canonical_name": in.Body.CanonicalName,
					"category":       in.Body.Category,
					"primary_mcc":    in.Body.PrimaryMCC,
					"country":        in.Body.Country,
					"risk_score":     in.Body.RiskScore,
				},
			})
		}
		out := &struct {
			Body struct {
				Merchant merchantDTO `json:"merchant"`
			}
		}{}
		out.Body.Merchant = merchantDTO{
			ID: id, CanonicalName: in.Body.CanonicalName, Category: in.Body.Category,
			PrimaryMCC: in.Body.PrimaryMCC, Country: in.Body.Country,
			RiskScore: in.Body.RiskScore,
		}
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID:   "addMerchantAlias",
		Method:        http.MethodPost,
		Path:          "/v1/merchants/{id}/aliases",
		Summary:       "Teach the enricher a new alias (operator-only)",
		Tags:          []string{"merchants"},
		DefaultStatus: http.StatusCreated,
	}, func(ctx context.Context, in *struct {
		ID   string `path:"id"`
		Body struct {
			Descriptor string `json:"descriptor" minLength:"1"`
			Source     string `json:"source,omitempty"`
		}
	}) (*struct {
		Body struct {
			Added bool `json:"added"`
		}
	}, error) {
		op, err := requireOperator(ctx, "ops")
		if err != nil {
			return nil, err
		}
		seed, ok := requireSeedingMerchantEnricher(d)
		if !ok {
			return nil, huma.Error503ServiceUnavailable("merchant: local adapter required for alias mutation")
		}
		if err := seed.AddAlias(ctx, in.ID, in.Body.Descriptor, in.Body.Source); err != nil {
			return nil, huma.Error400BadRequest(err.Error())
		}
		if d.AuditStore != nil {
			_, _ = d.AuditStore.Write(ctx, audit.Event{
				ActorType: audit.ActorOperator, ActorID: string(op.OperatorID),
				SubjectType: "merchant", SubjectID: in.ID,
				EventType: "merchant.alias.added",
				Payload:   map[string]any{"descriptor": in.Body.Descriptor, "source": in.Body.Source},
			})
		}
		out := &struct {
			Body struct {
				Added bool `json:"added"`
			}
		}{}
		out.Body.Added = true
		return out, nil
	})
}

// requireSeedingMerchantEnricher narrows the active enricher to one
// that supports operator-driven merchant + alias mutations. Today
// that's the local in-house adapter; any future vendor adapter would
// need to either implement the same surface or wire its own ingestion.
func requireSeedingMerchantEnricher(d Deps) (*local.Merchant, bool) {
	enricher := d.Router.MerchantEnricher(context.Background(), nil)
	m, ok := enricher.(*local.Merchant)
	return m, ok
}
