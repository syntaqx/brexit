// Package notifications owns the per-principal in-product inbox that
// backs the bell icon in both the customer app and the operator
// console. It is intentionally distinct from outbound delivery
// (ports/notifications, which models email + SMS dispatch) - the
// inbox is the historical record of every notification a principal
// has received in-product, regardless of which channels were also
// fired.
//
// Recipients are addressed by either UserID *or* OperatorID. The
// table has a CHECK constraint guaranteeing exactly one is set, and
// the Store enforces the same on the write path so callers get a
// useful error rather than a Postgres surprise.
package notifications

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/syntaqx/brexit/internal/platform/ids"
)

// Severity mirrors the design-system status palette.
type Severity string

const (
	SeverityInfo    Severity = "info"
	SeveritySuccess Severity = "success"
	SeverityWarning Severity = "warning"
	SeverityDanger  Severity = "danger"
)

// CreateRequest is the inbound shape; addressed to a user or an
// operator (never both).
type CreateRequest struct {
	UserID         ids.UserID     // mutually exclusive with OperatorID
	OperatorID     ids.OperatorID // mutually exclusive with UserID
	CustomerID     ids.CustomerID // optional but conventional for user notifications
	Category       string         // free-form (approval, card, expense, fraud, ...)
	Severity       Severity       // defaults to SeverityInfo
	Subject        string
	Body           string
	LinkHref       string // optional in-app deep link
	RelatedSubject string // optional ('approval', 'card', ...)
	RelatedID      string
	Metadata       map[string]any // marshaled to jsonb
}

// Notification is the read shape.
type Notification struct {
	ID             int64
	UserID         ids.UserID
	OperatorID     ids.OperatorID
	CustomerID     ids.CustomerID
	Category       string
	Severity       Severity
	Subject        string
	Body           string
	LinkHref       string
	RelatedSubject string
	RelatedID      string
	Metadata       map[string]any
	ReadAt         *time.Time
	CreatedAt      time.Time
}

// ListFilter narrows a read.
type ListFilter struct {
	UserID     ids.UserID
	OperatorID ids.OperatorID
	UnreadOnly bool
	Limit      int // defaults to 50, capped at 200
}

// ErrNotFound is returned by Get/MarkRead when the row doesn't exist
// (or doesn't belong to the caller).
var ErrNotFound = errors.New("notifications: not found")

// Store is the persistence boundary.
type Store struct {
	pool *pgxpool.Pool
}

// New constructs a Store. pool must be non-nil.
func New(pool *pgxpool.Pool) *Store {
	return &Store{pool: pool}
}

// Create appends a notification. Returns the assigned ID.
func (s *Store) Create(ctx context.Context, req CreateRequest) (int64, error) {
	if (req.UserID == "") == (req.OperatorID == "") {
		return 0, fmt.Errorf("notifications: exactly one of user_id or operator_id required")
	}
	if req.Subject == "" || req.Category == "" {
		return 0, fmt.Errorf("notifications: subject and category required")
	}
	severity := req.Severity
	if severity == "" {
		severity = SeverityInfo
	}
	metadata := []byte("{}")
	if len(req.Metadata) > 0 {
		b, err := json.Marshal(req.Metadata)
		if err != nil {
			return 0, fmt.Errorf("notifications: marshal metadata: %w", err)
		}
		metadata = b
	}
	var id int64
	err := s.pool.QueryRow(ctx, `
		INSERT INTO notification_inbox (
			user_id, operator_id, customer_id,
			category, severity, subject, body, link_href,
			related_subject, related_id, metadata
		) VALUES (
			NULLIF($1,''), NULLIF($2,''), NULLIF($3,''),
			$4, $5, $6, NULLIF($7,''), NULLIF($8,''),
			NULLIF($9,''), NULLIF($10,''), $11::jsonb
		) RETURNING id
	`,
		string(req.UserID), string(req.OperatorID), string(req.CustomerID),
		req.Category, string(severity), req.Subject, req.Body, req.LinkHref,
		req.RelatedSubject, req.RelatedID, metadata,
	).Scan(&id)
	if err != nil {
		return 0, fmt.Errorf("notifications: insert: %w", err)
	}
	return id, nil
}

// List returns notifications for the addressed principal, newest first.
func (s *Store) List(ctx context.Context, f ListFilter) ([]Notification, error) {
	if (f.UserID == "") == (f.OperatorID == "") {
		return nil, fmt.Errorf("notifications: exactly one of user_id or operator_id required")
	}
	limit := f.Limit
	if limit <= 0 {
		limit = 50
	}
	if limit > 200 {
		limit = 200
	}
	var (
		rows pgx.Rows
		err  error
	)
	switch {
	case f.UserID != "":
		query := `
			SELECT id, COALESCE(user_id,''), COALESCE(operator_id,''),
			       COALESCE(customer_id,''), category, severity,
			       subject, COALESCE(body,''), COALESCE(link_href,''),
			       COALESCE(related_subject,''), COALESCE(related_id,''),
			       metadata, read_at, created_at
			FROM notification_inbox
			WHERE user_id = $1
		`
		args := []any{string(f.UserID)}
		if f.UnreadOnly {
			query += ` AND read_at IS NULL`
		}
		query += ` ORDER BY created_at DESC LIMIT $2`
		args = append(args, limit)
		rows, err = s.pool.Query(ctx, query, args...)
	default:
		query := `
			SELECT id, COALESCE(user_id,''), COALESCE(operator_id,''),
			       COALESCE(customer_id,''), category, severity,
			       subject, COALESCE(body,''), COALESCE(link_href,''),
			       COALESCE(related_subject,''), COALESCE(related_id,''),
			       metadata, read_at, created_at
			FROM notification_inbox
			WHERE operator_id = $1
		`
		args := []any{string(f.OperatorID)}
		if f.UnreadOnly {
			query += ` AND read_at IS NULL`
		}
		query += ` ORDER BY created_at DESC LIMIT $2`
		args = append(args, limit)
		rows, err = s.pool.Query(ctx, query, args...)
	}
	if err != nil {
		return nil, fmt.Errorf("notifications: list: %w", err)
	}
	defer rows.Close()
	out := make([]Notification, 0, limit)
	for rows.Next() {
		var (
			n          Notification
			userID     string
			operatorID string
			customerID string
			severity   string
			metadata   []byte
			readAt     *time.Time
		)
		if err := rows.Scan(
			&n.ID, &userID, &operatorID, &customerID,
			&n.Category, &severity, &n.Subject, &n.Body, &n.LinkHref,
			&n.RelatedSubject, &n.RelatedID, &metadata, &readAt, &n.CreatedAt,
		); err != nil {
			return nil, fmt.Errorf("notifications: scan: %w", err)
		}
		n.UserID = ids.UserID(userID)
		n.OperatorID = ids.OperatorID(operatorID)
		n.CustomerID = ids.CustomerID(customerID)
		n.Severity = Severity(severity)
		n.ReadAt = readAt
		if len(metadata) > 0 {
			_ = json.Unmarshal(metadata, &n.Metadata)
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

// UnreadCount returns the number of unread rows for the addressed
// principal. Cheap (uses the partial index).
func (s *Store) UnreadCount(ctx context.Context, userID ids.UserID, operatorID ids.OperatorID) (int, error) {
	if (userID == "") == (operatorID == "") {
		return 0, fmt.Errorf("notifications: exactly one of user_id or operator_id required")
	}
	var count int
	var err error
	if userID != "" {
		err = s.pool.QueryRow(ctx, `
			SELECT count(*) FROM notification_inbox
			WHERE user_id = $1 AND read_at IS NULL
		`, string(userID)).Scan(&count)
	} else {
		err = s.pool.QueryRow(ctx, `
			SELECT count(*) FROM notification_inbox
			WHERE operator_id = $1 AND read_at IS NULL
		`, string(operatorID)).Scan(&count)
	}
	if err != nil {
		return 0, fmt.Errorf("notifications: count: %w", err)
	}
	return count, nil
}

// MarkRead flips read_at on a single row, scoped to the addressed
// principal so a user can never mutate another user's inbox.
func (s *Store) MarkRead(ctx context.Context, id int64, userID ids.UserID, operatorID ids.OperatorID) error {
	if (userID == "") == (operatorID == "") {
		return fmt.Errorf("notifications: exactly one of user_id or operator_id required")
	}
	var tag pgconn.CommandTag
	var err error
	if userID != "" {
		tag, err = s.pool.Exec(ctx, `
			UPDATE notification_inbox SET read_at = now()
			WHERE id = $1 AND user_id = $2 AND read_at IS NULL
		`, id, string(userID))
	} else {
		tag, err = s.pool.Exec(ctx, `
			UPDATE notification_inbox SET read_at = now()
			WHERE id = $1 AND operator_id = $2 AND read_at IS NULL
		`, id, string(operatorID))
	}
	if err != nil {
		return fmt.Errorf("notifications: mark read: %w", err)
	}
	if tag.RowsAffected() == 0 {
		// Either the row doesn't exist, isn't ours, or is already
		// read. Treat the first two as not-found; the third is a
		// no-op success, but distinguishing isn't worth a second
		// query for the bell icon.
		var exists bool
		var checkErr error
		if userID != "" {
			checkErr = s.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM notification_inbox WHERE id=$1 AND user_id=$2)`, id, string(userID)).Scan(&exists)
		} else {
			checkErr = s.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM notification_inbox WHERE id=$1 AND operator_id=$2)`, id, string(operatorID)).Scan(&exists)
		}
		if checkErr != nil {
			return fmt.Errorf("notifications: existence check: %w", checkErr)
		}
		if !exists {
			return ErrNotFound
		}
	}
	return nil
}

// MarkAllRead flips read_at on every unread row for the addressed
// principal. Returns the count affected.
func (s *Store) MarkAllRead(ctx context.Context, userID ids.UserID, operatorID ids.OperatorID) (int64, error) {
	if (userID == "") == (operatorID == "") {
		return 0, fmt.Errorf("notifications: exactly one of user_id or operator_id required")
	}
	var tag pgconn.CommandTag
	var err error
	if userID != "" {
		tag, err = s.pool.Exec(ctx, `
			UPDATE notification_inbox SET read_at = now()
			WHERE user_id = $1 AND read_at IS NULL
		`, string(userID))
	} else {
		tag, err = s.pool.Exec(ctx, `
			UPDATE notification_inbox SET read_at = now()
			WHERE operator_id = $1 AND read_at IS NULL
		`, string(operatorID))
	}
	if err != nil {
		return 0, fmt.Errorf("notifications: mark all read: %w", err)
	}
	return tag.RowsAffected(), nil
}
