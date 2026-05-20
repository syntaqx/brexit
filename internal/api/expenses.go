package httpapi

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/syntaqx/brexit/internal/domain/expenses"
	"github.com/syntaqx/brexit/internal/platform/ids"
	"github.com/syntaqx/brexit/internal/platform/money"
)

type expenseDTO struct {
	ID               string    `json:"id"`
	CustomerID       string    `json:"customer_id"`
	LegalEntityID    string    `json:"legal_entity_id"`
	SubmittedBy      string    `json:"submitted_by"`
	AmountMinor      int64     `json:"amount_minor"`
	Currency         string    `json:"currency"`
	MerchantName     string    `json:"merchant_name,omitempty"`
	MerchantMCC      string    `json:"merchant_mcc,omitempty"`
	OccurredAt       time.Time `json:"occurred_at"`
	Description      string    `json:"description,omitempty"`
	Category         string    `json:"category,omitempty"`
	ReceiptObjectKey string    `json:"receipt_object_key,omitempty"`
	TransactionID    string    `json:"transaction_id,omitempty"`
	Status           string    `json:"status"`
	ApprovalID       string    `json:"approval_id,omitempty"`
	CreatedAt        time.Time `json:"created_at"`
}

func toExpenseDTO(e *expenses.Expense) expenseDTO {
	return expenseDTO{
		ID: string(e.ID), CustomerID: string(e.CustomerID), LegalEntityID: string(e.LegalEntityID),
		SubmittedBy: e.SubmittedBy, AmountMinor: e.Amount.Minor(),
		Currency: string(e.Amount.Currency()), MerchantName: e.MerchantName,
		MerchantMCC: e.MerchantMCC, OccurredAt: e.OccurredAt,
		Description: e.Description, Category: e.Category,
		ReceiptObjectKey: e.ReceiptObjectKey, TransactionID: e.TransactionID,
		Status: string(e.Status), ApprovalID: e.ApprovalID, CreatedAt: e.CreatedAt,
	}
}

type createExpenseInput struct {
	Body struct {
		CustomerID       string    `json:"customer_id"`
		LegalEntityID    string    `json:"legal_entity_id"`
		SubmittedBy      string    `json:"submitted_by"`
		AmountMinor      int64     `json:"amount_minor" minimum:"1"`
		Currency         string    `json:"currency,omitempty" default:"USD"`
		MerchantName     string    `json:"merchant_name,omitempty"`
		MerchantMCC      string    `json:"merchant_mcc,omitempty"`
		OccurredAt       time.Time `json:"occurred_at"`
		Description      string    `json:"description,omitempty"`
		Category         string    `json:"category,omitempty"`
		ReceiptObjectKey string    `json:"receipt_object_key,omitempty"`
		TransactionID    string    `json:"transaction_id,omitempty"`
	}
}

type expenseOutput struct {
	Body struct {
		Expense expenseDTO `json:"expense"`
	}
}

type expenseByIDInput struct {
	ID string `path:"id"`
}

type listExpensesInput struct {
	LegalEntityID string `query:"legal_entity_id" doc:"Optional when X-Brexit-Entity header is set or principal has a single entity."`
	Limit         int    `query:"limit" minimum:"1" maximum:"500"`
}

type listExpensesOutput struct {
	Body struct {
		Expenses []expenseDTO `json:"expenses"`
	}
}

type setExpenseStatusInput struct {
	ID   string `path:"id"`
	Body struct {
		Status     string `json:"status" enum:"submitted,needs_receipt,approved,rejected,reimbursed"`
		ApprovalID string `json:"approval_id,omitempty"`
	}
}

func registerExpenses(api huma.API, d Deps) {
	if d.Expenses == nil {
		return
	}
	huma.Register(api, huma.Operation{
		OperationID: "createExpense",
		Method:      http.MethodPost,
		Path:        "/v1/expenses",
		Summary:     "Submit an expense",
		Tags:        []string{"expenses"},
	}, func(ctx context.Context, in *createExpenseInput) (*expenseOutput, error) {
		cid, err := resolveCustomerFromInput(ctx, in.Body.CustomerID)
		if err != nil {
			return nil, err
		}
		eid, err := resolveEntityFromInput(ctx, in.Body.LegalEntityID)
		if err != nil {
			return nil, err
		}
		cur := money.Currency(in.Body.Currency)
		if cur == "" {
			cur = money.USD
		}
		e, err := d.Expenses.Create(ctx, expenses.CreateRequest{
			CustomerID:       cid,
			LegalEntityID:    eid,
			SubmittedBy:      in.Body.SubmittedBy,
			Amount:           money.New(in.Body.AmountMinor, cur),
			MerchantName:     in.Body.MerchantName,
			MerchantMCC:      in.Body.MerchantMCC,
			OccurredAt:       in.Body.OccurredAt,
			Description:      in.Body.Description,
			Category:         in.Body.Category,
			ReceiptObjectKey: in.Body.ReceiptObjectKey,
			TransactionID:    in.Body.TransactionID,
		})
		if err != nil {
			return nil, huma.Error500InternalServerError("create expense: " + err.Error())
		}
		out := &expenseOutput{}
		out.Body.Expense = toExpenseDTO(e)
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "getExpense",
		Method:      http.MethodGet,
		Path:        "/v1/expenses/{id}",
		Summary:     "Fetch an expense",
		Tags:        []string{"expenses"},
	}, func(ctx context.Context, in *expenseByIDInput) (*expenseOutput, error) {
		p, err := requirePrincipal(ctx)
		if err != nil {
			return nil, err
		}
		e, err := d.Expenses.Get(ctx, ids.ExpenseID(in.ID))
		if err != nil {
			if errors.Is(err, expenses.ErrNotFound) {
				return nil, huma.Error404NotFound("expense not found")
			}
			return nil, huma.Error500InternalServerError("get expense: " + err.Error())
		}
		if err := assertEntityAccess(p, e.LegalEntityID); err != nil {
			return nil, err
		}
		out := &expenseOutput{}
		out.Body.Expense = toExpenseDTO(e)
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "listExpenses",
		Method:      http.MethodGet,
		Path:        "/v1/expenses",
		Summary:     "List expenses for a legal entity",
		Tags:        []string{"expenses"},
	}, func(ctx context.Context, in *listExpensesInput) (*listExpensesOutput, error) {
		eid, err := resolveEntityFromInput(ctx, in.LegalEntityID)
		if err != nil {
			return nil, err
		}
		es, err := d.Expenses.ListByEntity(ctx, eid, in.Limit)
		if err != nil {
			return nil, huma.Error500InternalServerError("list expenses: " + err.Error())
		}
		out := &listExpensesOutput{}
		out.Body.Expenses = make([]expenseDTO, len(es))
		for i := range es {
			out.Body.Expenses[i] = toExpenseDTO(&es[i])
		}
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "setExpenseStatus",
		Method:      http.MethodPost,
		Path:        "/v1/expenses/{id}/status",
		Summary:     "Update expense status (approve, reject, reimburse)",
		Tags:        []string{"expenses"},
	}, func(ctx context.Context, in *setExpenseStatusInput) (*struct{}, error) {
		p, err := requirePrincipal(ctx)
		if err != nil {
			return nil, err
		}
		e, err := d.Expenses.Get(ctx, ids.ExpenseID(in.ID))
		if err != nil {
			if errors.Is(err, expenses.ErrNotFound) {
				return nil, huma.Error404NotFound("expense not found")
			}
			return nil, huma.Error500InternalServerError("get expense: " + err.Error())
		}
		if err := assertEntityAccess(p, e.LegalEntityID); err != nil {
			return nil, err
		}
		if err := d.Expenses.SetStatus(ctx, ids.ExpenseID(in.ID),
			expenses.Status(in.Body.Status), in.Body.ApprovalID); err != nil {
			return nil, huma.Error500InternalServerError("set status: " + err.Error())
		}
		return nil, nil
	})
}
