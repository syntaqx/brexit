package httpapi

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	notifyinbox "github.com/syntaqx/brexit/internal/domain/notifications"
	"github.com/syntaqx/brexit/internal/ports/notifications"
)

// Two related but distinct surfaces live in this file:
//
//   1. Outbound dispatch (/v1/notifications/email|sms) - fires through
//      the configured adapter (local, Resend, ...). These don't
//      persist anything in the inbox; the dispatcher decides if a
//      parallel inbox row should land.
//
//   2. Per-principal inbox (/v1/notifications) - the bell icon. Backed
//      by domain/notifications.Store. Both customer users and
//      operators read from the same surface; the addressed principal
//      is derived from the bearer token.

// ---- outbound DTOs ----

type sendEmailInput struct {
	Body struct {
		From           string            `json:"from,omitempty"`
		To             []string          `json:"to" minItems:"1"`
		Cc             []string          `json:"cc,omitempty"`
		Bcc            []string          `json:"bcc,omitempty"`
		Subject        string            `json:"subject"`
		HTML           string            `json:"html,omitempty"`
		Text           string            `json:"text,omitempty"`
		ReplyTo        string            `json:"reply_to,omitempty"`
		Tags           map[string]string `json:"tags,omitempty"`
		IdempotencyKey string            `json:"idempotency_key,omitempty"`
	}
}

type emailReceiptOutput struct {
	Body struct {
		ProviderID string    `json:"provider_id"`
		AcceptedAt time.Time `json:"accepted_at"`
	}
}

type sendSMSInput struct {
	Body struct {
		From string `json:"from,omitempty"`
		To   string `json:"to"`
		Body string `json:"body"`
	}
}

type smsReceiptOutput struct {
	Body struct {
		ProviderID string    `json:"provider_id"`
		AcceptedAt time.Time `json:"accepted_at"`
	}
}

// ---- inbox DTOs ----

type notificationDTO struct {
	ID             int64          `json:"id"`
	Category       string         `json:"category"`
	Severity       string         `json:"severity"`
	Subject        string         `json:"subject"`
	Body           string         `json:"body,omitempty"`
	LinkHref       string         `json:"link_href,omitempty"`
	RelatedSubject string         `json:"related_subject,omitempty"`
	RelatedID      string         `json:"related_id,omitempty"`
	Metadata       map[string]any `json:"metadata,omitempty"`
	ReadAt         *time.Time     `json:"read_at,omitempty"`
	CreatedAt      time.Time      `json:"created_at"`
}

func toInboxDTO(n notifyinbox.Notification) notificationDTO {
	return notificationDTO{
		ID: n.ID, Category: n.Category, Severity: string(n.Severity),
		Subject: n.Subject, Body: n.Body, LinkHref: n.LinkHref,
		RelatedSubject: n.RelatedSubject, RelatedID: n.RelatedID,
		Metadata: n.Metadata, ReadAt: n.ReadAt, CreatedAt: n.CreatedAt,
	}
}

type listNotificationsInput struct {
	UnreadOnly bool `query:"unread_only"`
	Limit      int  `query:"limit" minimum:"1" maximum:"200"`
}

type listNotificationsOutput struct {
	Body struct {
		Notifications []notificationDTO `json:"notifications"`
		UnreadCount   int               `json:"unread_count"`
	}
}

type markNotificationReadInput struct {
	ID int64 `path:"id"`
}

type markAllNotificationsReadOutput struct {
	Body struct {
		MarkedRead int64 `json:"marked_read"`
	}
}

func registerNotifications(api huma.API, d Deps) {
	// ---- outbound ----

	huma.Register(api, huma.Operation{
		OperationID: "sendEmail",
		Method:      http.MethodPost,
		Path:        "/v1/notifications/email",
		Summary:     "Send a transactional email",
		Tags:        []string{"notifications"},
	}, func(ctx context.Context, in *sendEmailInput) (*emailReceiptOutput, error) {
		sender := d.Router.EmailSender(ctx, nil)
		rec, err := sender.Send(ctx, notifications.EmailMessage{
			From: in.Body.From, To: in.Body.To, Cc: in.Body.Cc, Bcc: in.Body.Bcc,
			Subject: in.Body.Subject, HTML: in.Body.HTML, Text: in.Body.Text,
			ReplyTo: in.Body.ReplyTo, Tags: in.Body.Tags,
			IdempotencyKey: in.Body.IdempotencyKey,
		})
		if err != nil {
			return nil, huma.Error502BadGateway("send email: " + err.Error())
		}
		out := &emailReceiptOutput{}
		out.Body.ProviderID = rec.ProviderID
		out.Body.AcceptedAt = rec.AcceptedAt
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "sendSMS",
		Method:      http.MethodPost,
		Path:        "/v1/notifications/sms",
		Summary:     "Send a transactional SMS",
		Tags:        []string{"notifications"},
	}, func(ctx context.Context, in *sendSMSInput) (*smsReceiptOutput, error) {
		sender := d.Router.SMSSender(ctx, nil)
		rec, err := sender.Send(ctx, notifications.SMSMessage{
			From: in.Body.From, To: in.Body.To, Body: in.Body.Body,
		})
		if err != nil {
			return nil, huma.Error502BadGateway("send sms: " + err.Error())
		}
		out := &smsReceiptOutput{}
		out.Body.ProviderID = rec.ProviderID
		out.Body.AcceptedAt = rec.AcceptedAt
		return out, nil
	})

	// ---- inbox ----

	huma.Register(api, huma.Operation{
		OperationID: "listMyNotifications",
		Method:      http.MethodGet,
		Path:        "/v1/notifications",
		Summary:     "List the caller's in-product notifications",
		Description: "Returns up to `limit` notifications (newest first) plus the current unread count.",
		Tags:        []string{"notifications"},
	}, func(ctx context.Context, in *listNotificationsInput) (*listNotificationsOutput, error) {
		if d.Inbox == nil {
			return nil, huma.Error503ServiceUnavailable("inbox not configured")
		}
		p, err := requirePrincipal(ctx)
		if err != nil {
			return nil, err
		}
		filter := notifyinbox.ListFilter{
			UserID:     p.UserID,
			OperatorID: p.OperatorID,
			UnreadOnly: in.UnreadOnly,
			Limit:      in.Limit,
		}
		rows, err := d.Inbox.List(ctx, filter)
		if err != nil {
			return nil, huma.Error500InternalServerError(err.Error())
		}
		count, err := d.Inbox.UnreadCount(ctx, p.UserID, p.OperatorID)
		if err != nil {
			return nil, huma.Error500InternalServerError(err.Error())
		}
		out := &listNotificationsOutput{}
		out.Body.Notifications = make([]notificationDTO, 0, len(rows))
		for _, n := range rows {
			out.Body.Notifications = append(out.Body.Notifications, toInboxDTO(n))
		}
		out.Body.UnreadCount = count
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID:   "markNotificationRead",
		Method:        http.MethodPost,
		Path:          "/v1/notifications/{id}/read",
		Summary:       "Mark a single notification read",
		Tags:          []string{"notifications"},
		DefaultStatus: http.StatusNoContent,
	}, func(ctx context.Context, in *markNotificationReadInput) (*struct{}, error) {
		if d.Inbox == nil {
			return nil, huma.Error503ServiceUnavailable("inbox not configured")
		}
		p, err := requirePrincipal(ctx)
		if err != nil {
			return nil, err
		}
		if err := d.Inbox.MarkRead(ctx, in.ID, p.UserID, p.OperatorID); err != nil {
			if errors.Is(err, notifyinbox.ErrNotFound) {
				return nil, huma.Error404NotFound("notification not found")
			}
			return nil, huma.Error500InternalServerError(err.Error())
		}
		return nil, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "markAllNotificationsRead",
		Method:      http.MethodPost,
		Path:        "/v1/notifications/read-all",
		Summary:     "Mark every unread notification read",
		Tags:        []string{"notifications"},
	}, func(ctx context.Context, _ *struct{}) (*markAllNotificationsReadOutput, error) {
		if d.Inbox == nil {
			return nil, huma.Error503ServiceUnavailable("inbox not configured")
		}
		p, err := requirePrincipal(ctx)
		if err != nil {
			return nil, err
		}
		n, err := d.Inbox.MarkAllRead(ctx, p.UserID, p.OperatorID)
		if err != nil {
			return nil, huma.Error500InternalServerError(err.Error())
		}
		out := &markAllNotificationsReadOutput{}
		out.Body.MarkedRead = n
		return out, nil
	})
}
