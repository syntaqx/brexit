// Package policy is the capability port for spend-policy evaluation. The
// policy engine runs on the authorization hot path between card resolution
// and ledger hold placement, so its budget is small (<5ms p99 per §13). In
// production it evaluates pre-compiled rule sets keyed by card/cardholder/
// entity scope; in this prototype the in-house local adapter implements a
// minimal rules-as-data evaluator that's enough to exercise the call
// site and drive the §12.5 17-rule vision forward.
package policy

import (
	"context"
	"errors"

	"github.com/syntaqx/brexit/internal/platform/ids"
	"github.com/syntaqx/brexit/internal/platform/money"
)

// Decision is the outcome of policy evaluation on an authorization.
type Decision string

const (
	// DecisionAllow means no policy rule denied or escalated; proceed.
	DecisionAllow Decision = "allow"
	// DecisionDeny means a policy rule explicitly rejected the spend.
	DecisionDeny Decision = "deny"
	// DecisionRequireApproval means a rule fired requiring out-of-band
	// approval. The hot path treats this as a decline for now (the
	// approvals workflow is a follow-up); the matched rule name is
	// surfaced to the operator for triage.
	DecisionRequireApproval Decision = "require_approval"
)

// EvaluateRequest is the input to Engine.Evaluate.
type EvaluateRequest struct {
	CardID          ids.CardID
	CardholderID    ids.UserID
	LegalEntityID   ids.LegalEntityID
	Amount          money.Money
	MerchantName    string
	MerchantMCC     string
	MerchantCountry string
}

// Result is the output of Engine.Evaluate.
type Result struct {
	Decision    Decision
	MatchedRule string // rule name that produced a non-Allow decision
	Reason      string // human-readable summary for operator triage
}

// Engine is the policy port.
type Engine interface {
	Evaluate(ctx context.Context, req EvaluateRequest) (*Result, error)
}

// BudgetReader is an optional collaborator the policy engine consults
// after rule evaluation. It returns the remaining spend allowance for
// the (legal entity, MCC) pair if a matching budget exists; ok=false
// means no budget applies and the engine should not enforce one.
//
// Lives in the policy port (not the budgets domain) so the policy
// adapter doesn't depend on the budgets package directly - the
// concrete reader is wired in via bootstrap.
type BudgetReader interface {
	Remaining(ctx context.Context, entityID ids.LegalEntityID, mcc string) (money.Money, bool, error)
}

// ErrNotConfigured signals the adapter wasn't loaded; treated as Allow
// at the call site so an unconfigured policy capability never blocks
// auth. Callers map this to Allow on the hot path.
var ErrNotConfigured = errors.New("policy: not configured")
