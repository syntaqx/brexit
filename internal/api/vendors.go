package httpapi

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/syntaqx/brexit/internal/domain/vendors"
	"github.com/syntaqx/brexit/internal/platform/ids"
)

type vendorDTO struct {
	ID               string    `json:"id"`
	CustomerID       string    `json:"customer_id"`
	LegalEntityID    string    `json:"legal_entity_id"`
	Name             string    `json:"name"`
	Email            string    `json:"email,omitempty"`
	PaymentMethod    string    `json:"payment_method"`
	Routing          string    `json:"routing,omitempty"`
	AccountNumber    string    `json:"account_number,omitempty"`
	DefaultGLAccount string    `json:"default_gl_account,omitempty"`
	Status           string    `json:"status"`
	CreatedAt        time.Time `json:"created_at"`
}

func toVendorDTO(v *vendors.Vendor) vendorDTO {
	return vendorDTO{
		ID: string(v.ID), CustomerID: string(v.CustomerID), LegalEntityID: string(v.LegalEntityID),
		Name: v.Name, Email: v.Email, PaymentMethod: string(v.PaymentMethod),
		Routing: v.Routing, AccountNumber: v.AccountNumber,
		DefaultGLAccount: v.DefaultGLAccount, Status: v.Status, CreatedAt: v.CreatedAt,
	}
}

type createVendorInput struct {
	Body struct {
		CustomerID       string `json:"customer_id"`
		LegalEntityID    string `json:"legal_entity_id"`
		Name             string `json:"name"`
		Email            string `json:"email,omitempty"`
		PaymentMethod    string `json:"payment_method,omitempty" enum:"check,ach,wire,card,virtual_card" default:"check"`
		Routing          string `json:"routing,omitempty"`
		AccountNumber    string `json:"account_number,omitempty"`
		DefaultGLAccount string `json:"default_gl_account,omitempty"`
	}
}

type vendorOutput struct {
	Body struct {
		Vendor vendorDTO `json:"vendor"`
	}
}

type vendorByIDInput struct {
	ID string `path:"id"`
}

type listVendorsInput struct {
	LegalEntityID string `query:"legal_entity_id" doc:"Optional when X-Brexit-Entity header is set or principal has a single entity."`
}

type listVendorsOutput struct {
	Body struct {
		Vendors []vendorDTO `json:"vendors"`
	}
}

func registerVendors(api huma.API, d Deps) {
	if d.Vendors == nil {
		return
	}
	huma.Register(api, huma.Operation{
		OperationID: "createVendor",
		Method:      http.MethodPost,
		Path:        "/v1/vendors",
		Summary:     "Create a spend vendor",
		Tags:        []string{"vendors"},
	}, func(ctx context.Context, in *createVendorInput) (*vendorOutput, error) {
		cid, err := resolveCustomerFromInput(ctx, in.Body.CustomerID)
		if err != nil {
			return nil, err
		}
		eid, err := resolveEntityFromInput(ctx, in.Body.LegalEntityID)
		if err != nil {
			return nil, err
		}
		v, err := d.Vendors.Create(ctx, vendors.CreateRequest{
			CustomerID:       cid,
			LegalEntityID:    eid,
			Name:             in.Body.Name,
			Email:            in.Body.Email,
			PaymentMethod:    vendors.PaymentMethod(in.Body.PaymentMethod),
			Routing:          in.Body.Routing,
			AccountNumber:    in.Body.AccountNumber,
			DefaultGLAccount: in.Body.DefaultGLAccount,
		})
		if err != nil {
			return nil, huma.Error500InternalServerError("create vendor: " + err.Error())
		}
		out := &vendorOutput{}
		out.Body.Vendor = toVendorDTO(v)
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "getVendor",
		Method:      http.MethodGet,
		Path:        "/v1/vendors/{id}",
		Summary:     "Fetch a vendor",
		Tags:        []string{"vendors"},
	}, func(ctx context.Context, in *vendorByIDInput) (*vendorOutput, error) {
		p, err := requirePrincipal(ctx)
		if err != nil {
			return nil, err
		}
		v, err := d.Vendors.Get(ctx, ids.VendorID(in.ID))
		if err != nil {
			if errors.Is(err, vendors.ErrNotFound) {
				return nil, huma.Error404NotFound("vendor not found")
			}
			return nil, huma.Error500InternalServerError("get vendor: " + err.Error())
		}
		if err := assertEntityAccess(p, v.LegalEntityID); err != nil {
			return nil, err
		}
		out := &vendorOutput{}
		out.Body.Vendor = toVendorDTO(v)
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "listVendors",
		Method:      http.MethodGet,
		Path:        "/v1/vendors",
		Summary:     "List active vendors for a legal entity",
		Tags:        []string{"vendors"},
	}, func(ctx context.Context, in *listVendorsInput) (*listVendorsOutput, error) {
		eid, err := resolveEntityFromInput(ctx, in.LegalEntityID)
		if err != nil {
			return nil, err
		}
		vs, err := d.Vendors.ListByEntity(ctx, eid)
		if err != nil {
			return nil, huma.Error500InternalServerError("list vendors: " + err.Error())
		}
		out := &listVendorsOutput{}
		out.Body.Vendors = make([]vendorDTO, len(vs))
		for i := range vs {
			out.Body.Vendors[i] = toVendorDTO(&vs[i])
		}
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "archiveVendor",
		Method:      http.MethodDelete,
		Path:        "/v1/vendors/{id}",
		Summary:     "Archive a vendor",
		Tags:        []string{"vendors"},
	}, func(ctx context.Context, in *vendorByIDInput) (*struct{}, error) {
		p, err := requirePrincipal(ctx)
		if err != nil {
			return nil, err
		}
		v, err := d.Vendors.Get(ctx, ids.VendorID(in.ID))
		if err != nil {
			if errors.Is(err, vendors.ErrNotFound) {
				return nil, huma.Error404NotFound("vendor not found")
			}
			return nil, huma.Error500InternalServerError("get vendor: " + err.Error())
		}
		if err := assertEntityAccess(p, v.LegalEntityID); err != nil {
			return nil, err
		}
		if err := d.Vendors.Archive(ctx, ids.VendorID(in.ID)); err != nil {
			return nil, huma.Error500InternalServerError("archive vendor: " + err.Error())
		}
		return nil, nil
	})
}
