// Command api serves the Brexit HTTP API. It boots the configured adapter
// registries via the AdapterRouter and exposes the customer + sudo + public
// surface defined in internal/api.
package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	qboadapter "github.com/syntaqx/brexit/internal/adapters/accounting/qbo"
	httpapi "github.com/syntaqx/brexit/internal/api"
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
	notifyinbox "github.com/syntaqx/brexit/internal/domain/notifications"
	"github.com/syntaqx/brexit/internal/domain/onboarding"
	"github.com/syntaqx/brexit/internal/domain/rewards"
	"github.com/syntaqx/brexit/internal/domain/underwriting"
	"github.com/syntaqx/brexit/internal/domain/vendors"
	"github.com/syntaqx/brexit/internal/migrations"
	"github.com/syntaqx/brexit/internal/platform/authn"
	"github.com/syntaqx/brexit/internal/platform/bootstrap"
	"github.com/syntaqx/brexit/internal/platform/clock"
	"github.com/syntaqx/brexit/internal/platform/config"
	"github.com/syntaqx/brexit/internal/platform/db"
	"github.com/syntaqx/brexit/internal/platform/logging"
	"github.com/syntaqx/brexit/internal/platform/migrate"
)

// version is replaced at build time via -ldflags.
var (
	version = "dev"
	commit  = "unknown"
)

func main() {
	if err := run(); err != nil {
		slog.Error("api exited with error", "err", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	log := logging.New(cfg.LogLevel, cfg.Env)
	slog.SetDefault(log)
	log.Info("api booting", "env", cfg.Env, "version", version, "commit", commit, "addr", cfg.APIAddr)

	rootCtx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	pool, err := db.Open(rootCtx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()

	applied, err := migrate.Apply(rootCtx, pool, migrations.FS)
	if err != nil {
		return err
	}
	for _, m := range applied {
		log.Info("applied migration", "version", m.Version, "name", m.Name)
	}
	riverApplied, err := migrate.ApplyRiver(rootCtx, pool)
	if err != nil {
		return err
	}
	for _, m := range riverApplied {
		log.Info("applied river migration", "version", m.Version, "name", m.Name)
	}

	clk := clock.System{}
	stack := bootstrap.Build(cfg, pool, clk)
	router := stack.Router
	ledgerStore := stack.Ledger

	accountingStore := accountingdomain.NewConnectionStore(pool, clk)
	var qboOAuth *qboadapter.OAuthClient
	if cfg.Vendors.QBOClientID != "" && cfg.Vendors.QBOClientSecret != "" && cfg.Vendors.QBORedirectURI != "" {
		qboOAuth = qboadapter.NewOAuthClient(
			cfg.Vendors.QBOClientID,
			cfg.Vendors.QBOClientSecret,
			cfg.Vendors.QBORedirectURI,
			clk,
		)
		accountingStore.RegisterRefresher("qbo", qboOAuth)
	}

	// The router's WorkflowEngine returns the producer-side workflows.Engine.
	// Domain stores that schedule typed River jobs (e.g. approvals expiry)
	// type-assert to their narrow engine interface. The Postgres adapter
	// implements both; a future Temporal adapter would too.
	approvalsStore := approvals.NewStore(pool, clk)
	if engine, ok := router.WorkflowEngine(rootCtx, nil).(approvals.Engine); ok {
		approvalsStore.WithEngine(engine)
		log.Info("approvals expiry scheduling enabled")
	} else {
		log.Warn("approvals expiry scheduling disabled: workflows engine does not implement approvals.Engine")
	}

	// Card-issuance saga producer. cmd/worker registers the matching
	// welcomeWorker; if the workflows adapter doesn't satisfy the
	// narrow Engine, the API skips enqueue and CreateCard stays
	// synchronous (no welcome notification).
	var cardsSaga cardsdomain.Engine
	if engine, ok := router.WorkflowEngine(rootCtx, nil).(cardsdomain.Engine); ok {
		cardsSaga = engine
		log.Info("cards issuance saga scheduling enabled")
	} else {
		log.Warn("cards issuance saga disabled: workflows engine does not implement cardsdomain.Engine")
	}

	// Onboarding saga producer. POST /v1/applications creates the row
	// and enqueues the first step through this engine; cmd/worker
	// registers the matching step worker.
	onboardingStore := onboarding.NewStore(pool)
	var onboardingEngine onboarding.Engine
	if engine, ok := router.WorkflowEngine(rootCtx, nil).(onboarding.Engine); ok {
		onboardingEngine = engine
		log.Info("onboarding saga scheduling enabled")
	} else {
		log.Warn("onboarding saga disabled: workflows engine does not implement onboarding.Engine")
	}

	handler, _ := httpapi.New(httpapi.Deps{
		Router: router, Ledger: ledgerStore, Clock: clk,
		DB:               pool,
		WebhooksURL:      cfg.WebhooksURL,
		Authenticator:    authn.NewPostgres(pool),
		AccountingStore:  accountingStore,
		QBOOAuth:         qboOAuth,
		Approvals:        approvalsStore,
		Underwriting:     underwriting.NewEngine(pool, clk),
		Budgets:          budgets.NewStore(pool, clk),
		Vendors:          vendors.NewStore(pool, clk),
		Expenses:         expenses.NewStore(pool, clk),
		Bills:            bills.NewStore(pool, clk),
		Rewards:          rewards.NewEngine(pool, clk),
		CardsSaga:        cardsSaga,
		Onboarding:       onboardingStore,
		OnboardingEngine: onboardingEngine,
		AuditStore:       audit.New(pool),
		AuthDecisions:    authdecisions.New(pool),
		Cases:            cases.NewStore(pool),
		CRM:              crm.NewStore(pool),
		Inbox:            notifyinbox.New(pool),
	})

	srv := &http.Server{
		Addr:              cfg.APIAddr,
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		log.Info("api listening", "addr", cfg.APIAddr)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
	}()

	select {
	case <-rootCtx.Done():
		log.Info("shutdown signal received")
	case err := <-errCh:
		return err
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	return srv.Shutdown(shutdownCtx)
}
