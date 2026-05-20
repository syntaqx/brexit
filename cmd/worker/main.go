// Command worker runs Brexit's async work: River-backed jobs and
// scheduled/periodic workflows (onboarding, bill payment, card
// issuance, reconciliation, credit monitoring, etc.).
//
// River on Postgres is the only engine. It owns durable, retryable
// work and the workflow state-machines, exposed to producers via the
// AdapterRouter as a workflows.Engine. NATS was retired on
// 2026-05-19; if a fire-and-forget streaming bus becomes useful
// again, slot it in as another capability port.
//
// Domain packages land their river.Worker implementations alongside
// their stores and wire them in here.
package main

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/riverqueue/river"

	notiflocal "github.com/syntaqx/brexit/internal/adapters/notifications/local"
	notifresend "github.com/syntaqx/brexit/internal/adapters/notifications/resend"
	workflowspostgres "github.com/syntaqx/brexit/internal/adapters/workflows/postgres"
	"github.com/syntaqx/brexit/internal/domain/approvals"
	"github.com/syntaqx/brexit/internal/domain/audit"
	cardsdomain "github.com/syntaqx/brexit/internal/domain/cards"
	"github.com/syntaqx/brexit/internal/domain/onboarding"
	"github.com/syntaqx/brexit/internal/domain/underwriting"
	"github.com/syntaqx/brexit/internal/platform/bootstrap"
	"github.com/syntaqx/brexit/internal/platform/clock"
	"github.com/syntaqx/brexit/internal/platform/config"
	"github.com/syntaqx/brexit/internal/platform/db"
	"github.com/syntaqx/brexit/internal/platform/logging"
	"github.com/syntaqx/brexit/internal/ports/notifications"
)

func main() {
	if err := run(); err != nil {
		slog.Error("worker exited with error", "err", err)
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
	log.Info("worker booting", "env", cfg.Env)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if cfg.DatabaseURL == "" {
		return errors.New("DATABASE_URL is required")
	}
	pool, err := db.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()

	// River workers are registered here as they land. An empty
	// registry is valid; the client just won't fetch any work.
	workers := river.NewWorkers()

	// Approvals expiry: flips pending → expired at the request's
	// scheduled expiration. Producer side (cmd/api) enqueues the
	// job inside approvals.Store.Create; this side executes it.
	clk := clock.System{}
	approvalsStore := approvals.NewStore(pool, clk)
	approvals.RegisterWorkers(workers, approvalsStore)

	// Cards issuance saga: dispatches welcome notifications (and
	// future audit/reconciliation steps) after CreateCard.
	// Adapter selection mirrors the API: BREXIT_NOTIFICATIONS_EMAIL
	// picks the channel; default is the local outbox writer so
	// developers always see the welcome .eml. Falls back to Resend
	// when its key is set and selected.
	var email notifications.Email = notiflocal.NewEmail(os.Getenv("BREXIT_OUTBOX_DIR"))
	switch os.Getenv("BREXIT_NOTIFICATIONS_EMAIL") {
	case "resend-sandbox", "resend-production":
		if key := os.Getenv("RESEND_API_KEY"); key != "" {
			email = notifresend.New(key)
			log.Info("cards saga: using Resend email adapter")
		} else {
			log.Warn("cards saga: Resend selected but RESEND_API_KEY missing; falling back to local outbox")
		}
	}
	cardsdomain.RegisterWorkers(workers, email, os.Getenv("BREXIT_NOTIFICATIONS_FROM"), audit.New(pool))

	engine, err := workflowspostgres.NewWithWorkers(pool, workers)
	if err != nil {
		return err
	}

	// Build every adapter registry + the AdapterRouter so onboarding
	// workers can resolve per-customer Linker / Issuer / Verifier
	// handles. Shared with cmd/api via internal/platform/bootstrap so
	// new capabilities only need wiring in one place.
	stack := bootstrap.Build(cfg, pool, clk)
	router := stack.Router
	ledgerStore := stack.Ledger

	// Onboarding saga: registers the single-worker dispatcher that
	// runs each saga step (KYC → KYB → bank link → underwrite →
	// provision) and chains to the next via engine.InsertOnboardingStep.
	// Resolver lets the steps call real Linker / Issuer ports; ledger
	// provisions the starter card's funding account; cardsSaga hands
	// off the welcome notification.
	onboardingStore := onboarding.NewStore(pool)
	underwritingEngine := underwriting.NewEngine(pool, clk)
	onboarding.RegisterWorkers(workers, onboardingStore, engine, audit.New(pool), router, ledgerStore, engine, underwritingEngine)

	if err := engine.Client().Start(ctx); err != nil {
		return err
	}
	log.Info("river worker started",
		"queues", "default",
		"registered", []string{"approvals.expire", "cards.issued", "onboarding.step"})

	<-ctx.Done()
	log.Info("worker shutting down")
	stopCtx, cancel := context.WithCancel(context.Background())
	defer cancel()
	return engine.Client().Stop(stopCtx)
}
