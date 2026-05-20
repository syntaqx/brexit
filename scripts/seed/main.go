// Command seed populates a fresh local Brexit DB with demonstration data.
// It is safe to run repeatedly; tenant insertion is keyed off the demo
// customer's primary_domain, and card issuance short-circuits once a few
// cards already exist for the demo entity.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	banklinkingadapters "github.com/syntaqx/brexit/internal/adapters/bank_linking"
	cardsadapters "github.com/syntaqx/brexit/internal/adapters/cards"
	identityadapters "github.com/syntaqx/brexit/internal/adapters/identity"
	"github.com/syntaqx/brexit/internal/domain/ledger"
	"github.com/syntaqx/brexit/internal/migrations"
	"github.com/syntaqx/brexit/internal/platform/authn"
	"github.com/syntaqx/brexit/internal/platform/clock"
	"github.com/syntaqx/brexit/internal/platform/config"
	"github.com/syntaqx/brexit/internal/platform/db"
	"github.com/syntaqx/brexit/internal/platform/ids"
	"github.com/syntaqx/brexit/internal/platform/logging"
	"github.com/syntaqx/brexit/internal/platform/migrate"
	"github.com/syntaqx/brexit/internal/platform/money"
	"github.com/syntaqx/brexit/internal/ports/bank_linking"
	"github.com/syntaqx/brexit/internal/ports/cards"
	"github.com/syntaqx/brexit/internal/ports/identity"
)

const demoDomain = "acme-robotics.example"

func main() {
	if err := run(); err != nil {
		slog.Error("seed failed", "err", err)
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
	if cfg.DatabaseURL == "" {
		return fmt.Errorf("DATABASE_URL is required")
	}

	ctx := context.Background()
	pool, err := db.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()

	applied, err := migrate.Apply(ctx, pool, migrations.FS)
	if err != nil {
		return err
	}
	for _, m := range applied {
		log.Info("applied migration", "version", m.Version, "name", m.Name)
	}

	customerID, entityID, userID, err := upsertDemoTenant(ctx, pool)
	if err != nil {
		return err
	}
	log.Info("demo tenant ready",
		"customer", customerID, "entity", entityID, "user", userID,
	)

	token, minted, err := ensureDemoToken(ctx, pool, customerID, userID)
	if err != nil {
		return err
	}
	if minted {
		log.Info("issued demo bearer token (store this; it cannot be recovered)",
			"user", userID, "token", token)
	} else {
		log.Info("demo bearer token already present (re-run with --reset to mint a new one)",
			"user", userID)
	}

	cardsReg := cardsadapters.New(cardsadapters.Deps{DB: pool, Clock: clock.System{}})
	issuer := cardsReg.Must(cardsadapters.AdapterLocal)
	ledgerStore := ledger.NewStore(pool, clock.System{})

	existing, err := issuer.ListCards(ctx, entityID, nil)
	if err != nil {
		return err
	}
	skipCardIssuance := len(existing) >= 3
	if skipCardIssuance {
		log.Info("cards already seeded; skipping issuance", "count", len(existing))
	} else {
		// Provision (or reuse) a single funding account for the entity, then
		// front-load it with operating cash from an equity opening transaction.
		// All three demo cards share the funding account - realistic for a
		// small business that runs everything off one operating account.
		fundingID, alreadyFunded, err := ensureFundingAccount(ctx, pool, ledgerStore, entityID)
		if err != nil {
			return err
		}
		if !alreadyFunded {
			if err := openingDeposit(ctx, ledgerStore, entityID, fundingID, money.InUSD(5_000_000)); err != nil {
				return err
			}
			log.Info("seeded funding account",
				"account", fundingID, "deposit", money.InUSD(5_000_000).String())
		} else {
			log.Info("funding account already exists", "account", fundingID)
		}

		demo := []cards.CreateCardRequest{
			{CardholderID: userID, LegalEntityID: entityID, FundingAccountID: fundingID, Type: cards.CardTypeVirtual, Limit: money.InUSD(100_000), Nickname: "Software & Subscriptions"},
			{CardholderID: userID, LegalEntityID: entityID, FundingAccountID: fundingID, Type: cards.CardTypeVirtual, Limit: money.InUSD(50_000), Nickname: "Travel"},
			{CardholderID: userID, LegalEntityID: entityID, FundingAccountID: fundingID, Type: cards.CardTypePhysical, Limit: money.InUSD(250_000), Nickname: "Office"},
		}
		for _, req := range demo {
			c, err := issuer.CreateCard(ctx, req)
			if err != nil {
				return err
			}
			log.Info("issued card",
				"id", c.ID, "type", c.Type,
				"limit", money.New(c.LimitMinor, c.LimitCurrency).String(),
				"last4", c.Last4, "nickname", c.Nickname,
			)
		}
	}

	if err := seedBankLink(ctx, pool, log, customerID, entityID); err != nil {
		return fmt.Errorf("seed bank link: %w", err)
	}
	if err := seedKYCInquiry(ctx, pool, log, userID); err != nil {
		return fmt.Errorf("seed kyc: %w", err)
	}
	if err := seedApplication(ctx, pool, log, customerID, entityID, userID); err != nil {
		return fmt.Errorf("seed application: %w", err)
	}

	extraCreds, err := seedExtraTenants(ctx, pool, log)
	if err != nil {
		return fmt.Errorf("seed extra tenants: %w", err)
	}

	// Fan out rich operational state (cards, history, approvals,
	// notifications, cases, contacts) across every customer in the DB
	// - Acme included - so the dashboard and Sudo console aren't full
	// of zeros. Idempotent: re-running the seed is a no-op.
	if err := seedRichHistoryForAll(ctx, pool, ledgerStore, log); err != nil {
		return fmt.Errorf("seed rich history: %w", err)
	}

	// Print credentials block last so it's easy to copy out of the log.
	// Tokens that were minted on a previous run cannot be recovered;
	// revoke the api_tokens row and re-seed to get a new one.
	fmt.Fprintln(os.Stderr, "")
	fmt.Fprintln(os.Stderr, "── demo credentials ───────────────────────────────────────────────────────────")
	fmt.Fprintln(os.Stderr, "customer app: send `Authorization: Bearer <token>` to api.brexit.dev.")
	fmt.Fprintln(os.Stderr, "sudo: POST /v1/auth/sso/exchange { code: \"local:<email>\", surface: \"sudo\" }.")
	fmt.Fprintln(os.Stderr, "all local-SSO logins use code=\"local:<email>\" - signups are disabled.")
	fmt.Fprintln(os.Stderr, "")
	fmt.Fprintf(os.Stderr, "%-44s  %s\n", "jane@acme-robotics.example", acmeTokenLine(token, minted))
	for _, l := range extraCreds {
		fmt.Fprintln(os.Stderr, l)
	}
	fmt.Fprintln(os.Stderr, "───────────────────────────────────────────────────────────────────────────────")
	fmt.Fprintln(os.Stderr, "")

	log.Info("seed complete")
	return nil
}

func acmeTokenLine(token string, minted bool) string {
	if minted {
		return fmt.Sprintf("customer=acme-robotics.example  role=owner    token=%s", token)
	}
	return "customer=acme-robotics.example  role=owner    token=(already issued)"
}

// seedBankLink runs the local Plaid-shaped link flow once so the demo
// customer has a linked operating-checking account with 60 days of
// transaction history (which the credit-underwriting engine reads).
func seedBankLink(ctx context.Context, pool *pgxpool.Pool, log *slog.Logger, customerID ids.CustomerID, entityID ids.LegalEntityID) error {
	var count int
	if err := pool.QueryRow(ctx,
		`SELECT count(*) FROM local.bank_links WHERE customer_id = $1`,
		string(customerID),
	).Scan(&count); err != nil {
		return err
	}
	if count > 0 {
		log.Info("bank link already seeded", "count", count)
		return nil
	}
	reg := banklinkingadapters.New(banklinkingadapters.Deps{DB: pool, Clock: clock.System{}})
	linker := reg.Must(banklinkingadapters.AdapterLocal)
	tok, err := linker.CreateLinkToken(ctx, bank_linking.CreateLinkTokenRequest{
		CustomerID: customerID, LegalEntityID: entityID,
	})
	if err != nil {
		return err
	}
	links, err := linker.ExchangePublicToken(ctx, bank_linking.ExchangePublicTokenRequest{
		CustomerID:  customerID,
		PublicToken: "lcl_public_chase",
	})
	if err != nil {
		return err
	}
	for _, l := range links {
		log.Info("linked bank account",
			"link", l.ID, "institution", l.InstitutionName,
			"available", l.BalanceAvailable.String(), "mask", l.Mask,
		)
	}
	_ = tok
	return nil
}

// seedKYCInquiry runs an approved local KYC inquiry against the demo
// founder so onboarding flows have a completed reference.
func seedKYCInquiry(ctx context.Context, pool *pgxpool.Pool, log *slog.Logger, userID ids.UserID) error {
	var count int
	if err := pool.QueryRow(ctx,
		`SELECT count(*) FROM local.kyc_individual WHERE user_id = $1`,
		string(userID),
	).Scan(&count); err != nil {
		return err
	}
	if count > 0 {
		log.Info("kyc inquiry already seeded", "count", count)
		return nil
	}
	regs := identityadapters.New(identityadapters.Deps{DB: pool, Clock: clock.System{}})
	verifier := regs.Individual.Must(identityadapters.AdapterLocal)
	inq, err := verifier.Start(ctx, identity.StartIndividualRequest{
		UserID:      userID,
		Email:       "jane@acme-robotics.example",
		FirstName:   "Jane",
		LastName:    "Roboticist",
		DateOfBirth: "1988-04-12",
		Country:     "US",
	})
	if err != nil {
		return err
	}
	log.Info("started KYC inquiry",
		"id", inq.ID, "result", inq.Result, "external", inq.ExternalID,
	)
	return nil
}

// seedApplication ensures the demo tenant has a fully-walked onboarding
// application in the 'provisioned' terminal state. The fixture is
// idempotent: it short-circuits if any application already exists for
// the customer. Outcomes are inserted directly with a representative
// timeline so the operator console has something to render without
// having to run the saga through River first.
func seedApplication(ctx context.Context, pool *pgxpool.Pool, log *slog.Logger, customerID ids.CustomerID, entityID ids.LegalEntityID, userID ids.UserID) error {
	var existing int
	if err := pool.QueryRow(ctx,
		`SELECT count(*) FROM applications WHERE customer_id = $1`,
		string(customerID),
	).Scan(&existing); err != nil {
		return err
	}
	if existing > 0 {
		log.Info("application already seeded", "count", existing)
		return nil
	}

	// Build a five-step approved timeline. Times are spaced so the
	// step_outcomes log reads like a plausible onboarding session
	// (each step a few minutes apart).
	type entry struct {
		Step     string `json:"step"`
		Decision string `json:"decision"`
		Reason   string `json:"reason,omitempty"`
		At       string `json:"at"`
	}
	t0 := "2026-04-01T15:30:00Z"
	t1 := "2026-04-01T15:31:00Z"
	t2 := "2026-04-01T15:33:00Z"
	t3 := "2026-04-01T15:34:00Z"
	t4 := "2026-04-01T15:35:00Z"
	outcomes := []entry{
		{Step: "kyc", Decision: "approved", Reason: "seed: individual verification cleared", At: t0},
		{Step: "kyb", Decision: "approved", Reason: "seed: business verification cleared", At: t1},
		{Step: "bank_link", Decision: "approved", Reason: "seed: operating-checking linked", At: t2},
		{Step: "underwrite", Decision: "approved", Reason: "seed: tier B, $25k limit", At: t3},
		{Step: "provision", Decision: "approved", Reason: "seed: first card issued", At: t4},
	}
	payload, err := json.Marshal(outcomes)
	if err != nil {
		return err
	}

	appID := string(ids.NewApplicationID())
	_, err = pool.Exec(ctx, `
		INSERT INTO applications (
			id, customer_id, legal_entity_id, primary_user_id,
			status, current_step, step_outcomes,
			credit_limit_minor, credit_currency
		) VALUES ($1, $2, $3, $4, 'provisioned', NULL, $5::jsonb, $6, 'USD')
	`, appID, string(customerID), string(entityID), string(userID), payload, int64(25_000_00))
	if err != nil {
		return err
	}
	log.Info("seeded onboarding application", "id", appID, "status", "provisioned")
	return nil
}

// ensureFundingAccount returns the entity's demo funding account, creating
// it (with external_ref="seed:funding") if it doesn't already exist. The
// second return value is true when the account pre-existed.
func ensureFundingAccount(ctx context.Context, pool *pgxpool.Pool, store *ledger.Store, entity ids.LegalEntityID) (ids.AccountID, bool, error) {
	// Look up by external_ref first to keep the seed idempotent.
	var existing string
	err := pool.QueryRow(ctx, `
        SELECT id FROM ledger_accounts
         WHERE legal_entity_id = $1 AND external_ref = 'seed:funding'
    `, string(entity)).Scan(&existing)
	if err == nil {
		return ids.AccountID(existing), true, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return "", false, err
	}
	acc, err := store.CreateAccount(ctx, ledger.CreateAccountRequest{
		LegalEntityID: entity,
		Type:          ledger.AccountAsset,
		Currency:      money.USD,
		Name:          "Operating Account",
		ExternalRef:   "seed:funding",
	})
	if err != nil {
		return "", false, err
	}
	return acc.ID, false, nil
}

// openingDeposit posts a balanced transaction crediting equity and
// debiting the funding (asset) account, giving the entity initial cash.
func openingDeposit(ctx context.Context, store *ledger.Store, entity ids.LegalEntityID, funding ids.AccountID, amount money.Money) error {
	equity, err := store.CreateAccount(ctx, ledger.CreateAccountRequest{
		LegalEntityID: entity,
		Type:          ledger.AccountEquity,
		Currency:      amount.Currency(),
		Name:          "Opening Equity",
		ExternalRef:   "seed:opening-equity",
	})
	if err != nil {
		return err
	}
	_, err = store.PostTransaction(ctx, ledger.PostTransactionRequest{
		LegalEntityID: entity,
		Type:          ledger.TxnAdjustment,
		Memo:          "seed: opening deposit",
		ExternalRef:   "seed:opening-deposit",
		Entries: []ledger.EntryInput{
			{AccountID: funding, Side: ledger.SideDebit, Amount: amount},
			{AccountID: equity.ID, Side: ledger.SideCredit, Amount: amount},
		},
	})
	return err
}

// upsertDemoTenant ensures the Acme Robotics customer, its US legal entity,
// and the founding user (jane@acme-robotics.example) exist. Returns their
// IDs whether they were newly inserted or already present.
func upsertDemoTenant(ctx context.Context, pool *pgxpool.Pool) (ids.CustomerID, ids.LegalEntityID, ids.UserID, error) {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return "", "", "", err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	customerID, err := findOrInsertCustomer(ctx, tx)
	if err != nil {
		return "", "", "", err
	}
	entityID, err := findOrInsertEntity(ctx, tx, customerID)
	if err != nil {
		return "", "", "", err
	}
	userID, err := findOrInsertUser(ctx, tx)
	if err != nil {
		return "", "", "", err
	}
	if err := ensureMembership(ctx, tx, customerID, userID, entityID); err != nil {
		return "", "", "", err
	}
	if err := tx.Commit(ctx); err != nil {
		return "", "", "", err
	}
	return customerID, entityID, userID, nil
}

func findOrInsertCustomer(ctx context.Context, tx pgx.Tx) (ids.CustomerID, error) {
	var id string
	err := tx.QueryRow(ctx,
		`SELECT id FROM customers WHERE primary_domain = $1`, demoDomain,
	).Scan(&id)
	if err == nil {
		return ids.CustomerID(id), nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return "", err
	}
	id = string(ids.NewCustomerID())
	_, err = tx.Exec(ctx, `
        INSERT INTO customers (id, legal_name, primary_domain, lifecycle_stage)
        VALUES ($1, $2, $3, 'active')
    `, id, "Acme Robotics, Inc.", demoDomain)
	return ids.CustomerID(id), err
}

func findOrInsertEntity(ctx context.Context, tx pgx.Tx, customerID ids.CustomerID) (ids.LegalEntityID, error) {
	var id string
	err := tx.QueryRow(ctx,
		`SELECT id FROM legal_entities WHERE customer_id = $1 AND is_primary = true`, string(customerID),
	).Scan(&id)
	if err == nil {
		return ids.LegalEntityID(id), nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return "", err
	}
	id = string(ids.NewLegalEntityID())
	_, err = tx.Exec(ctx, `
        INSERT INTO legal_entities (
            id, customer_id, legal_name, entity_type, country, is_primary, status
        ) VALUES ($1, $2, $3, 'corp', 'US', true, 'active')
    `, id, string(customerID), "Acme Robotics, Inc. (US)")
	return ids.LegalEntityID(id), err
}

func findOrInsertUser(ctx context.Context, tx pgx.Tx) (ids.UserID, error) {
	const email = "jane@acme-robotics.example"
	var id string
	err := tx.QueryRow(ctx,
		`SELECT id FROM users WHERE lower(email) = lower($1)`, email,
	).Scan(&id)
	if err == nil {
		return ids.UserID(id), nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return "", err
	}
	id = string(ids.NewUserID())
	_, err = tx.Exec(ctx, `
        INSERT INTO users (id, email, first_name, last_name)
        VALUES ($1, $2, $3, $4)
    `, id, email, "Jane", "Roboticist")
	return ids.UserID(id), err
}

func ensureMembership(ctx context.Context, tx pgx.Tx, customerID ids.CustomerID, userID ids.UserID, entityID ids.LegalEntityID) error {
	var membershipID string
	err := tx.QueryRow(ctx,
		`SELECT id FROM memberships WHERE customer_id = $1 AND user_id = $2`,
		string(customerID), string(userID),
	).Scan(&membershipID)
	if errors.Is(err, pgx.ErrNoRows) {
		membershipID = string(ids.NewMembershipID())
		if _, err := tx.Exec(ctx, `
            INSERT INTO memberships (id, customer_id, user_id, customer_role, status, accepted_at)
            VALUES ($1, $2, $3, 'owner', 'active', now())
        `, membershipID, string(customerID), string(userID)); err != nil {
			return err
		}
	} else if err != nil {
		return err
	}

	_, err = tx.Exec(ctx, `
        INSERT INTO entity_access (id, membership_id, legal_entity_id, entity_role)
        VALUES ($1, $2, $3, 'admin')
        ON CONFLICT (membership_id, legal_entity_id) DO NOTHING
    `, string(ids.NewEntityAccessID()), membershipID, string(entityID))
	return err
}

// ensureDemoToken mints a bearer token for the demo user the first time
// the seed runs. Subsequent runs detect the existing token by its label
// and return (token="", minted=false) - the plaintext is never
// retrievable after issuance. Operators who lose the demo token can
// revoke the row and re-seed; the prototype intentionally has no
// recovery path because the production posture must not have one.
//
// The token is customer-scoped so it can only ever act on the seeded
// Acme Robotics customer.
func ensureDemoToken(ctx context.Context, pool *pgxpool.Pool, customerID ids.CustomerID, userID ids.UserID) (string, bool, error) {
	const label = "demo seed token"

	var existing string
	err := pool.QueryRow(ctx, `
		SELECT id FROM api_tokens
		WHERE user_id = $1 AND label = $2 AND revoked_at IS NULL
		LIMIT 1
	`, string(userID), label).Scan(&existing)
	if err == nil {
		return "", false, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return "", false, err
	}

	plaintext, err := authn.GenerateToken()
	if err != nil {
		return "", false, err
	}
	tokenID := "tok_" + plaintext[:12]
	hash := authn.HashToken(plaintext)
	if _, err := pool.Exec(ctx, `
		INSERT INTO api_tokens (id, token_hash, user_id, customer_scope, label)
		VALUES ($1, $2, $3, $4, $5)
	`, tokenID, hash, string(userID), string(customerID), label); err != nil {
		return "", false, err
	}
	return plaintext, true, nil
}
