// Package identity is the capability port for KYC (individual), KYB
// (business), and watchlist screening. The classic vendors are Persona,
// Middesk, and ComplyAdvantage respectively; local development uses a
// faithful simulation. All three are separated here because operationally
// they run on independent contracts and SLAs.
package identity

import (
	"context"
	"errors"
	"time"

	"github.com/syntaqx/brexit/internal/platform/ids"
)

// Result is the verification outcome reported by the vendor.
type Result string

const (
	ResultPending  Result = "pending"
	ResultApproved Result = "approved"
	ResultDeclined Result = "declined"
	ResultReview   Result = "review"
)

// IndividualInquiry is a KYC inquiry against a natural person.
type IndividualInquiry struct {
	ID          ids.KYCInquiryID
	ExternalID  string
	UserID      ids.UserID
	Result      Result
	Reason      string
	Documents   []string // identifiers of submitted documents
	CompletedAt *time.Time
	CreatedAt   time.Time
}

// StartIndividualRequest is the input to IndividualVerifier.Start.
type StartIndividualRequest struct {
	UserID      ids.UserID
	Email       string
	FirstName   string
	LastName    string
	DateOfBirth string // ISO 8601
	Address     string
	Country     string
	WebhookURL  string
}

// IndividualVerifier is the KYC port.
type IndividualVerifier interface {
	Start(ctx context.Context, req StartIndividualRequest) (*IndividualInquiry, error)
	Get(ctx context.Context, id ids.KYCInquiryID) (*IndividualInquiry, error)
}

// BusinessInquiry is a KYB inquiry against a legal entity.
type BusinessInquiry struct {
	ID          ids.KYCInquiryID
	ExternalID  string
	EntityID    ids.LegalEntityID
	Result      Result
	Reason      string
	CompletedAt *time.Time
	CreatedAt   time.Time
}

// StartBusinessRequest is the input to BusinessVerifier.Start.
type StartBusinessRequest struct {
	EntityID         ids.LegalEntityID
	LegalName        string
	TaxID            string
	StateOfFormation string
	Country          string
	EntityType       string
}

// BusinessVerifier is the KYB port.
type BusinessVerifier interface {
	Start(ctx context.Context, req StartBusinessRequest) (*BusinessInquiry, error)
	Get(ctx context.Context, id ids.KYCInquiryID) (*BusinessInquiry, error)
}

// WatchlistHit is a single sanctions / PEP / adverse-media match.
type WatchlistHit struct {
	List   string
	Name   string
	Score  int
	Detail string
}

// WatchlistScreener is the sanctions / OFAC port.
type WatchlistScreener interface {
	Screen(ctx context.Context, name, country string) ([]WatchlistHit, error)
}

// ErrNotFound is returned when an inquiry can't be located.
var ErrNotFound = errors.New("identity: not found")
