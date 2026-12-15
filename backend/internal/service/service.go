// Package service holds the business rules: registering and activating
// devices, creating invoices and sending them to KRA, and retrying sends
// that failed.
package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"strings"
	"time"

	"github.com/X-culture24/avertis_revpay/backend/internal/kra"
	"github.com/X-culture24/avertis_revpay/backend/internal/model"
	"github.com/X-culture24/avertis_revpay/backend/internal/receipt"
	"github.com/X-culture24/avertis_revpay/backend/internal/store"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"
)

// Problem is a rule the request broke: shown to the user, status 400 unless
// Status says otherwise.
type Problem struct {
	Status  int
	Message string
	Code    string // machine-readable reason, e.g. invoice_limit_reached
	Fields  map[string]string
}

func (p *Problem) Error() string { return p.Message }

func bad(msg string) *Problem { return &Problem{Status: 400, Message: msg} }

type Service struct {
	Store *store.Store
	KRA   kra.Client
	Log   *slog.Logger
	// MaxOfflineHours: KRA's rule that a device offline longer than this
	// may not issue invoices; 0 turns the check off (development).
	MaxOfflineHours float64
	Now             func() time.Time
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

var (
	tinRE    = regexp.MustCompile(`^[A-Z0-9]{11}$`)
	custTIN  = regexp.MustCompile(`^[A-Z0-9]{11}$`)
	bhfRE    = regexp.MustCompile(`^\d{2}$`)
	emailRE  = regexp.MustCompile(`^[^@\s]+@[^@\s]+\.[^@\s]+$`)
	serialRE = regexp.MustCompile(`^[A-Za-z0-9._-]{3,50}$`)
)

func ValidTIN(t string) bool       { return tinRE.MatchString(t) }
func ValidEmail(e string) bool     { return emailRE.MatchString(e) }
func ValidSerial(s string) bool    { return serialRE.MatchString(s) }
func NormalizeTIN(t string) string { return strings.ToUpper(strings.TrimSpace(t)) }

// NormalizeBhfID is KRA's 2-character branch ID: empty means the head office
// (00), and the 3-digit form the app used before ("000", "001") is shortened.
func NormalizeBhfID(b string) string {
	b = strings.TrimSpace(b)
	switch {
	case b == "":
		return "00"
	case len(b) == 3 && b[0] == '0':
		return b[1:]
	}
	return b
}

// ---- devices ----

// ActivateDevice initialises the device with KRA and stores its CMC key.
// VSCU devices need no CMC key and are activated directly. On failure the
// device is marked failed and the KRA error returned.
func (s *Service) ActivateDevice(ctx context.Context, c model.Company, d model.Device) (model.Device, error) {
	if d.DeviceType == "vscu" {
		if err := s.Store.ActivateDevice(ctx, s.Store.Pool, d.ID, store.DeviceInfo{}); err != nil {
			return d, err
		}
		return s.Store.Device(ctx, s.Store.Pool, c.ID, d.ID)
	}
	res, err := s.KRA.InitDevice(ctx, c.ID, d.TIN, d.BhfID, d.SerialNumber)
	if err != nil {
		s.Log.Warn("device init failed", "device", d.SerialNumber, "err", err)
		_ = s.Store.SetDeviceStatus(ctx, s.Store.Pool, d.ID, "failed", false)
		return d, &Problem{Status: 502, Message: "KRA could not register the device: " + err.Error(), Code: "kra_init_failed"}
	}
	err = s.Store.InTx(ctx, func(tx pgx.Tx) error {
		info := store.DeviceInfo{CMCKey: res.CMCKey, SdcID: res.SdcID, MrcNo: res.MrcNo, DeviceID: res.DeviceID}
		if err := s.Store.ActivateDevice(ctx, tx, d.ID, info); err != nil {
			return err
		}
		if c.Status == "pending" || c.Status == "pending_approval" {
			return s.Store.SetCompanyStatus(ctx, tx, c.ID, "active")
		}
		return nil
	})
	if err != nil {
		return d, err
	}
	return s.Store.Device(ctx, s.Store.Pool, c.ID, d.ID)
}

// NewDevice is a device registration request.
type NewDevice struct {
	SerialNumber    string
	DeviceName      string
	DeviceType      string
	IntegrationType string
	BhfID           string
	POSVersion      string
}

// RegisterDevice adds a device to the company and initialises it with KRA.
func (s *Service) RegisterDevice(ctx context.Context, c model.Company, in NewDevice) (model.Device, error) {
	in.DeviceType = strings.ToLower(strings.TrimSpace(in.DeviceType))
	if in.DeviceType == "" {
		in.DeviceType = "oscu"
	}
	if in.DeviceType != "oscu" && in.DeviceType != "vscu" {
		return model.Device{}, bad("device_type must be oscu or vscu")
	}
	in.BhfID = NormalizeBhfID(in.BhfID)
	if !bhfRE.MatchString(in.BhfID) {
		return model.Device{}, bad("Branch ID must be 2 digits, e.g. 00 for the head office")
	}
	if in.SerialNumber == "" {
		in.SerialNumber = fmt.Sprintf("REV-%s-%s-%s", c.TIN, s.now().Format("20060102"), strings.ToUpper(uuid.NewString()[:6]))
	}
	if !ValidSerial(in.SerialNumber) {
		return model.Device{}, bad("Serial number may only use letters, digits, '.', '_' and '-' (3–50 characters)")
	}
	if in.DeviceName == "" {
		in.DeviceName = c.CompanyName + " - " + strings.ToUpper(in.DeviceType)
	}
	if in.IntegrationType == "" {
		in.IntegrationType = "mobile_app"
	}
	if in.POSVersion == "" {
		in.POSVersion = "1.0"
	}
	var d model.Device
	err := s.Store.InTx(ctx, func(tx pgx.Tx) error {
		if taken, err := s.Store.SerialTaken(ctx, tx, in.SerialNumber); err != nil {
			return err
		} else if taken {
			return bad("A device with this serial number already exists")
		}
		var err error
		d, err = s.Store.CreateDevice(ctx, tx, model.Device{CompanyID: c.ID, DeviceType: in.DeviceType,
			IntegrationType: in.IntegrationType, TIN: c.TIN, BhfID: in.BhfID, SerialNumber: in.SerialNumber,
			DeviceName: in.DeviceName, POSVersion: in.POSVersion})
		return err
	})
	if err != nil {
		return d, err
	}
	activated, err := s.ActivateDevice(ctx, c, d)
	if err != nil {
		var p *Problem
		if errors.As(err, &p) {
			// The device is saved (status failed); it can be activated later.
			reloaded, _ := s.Store.Device(ctx, s.Store.Pool, c.ID, d.ID)
			return reloaded, err
		}
		return d, err
	}
	return activated, nil
}

// SyncResult is the outcome of a device sync.
type SyncResult struct {
	Device    model.Device
	KRAStatus string // online | offline | batch
	Message   string
}

// SyncDevice checks the device's link with KRA and records the sync time.
func (s *Service) SyncDevice(ctx context.Context, c model.Company, d model.Device) (SyncResult, error) {
	if d.DeviceType == "oscu" && !d.HasCMCKey() {
		_ = s.Store.SetDeviceStatus(ctx, s.Store.Pool, d.ID, d.Status, true)
		return SyncResult{}, &Problem{Status: 400, Message: "Device is not registered with KRA. Activate it first.", Code: "requires_registration"}
	}
	res := SyncResult{}
	status := d.Status
	switch d.DeviceType {
	case "vscu":
		status, res.KRAStatus, res.Message = "active", "batch", "VSCU device synced. Ready for batch processing."
	default:
		if s.KRA.VerifyDevice(ctx, d) {
			status, res.KRAStatus, res.Message = "active", "online", "Device synced. Ready for real-time invoicing."
		} else {
			res.KRAStatus, res.Message = "offline", "KRA is unreachable. Invoices will be queued and retried."
		}
	}
	// Only a successful check counts as a sync for the 24-hour offline rule.
	if err := s.Store.SetDeviceStatus(ctx, s.Store.Pool, d.ID, status, res.KRAStatus != "offline"); err != nil {
		return res, err
	}
	var err error
	res.Device, err = s.Store.Device(ctx, s.Store.Pool, c.ID, d.ID)
	return res, err
}

// ---- invoices ----

// NewInvoice is an invoice as the app sends it.
type NewInvoice struct {
	CustomerName      string
	CustomerTIN       string
	PaymentType       string
	ReceiptType       string
	TransactionType   string
	Currency          string
	IsCopy            bool
	OriginalReceiptNo string
	TransactionDate   *time.Time
	// Credit notes (TransactionType "refund"): the approved sale they
	// reverse and KRA's credit note reason code (see RefundReasons).
	// Reverse invoices (TransactionType "purchase"): the customer fields
	// hold the seller; SupplierInvoiceNo is the seller's number, if any.
	OriginalInvoiceID *uuid.UUID
	RefundReason      string
	SupplierInvoiceNo string
	// OriginalExternalRef names the sale by the caller's reference instead.
	OriginalExternalRef string
	// TotalAmount, when given, must equal the items plus tax (to the cent).
	TotalAmount *decimal.Decimal
	Items       []NewItem
	// ExternalRef is the caller's own reference (POS receipt, ERP document):
	// sending it again returns the first invoice instead of a new one.
	ExternalRef string
	Source      string // app | api | import
	// Defer queues the invoice for the background sender instead of
	// waiting for KRA (batches and imports).
	Defer bool
}

type NewItem struct {
	ItemCode      string
	ItemName      string
	Quantity      decimal.Decimal
	UnitPrice     decimal.Decimal
	TaxType       string
	UnitOfMeasure string
}

var (
	paymentTypes     = model.PaymentCodes
	receiptTypes     = map[string]bool{"normal": true, "copy": true, "proforma": true, "training": true}
	transactionTypes = map[string]bool{"sale": true, "refund": true, "purchase": true}
)

// RefundReasons are KRA's credit note reasons (code class 32, OSCU spec 4.17).
var RefundReasons = map[string]string{
	"01": "Missing quantity", "02": "Missing data", "03": "Damaged", "04": "Wasted", "05": "Raw material shortage",
	"06": "Refund",
}

// buildInvoice validates the request and works out line and invoice totals.
// Tax rates come from the tax type, never from the client.
func buildInvoice(in NewInvoice) (model.Invoice, error) {
	inv := model.Invoice{
		CustomerName: strings.TrimSpace(in.CustomerName), CustomerTIN: NormalizeTIN(in.CustomerTIN),
		PaymentType: strings.ToUpper(strings.TrimSpace(in.PaymentType)), ReceiptType: strings.ToLower(strings.TrimSpace(in.ReceiptType)),
		TransactionType: strings.ToLower(strings.TrimSpace(in.TransactionType)), Currency: strings.ToUpper(strings.TrimSpace(in.Currency)),
		IsCopy: in.IsCopy, OriginalReceiptNo: strings.TrimSpace(in.OriginalReceiptNo),
		OriginalInvoiceID: in.OriginalInvoiceID, RefundReason: strings.TrimSpace(in.RefundReason),
		ExternalRef: strings.TrimSpace(in.ExternalRef), Source: in.Source,
		SupplierInvoiceNo: strings.TrimSpace(in.SupplierInvoiceNo),
	}
	if inv.Source == "" {
		inv.Source = "app"
	}
	if inv.PaymentType == "" {
		inv.PaymentType = "CASH"
	}
	if inv.ReceiptType == "" {
		inv.ReceiptType = "normal"
	}
	if inv.TransactionType == "" {
		inv.TransactionType = "sale"
	}
	if inv.Currency == "" {
		inv.Currency = "KES"
	}
	fields := map[string]string{}
	if _, ok := paymentTypes[inv.PaymentType]; !ok {
		fields["payment_type"] = "Must be one of CASH, CARD, MOBILE, BANK, CREDIT, CASH_CREDIT, OTHER"
	}
	if !receiptTypes[inv.ReceiptType] {
		fields["receipt_type"] = "Must be one of normal, copy, proforma, training"
	}
	if !transactionTypes[inv.TransactionType] {
		fields["transaction_type"] = "Must be sale, refund or purchase"
	}
	if inv.CustomerTIN != "" && !custTIN.MatchString(inv.CustomerTIN) {
		fields["customer_tin"] = "Customer PIN must be 11 letters or digits"
	}
	if len(inv.CustomerName) > 200 {
		fields["customer_name"] = "At most 200 characters"
	}
	if len(inv.ExternalRef) > 100 {
		fields["external_ref"] = "At most 100 characters"
	}
	if len(inv.Currency) != 3 {
		fields["currency"] = "Must be a 3-letter currency code"
	}
	// KRA: copies must reference the original receipt, and only copies may.
	if inv.IsCopy && inv.OriginalReceiptNo == "" {
		fields["original_receipt_no"] = "Copy receipts must reference the original receipt number"
	}
	refund := inv.TransactionType == "refund"
	if !inv.IsCopy && !refund && inv.OriginalReceiptNo != "" {
		fields["original_receipt_no"] = "Only copy receipts may have an original receipt number"
	}
	if refund {
		inv.OriginalReceiptNo = "" // set from the original invoice
		if inv.OriginalInvoiceID == nil && strings.TrimSpace(in.OriginalExternalRef) == "" {
			fields["original_invoice_id"] = "A credit note must name the invoice it reverses"
		}
		if _, ok := RefundReasons[inv.RefundReason]; !ok {
			fields["refund_reason"] = "Choose a KRA refund reason"
		}
	} else if inv.OriginalInvoiceID != nil || inv.RefundReason != "" || in.OriginalExternalRef != "" {
		fields["transaction_type"] = "Only credit notes (refund) may reference an invoice or a refund reason"
	}
	if inv.TransactionType == "purchase" {
		// A reverse invoice: the business records what it bought from a
		// seller who cannot issue an eTIMS invoice.
		if inv.CustomerName == "" {
			fields["customer_name"] = "Enter the seller's name"
		}
		if inv.IsCopy || inv.ReceiptType != "normal" {
			fields["receipt_type"] = "A reverse invoice is always a normal receipt"
		}
		if len(inv.SupplierInvoiceNo) > 50 {
			fields["supplier_invoice_no"] = "At most 50 characters"
		}
	} else if inv.SupplierInvoiceNo != "" {
		fields["supplier_invoice_no"] = "Only reverse invoices (purchase) have a seller's invoice number"
	}
	if len(in.Items) == 0 {
		fields["items"] = "Invoice must contain at least one item"
	}
	if len(in.Items) > 500 {
		fields["items"] = "At most 500 items"
	}
	hundred := decimal.NewFromInt(100)
	for i, it := range in.Items {
		key := fmt.Sprintf("items[%d]", i)
		code, name := strings.TrimSpace(it.ItemCode), strings.TrimSpace(it.ItemName)
		tax := strings.ToUpper(strings.TrimSpace(it.TaxType))
		if tax == "" {
			tax = model.DefaultTaxType
		}
		rate, ok := model.TaxRates[tax]
		switch {
		case name == "":
			fields[key] = "Item name is required"
		case len(name) > 200 || len(code) > 50:
			fields[key] = "Item name (200) or code (50) is too long"
		case !it.Quantity.IsPositive():
			fields[key] = "Quantity must be greater than 0"
		case it.Quantity.Exponent() < -3:
			fields[key] = "Quantity has at most 3 decimal places"
		case it.UnitPrice.IsNegative():
			fields[key] = "Unit price cannot be negative"
		case !ok:
			fields[key] = "Tax type must be A (exempt), B (16%), C (0%), D (non-VAT) or E (8%)"
		}
		if code == "" {
			code = fmt.Sprintf("ITEM%03d", i+1)
		}
		uom := strings.ToUpper(strings.TrimSpace(it.UnitOfMeasure))
		if uom == "" {
			uom = "PCS"
		}
		price := it.UnitPrice.Round(2)
		total := it.Quantity.Mul(price).Round(2)
		taxAmt := total.Mul(rate).Div(hundred).Round(2)
		inv.Items = append(inv.Items, model.InvoiceItem{ItemCode: code, ItemName: name, Quantity: it.Quantity,
			UnitPrice: price, TotalPrice: total, TaxType: tax, TaxRate: rate, TaxAmount: taxAmt, UnitOfMeasure: uom})
		inv.TotalAmount = inv.TotalAmount.Add(total).Add(taxAmt)
		inv.TaxAmount = inv.TaxAmount.Add(taxAmt)
	}
	if len(fields) > 0 {
		return inv, &Problem{Status: 400, Message: "Please correct the highlighted fields.", Fields: fields}
	}
	if in.TotalAmount != nil && in.TotalAmount.Sub(inv.TotalAmount).Abs().GreaterThan(decimal.New(1, -2)) {
		return inv, bad(fmt.Sprintf("Total amount %s does not match the items plus tax (%s)", in.TotalAmount.StringFixed(2), inv.TotalAmount.StringFixed(2)))
	}
	if inv.TransactionType != "refund" && !inv.TotalAmount.IsPositive() {
		return inv, bad("The total must be more than zero")
	}
	if inv.TotalAmount.GreaterThanOrEqual(decimal.New(1, 10)) {
		return inv, bad("Total amount is too large")
	}
	return inv, nil
}

// CreateInvoice checks the device rules, saves the invoice with a
// new invoice number and, for OSCU devices, sends it to KRA straight away.
// A send that fails for a retryable reason goes in the retry queue.
// checkCredit validates a credit note against the sale it reverses: the sale
// must belong to the company, be approved by KRA and not itself be a credit
// note, and all credit notes together may not exceed its total. It copies
// the sale's number and customer onto the credit note.
func (s *Service) checkCredit(ctx context.Context, tx pgx.Tx, c model.Company, inv *model.Invoice) (*Problem, error) {
	sale, err := s.Store.Invoice(ctx, tx, c.ID, *inv.OriginalInvoiceID)
	if errors.Is(err, store.ErrNotFound) {
		return &Problem{Status: 400, Message: "The invoice to credit was not found.", Fields: map[string]string{"original_invoice_id": "Not found"}}, nil
	}
	if err != nil {
		return nil, err
	}
	if sale.TransactionType == "refund" {
		return &Problem{Status: 400, Message: "A credit note cannot itself be credited.", Code: "invalid"}, nil
	}
	if sale.TransactionType != "sale" {
		return &Problem{Status: 400, Message: "Only sales can be credited.", Code: "invalid"}, nil
	}
	if sale.Status != "confirmed" {
		return &Problem{Status: 400, Message: "Only invoices approved by KRA can be credited.", Code: "invalid"}, nil
	}
	credited, err := s.Store.CreditedTotal(ctx, tx, sale.ID)
	if err != nil {
		return nil, err
	}
	if left := sale.TotalAmount.Sub(credited); inv.TotalAmount.GreaterThan(left) {
		return &Problem{Status: 400, Code: "invalid",
			Message: fmt.Sprintf("A credit note cannot exceed what is left to credit on %s: %s %s.", sale.InvoiceNo, sale.Currency, left.StringFixed(2))}, nil
	}
	inv.OriginalReceiptNo = sale.ReceiptNo
	if inv.OriginalReceiptNo == "" {
		inv.OriginalReceiptNo = sale.InvoiceNo
	}
	inv.OriginalKRAInvcNo = sale.KRAInvcNo
	if inv.CustomerName == "" {
		inv.CustomerName = sale.CustomerName
	}
	if inv.CustomerTIN == "" {
		inv.CustomerTIN = sale.CustomerTIN
	}
	inv.PaymentType = sale.PaymentType
	return nil, nil
}

// CreateInvoice issues an invoice (see Issue); a repeated external reference
// returns the first invoice.
func (s *Service) CreateInvoice(ctx context.Context, c model.Company, in NewInvoice) (model.Invoice, error) {
	inv, _, err := s.Issue(ctx, c, in)
	return inv, err
}

// Issue validates and saves the invoice with a new invoice number and, for
// OSCU devices, sends it to KRA straight away (unless Defer). duplicate is
// true when an invoice with the same external reference already existed: it
// is returned unchanged and nothing is sent.
func (s *Service) Issue(ctx context.Context, c model.Company, in NewInvoice) (inv model.Invoice, duplicate bool, err error) {
	inv, err = buildInvoice(in)
	if err != nil {
		return inv, false, err
	}
	if inv.ExternalRef != "" {
		if prev, err := s.Store.InvoiceByRef(ctx, s.Store.Pool, c.ID, inv.ExternalRef); err == nil {
			return prev, true, nil
		} else if !errors.Is(err, store.ErrNotFound) {
			return inv, false, err
		}
	}
	if inv.TransactionType == "refund" && inv.OriginalInvoiceID == nil {
		sale, err := s.Store.InvoiceByRef(ctx, s.Store.Pool, c.ID, strings.TrimSpace(in.OriginalExternalRef))
		if errors.Is(err, store.ErrNotFound) {
			return inv, false, &Problem{Status: 400, Message: "The invoice to credit was not found.", Fields: map[string]string{"original_external_ref": "Not found"}}
		} else if err != nil {
			return inv, false, err
		}
		inv.OriginalInvoiceID = &sale.ID
	}
	inv, err = s.create(ctx, c, inv, in)
	if err != nil && inv.ExternalRef != "" && isUniqueViolation(err) {
		// The same reference was sent twice at once: the other request won.
		prev, perr := s.Store.InvoiceByRef(ctx, s.Store.Pool, c.ID, inv.ExternalRef)
		if perr == nil {
			return prev, true, nil
		}
	}
	return inv, false, err
}

func isUniqueViolation(err error) bool { return err != nil && strings.Contains(err.Error(), "23505") }

func (s *Service) create(ctx context.Context, c model.Company, inv model.Invoice, in NewInvoice) (model.Invoice, error) {
	now := s.now()
	var device model.Device
	err := s.Store.InTx(ctx, func(tx pgx.Tx) error {
		var err error
		device, err = s.Store.ActiveDevice(ctx, tx, c.ID, true)
		if errors.Is(err, store.ErrNotFound) {
			return &Problem{Status: 400, Message: "No active device. Register or activate a device first.", Code: "no_active_device"}
		}
		if err != nil {
			return err
		}
		if p := s.checkDevice(device, now); p != nil {
			return p
		}
		inv.InvoiceNo, err = s.Store.NextInvoiceNo(ctx, tx, device, now)
		if err != nil {
			return err
		}
		inv.KRAInvcNo, err = s.Store.NextKRAInvcNo(ctx, tx, device.ID, inv.TransactionType == "purchase")
		if err != nil {
			return err
		}
		if inv.TransactionType == "refund" {
			if p, err := s.checkCredit(ctx, tx, c, &inv); p != nil || err != nil {
				if p != nil {
					return p
				}
				return err
			}
		}
		inv.DeviceID, inv.CompanyID, inv.TIN = device.ID, c.ID, c.TIN
		inv.TransactionDate = now
		if in.TransactionDate != nil && !in.TransactionDate.After(now.Add(5*time.Minute)) {
			inv.TransactionDate = *in.TransactionDate
		}
		return s.Store.CreateInvoice(ctx, tx, &inv)
	})
	if err != nil {
		return inv, err
	}
	inv.Device = &device
	if device.DeviceType == "vscu" || in.Defer {
		// VSCU invoices, batches and imports go to KRA in the background.
		reason := "VSCU batch submission"
		if device.DeviceType != "vscu" {
			reason = "Queued (" + inv.Source + ")"
		}
		if err := s.Store.QueueRetry(ctx, s.Store.Pool, inv.ID, now, reason); err != nil {
			return inv, err
		}
		return s.Store.Invoice(ctx, s.Store.Pool, c.ID, inv.ID)
	}
	if err := s.submit(ctx, &inv, device, false, 0); err != nil {
		return inv, err
	}
	return s.Store.Invoice(ctx, s.Store.Pool, c.ID, inv.ID)
}

// checkDevice applies KRA's device rules: certified, active, CMC key, and
// synced within the offline limit.
func (s *Service) checkDevice(d model.Device, now time.Time) *Problem {
	switch {
	case !d.IsCertified:
		return &Problem{Status: 400, Message: "Device is not certified by KRA", Code: "device_not_certified"}
	case d.DeviceType == "oscu" && !d.HasCMCKey():
		return &Problem{Status: 400, Message: "Device is missing its KRA CMC key. Activate it again.", Code: "device_not_registered"}
	}
	if s.MaxOfflineHours > 0 {
		if d.LastSync == nil {
			return &Problem{Status: 400, Message: "Device has never synced with KRA. Sync the device first.", Code: "device_offline"}
		}
		if h := now.Sub(*d.LastSync).Hours(); h > s.MaxOfflineHours {
			return &Problem{Status: 400, Code: "device_offline", Message: fmt.Sprintf(
				"Device offline for %d hours. KRA allows at most %.0f hours. Sync the device before creating invoices.", int(h), s.MaxOfflineHours)}
		}
	}
	return nil
}

// Backoff before retry attempt n (1-based): 1, 2, 4 … minutes, at most an hour.
func Backoff(attempt int) time.Duration {
	d := time.Minute << max(attempt-1, 0)
	if d > time.Hour || d <= 0 {
		return time.Hour
	}
	return d
}

// MaxAttempts is how many sends the retry queue makes before giving up.
const MaxAttempts = 5

// submit sends inv to KRA and saves the result. attempts is how many
// retry-queue attempts have been made (0 on the first send).
func (s *Service) submit(ctx context.Context, inv *model.Invoice, d model.Device, retry bool, attempts int) error {
	res := s.KRA.Send(ctx, *inv, d, retry)
	now := s.now()
	if res.OK {
		inv.Status, inv.ErrorMessage = "confirmed", ""
		inv.InternalData, inv.ReceiptSignature = res.InternalData, res.Signature
		inv.SCUReceiptNo, inv.SCUTotalReceiptNo, inv.SCUDateTime, inv.SCUID = res.CurRcptNo, res.TotRcptNo, res.SDCDateTime, d.SdcID
		inv.ReceiptNo = receipt.CUInvoiceNo(*inv)
		inv.SyncedAt = &now
		inv.QRCodeData = receipt.QRData(*inv, d)
		if err := s.Store.SaveKRAResult(ctx, s.Store.Pool, inv); err != nil {
			return err
		}
		s.emit(ctx, *inv, "invoice.confirmed")
		return nil
	}
	inv.ErrorMessage = res.ErrorMessage
	if inv.ErrorMessage == "" {
		inv.ErrorMessage = "KRA submission failed"
	}
	if res.Retryable && attempts < MaxAttempts {
		inv.Status = "retry"
		if err := s.Store.SaveKRAResult(ctx, s.Store.Pool, inv); err != nil {
			return err
		}
		return s.Store.QueueRetry(ctx, s.Store.Pool, inv.ID, now.Add(Backoff(attempts+1)), inv.ErrorMessage)
	}
	inv.Status = "failed"
	if err := s.Store.SaveKRAResult(ctx, s.Store.Pool, inv); err != nil {
		return err
	}
	s.emit(ctx, *inv, "invoice.failed")
	if err := s.Store.NotifyCompany(ctx, inv.CompanyID, "Invoice rejected by KRA",
		fmt.Sprintf("Invoice %s was not accepted: %s", inv.InvoiceNo, inv.ErrorMessage), "high"); err != nil {
		s.Log.Warn("notify", "err", err)
	}
	return nil
}

// Resync puts a failed, retrying or pending invoice back in the queue now.
func (s *Service) Resync(ctx context.Context, c model.Company, id uuid.UUID) (model.Invoice, error) {
	var inv model.Invoice
	err := s.Store.InTx(ctx, func(tx pgx.Tx) error {
		var err error
		inv, err = s.Store.Invoice(ctx, tx, c.ID, id)
		if err != nil {
			return err
		}
		if inv.Status != "failed" && inv.Status != "retry" && inv.Status != "pending" {
			return bad("Only failed or pending invoices can be resynced")
		}
		return s.requeue(ctx, tx, &inv, "Manual resync requested")
	})
	return inv, err
}

func (s *Service) requeue(ctx context.Context, tx pgx.Tx, inv *model.Invoice, reason string) error {
	if err := s.Store.QueueRetry(ctx, tx, inv.ID, s.now(), reason); err != nil {
		return err
	}
	// A manual retry starts a fresh run of attempts.
	if _, err := tx.Exec(ctx, `UPDATE kra_retry_queue SET attempt_count=0 WHERE invoice_id=$1 AND status='pending'`, inv.ID); err != nil {
		return err
	}
	return tx.QueryRow(ctx, `UPDATE kra_invoices SET status='retry', retry_count=retry_count+1, updated_at=now()
		WHERE id=$1 RETURNING status, retry_count`, inv.ID).Scan(&inv.Status, &inv.RetryCount)
}

// RetryAllFailed queues every failed or retrying invoice of the company.
func (s *Service) RetryAllFailed(ctx context.Context, c model.Company) (int, error) {
	n := 0
	err := s.Store.InTx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT id FROM kra_invoices WHERE company_id=$1 AND status IN ('failed','retry') FOR UPDATE`, c.ID)
		if err != nil {
			return err
		}
		ids, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
		if err != nil {
			return err
		}
		for _, id := range ids {
			inv := model.Invoice{ID: id}
			if err := s.requeue(ctx, tx, &inv, "Manual retry all requested"); err != nil {
				return err
			}
		}
		n = len(ids)
		return nil
	})
	return n, err
}

// ProcessRetry sends one queued invoice again (called by the worker).
func (s *Service) ProcessRetry(ctx context.Context, job store.RetryJob) error {
	inv, err := s.Store.InvoiceByID(ctx, s.Store.Pool, job.InvoiceID, false)
	if errors.Is(err, store.ErrNotFound) {
		return s.Store.FinishRetry(ctx, s.Store.Pool, job.ID, "failed", nil, "Invoice no longer exists")
	}
	if err != nil {
		return err
	}
	if inv.Status == "confirmed" {
		return s.Store.FinishRetry(ctx, s.Store.Pool, job.ID, "completed", nil, "Already confirmed")
	}
	if inv.Device == nil {
		return s.Store.FinishRetry(ctx, s.Store.Pool, job.ID, "failed", nil, "Device no longer exists")
	}
	d := *inv.Device
	if d.DeviceType == "oscu" && !d.HasCMCKey() {
		inv.Status, inv.ErrorMessage = "failed", "Device is missing its KRA CMC key"
		if err := s.Store.SaveKRAResult(ctx, s.Store.Pool, &inv); err != nil {
			return err
		}
		s.emit(ctx, inv, "invoice.failed")
		return s.Store.FinishRetry(ctx, s.Store.Pool, job.ID, "failed", nil, inv.ErrorMessage)
	}
	// On a retryable error submit moves this (processing) entry back to
	// pending at the next backoff time, keeping its attempt count.
	if err := s.submit(ctx, &inv, d, true, job.Attempts); err != nil {
		return err
	}
	switch inv.Status {
	case "confirmed":
		return s.Store.FinishRetry(ctx, s.Store.Pool, job.ID, "completed", nil, "")
	case "failed":
		return s.Store.FinishRetry(ctx, s.Store.Pool, job.ID, "failed", nil, inv.ErrorMessage)
	}
	return nil
}
