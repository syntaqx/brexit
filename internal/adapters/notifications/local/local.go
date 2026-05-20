// Package local persists outbound emails to disk under ./outbox/ as
// individual .eml-like JSON files. This is the development inbox: open
// the directory in any text editor to read what would have been sent.
package local

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/syntaqx/brexit/internal/ports/notifications"
)

type EmailAdapter struct {
	dir string
}

var _ notifications.Email = (*EmailAdapter)(nil)

func NewEmail(dir string) *EmailAdapter {
	if dir == "" {
		dir = "./outbox"
	}
	return &EmailAdapter{dir: dir}
}

func (a *EmailAdapter) Send(ctx context.Context, msg notifications.EmailMessage) (*notifications.EmailReceipt, error) {
	if err := os.MkdirAll(a.dir, 0o755); err != nil {
		return nil, err
	}
	ts := time.Now().UTC()
	id := fmt.Sprintf("lcl_%d_%s", ts.UnixNano(), safeSubject(msg.Subject))
	path := filepath.Join(a.dir, id+".json")
	envelope := map[string]any{
		"id":              id,
		"from":            msg.From,
		"to":              msg.To,
		"cc":              msg.Cc,
		"bcc":             msg.Bcc,
		"subject":         msg.Subject,
		"text":            msg.Text,
		"html":            msg.HTML,
		"reply_to":        msg.ReplyTo,
		"tags":            msg.Tags,
		"queued_at":       ts.Format(time.RFC3339Nano),
		"idempotency_key": msg.IdempotencyKey,
	}
	f, err := os.Create(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	enc := json.NewEncoder(f)
	enc.SetIndent("", "  ")
	if err := enc.Encode(envelope); err != nil {
		return nil, err
	}
	return &notifications.EmailReceipt{ProviderID: id, AcceptedAt: ts}, nil
}

func safeSubject(s string) string {
	out := make([]byte, 0, len(s))
	for i := 0; i < len(s) && i < 40; i++ {
		c := s[i]
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9':
			out = append(out, c)
		case c == ' ' || c == '-' || c == '_':
			out = append(out, '_')
		}
	}
	if len(out) == 0 {
		return "no_subject"
	}
	return string(out)
}

type SMSAdapter struct {
	dir string
}

var _ notifications.SMS = (*SMSAdapter)(nil)

func NewSMS(dir string) *SMSAdapter {
	if dir == "" {
		dir = "./outbox/sms"
	}
	return &SMSAdapter{dir: dir}
}

func (a *SMSAdapter) Send(ctx context.Context, msg notifications.SMSMessage) (*notifications.SMSReceipt, error) {
	if err := os.MkdirAll(a.dir, 0o755); err != nil {
		return nil, err
	}
	ts := time.Now().UTC()
	id := fmt.Sprintf("lcl_sms_%d", ts.UnixNano())
	path := filepath.Join(a.dir, id+".json")
	envelope := map[string]any{"id": id, "from": msg.From, "to": msg.To, "body": msg.Body, "queued_at": ts.Format(time.RFC3339Nano)}
	f, err := os.Create(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	enc := json.NewEncoder(f)
	enc.SetIndent("", "  ")
	if err := enc.Encode(envelope); err != nil {
		return nil, err
	}
	return &notifications.SMSReceipt{ProviderID: id, AcceptedAt: ts}, nil
}
