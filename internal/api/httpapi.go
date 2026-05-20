// Package httpapi assembles the customer + sudo + public HTTP API.
//
// Routes are registered into a Huma v2 API instance, which means OpenAPI is
// the canonical contract: any handler exposed here will appear in the
// generated openapi.yaml and the published @syntaqx/brexit-sdk.
package httpapi

import (
	"context"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humachi"
	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	qboadapter "github.com/syntaqx/brexit/internal/adapters/accounting/qbo"
	accountingdomain "github.com/syntaqx/brexit/internal/domain/accounting"
	"github.com/syntaqx/brexit/internal/domain/approvals"
	"github.com/syntaqx/brexit/internal/domain/audit"
	"github.com/syntaqx/brexit/internal/domain/authdecisions"
	"github.com/syntaqx/brexit/internal/domain/bills"
	"github.com/syntaqx/brexit/internal/domain/budgets"
	cardsdomain "github.com/syntaqx/brexit/internal/domain/cards"
	"github.com/syntaqx/brexit/internal/domain/cases"
	"github.com/syntaqx/brexit/internal/domain/crm"
	"github.com/syntaqx/brexit/internal/domain/expenses"
	"github.com/syntaqx/brexit/internal/domain/ledger"
	notifyinbox "github.com/syntaqx/brexit/internal/domain/notifications"
	"github.com/syntaqx/brexit/internal/domain/onboarding"
	"github.com/syntaqx/brexit/internal/domain/rewards"
	"github.com/syntaqx/brexit/internal/domain/underwriting"
	"github.com/syntaqx/brexit/internal/domain/vendors"
	"github.com/syntaqx/brexit/internal/platform/adapterrouter"
	"github.com/syntaqx/brexit/internal/platform/authn"
	"github.com/syntaqx/brexit/internal/platform/clock"
	"github.com/syntaqx/brexit/internal/platform/tenancy"
	"github.com/syntaqx/brexit/internal/ports/cards"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Deps is the bag of dependencies all handlers may need.
type Deps struct {
	Router          *adapterrouter.Router
	DB              *pgxpool.Pool // direct pool access for endpoints that read shared platform tables (api_tokens, etc.)
	Ledger          *ledger.Store
	Clock           clock.Clock
	WebhooksURL     string              // base URL of the cmd/webhooks process for admin simulators
	Authenticator   authn.Authenticator // bearer-token resolver; nil disables auth (local dev convenience)
	AccountingStore *accountingdomain.ConnectionStore
	QBOOAuth        *qboadapter.OAuthClient

	// In-house product engines.
	Approvals    *approvals.Store
	Underwriting *underwriting.Engine
	Budgets      *budgets.Store
	Vendors      *vendors.Store
	Expenses     *expenses.Store
	Bills        *bills.Store
	Rewards      *rewards.Engine

	// CardsSaga, when set, is enqueued after a successful CreateCard
	// to dispatch the welcome notification and any future post-issue
	// side effects. Nil disables the saga (synchronous flow only) -
	// used in tests and in deploys where cmd/worker isn't running.
	CardsSaga cardsdomain.Engine

	// Onboarding wires the application state machine. The handler
	// creates rows via the Store and enqueues the first saga step
	// through the Engine. Nil disables the /v1/applications surface.
	Onboarding       *onboarding.Store
	OnboardingEngine onboarding.Engine

	// Sudo + cross-cutting stores. Nil values disable the
	// corresponding HTTP surface (the modules early-return when their
	// store dependency is missing).
	AuditStore    *audit.Store
	AuthDecisions *authdecisions.Store
	Cases         *cases.Store
	CRM           *crm.Store
	Inbox         *notifyinbox.Store // per-principal notification inbox; nil disables /v1/notifications
}

// New wires every HTTP route into a single chi router and returns it along
// with the underlying Huma API for testing.
func New(d Deps) (http.Handler, huma.API) {
	r := chi.NewMux()
	r.Use(middleware.RequestID)
	r.Use(middleware.RealIP)
	r.Use(middleware.Recoverer)
	r.Use(corsMiddleware)
	r.Use(middleware.Timeout(30 * time.Second))
	if d.Authenticator != nil {
		// Open paths: liveness probe + OpenAPI doc + local-only admin
		// simulators (the latter intentionally permissive so the demo
		// playground works without minting a token).
		r.Use(tenancy.HTTPMiddleware(d.Authenticator,
			"/health", "/openapi.yaml", "/openapi.json", "/docs",
			"/v1/admin/local/", "/v1/auth/",
		))
	}

	config := huma.DefaultConfig("Brexit API", "0.1.0")
	config.Info.Description = "Brexit corporate spend platform API."
	config.Servers = []*huma.Server{{URL: "/", Description: "Current host"}}
	api := humachi.New(r, config)

	registerHealth(api)
	registerMe(api, d)
	registerTokens(api, d)
	registerCards(api, d)
	registerAdmin(api, d)
	registerLedger(api, d)
	registerBanking(api, d)
	registerBankLinking(api, d)
	registerIdentity(api, d)
	registerHRIS(api, d)
	registerAccounting(api, d)
	registerNotifications(api, d)
	registerEnrichment(api, d)
	registerObjectStore(api, d)
	registerApprovals(api, d)
	registerUnderwriting(api, d)
	registerBudgets(api, d)
	registerVendors(api, d)
	registerExpenses(api, d)
	registerBills(api, d)
	registerRewards(api, d)
	registerApplications(api, d)

	// Backend close-out surfaces (Tier 1 + Tier 2):
	// auth flow, adapter overrides, operators CRUD, audit query,
	// fraud queue, cases, CRM, merchant enrichment.
	registerAuth(api, d)
	registerAdapterAdmin(api, d)
	registerOperators(api, d)
	registerAudit(api, d)
	registerFraud(api, d)
	registerCases(api, d)
	registerCRM(api, d)
	registerMerchants(api, d)

	// Aggregate / cross-domain projections: dashboard, unified
	// transaction history, and /me/summary badge counts.
	registerMeSummary(api, d)
	registerDashboard(api, d)
	registerTransactions(api, d)
	registerMembers(api, d)

	// Operator-only utility surfaces: impersonation, global search,
	// queue counters, mock event injector.
	registerImpersonation(api, d)
	registerAdminSearch(api, d)
	registerAdminCustomers(api, d)
	registerAdminQueues(api, d)

	return r, api
}

// corsMiddleware allows the customer + sudo + playground frontends to
// call the API from a different origin. We authenticate via Bearer
// tokens (no cookies on the API surface), so we can stay liberal -
// reflect any Origin and skip credentialed-mode entirely. Preflights
// short-circuit before tenancy middleware so anonymous OPTIONS never
// hit the authenticator.
func corsMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		if origin != "" {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Add("Vary", "Origin")
		}
		if r.Method == http.MethodOptions && r.Header.Get("Access-Control-Request-Method") != "" {
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
			reqHdrs := r.Header.Get("Access-Control-Request-Headers")
			if reqHdrs == "" {
				reqHdrs = "Authorization, Content-Type, Idempotency-Key"
			}
			w.Header().Set("Access-Control-Allow-Headers", reqHdrs)
			w.Header().Set("Access-Control-Max-Age", "600")
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// ---- health ----

type healthOutput struct {
	Body struct {
		Status string    `json:"status" example:"ok"`
		Time   time.Time `json:"time"`
	}
}

func registerHealth(api huma.API) {
	huma.Register(api, huma.Operation{
		OperationID: "health",
		Method:      http.MethodGet,
		Path:        "/health",
		Summary:     "Liveness probe",
		Tags:        []string{"meta"},
	}, func(ctx context.Context, _ *struct{}) (*healthOutput, error) {
		out := &healthOutput{}
		out.Body.Status = "ok"
		out.Body.Time = time.Now().UTC()
		return out, nil
	})
}

// ---- cards ----

type cardDTO struct {
	ID               string    `json:"id"`
	CardholderID     string    `json:"cardholder_id"`
	LegalEntityID    string    `json:"legal_entity_id"`
	FundingAccountID string    `json:"funding_account_id,omitempty"`
	Type             string    `json:"type"`
	Status           string    `json:"status"`
	Last4            string    `json:"last4"`
	Brand            string    `json:"brand"`
	LimitMinor       int64     `json:"limit_minor"`
	LimitCurrency    string    `json:"limit_currency"`
	Nickname         string    `json:"nickname,omitempty"`
	CreatedAt        time.Time `json:"created_at"`
}

func toDTO(c *cards.Card) cardDTO {
	return cardDTO{
		ID:               string(c.ID),
		CardholderID:     string(c.CardholderID),
		LegalEntityID:    string(c.LegalEntityID),
		FundingAccountID: string(c.FundingAccountID),
		Type:             string(c.Type),
		Status:           string(c.Status),
		Last4:            c.Last4,
		Brand:            c.Brand,
		LimitMinor:       c.LimitMinor,
		LimitCurrency:    string(c.LimitCurrency),
		Nickname:         c.Nickname,
		CreatedAt:        c.CreatedAt,
	}
}
