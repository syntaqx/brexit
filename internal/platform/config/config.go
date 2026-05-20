// Package config centralizes process configuration. Values are read from the
// environment, with .env.local taking precedence over .env taking precedence
// over already-set process environment.
//
// All per-capability adapter selections live here. There is no implicit
// default for any capability: missing values surface at startup, never at
// the call site.
package config

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"strings"
)

// Config is the resolved, in-memory configuration for any Brexit binary.
type Config struct {
	Env       string
	LogLevel  string
	APIAddr   string
	HooksAddr string

	// WebhooksURL is the base URL the API and adapters use to POST
	// simulated vendor webhooks into the cmd/webhooks process. Defaults
	// to "https://webhooks.brexit.dev" so deployed instances work without
	// any explicit configuration. Local dev sets BREXIT_WEBHOOKS_URL=
	// http://127.0.0.1:8081 in .env (see .env.example).
	WebhooksURL string

	DatabaseURL string
	RedisURL    string

	// CacheDisabled, when true, forces every cache layer (L1 in-process
	// LRU, L2 Redis) into noop mode so all reads fall through to the
	// Postgres source of truth. Set via BREXIT_CACHE_DISABLED=1. Useful
	// for debugging cache-coherency issues, for local environments that
	// want strict read-your-writes semantics, and for production canaries
	// that want to measure raw Postgres latency without warm caches
	// hiding regressions. Default false - caches are honored when
	// available (Redis if REDIS_URL is set, L1 always).
	CacheDisabled bool

	// Capability adapter selection. Map key is the lower-snake-case capability
	// name (e.g. "cards", "bank_linking"). Value is the adapter ID
	// (e.g. "local", "lithic-sandbox").
	Capabilities map[string]string

	// DefaultAdapter, if non-empty, is returned by CapabilityAdapter for any
	// capability that has no explicit BREXIT_<CAPABILITY> override. This is an
	// opt-in convenience for first deploys and demo environments where the
	// operator wants every capability to fall back to "local" (or "stub")
	// without enumerating all 27 keys. Production deploys that move real
	// money MUST leave this unset so the router panics on accidentally
	// unconfigured capabilities. Set via BREXIT_DEFAULT_ADAPTER.
	DefaultAdapter string

	// Vendor credentials, all optional (only checked by adapters that need
	// them at construction time).
	Vendors VendorCredentials

	// ProductionConfirmed is true only when BREXIT_CONFIRM_PRODUCTION is set
	// to the magic string. Required when Env == "production".
	ProductionConfirmed bool
}

// VendorCredentials is a flat bag of vendor API keys.
type VendorCredentials struct {
	LithicSandboxAPIKey    string
	LithicProductionAPIKey string

	IncreaseSandboxAPIKey    string
	IncreaseProductionAPIKey string

	PlaidClientID         string
	PlaidSandboxSecret    string
	PlaidProductionSecret string

	PersonaSandboxAPIKey    string
	PersonaProductionAPIKey string

	MindeeAPIKey string

	QBOClientID     string
	QBOClientSecret string
	QBORedirectURI  string
	QBOEnvironment  string // "sandbox" or "production" - drives the QBO API base URL

	WorkOSCustomersAPIKey string
	WorkOSCustomersClient string
	WorkOSSudoAPIKey      string
	WorkOSSudoClient      string

	ResendAPIKey string

	R2AccountID       string
	R2AccessKeyID     string
	R2SecretAccessKey string
	R2Endpoint        string

	// DevEmail is the hardcoded developer identity returned by the
	// local SSO adapter when no real provider is configured.
	DevEmail string
}

// CapabilityKeys is the canonical set of capability names recognized by the
// process. Anything missing from this list cannot be configured.
var CapabilityKeys = []string{
	"cards",
	"banking",
	"bank_linking",
	"identity_individual",
	"identity_business",
	"identity_watchlist",
	"fraud",
	"enrichment_merchant",
	"enrichment_ocr",
	"underwriting",
	"policy",
	"approvals",
	"rewards",
	"accounting",
	"bills_intake",
	"bills_payment",
	"aml",
	// "disputes" intentionally removed: no port, no domain, no UI. See
	// docs/capability-states.md "Not built / fabrications cleanup". Add
	// it back here the same day a `internal/ports/disputes` lands.
	"notifications_email",
	"notifications_sms",
	"notifications_push",
	"object_store",
	"sso",
	"hris",
	"treasury",
	"international",
	"travel",
	"workflows",
}

// Load reads .env.local, then .env (each non-fatal if absent), then resolves
// the configuration from the current process environment. The first value
// encountered for a key wins, matching standard dotenv tooling.
func Load() (*Config, error) {
	// Apply file overlays without clobbering values already in the env.
	if err := loadDotenv(".env.local"); err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("config: read .env.local: %w", err)
	}
	if err := loadDotenv(".env"); err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("config: read .env: %w", err)
	}

	cfg := &Config{
		Env:                 envOr("BREXIT_ENV", "local"),
		LogLevel:            envOr("BREXIT_LOG_LEVEL", "info"),
		APIAddr:             envOr("BREXIT_API_ADDR", ":8080"),
		HooksAddr:           envOr("BREXIT_WEBHOOKS_ADDR", ":8081"),
		WebhooksURL:         os.Getenv("BREXIT_WEBHOOKS_URL"),
		DatabaseURL:         os.Getenv("DATABASE_URL"),
		RedisURL:            os.Getenv("REDIS_URL"),
		CacheDisabled:       parseBool(os.Getenv("BREXIT_CACHE_DISABLED")),
		Capabilities:        make(map[string]string, len(CapabilityKeys)),
		DefaultAdapter:      os.Getenv("BREXIT_DEFAULT_ADAPTER"),
		ProductionConfirmed: os.Getenv("BREXIT_CONFIRM_PRODUCTION") == "yes-i-mean-it",
		Vendors: VendorCredentials{
			LithicSandboxAPIKey:      os.Getenv("LITHIC_SANDBOX_API_KEY"),
			LithicProductionAPIKey:   os.Getenv("LITHIC_PRODUCTION_API_KEY"),
			IncreaseSandboxAPIKey:    os.Getenv("INCREASE_SANDBOX_API_KEY"),
			IncreaseProductionAPIKey: os.Getenv("INCREASE_PRODUCTION_API_KEY"),
			PlaidClientID:            os.Getenv("PLAID_CLIENT_ID"),
			PlaidSandboxSecret:       os.Getenv("PLAID_SANDBOX_SECRET"),
			PlaidProductionSecret:    os.Getenv("PLAID_PRODUCTION_SECRET"),
			PersonaSandboxAPIKey:     os.Getenv("PERSONA_SANDBOX_API_KEY"),
			PersonaProductionAPIKey:  os.Getenv("PERSONA_PRODUCTION_API_KEY"),
			MindeeAPIKey:             os.Getenv("MINDEE_API_KEY"),
			QBOClientID:              os.Getenv("QBO_CLIENT_ID"),
			QBOClientSecret:          os.Getenv("QBO_CLIENT_SECRET"),
			QBORedirectURI:           os.Getenv("QBO_REDIRECT_URI"),
			QBOEnvironment:           envOr("QBO_ENVIRONMENT", "sandbox"),
			WorkOSCustomersAPIKey:    os.Getenv("WORKOS_CUSTOMERS_API_KEY"),
			WorkOSCustomersClient:    os.Getenv("WORKOS_CUSTOMERS_CLIENT_ID"),
			WorkOSSudoAPIKey:         os.Getenv("WORKOS_SUDO_API_KEY"),
			WorkOSSudoClient:         os.Getenv("WORKOS_SUDO_CLIENT_ID"),
			ResendAPIKey:             os.Getenv("RESEND_API_KEY"),
			R2AccountID:              os.Getenv("R2_ACCOUNT_ID"),
			R2AccessKeyID:            os.Getenv("R2_ACCESS_KEY_ID"),
			R2SecretAccessKey:        os.Getenv("R2_SECRET_ACCESS_KEY"),
			R2Endpoint:               os.Getenv("R2_ENDPOINT"),
			DevEmail:                 envOr("BREXIT_DEV_EMAIL", ""),
		},
	}

	for _, key := range CapabilityKeys {
		if v := os.Getenv("BREXIT_" + strings.ToUpper(key)); v != "" {
			cfg.Capabilities[key] = v
		}
	}

	if cfg.Env == "production" && !cfg.ProductionConfirmed {
		return nil, errors.New("config: refusing to start in production without BREXIT_CONFIRM_PRODUCTION=yes-i-mean-it")
	}
	if cfg.WebhooksURL == "" {
		// Default to the hosted webhook receiver so deployed instances
		// work without any explicit configuration. Local dev overrides
		// via BREXIT_WEBHOOKS_URL in .env (see .env.example) to point
		// at the in-process webhooks port (127.0.0.1:8081).
		cfg.WebhooksURL = "https://webhooks.brexit.dev"
	}
	return cfg, nil
}

// CapabilityAdapter returns the configured adapter ID for the given
// capability. Resolution order:
//  1. Explicit BREXIT_<CAPABILITY> env var.
//  2. BREXIT_DEFAULT_ADAPTER, if the operator opted into a global fallback.
//  3. "" - caller (typically the AdapterRouter) panics.
func (c *Config) CapabilityAdapter(capability string) string {
	if v := c.Capabilities[capability]; v != "" {
		return v
	}
	return c.DefaultAdapter
}

// envOr returns the env var or the fallback.
func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

// parseBool accepts the usual truthy strings (1, true, yes, on, t, y)
// case-insensitively; everything else is false.
func parseBool(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "1", "true", "yes", "on", "t", "y":
		return true
	}
	return false
}

// loadDotenv is a minimal KEY=VALUE reader. It does not clobber values
// already present in the environment, so multiple files layer naturally.
// Lines starting with "#" and empty lines are skipped. Quotes are stripped
// from values that begin and end with matching single or double quotes.
func loadDotenv(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	s := bufio.NewScanner(f)
	for s.Scan() {
		line := strings.TrimSpace(s.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		eq := strings.IndexByte(line, '=')
		if eq <= 0 {
			continue
		}
		key := strings.TrimSpace(line[:eq])
		val := strings.TrimSpace(line[eq+1:])
		if len(val) >= 2 && (val[0] == '"' && val[len(val)-1] == '"' || val[0] == '\'' && val[len(val)-1] == '\'') {
			val = val[1 : len(val)-1]
		}
		if _, exists := os.LookupEnv(key); exists {
			continue
		}
		if err := os.Setenv(key, val); err != nil {
			return err
		}
	}
	return s.Err()
}
