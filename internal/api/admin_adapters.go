package httpapi

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/jackc/pgx/v5"

	"github.com/syntaqx/brexit/internal/domain/audit"
	"github.com/syntaqx/brexit/internal/platform/ids"
)

// ---- adapter override admin ----
//
// Operator-only endpoints behind /v1/admin/customers/{id}/adapters that
// read / mutate customer_adapter_config. The router consults this
// table on every capability resolve so changes take effect immediately
// across the cluster. Every write lands in audit_events for forensics.

type adapterConfigDTO struct {
	CustomerID    string    `json:"customer_id"`
	Capability    string    `json:"capability"`
	AdapterID     string    `json:"adapter_id"`
	Reason        string    `json:"reason,omitempty"`
	SetByOperator string    `json:"set_by_operator,omitempty"`
	SetAt         time.Time `json:"set_at"`
}

type listAdapterConfigInput struct {
	ID string `path:"id" doc:"Customer ID."`
}

type listAdapterConfigOutput struct {
	Body struct {
		Adapters []adapterConfigDTO `json:"adapters"`
	}
}

type setAdapterConfigInput struct {
	ID         string `path:"id" doc:"Customer ID."`
	Capability string `path:"capability" doc:"Capability key (e.g. 'cards', 'banking')."`
	Body       struct {
		AdapterID string `json:"adapter_id" minLength:"1"`
		Reason    string `json:"reason,omitempty"`
	}
}

type adapterConfigOutput struct {
	Body struct {
		Adapter adapterConfigDTO `json:"adapter"`
	}
}

type deleteAdapterConfigInput struct {
	ID         string `path:"id"`
	Capability string `path:"capability"`
}

type deleteAdapterConfigOutput struct {
	Body struct {
		Deleted bool `json:"deleted"`
	}
}

func registerAdapterAdmin(api huma.API, d Deps) {
	auditStore := d.AuditStore

	huma.Register(api, huma.Operation{
		OperationID: "listCustomerAdapters",
		Method:      http.MethodGet,
		Path:        "/v1/admin/customers/{id}/adapters",
		Summary:     "List per-customer adapter overrides",
		Tags:        []string{"admin"},
	}, func(ctx context.Context, in *listAdapterConfigInput) (*listAdapterConfigOutput, error) {
		if _, err := requireOperator(ctx, ""); err != nil {
			return nil, err
		}
		if d.DB == nil {
			return nil, huma.Error503ServiceUnavailable("db not configured")
		}
		rows, err := d.DB.Query(ctx, `
			SELECT customer_id, capability, adapter_id, COALESCE(reason,''),
			       COALESCE(set_by_operator,''), set_at
			FROM customer_adapter_config WHERE customer_id = $1
			ORDER BY capability
		`, in.ID)
		if err != nil {
			return nil, huma.Error500InternalServerError(err.Error())
		}
		defer rows.Close()
		out := &listAdapterConfigOutput{}
		out.Body.Adapters = []adapterConfigDTO{}
		for rows.Next() {
			var a adapterConfigDTO
			if err := rows.Scan(&a.CustomerID, &a.Capability, &a.AdapterID,
				&a.Reason, &a.SetByOperator, &a.SetAt); err != nil {
				return nil, huma.Error500InternalServerError(err.Error())
			}
			out.Body.Adapters = append(out.Body.Adapters, a)
		}
		return out, rows.Err()
	})

	huma.Register(api, huma.Operation{
		OperationID:   "setCustomerAdapter",
		Method:        http.MethodPut,
		Path:          "/v1/admin/customers/{id}/adapters/{capability}",
		Summary:       "Set a per-customer adapter override",
		Tags:          []string{"admin"},
		DefaultStatus: http.StatusOK,
	}, func(ctx context.Context, in *setAdapterConfigInput) (*adapterConfigOutput, error) {
		p, err := requireOperator(ctx, "admin")
		if err != nil {
			return nil, err
		}
		if d.DB == nil {
			return nil, huma.Error503ServiceUnavailable("db not configured")
		}
		var a adapterConfigDTO
		err = d.DB.QueryRow(ctx, `
			INSERT INTO customer_adapter_config
			    (customer_id, capability, adapter_id, reason, set_by_operator, set_at)
			VALUES ($1, $2, $3, NULLIF($4,''), $5, now())
			ON CONFLICT (customer_id, capability) DO UPDATE SET
			    adapter_id = EXCLUDED.adapter_id,
			    reason = EXCLUDED.reason,
			    set_by_operator = EXCLUDED.set_by_operator,
			    set_at = now()
			RETURNING customer_id, capability, adapter_id, COALESCE(reason,''),
			          COALESCE(set_by_operator,''), set_at
		`, in.ID, in.Capability, in.Body.AdapterID, in.Body.Reason, string(p.OperatorID),
		).Scan(&a.CustomerID, &a.Capability, &a.AdapterID, &a.Reason,
			&a.SetByOperator, &a.SetAt)
		if err != nil {
			return nil, huma.Error500InternalServerError(err.Error())
		}
		if auditStore != nil {
			_, _ = auditStore.Write(ctx, audit.Event{
				ActorType:   audit.ActorOperator,
				ActorID:     string(p.OperatorID),
				CustomerID:  ids.CustomerID(in.ID),
				SubjectType: "adapter_config",
				SubjectID:   in.Capability,
				EventType:   "adapter.override.set",
				Payload: map[string]any{
					"capability": in.Capability,
					"adapter_id": in.Body.AdapterID,
					"reason":     in.Body.Reason,
				},
			})
		}
		out := &adapterConfigOutput{}
		out.Body.Adapter = a
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "deleteCustomerAdapter",
		Method:      http.MethodDelete,
		Path:        "/v1/admin/customers/{id}/adapters/{capability}",
		Summary:     "Clear a per-customer adapter override",
		Tags:        []string{"admin"},
	}, func(ctx context.Context, in *deleteAdapterConfigInput) (*deleteAdapterConfigOutput, error) {
		p, err := requireOperator(ctx, "admin")
		if err != nil {
			return nil, err
		}
		if d.DB == nil {
			return nil, huma.Error503ServiceUnavailable("db not configured")
		}
		tag, err := d.DB.Exec(ctx, `
			DELETE FROM customer_adapter_config WHERE customer_id = $1 AND capability = $2
		`, in.ID, in.Capability)
		if err != nil {
			return nil, huma.Error500InternalServerError(err.Error())
		}
		deleted := tag.RowsAffected() > 0
		if deleted && auditStore != nil {
			_, _ = auditStore.Write(ctx, audit.Event{
				ActorType:   audit.ActorOperator,
				ActorID:     string(p.OperatorID),
				CustomerID:  ids.CustomerID(in.ID),
				SubjectType: "adapter_config",
				SubjectID:   in.Capability,
				EventType:   "adapter.override.cleared",
			})
		}
		out := &deleteAdapterConfigOutput{}
		out.Body.Deleted = deleted
		return out, nil
	})
}

// ---- operators CRUD ----
//
// Sudo's /operators surface. The operators table is the source of
// truth for who can sign in to sudo.brexit.dev. The initial operator
// row is provisioned by hand or by the bootstrap seed; thereafter
// operators promote each other via these endpoints.

type operatorDTO struct {
	ID        string    `json:"id"`
	Email     string    `json:"email"`
	Name      string    `json:"name"`
	Roles     []string  `json:"roles"`
	Active    bool      `json:"active"`
	CreatedAt time.Time `json:"created_at"`
}

type listOperatorsOutput struct {
	Body struct {
		Operators []operatorDTO `json:"operators"`
	}
}

type getOperatorInput struct {
	ID string `path:"id"`
}

type operatorOutput struct {
	Body struct {
		Operator operatorDTO `json:"operator"`
	}
}

type createOperatorInput struct {
	Body struct {
		Email string   `json:"email" minLength:"3"`
		Name  string   `json:"name" minLength:"1"`
		Roles []string `json:"roles,omitempty"`
	}
}

type updateOperatorInput struct {
	ID   string `path:"id"`
	Body struct {
		Name   *string  `json:"name,omitempty"`
		Roles  []string `json:"roles,omitempty"`
		Active *bool    `json:"active,omitempty"`
	}
}

func registerOperators(api huma.API, d Deps) {
	huma.Register(api, huma.Operation{
		OperationID: "listOperators",
		Method:      http.MethodGet,
		Path:        "/v1/operators",
		Summary:     "List operators",
		Tags:        []string{"operators"},
	}, func(ctx context.Context, _ *struct{}) (*listOperatorsOutput, error) {
		if _, err := requireOperator(ctx, ""); err != nil {
			return nil, err
		}
		if d.DB == nil {
			return nil, huma.Error503ServiceUnavailable("db not configured")
		}
		rows, err := d.DB.Query(ctx, `
			SELECT id, email, name, roles, active, created_at
			FROM operators ORDER BY created_at
		`)
		if err != nil {
			return nil, huma.Error500InternalServerError(err.Error())
		}
		defer rows.Close()
		out := &listOperatorsOutput{}
		out.Body.Operators = []operatorDTO{}
		for rows.Next() {
			var o operatorDTO
			if err := rows.Scan(&o.ID, &o.Email, &o.Name, &o.Roles, &o.Active, &o.CreatedAt); err != nil {
				return nil, huma.Error500InternalServerError(err.Error())
			}
			out.Body.Operators = append(out.Body.Operators, o)
		}
		return out, rows.Err()
	})

	huma.Register(api, huma.Operation{
		OperationID: "getOperator",
		Method:      http.MethodGet,
		Path:        "/v1/operators/{id}",
		Summary:     "Get operator",
		Tags:        []string{"operators"},
	}, func(ctx context.Context, in *getOperatorInput) (*operatorOutput, error) {
		if _, err := requireOperator(ctx, ""); err != nil {
			return nil, err
		}
		o, err := loadOperator(ctx, d, in.ID)
		if err != nil {
			return nil, err
		}
		out := &operatorOutput{}
		out.Body.Operator = *o
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID:   "createOperator",
		Method:        http.MethodPost,
		Path:          "/v1/operators",
		Summary:       "Provision a new operator",
		Tags:          []string{"operators"},
		DefaultStatus: http.StatusCreated,
	}, func(ctx context.Context, in *createOperatorInput) (*operatorOutput, error) {
		p, err := requireOperator(ctx, "admin")
		if err != nil {
			return nil, err
		}
		roles := in.Body.Roles
		if len(roles) == 0 {
			roles = []string{"viewer"}
		}
		o := operatorDTO{
			ID:    string(ids.NewOperatorID()),
			Email: in.Body.Email,
			Name:  in.Body.Name,
			Roles: roles,
		}
		err = d.DB.QueryRow(ctx, `
			INSERT INTO operators (id, email, name, roles, active)
			VALUES ($1, $2, $3, $4, true)
			RETURNING active, created_at
		`, o.ID, o.Email, o.Name, o.Roles).Scan(&o.Active, &o.CreatedAt)
		if err != nil {
			return nil, huma.Error500InternalServerError(err.Error())
		}
		if d.AuditStore != nil {
			_, _ = d.AuditStore.Write(ctx, audit.Event{
				ActorType:   audit.ActorOperator,
				ActorID:     string(p.OperatorID),
				SubjectType: "operator",
				SubjectID:   o.ID,
				EventType:   "operator.created",
				Payload:     map[string]any{"email": o.Email, "roles": o.Roles},
			})
		}
		out := &operatorOutput{}
		out.Body.Operator = o
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "updateOperator",
		Method:      http.MethodPatch,
		Path:        "/v1/operators/{id}",
		Summary:     "Update operator name/roles/active",
		Tags:        []string{"operators"},
	}, func(ctx context.Context, in *updateOperatorInput) (*operatorOutput, error) {
		p, err := requireOperator(ctx, "admin")
		if err != nil {
			return nil, err
		}
		existing, err := loadOperator(ctx, d, in.ID)
		if err != nil {
			return nil, err
		}
		name := existing.Name
		roles := existing.Roles
		active := existing.Active
		if in.Body.Name != nil {
			name = *in.Body.Name
		}
		if in.Body.Roles != nil {
			roles = in.Body.Roles
		}
		if in.Body.Active != nil {
			active = *in.Body.Active
		}
		_, err = d.DB.Exec(ctx, `
			UPDATE operators SET name = $2, roles = $3, active = $4 WHERE id = $1
		`, in.ID, name, roles, active)
		if err != nil {
			return nil, huma.Error500InternalServerError(err.Error())
		}
		if d.AuditStore != nil {
			_, _ = d.AuditStore.Write(ctx, audit.Event{
				ActorType:   audit.ActorOperator,
				ActorID:     string(p.OperatorID),
				SubjectType: "operator",
				SubjectID:   in.ID,
				EventType:   "operator.updated",
				Payload:     map[string]any{"name": name, "roles": roles, "active": active},
			})
		}
		out := &operatorOutput{}
		out.Body.Operator = operatorDTO{
			ID: in.ID, Email: existing.Email, Name: name, Roles: roles,
			Active: active, CreatedAt: existing.CreatedAt,
		}
		return out, nil
	})
}

func loadOperator(ctx context.Context, d Deps, id string) (*operatorDTO, error) {
	if d.DB == nil {
		return nil, huma.Error503ServiceUnavailable("db not configured")
	}
	o := &operatorDTO{ID: id}
	err := d.DB.QueryRow(ctx, `
		SELECT email, name, roles, active, created_at
		FROM operators WHERE id = $1
	`, id).Scan(&o.Email, &o.Name, &o.Roles, &o.Active, &o.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, huma.Error404NotFound("operator not found")
	}
	if err != nil {
		return nil, huma.Error500InternalServerError(err.Error())
	}
	return o, nil
}

// ---- audit query ----

type auditEventDTO struct {
	ID            int64          `json:"id"`
	ActorType     string         `json:"actor_type"`
	ActorID       string         `json:"actor_id,omitempty"`
	CustomerID    string         `json:"customer_id,omitempty"`
	LegalEntityID string         `json:"legal_entity_id,omitempty"`
	SubjectType   string         `json:"subject_type"`
	SubjectID     string         `json:"subject_id"`
	EventType     string         `json:"event_type"`
	RequestID     string         `json:"request_id,omitempty"`
	Payload       map[string]any `json:"payload"`
	CreatedAt     time.Time      `json:"created_at"`
}

type listAuditEventsInput struct {
	CustomerID    string `query:"customer_id"`
	LegalEntityID string `query:"legal_entity_id"`
	SubjectType   string `query:"subject_type"`
	SubjectID     string `query:"subject_id"`
	ActorType     string `query:"actor_type"`
	EventType     string `query:"event_type"`
	Since         string `query:"since" doc:"RFC 3339 timestamp"`
	Limit         int    `query:"limit" minimum:"1" maximum:"500"`
}

type listAuditEventsOutput struct {
	Body struct {
		Events []auditEventDTO `json:"events"`
	}
}

func registerAudit(api huma.API, d Deps) {
	huma.Register(api, huma.Operation{
		OperationID: "listAuditEvents",
		Method:      http.MethodGet,
		Path:        "/v1/audit/events",
		Summary:     "Query the audit timeline",
		Tags:        []string{"audit"},
	}, func(ctx context.Context, in *listAuditEventsInput) (*listAuditEventsOutput, error) {
		if _, err := requireOperator(ctx, ""); err != nil {
			return nil, err
		}
		if d.AuditStore == nil {
			return nil, huma.Error503ServiceUnavailable("audit store not configured")
		}
		f := audit.ListFilter{
			CustomerID:    ids.CustomerID(in.CustomerID),
			LegalEntityID: ids.LegalEntityID(in.LegalEntityID),
			SubjectType:   in.SubjectType,
			SubjectID:     in.SubjectID,
			ActorType:     audit.ActorType(in.ActorType),
			EventType:     in.EventType,
			Limit:         in.Limit,
		}
		if in.Since != "" {
			t, err := time.Parse(time.RFC3339, in.Since)
			if err != nil {
				return nil, huma.Error400BadRequest("since: " + err.Error())
			}
			f.Since = t
		}
		events, err := d.AuditStore.List(ctx, f)
		if err != nil {
			return nil, huma.Error500InternalServerError(err.Error())
		}
		out := &listAuditEventsOutput{}
		out.Body.Events = make([]auditEventDTO, 0, len(events))
		for _, e := range events {
			var payload map[string]any
			if len(e.Payload) > 0 {
				_ = jsonUnmarshal(e.Payload, &payload)
			}
			out.Body.Events = append(out.Body.Events, auditEventDTO{
				ID: e.ID, ActorType: string(e.ActorType), ActorID: e.ActorID,
				CustomerID: string(e.CustomerID), LegalEntityID: string(e.LegalEntityID),
				SubjectType: e.SubjectType, SubjectID: e.SubjectID,
				EventType: e.EventType, RequestID: e.RequestID,
				Payload: payload, CreatedAt: e.CreatedAt,
			})
		}
		return out, nil
	})
}
