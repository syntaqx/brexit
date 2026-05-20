// Package local synthesizes plausible-looking OCR output without any
// external dependency. It returns the same shape Mindee returns so the
// rest of the platform doesn't care which adapter ran.
package local

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"time"

	"github.com/syntaqx/brexit/internal/ports/enrichment"
)

type ReceiptAdapter struct{}

var _ enrichment.ReceiptOCR = (*ReceiptAdapter)(nil)

func NewReceipt() *ReceiptAdapter { return &ReceiptAdapter{} }

// Parse returns a deterministic synthesized result keyed by the file
// contents - same file in always produces the same output, which makes
// demos reproducible.
func (a *ReceiptAdapter) Parse(ctx context.Context, fileName, contentType string, data []byte) (*enrichment.ReceiptResult, error) {
	seed := sha256.Sum256(data)
	pick := func(slice []string) string { return slice[binary.BigEndian.Uint32(seed[:4])%uint32(len(slice))] }
	merchants := []string{"BLUE BOTTLE COFFEE", "WHOLE FOODS MARKET", "UNITED AIRLINES", "AWS BILLING", "FIGMA INC"}
	merchant := pick(merchants)
	total := int64(binary.BigEndian.Uint32(seed[4:8])%9900) + 100 // 1.00 – 100.00 USD
	tax := total * 8 / 100
	subtotal := total - tax
	now := time.Now().UTC().Truncate(24 * time.Hour)
	return &enrichment.ReceiptResult{
		MerchantName:    merchant,
		TransactionDate: &now,
		SubtotalMinor:   subtotal,
		TaxMinor:        tax,
		TotalMinor:      total,
		Currency:        "USD",
		Last4:           "4242",
		LineItems:       LineItems(merchant, subtotal),
		ConfidenceScore: 0.92,
	}, nil
}

// LineItems helper kept exported so seed fixtures can build receipts
// with the same shape the OCR adapter would produce.
func LineItems(merchant string, subtotal int64) []enrichment.LineItem {
	return []enrichment.LineItem{
		{Description: merchant + " line item", Quantity: 1, UnitPrice: subtotal, Total: subtotal},
	}
}

type InvoiceAdapter struct{}

var _ enrichment.InvoiceOCR = (*InvoiceAdapter)(nil)

func NewInvoice() *InvoiceAdapter { return &InvoiceAdapter{} }

func (a *InvoiceAdapter) Parse(ctx context.Context, fileName, contentType string, data []byte) (*enrichment.InvoiceResult, error) {
	seed := sha256.Sum256(data)
	total := int64(binary.BigEndian.Uint32(seed[8:12])%900000) + 10000
	tax := total * 8 / 100
	subtotal := total - tax
	issued := time.Now().UTC().Truncate(24 * time.Hour)
	due := issued.AddDate(0, 0, 30)
	return &enrichment.InvoiceResult{
		VendorName:    "Acme Software, Inc.",
		InvoiceNumber: "INV-2024-0001",
		InvoiceDate:   &issued,
		DueDate:       &due,
		SubtotalMinor: subtotal,
		TaxMinor:      tax,
		TotalMinor:    total,
		Currency:      "USD",
		LineItems: []enrichment.LineItem{
			{Description: "Software subscription", Quantity: 1, UnitPrice: subtotal, Total: subtotal},
		},
		ConfidenceScore: 0.88,
	}, nil
}
