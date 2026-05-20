// Package notifications is the capability port for outbound customer
// communications. Email is the only channel with a full adapter today;
// SMS, push, and Slack ports live alongside this file for future
// implementation. Each channel has its own interface so a notification
// dispatcher can fan out to the right adapter per channel without one
// vendor's outage taking down every channel.
package notifications

import (
	"context"
	"errors"
	"time"
)

// EmailMessage is the channel-shaped payload for the Email port.
// Recipients are addresses, not user IDs; the dispatcher upstream is
// responsible for resolving Brexit user IDs → addresses.
type EmailMessage struct {
	From           string
	To             []string
	Cc             []string
	Bcc            []string
	Subject        string
	HTML           string
	Text           string
	ReplyTo        string
	Tags           map[string]string
	IdempotencyKey string
}

// EmailReceipt is what every Email adapter returns on a successful send.
// `ProviderID` is the vendor-side message ID (Resend's id, SES's
// MessageId, etc.) - keep it so support staff can grep vendor logs.
type EmailReceipt struct {
	ProviderID string
	AcceptedAt time.Time
}

// Email is the channel-shaped port. Local adapter writes .eml files to
// disk; Resend adapter calls Resend; future SES adapter calls SES.
type Email interface {
	Send(ctx context.Context, msg EmailMessage) (*EmailReceipt, error)
}

// SMSMessage is the SMS channel payload.
type SMSMessage struct {
	From string
	To   string
	Body string
}

// SMSReceipt mirrors EmailReceipt for SMS.
type SMSReceipt struct {
	ProviderID string
	AcceptedAt time.Time
}

// SMS is the SMS channel port.
type SMS interface {
	Send(ctx context.Context, msg SMSMessage) (*SMSReceipt, error)
}

// ErrTransient indicates the send failed but the caller should retry.
// Persistent failures should return a regular error so the caller can
// classify them as permanent.
var ErrTransient = errors.New("notifications: transient failure")
