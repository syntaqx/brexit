// Package local is the in-house policy evaluator. It reads rules from
// the rules table (when present) and evaluates them in priority order,
// short-circuiting on the first deny or require_approval. The
// implementation is deliberately allocation-light so the hot-path
// budget in §13 stays attainable.
//
// For the prototype, the seeded rule set is small (high-risk MCC block,
// optional country allowlist, an "approval above amount" threshold).
// Adding rule types is a matter of adding a case in evalRule - no
// schema change required for value-typed rules.
package local

import (
	"context"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/sync/singleflight"

	"github.com/syntaqx/brexit/internal/platform/clock"
	"github.com/syntaqx/brexit/internal/platform/ids"
	"github.com/syntaqx/brexit/internal/ports/policy"
)

// Adapter is the in-house rules-as-data policy evaluator.
//
// The compiled rule set is the L1 hot-path cache (§13.2): rules
// rarely change outside our own writes and a single auth touches the
// same scope triple (card, cardholder, legal entity) every time, so
// loadRules collapses to one Postgres round-trip per scope per TTL
// window. Singleflight guards against thundering-herd reloads when a
// new card sees its first burst of authorizations. cacheTTL <= 0
// disables the cache (every Evaluate hits Postgres) - wired to the
// global BREXIT_CACHE_DISABLED toggle from cmd/webhooks/main.go.
type Adapter struct {
	db    *pgxpool.Pool
	clock clock.Clock

	cacheTTL time.Duration
	cacheMu  sync.RWMutex
	cache    map[string]rulesEntry
	single   singleflight.Group

	budgets policy.BudgetReader
}

type rulesEntry struct {
	rules     []rule
	expiresAt time.Time
}

var _ policy.Engine = (*Adapter)(nil)

// New constructs the local policy adapter. db may be nil; in that case
// Evaluate degrades to Allow on every call (the engine never blocks the
// hot path on missing policy infrastructure). cacheTTL controls the L1
// rule-set cache; pass 0 to disable.
func New(db *pgxpool.Pool, clk clock.Clock, cacheTTL time.Duration) *Adapter {
	if clk == nil {
		clk = clock.System{}
	}
	return &Adapter{
		db:       db,
		clock:    clk,
		cacheTTL: cacheTTL,
		cache:    make(map[string]rulesEntry),
	}
}

// SetBudgetReader wires the optional BudgetReader collaborator.
// Pass nil (or never call) to disable budget enforcement at this
// adapter - Evaluate will then only consult the rules table.
// Set after construction so callers don't have to thread the
// reader through New() at every test site that doesn't care.
func (a *Adapter) SetBudgetReader(r policy.BudgetReader) {
	a.budgets = r
}

// rule is the in-memory shape of a policy rule. Keep mirrored with
// migrations/0005_policy_rules.sql.
type rule struct {
	name            string
	scopeType       string // card|cardholder|legal_entity
	scopeID         string
	kind            string // hard_limit|mcc_blocklist|country_allowlist|require_approval_above
	thresholdMinor  int64
	stringValues    []string
	requireApproval bool
}

// Evaluate runs the rule set in priority order. Behavior on empty rule
// set is Allow.
func (a *Adapter) Evaluate(ctx context.Context, req policy.EvaluateRequest) (*policy.Result, error) {
	rules, err := a.loadRules(ctx, req)
	if err != nil {
		return nil, err
	}
	for _, r := range rules {
		if d, why := evalRule(r, req); d != policy.DecisionAllow {
			return &policy.Result{Decision: d, MatchedRule: r.name, Reason: why}, nil
		}
	}
	if a.budgets != nil {
		remaining, ok, err := a.budgets.Remaining(ctx, req.LegalEntityID, req.MerchantMCC)
		if err == nil && ok && req.Amount.Minor() > remaining.Minor() {
			return &policy.Result{
				Decision:    policy.DecisionDeny,
				MatchedRule: "budget_remaining",
				Reason:      "amount exceeds remaining budget",
			}, nil
		}
	}
	return &policy.Result{Decision: policy.DecisionAllow}, nil
}

// loadRules fetches every rule that scopes to the request. Returns an
// empty slice (not nil error) when the table is empty or absent.
// Cached in-process for cacheTTL; concurrent loads for the same scope
// triple collapse via singleflight.
func (a *Adapter) loadRules(ctx context.Context, req policy.EvaluateRequest) ([]rule, error) {
	if a.db == nil {
		return nil, nil
	}
	key := string(req.CardID) + "|" + string(req.CardholderID) + "|" + string(req.LegalEntityID)
	if a.cacheTTL > 0 {
		if rules, ok := a.lookupCache(key); ok {
			return rules, nil
		}
	}
	v, err, _ := a.single.Do(key, func() (any, error) {
		return a.loadRulesFromDB(ctx, req)
	})
	if err != nil {
		return nil, err
	}
	rules := v.([]rule)
	if a.cacheTTL > 0 {
		a.storeCache(key, rules)
	}
	return rules, nil
}

func (a *Adapter) lookupCache(key string) ([]rule, bool) {
	a.cacheMu.RLock()
	e, ok := a.cache[key]
	a.cacheMu.RUnlock()
	if !ok || a.clock.Now().After(e.expiresAt) {
		return nil, false
	}
	return e.rules, true
}

func (a *Adapter) storeCache(key string, rules []rule) {
	a.cacheMu.Lock()
	a.cache[key] = rulesEntry{rules: rules, expiresAt: a.clock.Now().Add(a.cacheTTL)}
	a.cacheMu.Unlock()
}

// InvalidateScope drops any cached rule set whose scope triple touches
// the given IDs. Call after any policy_rules write so the next
// Evaluate sees fresh state. Empty IDs match all entries on that axis.
func (a *Adapter) InvalidateScope(card ids.CardID, holder ids.UserID, entity ids.LegalEntityID) {
	a.cacheMu.Lock()
	defer a.cacheMu.Unlock()
	for k := range a.cache {
		parts := strings.SplitN(k, "|", 3)
		if len(parts) != 3 {
			continue
		}
		if (card == "" || parts[0] == string(card)) &&
			(holder == "" || parts[1] == string(holder)) &&
			(entity == "" || parts[2] == string(entity)) {
			delete(a.cache, k)
		}
	}
}

func (a *Adapter) loadRulesFromDB(ctx context.Context, req policy.EvaluateRequest) ([]rule, error) {
	// Short timeout so a slow DB query never blows the auth budget;
	// fall back to "no rules" on timeout rather than denying.
	ctx, cancel := context.WithTimeout(ctx, 50*time.Millisecond)
	defer cancel()

	rows, err := a.db.Query(ctx, `
        SELECT name, scope_type, scope_id, kind,
               COALESCE(threshold_minor, 0),
               COALESCE(string_values, '{}'::text[]),
               COALESCE(require_approval, false)
          FROM policy_rules
         WHERE (scope_type = 'card'          AND scope_id = $1)
            OR (scope_type = 'cardholder'    AND scope_id = $2)
            OR (scope_type = 'legal_entity'  AND scope_id = $3)
            OR (scope_type = 'global')
         ORDER BY priority ASC, name ASC
    `, string(req.CardID), string(req.CardholderID), string(req.LegalEntityID))
	if err != nil {
		// Missing table is OK for the prototype - treat as no rules.
		if isMissingRelation(err) {
			return nil, nil
		}
		return nil, err
	}
	defer rows.Close()
	out := make([]rule, 0, 8)
	for rows.Next() {
		var r rule
		if err := rows.Scan(&r.name, &r.scopeType, &r.scopeID, &r.kind,
			&r.thresholdMinor, &r.stringValues, &r.requireApproval); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// evalRule returns the decision (and human reason) for a single rule.
func evalRule(r rule, req policy.EvaluateRequest) (policy.Decision, string) {
	switch r.kind {
	case "hard_limit":
		if r.thresholdMinor > 0 && req.Amount.Minor() > r.thresholdMinor {
			return policy.DecisionDeny, "amount exceeds hard limit"
		}
	case "mcc_blocklist":
		if req.MerchantMCC != "" && contains(r.stringValues, req.MerchantMCC) {
			return policy.DecisionDeny, "merchant category blocked"
		}
	case "country_allowlist":
		if req.MerchantCountry != "" && len(r.stringValues) > 0 &&
			!contains(r.stringValues, req.MerchantCountry) {
			return policy.DecisionDeny, "merchant country not in allowlist"
		}
	case "require_approval_above":
		if r.thresholdMinor > 0 && req.Amount.Minor() > r.thresholdMinor {
			return policy.DecisionRequireApproval, "amount above approval threshold"
		}
	}
	return policy.DecisionAllow, ""
}

func contains(haystack []string, needle string) bool {
	for _, h := range haystack {
		if strings.EqualFold(h, needle) {
			return true
		}
	}
	return false
}

// isMissingRelation returns true for the Postgres 42P01 SQLSTATE the
// driver produces when the policy_rules table doesn't exist. A simple
// substring check keeps us out of the pgconn import for one call site.
func isMissingRelation(err error) bool {
	return err != nil && strings.Contains(err.Error(), "SQLSTATE 42P01")
}

// Unused, retained for future ergonomic helpers.
var _ = ids.NewCardID
