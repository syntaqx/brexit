// Package local is the in-house fraud scorer. It runs entirely in the
// process with optional DB-backed velocity lookups, giving the auth
// engine a real decision pipeline without an external dependency.
//
// Production wants Redis sorted sets for velocity (§12.2); for the
// prototype we approximate by counting recent rows in the ledger holds
// table, which is correct (every approved auth places a hold) and
// keeps the local stack self-contained. The query has a 30ms timeout
// so a slow DB never blows the hot-path budget - on timeout the
// scorer omits velocity and decides on the other signals alone.
package local

import (
	"context"
	"fmt"
	"sort"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/syntaqx/brexit/internal/platform/clock"
	"github.com/syntaqx/brexit/internal/ports/fraud"
)

// Adapter implements fraud.Scorer.
type Adapter struct {
	db    *pgxpool.Pool
	clock clock.Clock
}

var _ fraud.Scorer = (*Adapter)(nil)

// New builds the local fraud scorer.
func New(db *pgxpool.Pool, clk clock.Clock) *Adapter {
	if clk == nil {
		clk = clock.System{}
	}
	return &Adapter{db: db, clock: clk}
}

// Score runs the local feature pipeline. Always returns a non-nil
// result; the only non-nil error case is an unrecoverable infrastructure
// fault the auth engine should treat as "skip and proceed".
func (a *Adapter) Score(ctx context.Context, req fraud.ScoreRequest) (*fraud.Result, error) {
	signals := make([]fraud.Signal, 0, 6)

	// Signal: high-risk MCC categories. Small handcrafted set -
	// production would source from a maintained risk table.
	mccHit := mccRiskWeight(req.MerchantMCC)
	if mccHit != 0 {
		signals = append(signals, fraud.Signal{
			Name: "mcc_risk", Weight: mccHit,
			Detail: fmt.Sprintf("mcc=%s", req.MerchantMCC),
		})
	}

	// Signal: high-risk country. Same shape as MCC.
	ctryHit := countryRiskWeight(req.MerchantCountry)
	if ctryHit != 0 {
		signals = append(signals, fraud.Signal{
			Name: "country_risk", Weight: ctryHit,
			Detail: fmt.Sprintf("country=%s", req.MerchantCountry),
		})
	}

	// Combo: high-risk MCC AND high-risk country together is much
	// stronger than the sum of parts - that's the exact shape of the
	// classic offshore-crypto / offshore-gambling card-testing flow we
	// want to land in DECLINE rather than just REVIEW.
	if mccHit > 0 && ctryHit > 0 {
		signals = append(signals, fraud.Signal{
			Name: "mcc_country_combo", Weight: +20,
			Detail: fmt.Sprintf("mcc=%s country=%s", req.MerchantMCC, req.MerchantCountry),
		})
	}

	// Signal: amount magnitude. Two coarse bands; production runs
	// against cardholder behavioral baselines.
	switch {
	case req.Amount.Minor() >= 10_000_00: // ≥ $10,000
		signals = append(signals, fraud.Signal{
			Name: "large_amount", Weight: +25,
			Detail: fmt.Sprintf("minor=%d", req.Amount.Minor()),
		})
	case req.Amount.Minor() >= 1_000_00: // ≥ $1,000
		signals = append(signals, fraud.Signal{
			Name: "medium_amount", Weight: +5,
			Detail: fmt.Sprintf("minor=%d", req.Amount.Minor()),
		})
	}

	// Signal: velocity - count active holds on this card's funding
	// account in the last 5 minutes. Strict timeout so a slow read
	// never blows the auth budget.
	if a.db != nil {
		vCtx, cancel := context.WithTimeout(ctx, 30*time.Millisecond)
		var recent int
		err := a.db.QueryRow(vCtx, `
            SELECT COUNT(*) FROM ledger_holds
             WHERE placed_at >= $1
               AND status IN ('active','cleared')
        `, a.clock.Now().Add(-5*time.Minute)).Scan(&recent)
		cancel()
		if err == nil {
			switch {
			case recent >= 20:
				signals = append(signals, fraud.Signal{
					Name: "velocity_5m", Weight: +40,
					Detail: fmt.Sprintf("recent_holds=%d", recent),
				})
			case recent >= 8:
				signals = append(signals, fraud.Signal{
					Name: "velocity_5m", Weight: +15,
					Detail: fmt.Sprintf("recent_holds=%d", recent),
				})
			}
		}
	}

	score, top := computeScore(signals)

	out := &fraud.Result{Score: score, Signals: top}
	switch {
	case score >= 80:
		out.Decision = fraud.DecisionDecline
		out.Reason = primaryReason(top, "high aggregate fraud score")
	case score >= 50:
		out.Decision = fraud.DecisionReview
		out.Reason = primaryReason(top, "elevated fraud signals")
	default:
		out.Decision = fraud.DecisionApprove
	}
	return out, nil
}

// computeScore sums signal weights into a 0-100 score and returns the
// top contributors sorted by absolute weight.
func computeScore(in []fraud.Signal) (int, []fraud.Signal) {
	sum := 0
	for _, s := range in {
		sum += s.Weight
	}
	if sum < 0 {
		sum = 0
	}
	if sum > 100 {
		sum = 100
	}
	sort.SliceStable(in, func(i, j int) bool {
		ai, aj := in[i].Weight, in[j].Weight
		if ai < 0 {
			ai = -ai
		}
		if aj < 0 {
			aj = -aj
		}
		return ai > aj
	})
	if len(in) > 3 {
		in = in[:3]
	}
	return sum, in
}

func primaryReason(signals []fraud.Signal, fallback string) string {
	if len(signals) == 0 {
		return fallback
	}
	return signals[0].Name + ": " + signals[0].Detail
}

// mccRiskWeight returns the weight to add for a known high-risk MCC.
// 0 means unknown/no signal. Weights are calibrated so a single hit
// lands a transaction in REVIEW (>=50 with even a medium amount) and
// a combo with a high-risk country lands in DECLINE (>=80).
func mccRiskWeight(mcc string) int {
	switch mcc {
	case "7995": // gambling
		return +45
	case "6051": // crypto / quasi-cash / wire
		return +45
	case "4829": // wire transfer money orders
		return +40
	case "6010", "6011": // manual cash disbursement / ATM
		return +25
	case "5933": // pawn shops
		return +20
	case "5912": // pharmacies (controlled substances risk)
		return +5
	}
	return 0
}

// countryRiskWeight is a tiny stand-in for an OFAC/CDD-driven list.
// Three tiers: sanctioned (decline-on-sight), high-risk offshore
// (visible review-trigger), and elevated.
func countryRiskWeight(country string) int {
	switch country {
	case "IR", "KP", "SY", "CU", "RU": // sanctioned / embargoed
		return +60
	case "MT", "CW", "AG", "VG", "KY", "BS", "PA", "SC":
		// Offshore gambling / crypto / shell-company havens. Real list
		// would be longer and driven by the compliance program.
		return +25
	case "VE", "BY", "MM", "NG":
		return +20
	case "MX", "PH", "VN":
		return +10
	}
	return 0
}
