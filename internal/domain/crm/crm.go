// Package crm holds the Sudo CRM substrate:
// company records (extended customer metadata), contacts (people
// across all customers), activities (touchpoints) and the pipeline
// stage model. None of these are customer-facing - they back the
// Sudo CRM mode at apps/sudo/.
package crm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/syntaqx/brexit/internal/platform/ids"
)

// CompanyRecord is the CRM-flavored extension of a customer.
type CompanyRecord struct {
	CustomerID       ids.CustomerID
	LifecycleStage   string
	HealthScore      *int
	HealthScoreAt    *time.Time
	NPSScore         *int
	LastQBRAt        *time.Time
	NextQBRAt        *time.Time
	ChurnRiskFactors []string
	CustomFields     map[string]any
	UpdatedAt        time.Time
}

// Contact is a person attached (optionally) to a customer.
type Contact struct {
	ID              ids.ContactID
	CustomerID      ids.CustomerID
	Email           string
	FirstName       string
	LastName        string
	Title           string
	Phone           string
	IsPrimary       bool
	IsDecisionMaker bool
	Source          string
	OwnerID         ids.OperatorID
	CustomFields    map[string]any
	CreatedAt       time.Time
	UpdatedAt       time.Time
}

// Activity is one touchpoint logged by an operator.
type Activity struct {
	ID          ids.ActivityID
	CustomerID  ids.CustomerID
	ContactID   ids.ContactID
	OperatorID  ids.OperatorID
	Type        string
	Direction   string
	Subject     string
	Body        string
	Outcome     string
	ScheduledAt *time.Time
	CompletedAt *time.Time
	Metadata    map[string]any
	CreatedAt   time.Time
}

// PipelineStage is a stage in the sales pipeline.
type PipelineStage struct {
	ID       string
	Name     string
	Category string
	Position int
	IsWon    bool
	IsLost   bool
}

// PipelineTransition records a customer moving between stages.
type PipelineTransition struct {
	ID          ids.PipelineTransitionID
	CustomerID  ids.CustomerID
	FromStageID string
	ToStageID   string
	OperatorID  ids.OperatorID
	Reason      string
	OccurredAt  time.Time
}

// Store wraps the CRM tables.
type Store struct{ pool *pgxpool.Pool }

// NewStore constructs a Store.
func NewStore(pool *pgxpool.Pool) *Store { return &Store{pool: pool} }

// ErrNotFound is returned for missing lookups.
var ErrNotFound = errors.New("crm: not found")

// ----------------------------------------------------------------------
// CompanyRecord
// ----------------------------------------------------------------------

// UpsertCompany creates or updates the company record for a customer.
func (s *Store) UpsertCompany(ctx context.Context, c CompanyRecord) error {
	if c.LifecycleStage == "" {
		c.LifecycleStage = "prospect"
	}
	custom, _ := json.Marshal(c.CustomFields)
	if len(custom) == 0 {
		custom = []byte("{}")
	}
	factors := c.ChurnRiskFactors
	if factors == nil {
		factors = []string{}
	}
	_, err := s.pool.Exec(ctx, `
		INSERT INTO company_records (customer_id, lifecycle_stage, health_score,
		    health_score_at, nps_score, last_qbr_at, next_qbr_at,
		    churn_risk_factors, custom_fields, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, now())
		ON CONFLICT (customer_id) DO UPDATE SET
		    lifecycle_stage = EXCLUDED.lifecycle_stage,
		    health_score = EXCLUDED.health_score,
		    health_score_at = EXCLUDED.health_score_at,
		    nps_score = EXCLUDED.nps_score,
		    last_qbr_at = EXCLUDED.last_qbr_at,
		    next_qbr_at = EXCLUDED.next_qbr_at,
		    churn_risk_factors = EXCLUDED.churn_risk_factors,
		    custom_fields = EXCLUDED.custom_fields,
		    updated_at = now()
	`, string(c.CustomerID), c.LifecycleStage, c.HealthScore, c.HealthScoreAt,
		c.NPSScore, c.LastQBRAt, c.NextQBRAt, factors, custom)
	if err != nil {
		return fmt.Errorf("crm: upsert company: %w", err)
	}
	return nil
}

// GetCompany returns the company record for a customer.
func (s *Store) GetCompany(ctx context.Context, id ids.CustomerID) (*CompanyRecord, error) {
	c := &CompanyRecord{CustomerID: id}
	var custom []byte
	err := s.pool.QueryRow(ctx, `
		SELECT lifecycle_stage, health_score, health_score_at, nps_score,
		       last_qbr_at, next_qbr_at, churn_risk_factors, custom_fields, updated_at
		FROM company_records WHERE customer_id = $1
	`, string(id)).Scan(
		&c.LifecycleStage, &c.HealthScore, &c.HealthScoreAt, &c.NPSScore,
		&c.LastQBRAt, &c.NextQBRAt, &c.ChurnRiskFactors, &custom, &c.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("crm: get company: %w", err)
	}
	if len(custom) > 0 {
		_ = json.Unmarshal(custom, &c.CustomFields)
	}
	return c, nil
}

// ----------------------------------------------------------------------
// Contact
// ----------------------------------------------------------------------

// CreateContact inserts a new contact.
func (s *Store) CreateContact(ctx context.Context, c Contact) (*Contact, error) {
	if c.Email == "" {
		return nil, errors.New("crm: contact email required")
	}
	c.ID = ids.NewContactID()
	custom, _ := json.Marshal(c.CustomFields)
	if len(custom) == 0 {
		custom = []byte("{}")
	}
	err := s.pool.QueryRow(ctx, `
		INSERT INTO contacts (id, customer_id, email, first_name, last_name, title, phone,
		    is_primary, is_decision_maker, source, owner_id, custom_fields)
		VALUES ($1, NULLIF($2,''), $3, NULLIF($4,''), NULLIF($5,''), NULLIF($6,''),
		        NULLIF($7,''), $8, $9, NULLIF($10,''), NULLIF($11,''), $12)
		RETURNING created_at, updated_at
	`, string(c.ID), string(c.CustomerID), c.Email, c.FirstName, c.LastName, c.Title, c.Phone,
		c.IsPrimary, c.IsDecisionMaker, c.Source, string(c.OwnerID), custom,
	).Scan(&c.CreatedAt, &c.UpdatedAt)
	if err != nil {
		return nil, fmt.Errorf("crm: insert contact: %w", err)
	}
	return &c, nil
}

// ListContacts returns contacts for a customer (or all when empty).
func (s *Store) ListContacts(ctx context.Context, customer ids.CustomerID, limit int) ([]Contact, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	args := []any{limit}
	q := `SELECT id, COALESCE(customer_id,''), email, COALESCE(first_name,''),
	             COALESCE(last_name,''), COALESCE(title,''), COALESCE(phone,''),
	             is_primary, is_decision_maker, COALESCE(source,''),
	             COALESCE(owner_id,''), custom_fields, created_at, updated_at
	      FROM contacts`
	if customer != "" {
		q += ` WHERE customer_id = $2`
		args = append(args, string(customer))
	}
	q += ` ORDER BY created_at DESC LIMIT $1`
	rows, err := s.pool.Query(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("crm: list contacts: %w", err)
	}
	defer rows.Close()
	var out []Contact
	for rows.Next() {
		var c Contact
		var owner string
		var custom []byte
		if err := rows.Scan(&c.ID, &c.CustomerID, &c.Email, &c.FirstName, &c.LastName,
			&c.Title, &c.Phone, &c.IsPrimary, &c.IsDecisionMaker, &c.Source,
			&owner, &custom, &c.CreatedAt, &c.UpdatedAt); err != nil {
			return nil, fmt.Errorf("crm: scan contact: %w", err)
		}
		c.OwnerID = ids.OperatorID(owner)
		if len(custom) > 0 {
			_ = json.Unmarshal(custom, &c.CustomFields)
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// ----------------------------------------------------------------------
// Activity
// ----------------------------------------------------------------------

// LogActivity inserts a new activity.
func (s *Store) LogActivity(ctx context.Context, a Activity) (*Activity, error) {
	if a.OperatorID == "" || a.Type == "" {
		return nil, errors.New("crm: operator and type required")
	}
	a.ID = ids.NewActivityID()
	meta, _ := json.Marshal(a.Metadata)
	if len(meta) == 0 {
		meta = []byte("{}")
	}
	err := s.pool.QueryRow(ctx, `
		INSERT INTO activities (id, customer_id, contact_id, operator_id, type,
		    direction, subject, body, outcome, scheduled_at, completed_at, metadata)
		VALUES ($1, NULLIF($2,''), NULLIF($3,''), $4, $5,
		        NULLIF($6,''), NULLIF($7,''), NULLIF($8,''), NULLIF($9,''),
		        $10, $11, $12)
		RETURNING created_at
	`, string(a.ID), string(a.CustomerID), string(a.ContactID), string(a.OperatorID),
		a.Type, a.Direction, a.Subject, a.Body, a.Outcome,
		a.ScheduledAt, a.CompletedAt, meta,
	).Scan(&a.CreatedAt)
	if err != nil {
		return nil, fmt.Errorf("crm: insert activity: %w", err)
	}
	return &a, nil
}

// ListActivities returns activities for a customer (or all) newest-first.
func (s *Store) ListActivities(ctx context.Context, customer ids.CustomerID, limit int) ([]Activity, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	args := []any{limit}
	q := `SELECT id, COALESCE(customer_id,''), COALESCE(contact_id,''), operator_id,
	             type, COALESCE(direction,''), COALESCE(subject,''),
	             COALESCE(body,''), COALESCE(outcome,''),
	             scheduled_at, completed_at, metadata, created_at
	      FROM activities`
	if customer != "" {
		q += ` WHERE customer_id = $2`
		args = append(args, string(customer))
	}
	q += ` ORDER BY created_at DESC LIMIT $1`
	rows, err := s.pool.Query(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("crm: list activities: %w", err)
	}
	defer rows.Close()
	var out []Activity
	for rows.Next() {
		var a Activity
		var meta []byte
		if err := rows.Scan(&a.ID, &a.CustomerID, &a.ContactID, &a.OperatorID,
			&a.Type, &a.Direction, &a.Subject, &a.Body, &a.Outcome,
			&a.ScheduledAt, &a.CompletedAt, &meta, &a.CreatedAt); err != nil {
			return nil, fmt.Errorf("crm: scan activity: %w", err)
		}
		if len(meta) > 0 {
			_ = json.Unmarshal(meta, &a.Metadata)
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// ----------------------------------------------------------------------
// Pipeline
// ----------------------------------------------------------------------

// ListStages returns all pipeline stages in position order.
func (s *Store) ListStages(ctx context.Context) ([]PipelineStage, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, name, category, position, is_won, is_lost
		FROM pipeline_stages ORDER BY position
	`)
	if err != nil {
		return nil, fmt.Errorf("crm: list stages: %w", err)
	}
	defer rows.Close()
	var out []PipelineStage
	for rows.Next() {
		var s PipelineStage
		if err := rows.Scan(&s.ID, &s.Name, &s.Category, &s.Position, &s.IsWon, &s.IsLost); err != nil {
			return nil, fmt.Errorf("crm: scan stage: %w", err)
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// MoveStage records a pipeline transition and updates the customer's
// lifecycle_stage column to match.
func (s *Store) MoveStage(ctx context.Context, t PipelineTransition) (*PipelineTransition, error) {
	if t.CustomerID == "" || t.ToStageID == "" {
		return nil, errors.New("crm: customer and to_stage required")
	}
	t.ID = ids.NewPipelineTransitionID()
	if t.OccurredAt.IsZero() {
		t.OccurredAt = time.Now().UTC()
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("crm: begin: %w", err)
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `
		INSERT INTO pipeline_transitions (id, customer_id, from_stage_id, to_stage_id,
		    operator_id, reason, occurred_at)
		VALUES ($1, $2, NULLIF($3,''), $4, NULLIF($5,''), NULLIF($6,''), $7)
	`, string(t.ID), string(t.CustomerID), t.FromStageID, t.ToStageID,
		string(t.OperatorID), t.Reason, t.OccurredAt); err != nil {
		return nil, fmt.Errorf("crm: insert transition: %w", err)
	}
	if _, err := tx.Exec(ctx, `
		UPDATE customers SET lifecycle_stage = (
			SELECT name FROM pipeline_stages WHERE id = $2
		) WHERE id = $1
	`, string(t.CustomerID), t.ToStageID); err != nil {
		return nil, fmt.Errorf("crm: update lifecycle: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("crm: commit: %w", err)
	}
	return &t, nil
}
