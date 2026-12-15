package service

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"math/big"
	"net"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/X-culture24/avertis_revpay/backend/internal/model"
	"github.com/X-culture24/avertis_revpay/backend/internal/store"
	"github.com/google/uuid"
	"github.com/shopspring/decimal"
)

// ---- API keys ----

const keyAlphabet = "ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz23456789"

func randomString(n int) string {
	b := make([]byte, n)
	max := big.NewInt(int64(len(keyAlphabet)))
	for i := range b {
		x, err := rand.Int(rand.Reader, max)
		if err != nil {
			panic(err)
		}
		b[i] = keyAlphabet[x.Int64()]
	}
	return string(b)
}

// HashKey is how API keys are stored and looked up.
func HashKey(key string) string {
	sum := sha256.Sum256([]byte(key))
	return hex.EncodeToString(sum[:])
}

// CreateAPIKey makes a key for the company. The full key is returned once;
// only its hash is kept. Keys start rvp_test_ in sandbox, rvp_live_ in
// production.
func (s *Service) CreateAPIKey(ctx context.Context, c model.Company, userID int, name string, sandbox bool) (store.APIKey, string, error) {
	name = strings.TrimSpace(name)
	if name == "" || len(name) > 100 {
		return store.APIKey{}, "", &Problem{Status: 400, Message: "Give the key a name (at most 100 characters), e.g. the system that will use it.",
			Fields: map[string]string{"name": "Required"}}
	}
	keys, err := s.Store.APIKeys(ctx, c.ID)
	if err != nil {
		return store.APIKey{}, "", err
	}
	active := 0
	for _, k := range keys {
		if k.RevokedAt == nil {
			active++
		}
	}
	if active >= 10 {
		return store.APIKey{}, "", bad("A business can have at most 10 active API keys. Revoke one you no longer use.")
	}
	mode := "live"
	if sandbox {
		mode = "test"
	}
	key := "rvp_" + mode + "_" + randomString(40)
	k, err := s.Store.CreateAPIKey(ctx, c.ID, userID, name, key[:13], HashKey(key))
	return k, key, err
}

// ---- webhooks ----

// CheckWebhookURL accepts http(s) URLs on public hosts only, so a webhook
// cannot be pointed at the server's own network.
func CheckWebhookURL(raw string) error {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || len(raw) > 500 {
		return &Problem{Status: 400, Message: "Enter a full web address starting with https://", Fields: map[string]string{"url": "Not a valid URL"}}
	}
	host := u.Hostname()
	if strings.EqualFold(host, "localhost") || strings.HasSuffix(strings.ToLower(host), ".local") || strings.HasSuffix(strings.ToLower(host), ".internal") {
		return &Problem{Status: 400, Message: "The webhook must be on a public address.", Fields: map[string]string{"url": "Private address"}}
	}
	if ip := net.ParseIP(host); ip != nil && !PublicIP(ip) {
		return &Problem{Status: 400, Message: "The webhook must be on a public address.", Fields: map[string]string{"url": "Private address"}}
	}
	return nil
}

// PublicIP is false for loopback, private, link-local and similar ranges.
func PublicIP(ip net.IP) bool {
	return !(ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() ||
		ip.IsUnspecified() || ip.IsMulticast() || ip.IsInterfaceLocalMulticast() ||
		(ip.To4() != nil && ip.To4()[0] == 100 && ip.To4()[1]&0xC0 == 64)) // 100.64/10 carrier NAT
}

// SetWebhook saves the company's webhook. A secret is made the first time
// (or when rotate is true) and returned; otherwise secret is "".
func (s *Service) SetWebhook(ctx context.Context, c model.Company, rawURL string, enabled, rotate bool) (secret string, err error) {
	if err := CheckWebhookURL(rawURL); err != nil {
		return "", err
	}
	_, err = s.Store.Webhook(ctx, c.ID)
	if err != nil && err != store.ErrNotFound {
		return "", err
	}
	if err == store.ErrNotFound || rotate {
		secret = "whsec_" + randomString(40)
	}
	return secret, s.Store.SetWebhook(ctx, c.ID, strings.TrimSpace(rawURL), secret, enabled)
}

// InvoiceEvent is the webhook body for an invoice event.
func InvoiceEvent(event string, v model.Invoice) map[string]any {
	return map[string]any{
		"id": uuid.NewString(), "event": event, "created_at": time.Now().UTC(),
		"data": map[string]any{
			"id": v.ID, "external_ref": v.ExternalRef, "invoice_no": v.InvoiceNo, "receipt_no": v.ReceiptNo,
			"status": v.Status, "transaction_type": v.TransactionType, "total_amount": v.TotalAmount.StringFixed(2),
			"tax_amount": v.TaxAmount.StringFixed(2), "currency": v.Currency, "customer_name": v.CustomerName,
			"customer_tin": v.CustomerTIN, "receipt_signature": v.ReceiptSignature, "internal_data": v.InternalData,
			"qr_code_data": v.QRCodeData, "error_message": v.ErrorMessage, "synced_at": v.SyncedAt,
			"original_invoice_id": v.OriginalInvoiceID, "source": v.Source,
		},
	}
}

// emit queues a webhook event for the invoice; failures are only logged.
func (s *Service) emit(ctx context.Context, v model.Invoice, event string) {
	if _, err := s.Store.EnqueueWebhook(ctx, s.Store.Pool, v.CompanyID, event, &v.ID, InvoiceEvent(event, v), false); err != nil {
		s.Log.Warn("webhook: enqueue", "invoice", v.ID, "err", err)
	}
}

// ---- imports ----

// Sheet is an uploaded table: a header row, then data rows.
type Sheet struct {
	Header []string
	Rows   [][]string
}

func (t Sheet) col(names ...string) int {
	for i, h := range t.Header {
		h = strings.ToLower(strings.TrimSpace(strings.ReplaceAll(h, " ", "_")))
		for _, n := range names {
			if h == n {
				return i
			}
		}
	}
	return -1
}

func cell(row []string, i int) string {
	if i < 0 || i >= len(row) {
		return ""
	}
	return strings.TrimSpace(row[i])
}

func blank(row []string) bool {
	for _, c := range row {
		if strings.TrimSpace(c) != "" {
			return false
		}
	}
	return true
}

func parseNumber(s string) (decimal.Decimal, error) {
	s = strings.NewReplacer(",", "", "KES", "", "KSh", "", " ", "").Replace(s)
	return decimal.NewFromString(s)
}

// InvoiceColumns is the invoice import template, in order.
var InvoiceColumns = []string{"reference", "customer_name", "customer_pin", "payment_type", "item_code", "item_name",
	"quantity", "unit_price", "tax_type", "unit"}

// ItemColumns is the item import template, in order.
var ItemColumns = []string{"item_code", "item_name", "unit_price", "tax_type", "unit", "category"}

// RowError is a problem with one row of an upload (row numbers as in the
// spreadsheet, the header being row 1).
type RowError struct {
	Row     int    `json:"row"`
	Ref     string `json:"reference,omitempty"`
	Message string `json:"message"`
}

// ImportedInvoice is one invoice of an import: what will be (or was) issued.
type ImportedInvoice struct {
	Ref       string          `json:"reference"`
	Customer  string          `json:"customer"`
	Items     int             `json:"items"`
	Total     decimal.Decimal `json:"total"`
	Tax       decimal.Decimal `json:"tax"`
	Rows      []int           `json:"rows"`
	Status    string          `json:"status"` // ready | error | duplicate | queued | confirmed | failed
	Error     string          `json:"error,omitempty"`
	InvoiceID *uuid.UUID      `json:"invoice_id,omitempty"`
	InvoiceNo string          `json:"invoice_no,omitempty"`
	in        NewInvoice
}

type ImportResult struct {
	Invoices   []ImportedInvoice `json:"invoices"`
	RowErrors  []RowError        `json:"row_errors"`
	Ready      int               `json:"ready"`
	Duplicates int               `json:"duplicates"`
	Errors     int               `json:"errors"`
	Issued     int               `json:"issued"`
	Total      decimal.Decimal   `json:"total"`
	DryRun     bool              `json:"dry_run"`
}

// MaxImportRows caps one upload.
const MaxImportRows = 5000

// ImportInvoices reads invoice rows (one row per item, rows with the same
// reference make one invoice). With dryRun it only checks them; otherwise it
// issues every valid invoice, queued for KRA in the background. The
// reference is kept as the invoice's external reference, so uploading the
// same file twice does not issue anything twice.
func (s *Service) ImportInvoices(ctx context.Context, c model.Company, t Sheet, dryRun bool) (ImportResult, error) {
	res := ImportResult{DryRun: dryRun, RowErrors: []RowError{}, Invoices: []ImportedInvoice{}}
	cRef, cName, cItem := t.col("reference", "ref", "invoice_ref", "receipt_no"), t.col("item_name", "item", "description"), t.col("item_code", "code")
	cQty, cPrice := t.col("quantity", "qty"), t.col("unit_price", "price")
	cCust, cPIN, cPay := t.col("customer_name", "customer"), t.col("customer_pin", "customer_tin", "pin"), t.col("payment_type", "payment")
	cTax, cUnit := t.col("tax_type", "tax"), t.col("unit", "unit_of_measure", "uom")
	missing := []string{}
	for name, i := range map[string]int{"reference": cRef, "item_name": cName, "quantity": cQty, "unit_price": cPrice} {
		if i < 0 {
			missing = append(missing, name)
		}
	}
	if len(missing) > 0 {
		sort.Strings(missing)
		return res, bad("The file is missing these columns: " + strings.Join(missing, ", ") + ". Download the template to see the layout.")
	}
	if len(t.Rows) > MaxImportRows {
		return res, bad(fmt.Sprintf("At most %d rows per upload; this file has %d.", MaxImportRows, len(t.Rows)))
	}
	byRef := map[string]*ImportedInvoice{}
	order := []string{}
	for i, row := range t.Rows {
		n := i + 2
		if blank(row) {
			continue
		}
		ref := cell(row, cRef)
		if ref == "" {
			res.RowErrors = append(res.RowErrors, RowError{Row: n, Message: "Reference is empty"})
			continue
		}
		g := byRef[ref]
		if g == nil {
			g = &ImportedInvoice{Ref: ref, in: NewInvoice{ExternalRef: ref, Source: "import", Defer: true,
				CustomerName: cell(row, cCust), CustomerTIN: cell(row, cPIN), PaymentType: cell(row, cPay)}}
			byRef[ref] = g
			order = append(order, ref)
		}
		g.Rows = append(g.Rows, n)
		qty, err := parseNumber(cell(row, cQty))
		if err != nil {
			res.RowErrors = append(res.RowErrors, RowError{Row: n, Ref: ref, Message: "Quantity is not a number"})
			continue
		}
		price, err := parseNumber(cell(row, cPrice))
		if err != nil {
			res.RowErrors = append(res.RowErrors, RowError{Row: n, Ref: ref, Message: "Unit price is not a number"})
			continue
		}
		g.in.Items = append(g.in.Items, NewItem{ItemCode: cell(row, cItem), ItemName: cell(row, cName), Quantity: qty,
			UnitPrice: price, TaxType: cell(row, cTax), UnitOfMeasure: cell(row, cUnit)})
	}
	for _, ref := range order {
		g := byRef[ref]
		// Rows of one invoice with a bad row would issue a partial invoice.
		for _, e := range res.RowErrors {
			if e.Ref == ref {
				g.Status, g.Error = "error", fmt.Sprintf("Row %d: %s", e.Row, e.Message)
				break
			}
		}
		inv, err := buildInvoice(g.in)
		g.Customer, g.Items, g.Total, g.Tax = inv.CustomerName, len(g.in.Items), inv.TotalAmount, inv.TaxAmount
		if g.Customer == "" {
			g.Customer = "Walk-in customer"
		}
		if g.Status == "" && err != nil {
			g.Status, g.Error = "error", problemText(err)
		}
		if g.Status == "" {
			prev, err := s.Store.InvoiceByRef(ctx, s.Store.Pool, c.ID, ref)
			switch {
			case err == nil:
				g.Status, g.InvoiceID, g.InvoiceNo = "duplicate", &prev.ID, prev.InvoiceNo
				g.Error = "Already issued as " + prev.InvoiceNo
			case err != store.ErrNotFound:
				return res, err
			default:
				g.Status = "ready"
			}
		}
		res.Invoices = append(res.Invoices, *g)
	}
	if !dryRun {
		for i := range res.Invoices {
			g := &res.Invoices[i]
			if g.Status != "ready" {
				continue
			}
			inv, dup, err := s.Issue(ctx, c, byRef[g.Ref].in)
			switch {
			case err != nil:
				g.Status, g.Error = "error", problemText(err)
				if _, isProblem := err.(*Problem); !isProblem {
					return res, err
				}
			case dup:
				g.Status, g.InvoiceID, g.InvoiceNo = "duplicate", &inv.ID, inv.InvoiceNo
			default:
				g.Status, g.InvoiceID, g.InvoiceNo = "queued", &inv.ID, inv.InvoiceNo
				if inv.Status == "confirmed" || inv.Status == "failed" {
					g.Status = inv.Status
				}
			}
		}
	}
	for _, g := range res.Invoices {
		switch g.Status {
		case "ready":
			res.Ready++
			res.Total = res.Total.Add(g.Total)
		case "queued", "confirmed", "failed":
			res.Issued++
			res.Total = res.Total.Add(g.Total)
		case "duplicate":
			res.Duplicates++
		default:
			res.Errors++
		}
	}
	return res, nil
}

func problemText(err error) string {
	if p, ok := err.(*Problem); ok {
		if len(p.Fields) > 0 {
			keys := make([]string, 0, len(p.Fields))
			for k := range p.Fields {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			parts := []string{}
			for _, k := range keys {
				parts = append(parts, strings.ReplaceAll(k, "_", " ")+": "+p.Fields[k])
			}
			return strings.Join(parts, "; ")
		}
		return p.Message
	}
	return err.Error()
}

// ItemImport is the outcome of an item upload.
type ItemImport struct {
	Added     int        `json:"added"`
	Updated   int        `json:"updated"`
	Valid     int        `json:"valid"`
	RowErrors []RowError `json:"row_errors"`
	DryRun    bool       `json:"dry_run"`
}

// ImportItems adds or updates the company's items from a table.
func (s *Service) ImportItems(ctx context.Context, c model.Company, t Sheet, dryRun bool) (ItemImport, error) {
	res := ItemImport{DryRun: dryRun, RowErrors: []RowError{}}
	cCode, cName, cPrice := t.col("item_code", "code"), t.col("item_name", "name", "item"), t.col("unit_price", "price", "default_price")
	cTax, cUnit, cCat := t.col("tax_type", "tax"), t.col("unit", "unit_of_measure", "uom"), t.col("category")
	if cCode < 0 || cName < 0 {
		return res, bad("The file needs at least item_code and item_name columns. Download the template to see the layout.")
	}
	if len(t.Rows) > MaxImportRows {
		return res, bad(fmt.Sprintf("At most %d rows per upload.", MaxImportRows))
	}
	seen := map[string]int{}
	var items []store.Item
	for i, row := range t.Rows {
		n := i + 2
		if blank(row) {
			continue
		}
		it := store.Item{ItemCode: cell(row, cCode), ItemName: cell(row, cName), TaxType: strings.ToUpper(cell(row, cTax)),
			UnitOfMeasure: strings.ToUpper(cell(row, cUnit)), Category: cell(row, cCat)}
		if it.TaxType == "" {
			it.TaxType = model.DefaultTaxType
		}
		if it.UnitOfMeasure == "" {
			it.UnitOfMeasure = "PCS"
		}
		_, taxOK := model.TaxRates[it.TaxType]
		switch {
		case it.ItemCode == "" || it.ItemName == "":
			res.RowErrors = append(res.RowErrors, RowError{Row: n, Message: "Item code and name are required"})
			continue
		case len(it.ItemCode) > 50 || len(it.ItemName) > 200 || len(it.Category) > 100 || len(it.UnitOfMeasure) > 20:
			res.RowErrors = append(res.RowErrors, RowError{Row: n, Message: "A value is too long"})
			continue
		case !taxOK:
			res.RowErrors = append(res.RowErrors, RowError{Row: n, Message: "Tax type must be A, B, C, D or E"})
			continue
		}
		if p := cell(row, cPrice); p != "" {
			d, err := parseNumber(p)
			if err != nil || d.IsNegative() {
				res.RowErrors = append(res.RowErrors, RowError{Row: n, Message: "Unit price is not a valid amount"})
				continue
			}
			d = d.Round(2)
			it.DefaultPrice = &d
		}
		if prev, dup := seen[it.ItemCode]; dup {
			res.RowErrors = append(res.RowErrors, RowError{Row: n, Message: fmt.Sprintf("Item code repeats row %d", prev)})
			continue
		}
		seen[it.ItemCode] = n
		items = append(items, it)
	}
	res.Valid = len(items)
	if dryRun || len(items) == 0 {
		return res, nil
	}
	var err error
	res.Added, res.Updated, err = s.Store.UpsertItems(ctx, c.ID, items)
	return res, err
}
