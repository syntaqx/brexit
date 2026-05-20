package httpapi

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/syntaqx/brexit/internal/ports/hris"
)

// ---- DTOs ----

type employeeDTO struct {
	ExternalID      string `json:"external_id"`
	Email           string `json:"email"`
	FirstName       string `json:"first_name"`
	LastName        string `json:"last_name"`
	Title           string `json:"title,omitempty"`
	Department      string `json:"department,omitempty"`
	ManagerExtID    string `json:"manager_external_id,omitempty"`
	Status          string `json:"status"`
	StartDate       string `json:"start_date,omitempty"`
	TerminationDate string `json:"termination_date,omitempty"`
	AnnualSalary    int64  `json:"annual_salary_minor,omitempty"`
	SalaryCurrency  string `json:"salary_currency,omitempty"`
}

func toEmployeeDTO(e hris.Employee) employeeDTO {
	out := employeeDTO{
		ExternalID:   e.ExternalID,
		Email:        e.Email,
		FirstName:    e.FirstName,
		LastName:     e.LastName,
		Title:        e.Title,
		Department:   e.Department,
		ManagerExtID: e.ManagerExtID,
		Status:       e.Status,
	}
	if e.StartDate != nil {
		out.StartDate = e.StartDate.Format("2006-01-02")
	}
	if e.TerminationDate != nil {
		out.TerminationDate = e.TerminationDate.Format("2006-01-02")
	}
	if e.Compensation != nil {
		out.AnnualSalary = e.Compensation.AnnualSalary
		out.SalaryCurrency = e.Compensation.Currency
	}
	return out
}

// ---- inputs / outputs ----

type listEmployeesInput struct {
	CustomerID string `query:"customer_id" doc:"Optional when token is customer-scoped or principal has a single membership."`
}

type listEmployeesOutput struct {
	Body struct {
		Employees []employeeDTO `json:"employees"`
	}
}

type getEmployeeInput struct {
	CustomerID string `query:"customer_id" doc:"Optional when token is customer-scoped or principal has a single membership."`
	ExternalID string `path:"external_id"`
}

type employeeOutput struct {
	Body struct {
		Employee employeeDTO `json:"employee"`
	}
}

type syncHRISInput struct {
	Body struct {
		CustomerID string `json:"customer_id"`
	}
}

type syncHRISOutput struct {
	Body struct {
		Added      int    `json:"added"`
		Updated    int    `json:"updated"`
		Terminated int    `json:"terminated"`
		SyncedAt   string `json:"synced_at"`
	}
}

// ---- registration ----

func registerHRIS(api huma.API, d Deps) {
	huma.Register(api, huma.Operation{
		OperationID: "listEmployees",
		Method:      http.MethodGet,
		Path:        "/v1/hris/employees",
		Summary:     "List employees from the connected HRIS",
		Tags:        []string{"hris"},
	}, func(ctx context.Context, in *listEmployeesInput) (*listEmployeesOutput, error) {
		cid, err := resolveCustomerFromInput(ctx, in.CustomerID)
		if err != nil {
			return nil, err
		}
		c := d.Router.HRIS(ctx, nil)
		emps, err := c.ListEmployees(ctx, string(cid))
		if err != nil {
			return nil, huma.Error500InternalServerError(err.Error())
		}
		out := &listEmployeesOutput{}
		out.Body.Employees = make([]employeeDTO, 0, len(emps))
		for _, e := range emps {
			out.Body.Employees = append(out.Body.Employees, toEmployeeDTO(e))
		}
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "getEmployee",
		Method:      http.MethodGet,
		Path:        "/v1/hris/employees/{external_id}",
		Summary:     "Get a single employee",
		Tags:        []string{"hris"},
	}, func(ctx context.Context, in *getEmployeeInput) (*employeeOutput, error) {
		cid, err := resolveCustomerFromInput(ctx, in.CustomerID)
		if err != nil {
			return nil, err
		}
		c := d.Router.HRIS(ctx, nil)
		emp, err := c.GetEmployee(ctx, string(cid), in.ExternalID)
		if err != nil {
			return nil, huma.Error404NotFound("employee not found")
		}
		out := &employeeOutput{}
		out.Body.Employee = toEmployeeDTO(*emp)
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "syncHRIS",
		Method:      http.MethodPost,
		Path:        "/v1/hris/sync",
		Summary:     "Run a one-shot HRIS sync for a customer",
		Tags:        []string{"hris"},
	}, func(ctx context.Context, in *syncHRISInput) (*syncHRISOutput, error) {
		cid, err := resolveCustomerFromInput(ctx, in.Body.CustomerID)
		if err != nil {
			return nil, err
		}
		c := d.Router.HRIS(ctx, nil)
		res, err := c.Sync(ctx, string(cid))
		if err != nil {
			return nil, huma.Error500InternalServerError(err.Error())
		}
		out := &syncHRISOutput{}
		out.Body.Added = res.Added
		out.Body.Updated = res.Updated
		out.Body.Terminated = res.Terminated
		out.Body.SyncedAt = res.SyncedAt.Format("2006-01-02T15:04:05Z07:00")
		return out, nil
	})
}
