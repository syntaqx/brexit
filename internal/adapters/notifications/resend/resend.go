// Package resend implements notifications.Email against the Resend
// API (https://resend.com/docs/api-reference). One HTTP call per send;
// idempotency is supported via Resend's `Idempotency-Key` header.
package resend

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/syntaqx/brexit/internal/ports/notifications"
)

type Adapter struct {
	apiKey string
	http   *http.Client
}

var _ notifications.Email = (*Adapter)(nil)

func New(apiKey string) *Adapter {
	return &Adapter{apiKey: apiKey, http: &http.Client{Timeout: 10 * time.Second}}
}

type resendRequest struct {
	From    string            `json:"from"`
	To      []string          `json:"to"`
	Cc      []string          `json:"cc,omitempty"`
	Bcc     []string          `json:"bcc,omitempty"`
	Subject string            `json:"subject"`
	HTML    string            `json:"html,omitempty"`
	Text    string            `json:"text,omitempty"`
	ReplyTo string            `json:"reply_to,omitempty"`
	Tags    []resendTag       `json:"tags,omitempty"`
	Headers map[string]string `json:"headers,omitempty"`
}

type resendTag struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

type resendResponse struct {
	ID string `json:"id"`
}

func (a *Adapter) Send(ctx context.Context, msg notifications.EmailMessage) (*notifications.EmailReceipt, error) {
	req := resendRequest{
		From: msg.From, To: msg.To, Cc: msg.Cc, Bcc: msg.Bcc,
		Subject: msg.Subject, HTML: msg.HTML, Text: msg.Text, ReplyTo: msg.ReplyTo,
	}
	for k, v := range msg.Tags {
		req.Tags = append(req.Tags, resendTag{Name: k, Value: v})
	}
	buf, err := json.Marshal(req)
	if err != nil {
		return nil, err
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://api.resend.com/emails", bytes.NewReader(buf))
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("Authorization", "Bearer "+a.apiKey)
	httpReq.Header.Set("Content-Type", "application/json")
	if msg.IdempotencyKey != "" {
		httpReq.Header.Set("Idempotency-Key", msg.IdempotencyKey)
	}
	resp, err := a.http.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("resend: send: %w", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 500 {
		return nil, fmt.Errorf("%w: resend http %d: %s", notifications.ErrTransient, resp.StatusCode, string(body))
	}
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("resend: http %d: %s", resp.StatusCode, string(body))
	}
	var out resendResponse
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, fmt.Errorf("resend: decode: %w", err)
	}
	return &notifications.EmailReceipt{ProviderID: out.ID, AcceptedAt: time.Now().UTC()}, nil
}
