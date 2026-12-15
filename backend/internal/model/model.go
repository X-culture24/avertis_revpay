// Package model holds the records shared by the API, KRA client and
// receipt code. Money is decimal, as NUMERIC in the database.
package model

import (
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
)

type Company struct {
	ID              uuid.UUID `json:"id"`
	CompanyName     string    `json:"company_name"`
	TIN             string    `json:"tin"`
	ContactPerson   string    `json:"contact_person"`
	ContactEmail    string    `json:"contact_email"`
	ContactPhone    string    `json:"contact_phone"`
	BusinessAddress string    `json:"business_address"`
	BusinessType    string    `json:"business_type"`
	Status          string    `json:"status"`
	IsSandbox       bool      `json:"is_sandbox"`
	OnboardingDate  time.Time `json:"onboarding_date"`
	CreatedAt       time.Time `json:"created_at"`
	UpdatedAt       time.Time `json:"updated_at"`
}

type Device struct {
	ID                uuid.UUID  `json:"id"`
	CompanyID         uuid.UUID  `json:"company_id"`
	DeviceType        string     `json:"device_type"` // oscu | vscu
	IntegrationType   string     `json:"integration_type"`
	TIN               string     `json:"tin"`
	BhfID             string     `json:"bhf_id"`
	SerialNumber      string     `json:"serial_number"`
	DeviceName        string     `json:"device_name"`
	POSVersion        string     `json:"pos_version"`
	Status            string     `json:"status"`
	IsCertified       bool       `json:"is_certified"`
	LastSync          *time.Time `json:"last_sync"`
	CertificationDate *time.Time `json:"certification_date"`
	CreatedAt         time.Time  `json:"created_at"`
	CMCKey            string     `json:"-"`      // decrypted; never sent to clients
	SdcID             string     `json:"sdc_id"` // SCU ID from KRA, e.g. KRACU0100000001
	MrcNo             string     `json:"mrc_no"`
}

func (d Device) HasCMCKey() bool { return d.CMCKey != "" }

// DeviceTypeLabel is the long name, as Django's get_device_type_display.
func (d Device) DeviceTypeLabel() string {
	if d.DeviceType == "vscu" {
		return "Virtual Sales Control Unit (VSCU)"
	}
	return "Online Sales Control Unit (OSCU)"
}

type Invoice struct {
	ID                uuid.UUID       `json:"id"`
	InvoiceNo         string          `json:"invoice_no"`
	ReceiptNo         string          `json:"receipt_no"`
	DeviceID          uuid.UUID       `json:"-"`
	CompanyID         uuid.UUID       `json:"-"`
	TIN               string          `json:"tin"`
	TotalAmount       decimal.Decimal `json:"total_amount"`
	TaxAmount         decimal.Decimal `json:"tax_amount"`
	Currency          string          `json:"currency"`
	CustomerTIN       string          `json:"customer_tin"`
	CustomerName      string          `json:"customer_name"`
	PaymentType       string          `json:"payment_type"`
	ReceiptType       string          `json:"receipt_type"`
	TransactionType   string          `json:"transaction_type"`
	QRCodeData        string          `json:"qr_code_data"`
	IsCopy            bool            `json:"is_copy"`
	OriginalReceiptNo string          `json:"original_receipt_no"`
	OriginalInvoiceID *uuid.UUID      `json:"original_invoice_id"` // credit notes: the sale they reverse
	RefundReason      string          `json:"refund_reason"`       // credit notes: KRA refund reason code
	ExternalRef       string          `json:"external_ref"`        // the caller's own reference; unique per business
	// KRA numbering: KRAInvcNo is invcNo (sales and credit notes share one
	// series per device, purchases another); the SCU fields are KRA's answer.
	KRAInvcNo         int64      `json:"kra_invc_no"`
	OriginalKRAInvcNo int64      `json:"original_kra_invc_no"` // credit notes: the sale's invcNo (orgInvcNo)
	SCUReceiptNo      int64      `json:"scu_receipt_no"`
	SCUTotalReceiptNo int64      `json:"scu_total_receipt_no"`
	SCUDateTime       *time.Time `json:"scu_datetime"`
	SCUID             string     `json:"scu_id"`
	// Reverse invoices (TransactionType "purchase"): the customer fields hold
	// the seller, and this is the seller's own invoice number, if any.
	SupplierInvoiceNo string        `json:"supplier_invoice_no"`
	Source            string        `json:"source"` // app | api | import
	InternalData      string        `json:"internal_data"`
	ReceiptSignature  string        `json:"receipt_signature"`
	SyncedAt          *time.Time    `json:"synced_at"`
	ErrorMessage      string        `json:"error_message"`
	Status            string        `json:"status"`
	TransactionDate   time.Time     `json:"transaction_date"`
	RetryCount        int           `json:"retry_count"`
	CreatedAt         time.Time     `json:"created_at"`
	UpdatedAt         time.Time     `json:"updated_at"`
	Items             []InvoiceItem `json:"items"`
	Device            *Device       `json:"device,omitempty"`
}

type InvoiceItem struct {
	ID            uuid.UUID       `json:"id"`
	ItemCode      string          `json:"item_code"`
	ItemName      string          `json:"item_name"`
	Quantity      decimal.Decimal `json:"quantity"`
	UnitPrice     decimal.Decimal `json:"unit_price"`
	TotalPrice    decimal.Decimal `json:"total_price"` // quantity × unit price, before tax
	TaxType       string          `json:"tax_type"`
	TaxRate       decimal.Decimal `json:"tax_rate"`
	TaxAmount     decimal.Decimal `json:"tax_amount"`
	UnitOfMeasure string          `json:"unit_of_measure"`
}

// Tax types and their rates, as KRA's code class 04 (OSCU spec 4.1).
var TaxRates = map[string]decimal.Decimal{
	"A": decimal.Zero,           // exempt
	"B": decimal.NewFromInt(16), // VAT 16%
	"C": decimal.Zero,           // zero rated (0%)
	"D": decimal.Zero,           // non-VAT
	"E": decimal.NewFromInt(8),  // VAT 8%
}

// TaxTypeLabels name the tax types as KRA prints them.
var TaxTypeLabels = map[string]string{"A": "Exempt", "B": "16%", "C": "0%", "D": "Non-VAT", "E": "8%"}

// DefaultTaxType is standard-rated VAT.
const DefaultTaxType = "B"

var PaymentTypeLabels = map[string]string{
	"CASH": "Cash", "CARD": "Credit/Debit Card", "MOBILE": "Mobile Money", "BANK": "Bank", "CREDIT": "Credit",
	"CASH_CREDIT": "Cash/Credit", "OTHER": "Other",
}

// PaymentCodes are KRA's payment method codes (code class 07, OSCU spec 4.11).
var PaymentCodes = map[string]string{
	"CASH": "01", "CREDIT": "02", "CASH_CREDIT": "03", "BANK": "04", "CARD": "05", "MOBILE": "06", "OTHER": "07",
}
