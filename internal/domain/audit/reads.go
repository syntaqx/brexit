package audit

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/syntaqx/brexit/internal/platform/ids"
)

// RecordedEvent is the read shape returned by List / Get. Distinct
// from Event so the write API stays opinionated about required
// fields while the read API can render whatever's actually in the
// row.
type RecordedEvent struct {
	ID            int64
	ActorType     ActorType
	ActorID       string
	CustomerID    ids.CustomerID
	LegalEntityID ids.LegalEntityID
	SubjectType   string
	SubjectID     string
	EventType     string
	RequestID     string
	Payload       json.RawMessage
	CreatedAt     time.Time
}

// ListFilter narrows a List call. Zero values are ignored.
type ListFilter struct {
	CustomerID    ids.CustomerID
	LegalEntityID ids.LegalEntityID
	SubjectType   string
	SubjectID     string
	ActorType     ActorType
	EventType     string
	Since         time.Time
	Until         time.Time
	Limit         int
}

// List returns matching events newest-first. Operator-only by
// convention; this package does not enforce auth.
func (s *Store) List(ctx context.Context, f ListFilter) ([]RecordedEvent, error) {
	args := make([]any, 0, 8)
	where := ""
	add := func(col string, val any) {
		args = append(args, val)
		c := fmt.Sprintf("%s = $%d", col, len(args))
		if where == "" {
			where = " WHERE " + c
		} else {
			where += " AND " + c
		}
	}
	if f.CustomerID != "" {
		add("customer_id", string(f.CustomerID))
	}
	if f.LegalEntityID != "" {
		add("legal_entity_id", string(f.LegalEntityID))
	}
	if f.SubjectType != "" {
		add("subject_type", f.SubjectType)
	}
	if f.SubjectID != "" {
		add("subject_id", f.SubjectID)
	}
	if f.ActorType != "" {
		add("actor_type", string(f.ActorType))
	}
	if f.EventType != "" {
		add("event_type", f.EventType)
	}
	if !f.Since.IsZero() {
		args = append(args, f.Since)
		c := fmt.Sprintf("created_at >= $%d", len(args))
		if where == "" {
			where = " WHERE " + c
		} else {
			where += " AND " + c
		}
	}
	if !f.Until.IsZero() {
		args = append(args, f.Until)
		c := fmt.Sprintf("created_at <= $%d", len(args))
		if where == "" {
			where = " WHERE " + c
		} else {
			where += " AND " + c
		}
	}
	limit := f.Limit
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	args = append(args, limit)
	q := `
		SELECT id, actor_type, COALESCE(actor_id,''), COALESCE(customer_id,''),
		       COALESCE(legal_entity_id,''), subject_type, subject_id,
		       event_type, COALESCE(request_id,''), payload, created_at
		FROM audit_events` + where + fmt.Sprintf(`
		ORDER BY created_at DESC LIMIT $%d`, len(args))
	rows, err := s.pool.Query(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("audit: list: %w", err)
	}
	defer rows.Close()
	out := make([]RecordedEvent, 0, limit)
	for rows.Next() {
		var ev RecordedEvent
		var custID, entID string
		if err := rows.Scan(&ev.ID, &ev.ActorType, &ev.ActorID,
			&custID, &entID, &ev.SubjectType, &ev.SubjectID,
			&ev.EventType, &ev.RequestID, &ev.Payload, &ev.CreatedAt); err != nil {
			return nil, fmt.Errorf("audit: scan: %w", err)
		}
		ev.CustomerID = ids.CustomerID(custID)
		ev.LegalEntityID = ids.LegalEntityID(entID)
		out = append(out, ev)
	}
	return out, rows.Err()
}

// Get returns a single event by id.
func (s *Store) Get(ctx context.Context, id int64) (*RecordedEvent, error) {
	ev := &RecordedEvent{ID: id}
	var custID, entID string
	err := s.pool.QueryRow(ctx, `
		SELECT actor_type, COALESCE(actor_id,''), COALESCE(customer_id,''),
		       COALESCE(legal_entity_id,''), subject_type, subject_id,
		       event_type, COALESCE(request_id,''), payload, created_at
		FROM audit_events WHERE id = $1
	`, id).Scan(&ev.ActorType, &ev.ActorID, &custID, &entID,
		&ev.SubjectType, &ev.SubjectID, &ev.EventType, &ev.RequestID,
		&ev.Payload, &ev.CreatedAt)
	if err == pgx.ErrNoRows {
		return nil, fmt.Errorf("audit: not found")
	}
	if err != nil {
		return nil, fmt.Errorf("audit: get: %w", err)
	}
	ev.CustomerID = ids.CustomerID(custID)
	ev.LegalEntityID = ids.LegalEntityID(entID)
	return ev, nil
}
