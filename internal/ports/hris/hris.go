// Package hris is the capability port for human-resources integrations.
// HRIS is the system of record for employees and their employment
// status; Brexit pulls active employees into the cardholder list, with
// terminations flowing back to auto-freeze cards. The real production
// adapter would target Merge.dev's unified HRIS API or Finch; the
// prototype ships a local adapter only, but the port is shaped to
// match what those vendors return.
package hris

import (
	"context"
	"errors"
	"time"
)

// Employee is one person in the HRIS.
type Employee struct {
	ExternalID      string
	Email           string
	FirstName       string
	LastName        string
	Title           string
	Department      string
	ManagerExtID    string
	Status          string // "active", "leave", "terminated"
	StartDate       *time.Time
	TerminationDate *time.Time
	Compensation    *Compensation
}

// Compensation is the employee's pay info if exposed.
type Compensation struct {
	AnnualSalary int64 // minor units
	Currency     string
	PayFrequency string // "annual", "monthly", "biweekly"
}

// SyncResult is the receipt for a one-shot sync.
type SyncResult struct {
	Added      int
	Updated    int
	Terminated int
	SyncedAt   time.Time
}

// Connector is the port. Real adapters present a single connector that
// drives a customer-scoped HRIS account via OAuth.
type Connector interface {
	ListEmployees(ctx context.Context, customerID string) ([]Employee, error)
	GetEmployee(ctx context.Context, customerID, externalID string) (*Employee, error)
	Sync(ctx context.Context, customerID string) (*SyncResult, error)
}

// ErrNotConnected is returned when no HRIS link exists for the customer.
var ErrNotConnected = errors.New("hris: customer is not connected to an HRIS")
