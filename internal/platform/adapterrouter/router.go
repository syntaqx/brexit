// Package adapterrouter resolves which adapter implementation services a
// given (capability, customer) pair. Resolution order is:
//
//  1. Per-customer override stored in customer_adapter_config (DB).
//  2. Per-capability environment variable (loaded by config.Load from
//     .env.local, then .env, then real process env).
//
// There is no implicit default. Every capability must be configured; missing
// values panic at startup, not at the call site.
package adapterrouter

import (
	"context"
	"fmt"
	"strings"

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
	"github.com/syntaqx/brexit/internal/platform/config"
	"github.com/syntaqx/brexit/internal/platform/ids"
	"github.com/syntaqx/brexit/internal/ports/accounting"
	"github.com/syntaqx/brexit/internal/ports/bank_linking"
	"github.com/syntaqx/brexit/internal/ports/banking"
	"github.com/syntaqx/brexit/internal/ports/cards"
	"github.com/syntaqx/brexit/internal/ports/enrichment"
	"github.com/syntaqx/brexit/internal/ports/fraud"
	"github.com/syntaqx/brexit/internal/ports/hris"
	"github.com/syntaqx/brexit/internal/ports/identity"
	"github.com/syntaqx/brexit/internal/ports/notifications"
	"github.com/syntaqx/brexit/internal/ports/object_store"
	"github.com/syntaqx/brexit/internal/ports/policy"
	"github.com/syntaqx/brexit/internal/ports/sso"
	"github.com/syntaqx/brexit/internal/ports/workflows"
)

// Router is the central capability resolver.
type Router struct {
	cfg *config.Config
	db  *pgxpool.Pool
	hub Registries
}

// Registries is a struct of every capability's registry. Add a field per
// new capability so the compiler enforces complete wiring.
type Registries struct {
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

// New constructs a Router. The Router owns no state of its own; it is a
// thin lookup over the configured registries.
func New(cfg *config.Config, db *pgxpool.Pool, hub Registries) *Router {
	return &Router{cfg: cfg, db: db, hub: hub}
}

// CardIssuer returns the cards.Issuer to use for the given (optional)
// customer. Passing a nil customerID applies the global default; passing a
// real customerID consults the per-customer override table first.
func (r *Router) CardIssuer(ctx context.Context, customerID *ids.CustomerID) cards.Issuer {
	id := cardsadapters.AdapterID(r.resolve(ctx, "cards", customerID))
	return r.hub.Cards.Must(id)
}

// PolicyEngine returns the policy.Engine for the given (optional)
// customer. Resolution rules match CardIssuer.
func (r *Router) PolicyEngine(ctx context.Context, customerID *ids.CustomerID) policy.Engine {
	if r.hub.Policy == nil {
		return nil
	}
	id := policyadapters.AdapterID(r.resolve(ctx, "policy", customerID))
	return r.hub.Policy.Must(id)
}

// FraudScorer returns the fraud.Scorer for the given (optional)
// customer. Resolution rules match CardIssuer.
func (r *Router) FraudScorer(ctx context.Context, customerID *ids.CustomerID) fraud.Scorer {
	if r.hub.Fraud == nil {
		return nil
	}
	id := fraudadapters.AdapterID(r.resolve(ctx, "fraud", customerID))
	return r.hub.Fraud.Must(id)
}

// BankingRails returns the banking.Rails to use for the given customer.
func (r *Router) BankingRails(ctx context.Context, customerID *ids.CustomerID) banking.Rails {
	if r.hub.Banking == nil {
		return nil
	}
	id := bankingadapters.AdapterID(r.resolve(ctx, "banking", customerID))
	return r.hub.Banking.Must(id)
}

// BankLinker returns the bank_linking.Linker to use for the given
// customer.
func (r *Router) BankLinker(ctx context.Context, customerID *ids.CustomerID) bank_linking.Linker {
	if r.hub.BankLinking == nil {
		return nil
	}
	id := banklinkingadapters.AdapterID(r.resolve(ctx, "bank_linking", customerID))
	return r.hub.BankLinking.Must(id)
}

// IndividualVerifier returns the identity.IndividualVerifier (KYC).
func (r *Router) IndividualVerifier(ctx context.Context, customerID *ids.CustomerID) identity.IndividualVerifier {
	if r.hub.Identity == nil {
		return nil
	}
	id := identityadapters.AdapterID(r.resolve(ctx, "identity_individual", customerID))
	return r.hub.Identity.Individual.Must(id)
}

// BusinessVerifier returns the identity.BusinessVerifier (KYB).
func (r *Router) BusinessVerifier(ctx context.Context, customerID *ids.CustomerID) identity.BusinessVerifier {
	if r.hub.Identity == nil {
		return nil
	}
	id := identityadapters.AdapterID(r.resolve(ctx, "identity_business", customerID))
	return r.hub.Identity.Business.Must(id)
}

// WatchlistScreener returns the identity.WatchlistScreener.
func (r *Router) WatchlistScreener(ctx context.Context, customerID *ids.CustomerID) identity.WatchlistScreener {
	if r.hub.Identity == nil {
		return nil
	}
	id := identityadapters.AdapterID(r.resolve(ctx, "identity_watchlist", customerID))
	return r.hub.Identity.Watchlist.Must(id)
}

// EmailSender returns the notifications.Email adapter for the given
// customer. Customers can override per-tenant (e.g. white-label
// outbound domain) via customer_adapter_config.
func (r *Router) EmailSender(ctx context.Context, customerID *ids.CustomerID) notifications.Email {
	if r.hub.Notifications == nil {
		return nil
	}
	id := notificationadapters.AdapterID(r.resolve(ctx, "notifications_email", customerID))
	return r.hub.Notifications.Email.Must(id)
}

// SMSSender returns the notifications.SMS adapter.
func (r *Router) SMSSender(ctx context.Context, customerID *ids.CustomerID) notifications.SMS {
	if r.hub.Notifications == nil {
		return nil
	}
	id := notificationadapters.AdapterID(r.resolve(ctx, "notifications_sms", customerID))
	return r.hub.Notifications.SMS.Must(id)
}

// ObjectStore returns the object_store.Store for the given customer.
func (r *Router) ObjectStore(ctx context.Context, customerID *ids.CustomerID) object_store.Store {
	if r.hub.ObjectStore == nil {
		return nil
	}
	id := objectstoreadapters.AdapterID(r.resolve(ctx, "object_store", customerID))
	return r.hub.ObjectStore.Must(id)
}

// ReceiptOCR returns the enrichment.ReceiptOCR adapter.
func (r *Router) ReceiptOCR(ctx context.Context, customerID *ids.CustomerID) enrichment.ReceiptOCR {
	if r.hub.Enrichment == nil {
		return nil
	}
	id := enrichmentadapters.AdapterID(r.resolve(ctx, "enrichment_ocr", customerID))
	return r.hub.Enrichment.Receipt.Must(id)
}

// InvoiceOCR returns the enrichment.InvoiceOCR adapter. Shares the
// enrichment_ocr capability key with ReceiptOCR - separate vendors for
// receipts vs invoices is a future-flag we'd add when we need it.
func (r *Router) InvoiceOCR(ctx context.Context, customerID *ids.CustomerID) enrichment.InvoiceOCR {
	if r.hub.Enrichment == nil {
		return nil
	}
	id := enrichmentadapters.AdapterID(r.resolve(ctx, "enrichment_ocr", customerID))
	return r.hub.Enrichment.Invoice.Must(id)
}

// MerchantEnricher returns the enrichment.MerchantEnricher adapter
// for the given customer.
func (r *Router) MerchantEnricher(ctx context.Context, customerID *ids.CustomerID) enrichment.MerchantEnricher {
	if r.hub.Enrichment == nil || r.hub.Enrichment.Merchant == nil {
		return nil
	}
	id := enrichmentadapters.AdapterID(r.resolve(ctx, "enrichment_merchant", customerID))
	return r.hub.Enrichment.Merchant.Must(id)
}

// SSO returns the configured sso.Provider for the request surface.
// Pass nil customerID for the customers environment; pass an
// operator-bound context for the sudo environment.
func (r *Router) SSO(ctx context.Context, customerID *ids.CustomerID) sso.Provider {
	if r.hub.SSO == nil {
		return nil
	}
	id := ssoadapters.AdapterID(r.resolve(ctx, "sso", customerID))
	return r.hub.SSO.Must(id)
}

// AccountingSync returns the accounting.Sync adapter for the given
// customer. Connections (realm ID + tokens) are passed per-call; the
// adapter itself is stateless.
func (r *Router) AccountingSync(ctx context.Context, customerID *ids.CustomerID) accounting.Sync {
	if r.hub.Accounting == nil {
		return nil
	}
	id := accountingadapters.AdapterID(r.resolve(ctx, "accounting", customerID))
	return r.hub.Accounting.Must(id)
}

// HRIS returns the hris.Connector for the given customer.
func (r *Router) HRIS(ctx context.Context, customerID *ids.CustomerID) hris.Connector {
	if r.hub.HRIS == nil {
		return nil
	}
	id := hrisadapters.AdapterID(r.resolve(ctx, "hris", customerID))
	return r.hub.HRIS.Must(id)
}

// WorkflowEngine returns the workflows.Engine for the given customer.
// The default everywhere is the Postgres+River adapter; per-customer
// or per-workflow Temporal overrides land via customer_adapter_config
// once the Temporal adapter is implemented.
func (r *Router) WorkflowEngine(ctx context.Context, customerID *ids.CustomerID) workflows.Engine {
	if r.hub.Workflows == nil {
		return nil
	}
	id := workflowsadapters.AdapterID(r.resolve(ctx, "workflows", customerID))
	return r.hub.Workflows.Must(id)
}

// resolve returns the adapter ID for the given capability + optional
// customer override. Panics if nothing is configured.
func (r *Router) resolve(ctx context.Context, capability string, customerID *ids.CustomerID) string {
	if customerID != nil && r.db != nil {
		if id := r.dbOverride(ctx, *customerID, capability); id != "" {
			return id
		}
	}
	if id := r.cfg.CapabilityAdapter(capability); id != "" {
		return id
	}
	panic(fmt.Sprintf(
		"adapterrouter: no adapter configured for capability %q (set BREXIT_%s, or BREXIT_DEFAULT_ADAPTER=local for an all-local fallback)",
		capability, strings.ToUpper(capability),
	))
}

// dbOverride looks up a per-customer adapter override. Returns "" if absent
// or on any error (logging-worthy but never fatal in the hot path).
func (r *Router) dbOverride(ctx context.Context, customerID ids.CustomerID, capability string) string {
	var adapterID string
	err := r.db.QueryRow(ctx, `
        SELECT adapter_id FROM customer_adapter_config
         WHERE customer_id = $1 AND capability = $2
    `, string(customerID), capability).Scan(&adapterID)
	if err != nil {
		return ""
	}
	return adapterID
}
