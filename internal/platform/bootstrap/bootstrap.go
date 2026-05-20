// Package bootstrap wires every capability registry, the AdapterRouter,
// and the cross-cutting platform handles (clock, vendormap, ledger
// store) that any Brexit binary needs at startup.
//
// Both cmd/api and cmd/worker build identical registry sets; keeping the
// construction in one place means a new capability adapter only has to
// land in one wiring file, not two. Binary-specific concerns (HTTP
// server, River workers, OAuth refreshers) stay in cmd/*.
package bootstrap

import (
	"os"

	"github.com/jackc/pgx/v5/pgxpool"

	accountingadapters "github.com/syntaqx/brexit/internal/adapters/accounting"
	banklinkingadapters "github.com/syntaqx/brexit/internal/adapters/bank_linking"
	bankingadapters "github.com/syntaqx/brexit/internal/adapters/banking"
	cardsadapters "github.com/syntaqx/brexit/internal/adapters/cards"
	enrichmentadapters "github.com/syntaqx/brexit/internal/adapters/enrichment"
	fraudadapters "github.com/syntaqx/brexit/internal/adapters/fraud"
	hrisadapters "github.com/syntaqx/brexit/internal/adapters/hris"
	identityadapters "github.com/syntaqx/brexit/internal/adapters/identity"
	notificationadapters "github.com/syntaqx/brexit/internal/adapters/notifications"
	objectstoreadapters "github.com/syntaqx/brexit/internal/adapters/object_store"
	policyadapters "github.com/syntaqx/brexit/internal/adapters/policy"
	ssoadapters "github.com/syntaqx/brexit/internal/adapters/sso"
	workflowsadapters "github.com/syntaqx/brexit/internal/adapters/workflows"
	"github.com/syntaqx/brexit/internal/domain/budgets"
	"github.com/syntaqx/brexit/internal/domain/ledger"
	"github.com/syntaqx/brexit/internal/platform/adapterrouter"
	"github.com/syntaqx/brexit/internal/platform/clock"
	"github.com/syntaqx/brexit/internal/platform/config"
	"github.com/syntaqx/brexit/internal/platform/vendormap"
)

// Stack groups everything constructed during Build. Binaries take what
// they need and ignore the rest; the AdapterRouter is the primary
// consumer surface, the other fields are convenience handles that would
// otherwise be re-constructed identically in each cmd/* main.
type Stack struct {
	Cfg       *config.Config
	DB        *pgxpool.Pool
	Clock     clock.Clock
	VendorMap *vendormap.Store
	Ledger    *ledger.Store
	Router    *adapterrouter.Router

	// Registries are surfaced individually for the rare caller that
	// needs to talk to one directly (Sudo's adapter swap UI, the
	// admin API). Routine code should go through Router.
	Cards         *cardsadapters.Registry
	Policy        *policyadapters.Registry
	Fraud         *fraudadapters.Registry
	Banking       *bankingadapters.Registry
	BankLinking   *banklinkingadapters.Registry
	Identity      *identityadapters.Registries
	Notifications *notificationadapters.Registries
	ObjectStore   *objectstoreadapters.Registry
	Enrichment    *enrichmentadapters.Registries
	SSO           *ssoadapters.Registry
	Accounting    *accountingadapters.Registry
	HRIS          *hrisadapters.Registry
	Workflows     *workflowsadapters.Registry
}

// Build constructs every adapter registry whose dependencies are
// satisfied by cfg and wires them into an AdapterRouter. The pool
// is borrowed, not owned; callers remain responsible for Close().
// clk defaults to clock.System when zero.
func Build(cfg *config.Config, pool *pgxpool.Pool, clk clock.Clock) *Stack {
	if clk == nil {
		clk = clock.System{}
	}
	vmap := vendormap.New(pool)

	cards := cardsadapters.New(cardsadapters.Deps{DB: pool, Clock: clk, Creds: cfg.Vendors})
	budgetReader := budgets.NewReader(pool, clk)
	policy := policyadapters.New(policyadapters.Deps{DB: pool, Clock: clk, Budgets: budgetReader})
	fraud := fraudadapters.New(fraudadapters.Deps{DB: pool, Clock: clk})
	banking := bankingadapters.New(bankingadapters.Deps{
		DB: pool, Clock: clk, VendorMap: vmap,
		IncreaseSandboxKey:    cfg.Vendors.IncreaseSandboxAPIKey,
		IncreaseProductionKey: cfg.Vendors.IncreaseProductionAPIKey,
	})
	banklinking := banklinkingadapters.New(banklinkingadapters.Deps{
		DB: pool, Clock: clk, VendorMap: vmap,
		PlaidClientID:         cfg.Vendors.PlaidClientID,
		PlaidSandboxSecret:    cfg.Vendors.PlaidSandboxSecret,
		PlaidProductionSecret: cfg.Vendors.PlaidProductionSecret,
	})
	identity := identityadapters.New(identityadapters.Deps{
		DB: pool, Clock: clk, VendorMap: vmap,
		PersonaSandboxKey:    cfg.Vendors.PersonaSandboxAPIKey,
		PersonaProductionKey: cfg.Vendors.PersonaProductionAPIKey,
	})
	notif := notificationadapters.New(notificationadapters.Deps{
		OutboxDir:    os.Getenv("BREXIT_OUTBOX_DIR"),
		ResendAPIKey: cfg.Vendors.ResendAPIKey,
	})
	objectStore := objectstoreadapters.New(objectstoreadapters.Deps{
		LocalRoot:         os.Getenv("BREXIT_LOCAL_STORAGE_DIR"),
		R2AccountID:       cfg.Vendors.R2AccountID,
		R2AccessKeyID:     cfg.Vendors.R2AccessKeyID,
		R2SecretAccessKey: cfg.Vendors.R2SecretAccessKey,
		R2Endpoint:        cfg.Vendors.R2Endpoint,
	})
	enrichment := enrichmentadapters.New(enrichmentadapters.Deps{
		Pool:         pool,
		MindeeAPIKey: cfg.Vendors.MindeeAPIKey,
	})
	sso := ssoadapters.New(ssoadapters.Deps{
		DevEmail:              cfg.Vendors.DevEmail,
		WorkOSCustomersAPIKey: cfg.Vendors.WorkOSCustomersAPIKey,
		WorkOSCustomersClient: cfg.Vendors.WorkOSCustomersClient,
		WorkOSSudoAPIKey:      cfg.Vendors.WorkOSSudoAPIKey,
		WorkOSSudoClient:      cfg.Vendors.WorkOSSudoClient,
	})
	accounting := accountingadapters.New(accountingadapters.Deps{DB: pool})
	hris := hrisadapters.New(hrisadapters.Deps{})
	workflows := workflowsadapters.New(workflowsadapters.Deps{DB: pool})

	router := adapterrouter.New(cfg, pool, adapterrouter.Registries{
		Cards: cards, Policy: policy, Fraud: fraud,
		Banking: banking, BankLinking: banklinking, Identity: identity,
		Notifications: notif, ObjectStore: objectStore,
		Enrichment: enrichment, SSO: sso,
		Accounting: accounting, HRIS: hris,
		Workflows: workflows,
	})

	return &Stack{
		Cfg:       cfg,
		DB:        pool,
		Clock:     clk,
		VendorMap: vmap,
		Ledger:    ledger.NewStore(pool, clk),
		Router:    router,

		Cards: cards, Policy: policy, Fraud: fraud,
		Banking: banking, BankLinking: banklinking, Identity: identity,
		Notifications: notif, ObjectStore: objectStore,
		Enrichment: enrichment, SSO: sso,
		Accounting: accounting, HRIS: hris,
		Workflows: workflows,
	}
}
