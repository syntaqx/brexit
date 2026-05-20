package httpapi

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/syntaqx/brexit/internal/domain/bills"
	"github.com/syntaqx/brexit/internal/platform/ids"
	"github.com/syntaqx/brexit/internal/platform/money"
)

type billDTO struct {
	ID                string     `json:"id"`
	CustomerID        string     `json:"customer_id"`
	LegalEntityID     string     `json:"legal_entity_id"`
	VendorID          string     `json:"vendor_id,omitempty"`
	InvoiceNumber     string     `json:"invoice_number,omitempty"`
	AmountMinor       int64      `json:"amount_minor"`
	Currency          string     `json:"currency"`
	IssuedAt          *time.Time `json:"issued_at,omitempty"`
	DueAt             *time.Time `json:"due_at,omitempty"`
	Description       string     `json:"description,omitempty"`
	Source            string     `json:"source"`
	DocumentObjectKey string     `json:"document_object_key,omitempty"`
	Status            string     `json:"status"`
	ApprovalID        string     `json:"approval_id,omitempty"`
	ScheduledPayAt    *time.Time `json:"scheduled_pay_at,omitempty"`
	PaidAt            *time.Time `json:"paid_at,omitempty"`
	PaymentMethod     string     `json:"payment_method,omitempty"`
	PaymentReference  string     `json:"payment_reference,omitempty"`
	CreatedAt         time.Time  `json:"created_at"`
}

func toBillDTO(b *bills.Bill) billDTO {
	return billDTO{
		ID: string(b.ID), CustomerID: string(b.CustomerID), LegalEntityID: string(b.LegalEntityID),
		VendorID: b.VendorID, InvoiceNumber: b.InvoiceNumber,
		AmountMinor: b.Amount.Minor(), Currency: string(b.Amount.Currency()),
		IssuedAt: b.IssuedAt, DueAt: b.DueAt, Description: b.Description,
		Source: string(b.Source), DocumentObjectKey: b.DocumentObjectKey,
		Status: string(b.Status), ApprovalID: b.ApprovalID,
		ScheduledPayAt: b.ScheduledPayAt, PaidAt: b.PaidAt,
		PaymentMethod: b.PaymentMethod, PaymentReference: b.PaymentReference,
		CreatedAt: b.CreatedAt,
	}
}

type createBillInput struct {
	Body struct {
		CustomerID        string     `json:"customer_id"`
		LegalEntityID     string     `json:"legal_entity_id"`
		VendorID          string     `json:"vendor_id,omitempty"`
		InvoiceNumber     string     `json:"invoice_number,omitempty"`
		AmountMinor       int64      `json:"amount_minor" minimum:"1"`
		Currency          string     `json:"currency,omitempty" default:"USD"`
		IssuedAt          *time.Time `json:"issued_at,omitempty"`
		DueAt             *time.Time `json:"due_at,omitempty"`
		Description       string     `json:"description,omitempty"`
		Source            string     `json:"source,omitempty" enum:"upload,email,api" default:"upload"`
		DocumentObjectKey string     `json:"document_object_key,omitempty"`
	}
}

type billOutput struct {
	Body struct {
		Bill billDTO `json:"bill"`
	}
}

type billByIDInput struct {
	ID string `path:"id"`
}

type listBillsInput struct {
	LegalEntityID string `query:"legal_entity_id" doc:"Optional when X-Brexit-Entity header is set or principal has a single entity."`
	Limit         int    `query:"limit" minimum:"1" maximum:"500"`
}

type listBillsOutput struct {
	Body struct {
		Bills []billDTO `json:"bills"`
	}
}

type scheduleBillInput struct {
	ID   string `path:"id"`
	Body struct {
		PayAt         time.Time `json:"pay_at"`
		PaymentMethod string    `json:"payment_method" enum:"check,ach,wire,card,virtual_card"`
	}
}

type markBillPaidInput struct {
	ID   string `path:"id"`
	Body struct {
		PaymentReference string `json:"payment_reference,omitempty"`
	}
}

func registerBills(api huma.API, d Deps) {
	if d.Bills == nil {
		return
	}
	huma.Register(api, huma.Operation{
		OperationID: "createBill",
		Method:      http.MethodPost,
		Path:        "/v1/bills",
		Summary:     "Create a draft bill",
		Tags:        []string{"bills"},
	}, func(ctx context.Context, in *createBillInput) (*billOutput, error) {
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
		b, err := d.Bills.Create(ctx, bills.CreateRequest{
			CustomerID:        cid,
			LegalEntityID:     eid,
			VendorID:          in.Body.VendorID,
			InvoiceNumber:     in.Body.InvoiceNumber,
			Amount:            money.New(in.Body.AmountMinor, cur),
			IssuedAt:          in.Body.IssuedAt,
			DueAt:             in.Body.DueAt,
			Description:       in.Body.Description,
			Source:            bills.Source(in.Body.Source),
			DocumentObjectKey: in.Body.DocumentObjectKey,
		})
		if err != nil {
			return nil, huma.Error500InternalServerError("create bill: " + err.Error())
		}
		out := &billOutput{}
		out.Body.Bill = toBillDTO(b)
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "getBill",
		Method:      http.MethodGet,
		Path:        "/v1/bills/{id}",
		Summary:     "Fetch a bill",
		Tags:        []string{"bills"},
	}, func(ctx context.Context, in *billByIDInput) (*billOutput, error) {
		p, err := requirePrincipal(ctx)
		if err != nil {
			return nil, err
		}
		b, err := d.Bills.Get(ctx, ids.BillID(in.ID))
		if err != nil {
			if errors.Is(err, bills.ErrNotFound) {
				return nil, huma.Error404NotFound("bill not found")
			}
			return nil, huma.Error500InternalServerError("get bill: " + err.Error())
		}
		if err := assertEntityAccess(p, b.LegalEntityID); err != nil {
			return nil, err
		}
		out := &billOutput{}
		out.Body.Bill = toBillDTO(b)
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "listBills",
		Method:      http.MethodGet,
		Path:        "/v1/bills",
		Summary:     "List bills for a legal entity",
		Tags:        []string{"bills"},
	}, func(ctx context.Context, in *listBillsInput) (*listBillsOutput, error) {
		eid, err := resolveEntityFromInput(ctx, in.LegalEntityID)
		if err != nil {
			return nil, err
		}
		bs, err := d.Bills.ListByEntity(ctx, eid, in.Limit)
		if err != nil {
			return nil, huma.Error500InternalServerError("list bills: " + err.Error())
		}
		out := &listBillsOutput{}
		out.Body.Bills = make([]billDTO, len(bs))
		for i := range bs {
			out.Body.Bills[i] = toBillDTO(&bs[i])
		}
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "scheduleBill",
		Method:      http.MethodPost,
		Path:        "/v1/bills/{id}/schedule",
		Summary:     "Schedule a bill for payment",
		Tags:        []string{"bills"},
	}, func(ctx context.Context, in *scheduleBillInput) (*struct{}, error) {
		if _, err := billOwnedByPrincipal(ctx, d, in.ID); err != nil {
			return nil, err
		}
		if err := d.Bills.Schedule(ctx, ids.BillID(in.ID), in.Body.PayAt, in.Body.PaymentMethod); err != nil {
			return nil, huma.Error500InternalServerError("schedule bill: " + err.Error())
		}
		return nil, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "markBillPaid",
		Method:      http.MethodPost,
		Path:        "/v1/bills/{id}/paid",
		Summary:     "Mark a scheduled bill as paid",
		Tags:        []string{"bills"},
	}, func(ctx context.Context, in *markBillPaidInput) (*struct{}, error) {
		if _, err := billOwnedByPrincipal(ctx, d, in.ID); err != nil {
			return nil, err
		}
		if err := d.Bills.MarkPaid(ctx, ids.BillID(in.ID), in.Body.PaymentReference); err != nil {
			return nil, huma.Error500InternalServerError("mark paid: " + err.Error())
		}
		return nil, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "cancelBill",
		Method:      http.MethodDelete,
		Path:        "/v1/bills/{id}",
		Summary:     "Cancel an unpaid bill",
		Tags:        []string{"bills"},
	}, func(ctx context.Context, in *billByIDInput) (*struct{}, error) {
		if _, err := billOwnedByPrincipal(ctx, d, in.ID); err != nil {
			return nil, err
		}
		if err := d.Bills.Cancel(ctx, ids.BillID(in.ID)); err != nil {
			return nil, huma.Error500InternalServerError("cancel bill: " + err.Error())
		}
		return nil, nil
	})
}

func billOwnedByPrincipal(ctx context.Context, d Deps, billID string) (*bills.Bill, error) {
	p, err := requirePrincipal(ctx)
	if err != nil {
		return nil, err
	}
	b, err := d.Bills.Get(ctx, ids.BillID(billID))
	if err != nil {
		if errors.Is(err, bills.ErrNotFound) {
			return nil, huma.Error404NotFound("bill not found")
		}
		return nil, huma.Error500InternalServerError("get bill: " + err.Error())
	}
	if err := assertEntityAccess(p, b.LegalEntityID); err != nil {
		return nil, err
	}
	return b, nil
}
