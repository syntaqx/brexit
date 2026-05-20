// Package local is the development HRIS connector. It returns a fixed
// roster of employees per customer so the rest of the platform can
// exercise the HRIS-driven flows (employee onboarding → card issuance,
// termination → card freeze) without any external dependency.
package local

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"time"

	"github.com/syntaqx/brexit/internal/ports/hris"
)

type Adapter struct{}

var _ hris.Connector = (*Adapter)(nil)

func New() *Adapter { return &Adapter{} }

// rosterFor returns a deterministic roster keyed by customer ID so
// every customer's set of employees looks distinct but is stable
// across restarts.
func rosterFor(customerID string) []hris.Employee {
	seed := sha256.Sum256([]byte(customerID))
	size := int(seed[0]%10) + 8 // 8..17 employees
	start := time.Now().UTC().AddDate(-2, 0, 0)
	names := []struct{ first, last string }{
		{"Avery", "Tan"}, {"Bilal", "Rao"}, {"Casey", "Lin"}, {"Devon", "Wu"},
		{"Eva", "Park"}, {"Felix", "Ng"}, {"Gita", "Shah"}, {"Hiro", "Sato"},
		{"Iris", "Wei"}, {"Jules", "Kim"}, {"Kai", "Lee"}, {"Luna", "Vega"},
		{"Mai", "Bui"}, {"Noah", "Reed"}, {"Omar", "Diaz"}, {"Priya", "Mehta"},
		{"Quinn", "Yu"}, {"Rena", "Iyer"}, {"Sam", "Cho"}, {"Tara", "Khan"},
	}
	titles := []string{"Engineer", "Senior Engineer", "Engineering Manager", "Designer", "PM", "Ops"}
	depts := []string{"Engineering", "Design", "Operations", "Finance"}
	out := make([]hris.Employee, 0, size)
	for i := 0; i < size; i++ {
		idx := int(binary.BigEndian.Uint16(seed[i*2:i*2+2])) % len(names)
		n := names[idx]
		hireOffset := int(binary.BigEndian.Uint16(seed[(i*2)%30:(i*2)%30+2])) % 720
		hire := start.AddDate(0, 0, hireOffset)
		status := "active"
		var term *time.Time
		if i == size-1 {
			status = "terminated"
			t := time.Now().UTC().AddDate(0, -1, 0)
			term = &t
		}
		out = append(out, hris.Employee{
			ExternalID:      "hris_" + customerID[:min(8, len(customerID))] + "_" + n.first,
			Email:           n.first + "." + n.last + "@example.com",
			FirstName:       n.first,
			LastName:        n.last,
			Title:           titles[i%len(titles)],
			Department:      depts[i%len(depts)],
			Status:          status,
			StartDate:       &hire,
			TerminationDate: term,
			Compensation: &hris.Compensation{
				AnnualSalary: int64(120000+i*5000) * 100,
				Currency:     "USD",
				PayFrequency: "annual",
			},
		})
	}
	return out
}

func (a *Adapter) ListEmployees(ctx context.Context, customerID string) ([]hris.Employee, error) {
	return rosterFor(customerID), nil
}

func (a *Adapter) GetEmployee(ctx context.Context, customerID, externalID string) (*hris.Employee, error) {
	for _, e := range rosterFor(customerID) {
		if e.ExternalID == externalID {
			emp := e
			return &emp, nil
		}
	}
	return nil, hris.ErrNotConnected
}

func (a *Adapter) Sync(ctx context.Context, customerID string) (*hris.SyncResult, error) {
	roster := rosterFor(customerID)
	added, terminated := 0, 0
	for _, e := range roster {
		if e.Status == "terminated" {
			terminated++
		} else {
			added++
		}
	}
	return &hris.SyncResult{Added: added, Terminated: terminated, SyncedAt: time.Now().UTC()}, nil
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
