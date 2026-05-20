// Package enrichment is the capability port for data enrichment of
// merchant descriptors and document scans (receipts, invoices). The
// merchant enricher and receipt/invoice OCR adapters are independent
// because they have different vendor landscapes - merchant enrichment
// is in-house only today, while OCR has Mindee + a local stub.
package enrichment

import (
	"context"
	"errors"
	"time"
)

// LineItem is a parsed row from a receipt or invoice.
type LineItem struct {
	Description string
	Quantity    float64
	UnitPrice   int64 // minor units
	Total       int64 // minor units
	Category    string
}

// ReceiptResult is what ReceiptOCR.Parse returns.
type ReceiptResult struct {
	MerchantName    string
	MerchantAddress string
	MerchantPhone   string
	TransactionDate *time.Time
	SubtotalMinor   int64
	TaxMinor        int64
	TipMinor        int64
	TotalMinor      int64
	Currency        string
	PaymentMethod   string
	Last4           string
	LineItems       []LineItem
	RawJSON         []byte // full vendor response, kept for audit
	ConfidenceScore float64
}

// ReceiptOCR is the port; local synthesizes plausible output, Mindee
// adapter calls https://api.mindee.net.
type ReceiptOCR interface {
	Parse(ctx context.Context, fileName, contentType string, data []byte) (*ReceiptResult, error)
}

// InvoiceResult mirrors ReceiptResult for vendor invoices.
type InvoiceResult struct {
	VendorName      string
	VendorAddress   string
	VendorTaxID     string
	InvoiceNumber   string
	InvoiceDate     *time.Time
	DueDate         *time.Time
	SubtotalMinor   int64
	TaxMinor        int64
	TotalMinor      int64
	Currency        string
	LineItems       []LineItem
	RawJSON         []byte
	ConfidenceScore float64
}

// InvoiceOCR is the invoice-flavored port.
type InvoiceOCR interface {
	Parse(ctx context.Context, fileName, contentType string, data []byte) (*InvoiceResult, error)
}

// ErrUnsupportedDoc is returned when a file isn't a receipt/invoice
// the adapter can recognize.
var ErrUnsupportedDoc = errors.New("enrichment: unsupported document")
