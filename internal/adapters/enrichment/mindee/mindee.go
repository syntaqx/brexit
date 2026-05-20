// Package mindee implements enrichment.ReceiptOCR + InvoiceOCR against
// the Mindee API. Receipts go to /products/mindee/expense_receipts/v5;
// invoices go to /products/mindee/invoices/v4. Both endpoints accept
// multipart upload and return structured JSON with field-level
// confidence - we keep the raw JSON in the result for the audit trail.
package mindee

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"strings"
	"time"

	"github.com/syntaqx/brexit/internal/ports/enrichment"
)

type Adapter struct {
	apiKey string
	http   *http.Client
}

var (
	_ enrichment.ReceiptOCR = (*Adapter)(nil)
)

func New(apiKey string) *Adapter {
	return &Adapter{apiKey: apiKey, http: &http.Client{Timeout: 60 * time.Second}}
}

type mindeeField struct {
	Value      any     `json:"value"`
	Confidence float64 `json:"confidence"`
}

type mindeeAmount struct {
	Value      float64 `json:"value"`
	Confidence float64 `json:"confidence"`
}

type mindeeReceiptResponse struct {
	Document struct {
		Inference struct {
			Prediction struct {
				SupplierName  mindeeField  `json:"supplier_name"`
				Date          mindeeField  `json:"date"`
				TotalAmount   mindeeAmount `json:"total_amount"`
				TotalNet      mindeeAmount `json:"total_net"`
				TotalTax      mindeeAmount `json:"total_tax"`
				Tip           mindeeAmount `json:"tip"`
				Currency      mindeeField  `json:"locale"`
				PaymentMethod mindeeField  `json:"category"`
				LineItems     []struct {
					Description mindeeField `json:"description"`
					Quantity    float64     `json:"quantity"`
					UnitPrice   float64     `json:"unit_price"`
					TotalAmount float64     `json:"total_amount"`
				} `json:"line_items"`
			} `json:"prediction"`
		} `json:"inference"`
	} `json:"document"`
}

func (a *Adapter) Parse(ctx context.Context, fileName, contentType string, data []byte) (*enrichment.ReceiptResult, error) {
	raw, err := a.post(ctx, "https://api.mindee.net/v1/products/mindee/expense_receipts/v5/predict", fileName, contentType, data)
	if err != nil {
		return nil, err
	}
	var resp mindeeReceiptResponse
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil, fmt.Errorf("mindee: decode: %w", err)
	}
	pred := resp.Document.Inference.Prediction
	out := &enrichment.ReceiptResult{
		MerchantName:    stringOf(pred.SupplierName.Value),
		TotalMinor:      toMinor(pred.TotalAmount.Value),
		SubtotalMinor:   toMinor(pred.TotalNet.Value),
		TaxMinor:        toMinor(pred.TotalTax.Value),
		TipMinor:        toMinor(pred.Tip.Value),
		Currency:        stringOf(pred.Currency.Value),
		PaymentMethod:   stringOf(pred.PaymentMethod.Value),
		RawJSON:         raw,
		ConfidenceScore: pred.TotalAmount.Confidence,
	}
	if d := stringOf(pred.Date.Value); d != "" {
		if t, err := time.Parse("2006-01-02", d); err == nil {
			out.TransactionDate = &t
		}
	}
	for _, li := range pred.LineItems {
		out.LineItems = append(out.LineItems, enrichment.LineItem{
			Description: stringOf(li.Description.Value),
			Quantity:    li.Quantity,
			UnitPrice:   toMinor(li.UnitPrice),
			Total:       toMinor(li.TotalAmount),
		})
	}
	return out, nil
}

type mindeeInvoiceResponse struct {
	Document struct {
		Inference struct {
			Prediction struct {
				SupplierName  mindeeField  `json:"supplier_name"`
				InvoiceNumber mindeeField  `json:"invoice_number"`
				Date          mindeeField  `json:"date"`
				DueDate       mindeeField  `json:"due_date"`
				TotalAmount   mindeeAmount `json:"total_amount"`
				TotalNet      mindeeAmount `json:"total_net"`
				TotalTax      mindeeAmount `json:"total_tax"`
				LineItems     []struct {
					Description mindeeField `json:"description"`
					Quantity    float64     `json:"quantity"`
					UnitPrice   float64     `json:"unit_price"`
					TotalAmount float64     `json:"total_amount"`
				} `json:"line_items"`
			} `json:"prediction"`
		} `json:"inference"`
	} `json:"document"`
}

// ParseInvoice is the InvoiceOCR implementation - separate from Parse
// since the port distinguishes receipts vs invoices.
func (a *Adapter) ParseInvoice(ctx context.Context, fileName, contentType string, data []byte) (*enrichment.InvoiceResult, error) {
	raw, err := a.post(ctx, "https://api.mindee.net/v1/products/mindee/invoices/v4/predict", fileName, contentType, data)
	if err != nil {
		return nil, err
	}
	var resp mindeeInvoiceResponse
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil, fmt.Errorf("mindee: decode: %w", err)
	}
	pred := resp.Document.Inference.Prediction
	out := &enrichment.InvoiceResult{
		VendorName:      stringOf(pred.SupplierName.Value),
		InvoiceNumber:   stringOf(pred.InvoiceNumber.Value),
		SubtotalMinor:   toMinor(pred.TotalNet.Value),
		TaxMinor:        toMinor(pred.TotalTax.Value),
		TotalMinor:      toMinor(pred.TotalAmount.Value),
		RawJSON:         raw,
		ConfidenceScore: pred.TotalAmount.Confidence,
	}
	if d := stringOf(pred.Date.Value); d != "" {
		if t, err := time.Parse("2006-01-02", d); err == nil {
			out.InvoiceDate = &t
		}
	}
	if d := stringOf(pred.DueDate.Value); d != "" {
		if t, err := time.Parse("2006-01-02", d); err == nil {
			out.DueDate = &t
		}
	}
	for _, li := range pred.LineItems {
		out.LineItems = append(out.LineItems, enrichment.LineItem{
			Description: stringOf(li.Description.Value),
			Quantity:    li.Quantity,
			UnitPrice:   toMinor(li.UnitPrice),
			Total:       toMinor(li.TotalAmount),
		})
	}
	return out, nil
}

// InvoiceAdapter exposes ParseInvoice through the enrichment.InvoiceOCR
// interface signature (Parse) by delegating internally. Kept as a thin
// type so the registry can hand callers a properly-typed value.
type InvoiceAdapter struct{ inner *Adapter }

var _ enrichment.InvoiceOCR = (*InvoiceAdapter)(nil)

// NewInvoice returns the InvoiceOCR-facing wrapper around Adapter.
func NewInvoice(apiKey string) *InvoiceAdapter { return &InvoiceAdapter{inner: New(apiKey)} }

func (a *InvoiceAdapter) Parse(ctx context.Context, fileName, contentType string, data []byte) (*enrichment.InvoiceResult, error) {
	return a.inner.ParseInvoice(ctx, fileName, contentType, data)
}

func (a *Adapter) post(ctx context.Context, url, fileName, contentType string, data []byte) ([]byte, error) {
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	part, err := w.CreateFormFile("document", fileName)
	if err != nil {
		return nil, err
	}
	if _, err := part.Write(data); err != nil {
		return nil, err
	}
	if err := w.Close(); err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, &buf)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Token "+a.apiKey)
	req.Header.Set("Content-Type", w.FormDataContentType())
	resp, err := a.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("mindee: http: %w", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("mindee: http %d: %s", resp.StatusCode, string(body))
	}
	return body, nil
}

func stringOf(v any) string {
	if v == nil {
		return ""
	}
	if s, ok := v.(string); ok {
		return strings.TrimSpace(s)
	}
	return fmt.Sprint(v)
}

func toMinor(f float64) int64 { return int64(f * 100) }
