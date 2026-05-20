// Package enrichment wires receipt + invoice OCR + merchant
// enrichment adapter registries. OCR has Mindee + local; merchant
// enrichment is in-house only today (local adapter does the matching
// against the merchants / merchant_aliases tables).
package enrichment

import (
	"github.com/jackc/pgx/v5/pgxpool"

	enrichlocal "github.com/syntaqx/brexit/internal/adapters/enrichment/local"
	enrichmindee "github.com/syntaqx/brexit/internal/adapters/enrichment/mindee"
	"github.com/syntaqx/brexit/internal/ports/enrichment"
)

type AdapterID string

const (
	AdapterLocal            AdapterID = "local"
	AdapterMindeeSandbox    AdapterID = "mindee-sandbox"
	AdapterMindeeProduction AdapterID = "mindee-production"
)

type Deps struct {
	MindeeAPIKey string
	// Pool is used by the in-house merchant enricher. May be nil
	// in tests that do not exercise merchant enrichment.
	Pool *pgxpool.Pool
}

type ReceiptRegistry struct {
	a map[AdapterID]enrichment.ReceiptOCR
}

func (r *ReceiptRegistry) Get(id AdapterID) (enrichment.ReceiptOCR, bool) {
	v, ok := r.a[id]
	return v, ok
}

func (r *ReceiptRegistry) Must(id AdapterID) enrichment.ReceiptOCR {
	v, ok := r.Get(id)
	if !ok {
		panic("enrichment.receipt_ocr: no adapter registered for " + string(id))
	}
	return v
}

type InvoiceRegistry struct {
	a map[AdapterID]enrichment.InvoiceOCR
}

func (r *InvoiceRegistry) Get(id AdapterID) (enrichment.InvoiceOCR, bool) {
	v, ok := r.a[id]
	return v, ok
}

func (r *InvoiceRegistry) Must(id AdapterID) enrichment.InvoiceOCR {
	v, ok := r.Get(id)
	if !ok {
		panic("enrichment.invoice_ocr: no adapter registered for " + string(id))
	}
	return v
}

type Registries struct {
	Receipt  *ReceiptRegistry
	Invoice  *InvoiceRegistry
	Merchant *MerchantRegistry
}

type MerchantRegistry struct {
	a map[AdapterID]enrichment.MerchantEnricher
}

func (r *MerchantRegistry) Get(id AdapterID) (enrichment.MerchantEnricher, bool) {
	v, ok := r.a[id]
	return v, ok
}

func (r *MerchantRegistry) Must(id AdapterID) enrichment.MerchantEnricher {
	v, ok := r.Get(id)
	if !ok {
		panic("enrichment.merchant: no adapter registered for " + string(id))
	}
	return v
}

func New(deps Deps) *Registries {
	receipt := &ReceiptRegistry{a: map[AdapterID]enrichment.ReceiptOCR{
		AdapterLocal: enrichlocal.NewReceipt(),
	}}
	invoice := &InvoiceRegistry{a: map[AdapterID]enrichment.InvoiceOCR{
		AdapterLocal: enrichlocal.NewInvoice(),
	}}
	merchant := &MerchantRegistry{a: map[AdapterID]enrichment.MerchantEnricher{}}
	if deps.Pool != nil {
		merchant.a[AdapterLocal] = enrichlocal.NewMerchant(deps.Pool, 0)
	}
	if deps.MindeeAPIKey != "" {
		mindeeReceipt := enrichmindee.New(deps.MindeeAPIKey)
		mindeeInvoice := enrichmindee.NewInvoice(deps.MindeeAPIKey)
		receipt.a[AdapterMindeeSandbox] = mindeeReceipt
		receipt.a[AdapterMindeeProduction] = mindeeReceipt
		invoice.a[AdapterMindeeSandbox] = mindeeInvoice
		invoice.a[AdapterMindeeProduction] = mindeeInvoice
	}
	return &Registries{Receipt: receipt, Invoice: invoice, Merchant: merchant}
}
