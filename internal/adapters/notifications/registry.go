// Package notifications wires the email + sms channel registries.
// Slack and push channels stay marked TODO; their adapters slot in
// alongside the existing ones with no domain changes.
package notifications

import (
	notiflocal "github.com/syntaqx/brexit/internal/adapters/notifications/local"
	notifresend "github.com/syntaqx/brexit/internal/adapters/notifications/resend"
	"github.com/syntaqx/brexit/internal/ports/notifications"
)

type AdapterID string

const (
	AdapterLocal            AdapterID = "local"
	AdapterResendSandbox    AdapterID = "resend-sandbox"
	AdapterResendProduction AdapterID = "resend-production"
)

type Deps struct {
	OutboxDir    string
	ResendAPIKey string
}

// Registries bundles the per-channel registries so cmd/api can hand
// the router a single object.
type Registries struct {
	Email *EmailRegistry
	SMS   *SMSRegistry
}

type EmailRegistry struct {
	a map[AdapterID]notifications.Email
}

func (r *EmailRegistry) Get(id AdapterID) (notifications.Email, bool) {
	v, ok := r.a[id]
	return v, ok
}

func (r *EmailRegistry) Must(id AdapterID) notifications.Email {
	v, ok := r.Get(id)
	if !ok {
		panic("notifications.email: no adapter registered for " + string(id))
	}
	return v
}

type SMSRegistry struct {
	a map[AdapterID]notifications.SMS
}

func (r *SMSRegistry) Get(id AdapterID) (notifications.SMS, bool) {
	v, ok := r.a[id]
	return v, ok
}

func (r *SMSRegistry) Must(id AdapterID) notifications.SMS {
	v, ok := r.Get(id)
	if !ok {
		panic("notifications.sms: no adapter registered for " + string(id))
	}
	return v
}

func New(deps Deps) *Registries {
	email := &EmailRegistry{a: map[AdapterID]notifications.Email{
		AdapterLocal: notiflocal.NewEmail(deps.OutboxDir),
	}}
	if deps.ResendAPIKey != "" {
		// Resend has one credential namespace - same code path for
		// sandbox-style domains and production. We register both IDs so
		// `BREXIT_NOTIFICATIONS_EMAIL=resend-production` is selectable.
		adapter := notifresend.New(deps.ResendAPIKey)
		email.a[AdapterResendSandbox] = adapter
		email.a[AdapterResendProduction] = adapter
	}
	sms := &SMSRegistry{a: map[AdapterID]notifications.SMS{
		AdapterLocal: notiflocal.NewSMS(""),
	}}
	return &Registries{Email: email, SMS: sms}
}
