// Command webhooks receives vendor webhook callbacks (Lithic, Plaid,
// Persona, Increase, Mindee, QuickBooks). It runs as its own process so
// it can deploy multi-region close to vendor egress for low-latency auth
// path performance, and so its outage surface stays decoupled from the
// customer API.
//
// The Lithic authorization handler is the §13 hot path: it parses the
// vendor-shaped payload, runs auth_engine.Authorize, and serializes the
// decision back. Local development drives this same path by having the
// API admin endpoint POST a Lithic-shaped body here.
package main

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	authdecisionrecorder "github.com/syntaqx/brexit/internal/adapters/auth_engine_recorder"
	cardsadapters "github.com/syntaqx/brexit/internal/adapters/cards"
	cardscache "github.com/syntaqx/brexit/internal/adapters/cards/cached"
	fraudadapters "github.com/syntaqx/brexit/internal/adapters/fraud"
	policyadapters "github.com/syntaqx/brexit/internal/adapters/policy"
	"github.com/syntaqx/brexit/internal/domain/auth_engine"
	"github.com/syntaqx/brexit/internal/domain/authdecisions"
	"github.com/syntaqx/brexit/internal/domain/ledger"
	"github.com/syntaqx/brexit/internal/migrations"
	"github.com/syntaqx/brexit/internal/platform/clock"
	"github.com/syntaqx/brexit/internal/platform/config"
	"github.com/syntaqx/brexit/internal/platform/db"
	"github.com/syntaqx/brexit/internal/platform/logging"
	"github.com/syntaqx/brexit/internal/platform/migrate"
	"github.com/syntaqx/brexit/internal/platform/money"
	"github.com/syntaqx/brexit/internal/platform/velocity"
)

func main() {
	if err := run(); err != nil {
		slog.Error("webhooks exited with error", "err", err)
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
	log.Info("webhooks booting", "env", cfg.Env, "addr", cfg.HooksAddr)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	pool, err := db.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()

	// Apply migrations so a fresh deploy of the webhooks binary alone
	// still has the schema it needs to resolve cards + place holds.
	if _, err := migrate.Apply(ctx, pool, migrations.FS); err != nil {
		return err
	}

	clk := clock.System{}
	cardsReg := cardsadapters.New(cardsadapters.Deps{DB: pool, Clock: clk, Creds: cfg.Vendors})

	// The webhook receiver hits a single adapter (the one the inbound
	// vendor belongs to). For now the local adapter handles both
	// real-local traffic and the simulated Lithic webhooks fired by the
	// API admin endpoint; the real Lithic adapter will register its own
	// handler when it lands.
	rawIssuer := cardsReg.Must(cardsadapters.AdapterLocal)
	// L1 in-process cache (§13.2). Concurrent auths for the same card
	// collapse to one underlying lookup via singleflight; warm hits skip
	// Postgres entirely. 60s TTL is the spec default; mutations through
	// the same process invalidate immediately. Out-of-band mutations
	// (e.g. an operator status flip via cmd/api) get the next miss after
	// the TTL elapses - acceptable for a metadata cache.
	//
	// BREXIT_CACHE_DISABLED forces TTL=0, which the cardscache decorator
	// treats as a passthrough - every lookup hits Postgres so debugging
	// flows see source-of-truth state without warm cache interference.
	cacheTTL := 60 * time.Second
	if cfg.CacheDisabled {
		cacheTTL = 0
	}
	issuer := cardscache.New(rawIssuer, cacheTTL)
	ledgerStore := ledger.NewStore(pool, clk)
	policyReg := policyadapters.New(policyadapters.Deps{DB: pool, Clock: clk, CacheTTL: cacheTTL})
	fraudReg := fraudadapters.New(fraudadapters.Deps{DB: pool, Clock: clk})
	engine := auth_engine.NewWithOptions(issuer, ledgerStore, clk, auth_engine.Options{
		Policy:   policyReg.Must(policyadapters.AdapterLocal),
		Fraud:    fraudReg.Must(fraudadapters.AdapterLocal),
		Velocity: velocity.NewPostgres(pool, clk),
		Recorder: authdecisionrecorder.New(pool, authdecisions.New(pool), log),
		VelocityCaps: auth_engine.VelocityCaps{
			// Conservative defaults; per-customer overrides will come via
			// the policy engine. These are sized to catch obvious card-
			// testing bursts without false-positiving normal usage.
			PerMinuteCount:   20,
			DailyAmountMinor: 5_000_000, // $50,000 USD-cents
		},
	})

	mux := http.NewServeMux()
	mux.HandleFunc("/health", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"ok"}`))
	})
	mux.HandleFunc("/v1/webhooks/lithic/authorization", lithicAuthHandler(log, engine, os.Getenv("LITHIC_WEBHOOK_SIGNING_KEY")))
	mux.HandleFunc("/v1/webhooks/plaid", plaidHandler(log, os.Getenv("PLAID_WEBHOOK_VERIFICATION")))
	mux.HandleFunc("/v1/webhooks/persona", personaHandler(log, os.Getenv("PERSONA_WEBHOOK_SECRET")))
	mux.HandleFunc("/v1/webhooks/increase", increaseHandler(log, os.Getenv("INCREASE_WEBHOOK_SECRET")))
	// Catch-all dispatcher for vendors we haven't wired yet.
	mux.HandleFunc("/v1/webhooks/", func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(io.LimitReader(r.Body, 1<<20))
		_ = r.Body.Close()
		log.Info("unhandled webhook received", "path", r.URL.Path, "bytes", len(body))
		w.WriteHeader(http.StatusOK)
	})

	srv := &http.Server{
		Addr:              cfg.HooksAddr,
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
	}
	errCh := make(chan error, 1)
	go func() {
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
	}()
	select {
	case <-ctx.Done():
	case err := <-errCh:
		return err
	}
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return srv.Shutdown(shutdownCtx)
}

// ---- Lithic-shaped authorization handler ----

// lithicAuthRequest mirrors the subset of Lithic's authorization webhook
// payload Brexit consumes. The real Lithic envelope is richer; we model
// only the fields the auth_engine needs to make a decision.
type lithicAuthRequest struct {
	CardToken   string `json:"card_token"`
	Amount      int64  `json:"amount"` // minor units
	Currency    string `json:"currency"`
	ExternalRef string `json:"external_ref"`
	Merchant    struct {
		Name    string `json:"name"`
		MCC     string `json:"mcc"`
		Country string `json:"country"`
	} `json:"merchant"`
}

// lithicAuthResponse is the synchronous body returned to the acquirer.
// Lithic's real shape uses ALLCAPS for the decision; we follow the
// convention so a future swap to the real webhook is a no-op for clients.
// The non-standard fields (fraud_score, policy_match, idempotent) are
// Brexit extensions used by the API admin endpoint and Sudo; real
// acquirer-facing responses would strip them at the edge.
type lithicAuthResponse struct {
	Result        string `json:"result"`
	DeclineReason string `json:"decline_reason,omitempty"`
	HoldID        string `json:"hold_id,omitempty"`
	LatencyMicros int64  `json:"latency_micros"`
	FraudScore    int    `json:"fraud_score,omitempty"`
	PolicyMatch   string `json:"policy_match,omitempty"`
	Idempotent    bool   `json:"idempotent,omitempty"`
}

func lithicAuthHandler(log *slog.Logger, engine *auth_engine.Engine, signingKey string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
		if err != nil {
			http.Error(w, "read body", http.StatusBadRequest)
			return
		}
		// Verify the Lithic webhook signature when a signing key is
		// configured. Local dev with no key set bypasses verification
		// (the API admin endpoint forwards Lithic-shaped requests
		// internally; no untrusted caller reaches this handler in
		// local). Real deployments must set LITHIC_WEBHOOK_SIGNING_KEY.
		if signingKey != "" {
			provided := r.Header.Get("Webhook-Signature")
			if !verifyLithicSignature(signingKey, body, provided) {
				http.Error(w, "invalid signature", http.StatusUnauthorized)
				return
			}
		}
		var in lithicAuthRequest
		if err := json.Unmarshal(body, &in); err != nil {
			http.Error(w, "bad request: "+err.Error(), http.StatusBadRequest)
			return
		}
		if in.CardToken == "" || in.Amount <= 0 || in.Currency == "" {
			http.Error(w, "missing required fields", http.StatusBadRequest)
			return
		}

		res, err := engine.Authorize(r.Context(), auth_engine.AuthRequest{
			CardExternalID: in.CardToken,
			Amount:         money.New(in.Amount, money.Currency(in.Currency)),
			ExternalRef:    in.ExternalRef,
			Merchant: auth_engine.MerchantInfo{
				Name: in.Merchant.Name, MCC: in.Merchant.MCC, Country: in.Merchant.Country,
			},
		})
		if err != nil {
			log.Error("auth_engine internal error", "err", err, "card", in.CardToken)
			writeJSON(w, http.StatusOK, lithicAuthResponse{
				Result: "DECLINED", DeclineReason: string(auth_engine.DeclineInternalError),
			})
			return
		}
		resp := lithicAuthResponse{
			LatencyMicros: res.Latency.Microseconds(),
			FraudScore:    res.FraudScore,
			PolicyMatch:   res.PolicyMatch,
			Idempotent:    res.Idempotent,
		}
		if res.Approved() {
			resp.Result = "APPROVED"
			resp.HoldID = string(res.HoldID)
		} else {
			resp.Result = "DECLINED"
			resp.DeclineReason = string(res.DeclineReason)
		}
		log.Info("lithic auth decided",
			"card", in.CardToken, "amount_minor", in.Amount,
			"result", resp.Result, "reason", resp.DeclineReason,
			"latency_us", resp.LatencyMicros,
		)
		writeJSON(w, http.StatusOK, resp)
	}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// verifyLithicSignature implements the Lithic webhook signature scheme:
// HMAC-SHA256 of the raw request body using the configured signing
// secret, encoded as base64. The header may be either a bare base64
// signature or comma-separated key=value pairs (e.g.
// "t=<ts>,v1=<sig>"). Constant-time compare to defeat timing oracles.
func verifyLithicSignature(secret string, body []byte, header string) bool {
	if header == "" {
		return false
	}
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write(body)
	want := base64.StdEncoding.EncodeToString(mac.Sum(nil))

	// Try each candidate signature from the header.
	for _, part := range strings.Split(header, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		got := part
		if idx := strings.Index(part, "="); idx > 0 {
			got = strings.TrimSpace(part[idx+1:])
		}
		if subtle.ConstantTimeCompare([]byte(got), []byte(want)) == 1 {
			return true
		}
	}
	return false
}

// ---- Plaid, Persona, Increase informational handlers ----
//
// These webhooks are *not* on the hot path. They deliver state-change
// notifications (link refreshed, KYC inquiry completed, transfer
// settled). For now we verify the signature, decode the envelope, and
// log it. Persisting state-change side effects waits on the Brexit
// ↔ vendor ID mapping tables (see migration 0006).

func plaidHandler(log *slog.Logger, verificationKey string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
		if err != nil {
			http.Error(w, "read body", http.StatusBadRequest)
			return
		}
		// Plaid signs webhooks with a JWT in the Plaid-Verification
		// header. Full verification requires fetching the signing key
		// from `/webhook_verification_key/get` and validating the JWT's
		// signature + body SHA-256 claim. Until that's plumbed, the
		// presence of the header gates acceptance when a key is set.
		if verificationKey != "" && r.Header.Get("Plaid-Verification") == "" {
			http.Error(w, "missing Plaid-Verification", http.StatusUnauthorized)
			return
		}
		var env struct {
			WebhookType string `json:"webhook_type"`
			WebhookCode string `json:"webhook_code"`
			ItemID      string `json:"item_id"`
		}
		_ = json.Unmarshal(body, &env)
		log.Info("plaid webhook",
			"type", env.WebhookType, "code", env.WebhookCode, "item", env.ItemID,
			"bytes", len(body))
		w.WriteHeader(http.StatusOK)
	}
}

func personaHandler(log *slog.Logger, secret string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
		if err != nil {
			http.Error(w, "read body", http.StatusBadRequest)
			return
		}
		if secret != "" {
			if !verifyPersonaSignature(secret, body, r.Header.Get("Persona-Signature")) {
				http.Error(w, "invalid signature", http.StatusUnauthorized)
				return
			}
		}
		var env struct {
			Data struct {
				Type       string `json:"type"`
				Attributes struct {
					Name    string `json:"name"`
					Payload struct {
						Data struct {
							ID         string `json:"id"`
							Attributes struct {
								Status string `json:"status"`
							} `json:"attributes"`
						} `json:"data"`
					} `json:"payload"`
				} `json:"attributes"`
			} `json:"data"`
		}
		_ = json.Unmarshal(body, &env)
		log.Info("persona webhook",
			"event", env.Data.Attributes.Name,
			"inquiry", env.Data.Attributes.Payload.Data.ID,
			"status", env.Data.Attributes.Payload.Data.Attributes.Status,
			"bytes", len(body))
		w.WriteHeader(http.StatusOK)
	}
}

func increaseHandler(log *slog.Logger, secret string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
		if err != nil {
			http.Error(w, "read body", http.StatusBadRequest)
			return
		}
		if secret != "" {
			if !verifyTimestampedHMACHex(secret, body, r.Header.Get("Increase-Webhook-Signature")) {
				http.Error(w, "invalid signature", http.StatusUnauthorized)
				return
			}
		}
		var env struct {
			Type             string `json:"type"`
			AssociatedObject struct {
				ID   string `json:"id"`
				Type string `json:"type"`
			} `json:"associated_object"`
		}
		_ = json.Unmarshal(body, &env)
		log.Info("increase webhook",
			"event", env.Type,
			"object_id", env.AssociatedObject.ID,
			"object_type", env.AssociatedObject.Type,
			"bytes", len(body))
		w.WriteHeader(http.StatusOK)
	}
}

// verifyPersonaSignature implements Persona's webhook signature scheme:
// Persona-Signature: t=<unix_ts>,v1=<hex(hmac_sha256(secret, "ts.body"))>.
func verifyPersonaSignature(secret string, body []byte, header string) bool {
	return verifyTimestampedHMACHex(secret, body, header)
}

// verifyTimestampedHMACHex covers the common Stripe-style scheme used
// by both Persona and Increase: `t=<unix>,v1=<hex>` where the signed
// payload is `t + "." + body`. Multiple v1 candidates are accepted.
// Replay protection (rejecting old timestamps) is enforced at 5 minutes.
func verifyTimestampedHMACHex(secret string, body []byte, header string) bool {
	if header == "" {
		return false
	}
	var ts string
	candidates := make([]string, 0, 2)
	for _, part := range strings.Split(header, ",") {
		part = strings.TrimSpace(part)
		k, v, ok := strings.Cut(part, "=")
		if !ok {
			continue
		}
		switch strings.TrimSpace(k) {
		case "t":
			ts = strings.TrimSpace(v)
		case "v1":
			candidates = append(candidates, strings.TrimSpace(v))
		}
	}
	if ts == "" || len(candidates) == 0 {
		return false
	}
	// Replay guard: reject signatures with timestamps more than 5
	// minutes old, mitigating captured-and-replayed requests.
	if t, err := parseUnixSeconds(ts); err == nil {
		if time.Since(t) > 5*time.Minute {
			return false
		}
	}
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte(ts))
	_, _ = mac.Write([]byte("."))
	_, _ = mac.Write(body)
	want := hex.EncodeToString(mac.Sum(nil))
	for _, got := range candidates {
		if subtle.ConstantTimeCompare([]byte(strings.ToLower(got)), []byte(want)) == 1 {
			return true
		}
	}
	return false
}

func parseUnixSeconds(s string) (time.Time, error) {
	var sec int64
	if _, err := fmt.Sscanf(s, "%d", &sec); err != nil {
		return time.Time{}, err
	}
	return time.Unix(sec, 0), nil
}
