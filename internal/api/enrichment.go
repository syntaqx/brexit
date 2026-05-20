package httpapi

import (
	"context"
	"encoding/base64"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"
)

// ---- inputs ----

type parseReceiptInput struct {
	Body struct {
		FileName    string `json:"file_name"`
		ContentType string `json:"content_type"`
		// Data is base64-encoded so the OpenAPI spec keeps clean JSON
		// semantics; multipart upload via the customer app uses the
		// object_store presigned-PUT path then references the resulting
		// key from a separate enrichment-by-key endpoint (TODO).
		DataBase64 string `json:"data_base64"`
	}
}

type lineItemDTO struct {
	Description string  `json:"description,omitempty"`
	Quantity    float64 `json:"quantity,omitempty"`
	UnitPrice   int64   `json:"unit_price_minor,omitempty"`
	Total       int64   `json:"total_minor,omitempty"`
	Category    string  `json:"category,omitempty"`
}

type receiptResultOutput struct {
	Body struct {
		MerchantName    string        `json:"merchant_name,omitempty"`
		MerchantAddress string        `json:"merchant_address,omitempty"`
		MerchantPhone   string        `json:"merchant_phone,omitempty"`
		TransactionDate *time.Time    `json:"transaction_date,omitempty"`
		SubtotalMinor   int64         `json:"subtotal_minor"`
		TaxMinor        int64         `json:"tax_minor"`
		TipMinor        int64         `json:"tip_minor"`
		TotalMinor      int64         `json:"total_minor"`
		Currency        string        `json:"currency,omitempty"`
		PaymentMethod   string        `json:"payment_method,omitempty"`
		Last4           string        `json:"last4,omitempty"`
		LineItems       []lineItemDTO `json:"line_items,omitempty"`
		ConfidenceScore float64       `json:"confidence_score"`
	}
}

type parseInvoiceInput struct {
	Body struct {
		FileName    string `json:"file_name"`
		ContentType string `json:"content_type"`
		DataBase64  string `json:"data_base64"`
	}
}

type invoiceResultOutput struct {
	Body struct {
		VendorName      string        `json:"vendor_name,omitempty"`
		VendorAddress   string        `json:"vendor_address,omitempty"`
		VendorTaxID     string        `json:"vendor_tax_id,omitempty"`
		InvoiceNumber   string        `json:"invoice_number,omitempty"`
		InvoiceDate     *time.Time    `json:"invoice_date,omitempty"`
		DueDate         *time.Time    `json:"due_date,omitempty"`
		SubtotalMinor   int64         `json:"subtotal_minor"`
		TaxMinor        int64         `json:"tax_minor"`
		TotalMinor      int64         `json:"total_minor"`
		Currency        string        `json:"currency,omitempty"`
		LineItems       []lineItemDTO `json:"line_items,omitempty"`
		ConfidenceScore float64       `json:"confidence_score"`
	}
}

func registerEnrichment(api huma.API, d Deps) {
	huma.Register(api, huma.Operation{
		OperationID: "parseReceipt",
		Method:      http.MethodPost,
		Path:        "/v1/enrichment/receipts",
		Summary:     "OCR a receipt to structured data",
		Tags:        []string{"enrichment"},
	}, func(ctx context.Context, in *parseReceiptInput) (*receiptResultOutput, error) {
		data, err := base64.StdEncoding.DecodeString(in.Body.DataBase64)
		if err != nil {
			return nil, huma.Error400BadRequest("invalid base64 data: " + err.Error())
		}
		ocr := d.Router.ReceiptOCR(ctx, nil)
		res, err := ocr.Parse(ctx, in.Body.FileName, in.Body.ContentType, data)
		if err != nil {
			return nil, huma.Error502BadGateway("parse receipt: " + err.Error())
		}
		out := &receiptResultOutput{}
		out.Body.MerchantName = res.MerchantName
		out.Body.MerchantAddress = res.MerchantAddress
		out.Body.MerchantPhone = res.MerchantPhone
		out.Body.TransactionDate = res.TransactionDate
		out.Body.SubtotalMinor = res.SubtotalMinor
		out.Body.TaxMinor = res.TaxMinor
		out.Body.TipMinor = res.TipMinor
		out.Body.TotalMinor = res.TotalMinor
		out.Body.Currency = res.Currency
		out.Body.PaymentMethod = res.PaymentMethod
		out.Body.Last4 = res.Last4
		out.Body.ConfidenceScore = res.ConfidenceScore
		out.Body.LineItems = make([]lineItemDTO, len(res.LineItems))
		for i, li := range res.LineItems {
			out.Body.LineItems[i] = lineItemDTO{
				Description: li.Description, Quantity: li.Quantity,
				UnitPrice: li.UnitPrice, Total: li.Total, Category: li.Category,
			}
		}
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "parseInvoice",
		Method:      http.MethodPost,
		Path:        "/v1/enrichment/invoices",
		Summary:     "OCR an invoice to structured data",
		Tags:        []string{"enrichment"},
	}, func(ctx context.Context, in *parseInvoiceInput) (*invoiceResultOutput, error) {
		data, err := base64.StdEncoding.DecodeString(in.Body.DataBase64)
		if err != nil {
			return nil, huma.Error400BadRequest("invalid base64 data: " + err.Error())
		}
		ocr := d.Router.InvoiceOCR(ctx, nil)
		res, err := ocr.Parse(ctx, in.Body.FileName, in.Body.ContentType, data)
		if err != nil {
			return nil, huma.Error502BadGateway("parse invoice: " + err.Error())
		}
		out := &invoiceResultOutput{}
		out.Body.VendorName = res.VendorName
		out.Body.VendorAddress = res.VendorAddress
		out.Body.VendorTaxID = res.VendorTaxID
		out.Body.InvoiceNumber = res.InvoiceNumber
		out.Body.InvoiceDate = res.InvoiceDate
		out.Body.DueDate = res.DueDate
		out.Body.SubtotalMinor = res.SubtotalMinor
		out.Body.TaxMinor = res.TaxMinor
		out.Body.TotalMinor = res.TotalMinor
		out.Body.Currency = res.Currency
		out.Body.ConfidenceScore = res.ConfidenceScore
		out.Body.LineItems = make([]lineItemDTO, len(res.LineItems))
		for i, li := range res.LineItems {
			out.Body.LineItems[i] = lineItemDTO{
				Description: li.Description, Quantity: li.Quantity,
				UnitPrice: li.UnitPrice, Total: li.Total, Category: li.Category,
			}
		}
		return out, nil
	})
}
