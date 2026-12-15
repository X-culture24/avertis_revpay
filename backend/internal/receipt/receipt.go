// Package receipt formats invoices as KRA receipts, laid out as KRA's
// "Technical Specification of TIS for OSCU/VSCU" v2.0 prescribes: the
// receipt data the app shows, a printable HTML page, a PDF, and the Excel
// export.
package receipt

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"html/template"
	"strings"
	"time"

	"github.com/X-culture24/avertis_revpay/backend/internal/model"
	"github.com/shopspring/decimal"
	qrcode "github.com/skip2/go-qrcode"
)

// Nairobi is the time zone receipts are printed in.
var Nairobi = func() *time.Location {
	if l, err := time.LoadLocation("Africa/Nairobi"); err == nil {
		return l
	}
	return time.FixedZone("EAT", 3*3600)
}()

const dateLayout = "Mon, 02 Jan 2006, 15:04:05"

// QRBase is KRA's receipt verification page; the QR code adds the PIN, the
// branch and the receipt signature (TIS spec, normal invoice sample). Set
// to the sandbox page outside production.
var QRBase = "https://etims.kra.go.ke/common/link/etims/receipt/indexEtimsReceiptData?Data="

// SandboxQRBase is the verification page of KRA's sandbox.
const SandboxQRBase = "https://etims-sbx.kra.go.ke/common/link/etims/receipt/indexEtimsReceiptData?Data="

// QRData is the receipt's QR code: KRA's verification link. Only receipts
// KRA has signed have one.
func QRData(inv model.Invoice, d model.Device) string {
	if inv.ReceiptSignature == "" {
		return ""
	}
	return QRBase + d.TIN + d.BhfID + inv.ReceiptSignature
}

// QRPNG renders the invoice's QR code.
func QRPNG(inv model.Invoice, size int) ([]byte, error) {
	data := inv.QRCodeData
	if data == "" && inv.Device != nil {
		data = QRData(inv, *inv.Device)
	}
	if data == "" {
		return nil, fmt.Errorf("no QR code before KRA signs the receipt")
	}
	return qrcode.Encode(data, qrcode.Medium, size)
}

// CUInvoiceNo is the CU invoice number: the SCU ID and KRA's receipt number
// separated by a slash, e.g. KRACU0100000001/152 (TIS spec 6.23.4).
func CUInvoiceNo(inv model.Invoice) string {
	if inv.SCUReceiptNo == 0 {
		return ""
	}
	if inv.SCUID == "" {
		return fmt.Sprint(inv.SCUReceiptNo)
	}
	return fmt.Sprintf("%s/%d", inv.SCUID, inv.SCUReceiptNo)
}

// Label is the receipt label: receipt type (Normal, Copy, Training,
// Proforma) and transaction type (Sale, Credit note), e.g. NS (TIS spec 4.3).
func Label(inv model.Invoice) string {
	r := "N"
	switch {
	case inv.IsCopy || inv.ReceiptType == "copy":
		r = "C"
	case inv.ReceiptType == "training":
		r = "T"
	case inv.ReceiptType == "proforma":
		r = "P"
	}
	if inv.TransactionType == "refund" {
		return r + "C"
	}
	return r + "S"
}

// Dashed groups internal data and signatures in fours, as KRA prints them:
// TE68-SLA2-34J5-EAV3 (TIS spec 6.23.6-7).
func Dashed(s string) string {
	var b strings.Builder
	for i, r := range s {
		if i > 0 && i%4 == 0 {
			b.WriteByte('-')
		}
		b.WriteRune(r)
	}
	return b.String()
}

// TaxRow is one line of the tax table.
type TaxRow struct {
	Type    string          `json:"type"`
	Label   string          `json:"label"` // EX, 16%, 0%, Non-VAT, 8%
	Rate    decimal.Decimal `json:"rate"`
	Taxable decimal.Decimal `json:"taxable"`
	Tax     decimal.Decimal `json:"tax"`
}

var taxTableLabels = map[string]string{"A": "EX", "B": "16%", "C": "0%", "D": "Non-VAT", "E": "8%"}

// TaxTable lists the tax types A to E: every rate above zero always, a zero
// rate only when an item uses it (TIS spec 6.21-6.22).
func TaxTable(inv model.Invoice) []TaxRow {
	used := map[string]bool{}
	rows := map[string]*TaxRow{}
	for _, t := range []string{"A", "B", "C", "D", "E"} {
		rows[t] = &TaxRow{Type: t, Label: taxTableLabels[t], Rate: model.TaxRates[t]}
	}
	for _, it := range inv.Items {
		r, ok := rows[it.TaxType]
		if !ok {
			continue
		}
		used[it.TaxType] = true
		r.Taxable = r.Taxable.Add(it.TotalPrice)
		r.Tax = r.Tax.Add(it.TaxAmount)
	}
	out := []TaxRow{}
	for _, t := range []string{"A", "B", "C", "D", "E"} {
		if rows[t].Rate.IsPositive() || used[t] {
			out = append(out, *rows[t])
		}
	}
	return out
}

// ItemTaxLabel is the tax designation printed after each item: A-EX, B, ...
func ItemTaxLabel(t string) string {
	if t == "A" {
		return "A-EX"
	}
	return t
}

// TaxByType sums tax per tax type.
func TaxByType(inv model.Invoice) map[string]decimal.Decimal {
	out := map[string]decimal.Decimal{}
	for _, it := range inv.Items {
		out[it.TaxType] = out[it.TaxType].Add(it.TaxAmount)
	}
	return out
}

// Title is the heading under the business details.
// Issuable reports whether a receipt may be produced: only once KRA has
// answered and accepted the invoice (TIS spec section 10).
func Issuable(inv model.Invoice) bool { return inv.Status == "confirmed" }

func Title(inv model.Invoice) string {
	switch inv.TransactionType {
	case "refund":
		return "CREDIT NOTE"
	case "purchase":
		return "REVERSE INVOICE"
	}
	return "TAX INVOICE"
}

// Notice is the designation KRA requires on copies, training and proforma
// receipts: "THIS IS NOT AN OFFICIAL RECEIPT" (TIS spec 11).
func Notice(inv model.Invoice) string {
	switch {
	case inv.IsCopy || inv.ReceiptType == "copy":
		return "COPY"
	case inv.ReceiptType == "training":
		return "TRAINING"
	case inv.ReceiptType == "proforma":
		return "PROFORMA"
	}
	return ""
}

// SCU is the "SCU INFORMATION" block (TIS spec 6.23).
type SCU struct {
	Date, Time   string
	ID           string // CU ID
	InvoiceNo    string // CU invoice number
	Counter      string // receipt counter "A/B RT"
	InternalData string
	Signature    string
}

// SCUInfo is the block for a receipt KRA has signed; ok is false before.
func SCUInfo(inv model.Invoice) (SCU, bool) {
	if inv.TransactionType == "purchase" || inv.SCUReceiptNo == 0 {
		return SCU{}, false
	}
	s := SCU{ID: inv.SCUID, InvoiceNo: CUInvoiceNo(inv), InternalData: Dashed(inv.InternalData), Signature: Dashed(inv.ReceiptSignature),
		Counter: fmt.Sprintf("%d/%d %s", inv.SCUReceiptNo, inv.SCUTotalReceiptNo, Label(inv))}
	when := inv.SyncedAt
	if inv.SCUDateTime != nil {
		when = inv.SCUDateTime
	}
	if when != nil {
		s.Date, s.Time = when.In(Nairobi).Format("02/01/2006"), when.In(Nairobi).Format("15:04:05")
	}
	return s, true
}

func f(d decimal.Decimal) float64 { v, _ := d.Float64(); return v }

func or(s, def string) string {
	if s == "" {
		return def
	}
	return s
}

func pending(inv model.Invoice) string {
	switch inv.Status {
	case "failed":
		return "Not accepted by KRA"
	case "confirmed":
		return "Recorded with KRA"
	}
	return "Waiting for KRA"
}

// Mobile is the receipt as the app shows it.
func Mobile(inv model.Invoice, c model.Company) map[string]any {
	d := model.Device{}
	if inv.Device != nil {
		d = *inv.Device
	}
	tax := TaxByType(inv)
	items := make([]map[string]any, 0, len(inv.Items))
	for _, it := range inv.Items {
		items = append(items, map[string]any{
			"description": it.ItemName, "item_code": it.ItemCode, "quantity": f(it.Quantity), "unit_price": f(it.UnitPrice),
			"tax_type": it.TaxType, "tax_label": ItemTaxLabel(it.TaxType), "tax_rate": f(it.TaxRate), "tax_amount": f(it.TaxAmount),
			"total_amount": f(it.TotalPrice.Add(it.TaxAmount)), "unit_of_measure": it.UnitOfMeasure,
		})
	}
	table := []map[string]any{}
	for _, r := range TaxTable(inv) {
		table = append(table, map[string]any{"type": r.Type, "label": r.Label, "rate": f(r.Rate), "taxable": f(r.Taxable), "tax": f(r.Tax)})
	}
	qrImage := ""
	if png, err := QRPNG(inv, 256); err == nil {
		qrImage = base64.StdEncoding.EncodeToString(png)
	}
	payLabel := or(model.PaymentTypeLabels[inv.PaymentType], inv.PaymentType)
	scu, signed := SCUInfo(inv)
	scuMap := map[string]any{"signed": signed, "device_serial": d.SerialNumber, "device_type": d.DeviceTypeLabel(),
		"status": pending(inv), "qr_code": inv.QRCodeData}
	if signed {
		scuMap["date"], scuMap["time"], scuMap["scu_id"] = scu.Date, scu.Time, scu.ID
		scuMap["cu_invoice_no"], scuMap["receipt_counter"] = scu.InvoiceNo, scu.Counter
		scuMap["internal_data"], scuMap["receipt_signature"] = scu.InternalData, scu.Signature
	}
	party := map[string]any{"name": or(inv.CustomerName, "Walk-in Customer"), "tin": or(inv.CustomerTIN, "N/A")}
	out := map[string]any{
		"title":  Title(inv),
		"notice": Notice(inv),
		"label":  Label(inv),
		"store_information": map[string]any{"name": c.CompanyName, "address": c.BusinessAddress, "tin": c.TIN,
			"phone": c.ContactPhone, "email": c.ContactEmail},
		"transaction": map[string]any{"date": inv.TransactionDate.In(Nairobi).Format(dateLayout), "invoice_no": inv.InvoiceNo,
			"receipt_no": or(inv.ReceiptNo, pending(inv)), "payment_type": payLabel, "currency": inv.Currency, "status": inv.Status,
			"transaction_type": inv.TransactionType},
		"tax_information": map[string]any{"taxable_amount": f(inv.TotalAmount.Sub(inv.TaxAmount)),
			"tax_a": f(tax["A"]), "tax_b": f(tax["B"]), "tax_c": f(tax["C"]), "tax_d": f(tax["D"]), "tax_e": f(tax["E"]),
			"total_tax": f(inv.TaxAmount), "total_amount": f(inv.TotalAmount)},
		"tax_table":       table,
		"items_count":     len(inv.Items),
		"payment":         map[string]any{"method": payLabel, "amount": f(inv.TotalAmount)},
		"scu_information": scuMap,
		"tis_information": map[string]any{"receipt_number": inv.InvoiceNo,
			"date": inv.TransactionDate.In(Nairobi).Format("02/01/2006"), "time": inv.TransactionDate.In(Nairobi).Format("15:04:05")},
		"invoice_information": map[string]any{"invoice_no": inv.InvoiceNo, "receipt_no": or(inv.ReceiptNo, pending(inv)),
			"issue_date": inv.CreatedAt.In(Nairobi).Format(dateLayout), "transaction_date": inv.TransactionDate.In(Nairobi).Format(dateLayout)},
		"items":         items,
		"customer":      party,
		"is_copy":       inv.IsCopy,
		"copy_notice":   copyNotice(inv),
		"qr_code_image": qrImage,
		"footer": map[string]any{
			"company_name":    fmt.Sprintf("©%d Revpay Connect Ltd. All rights reserved", time.Now().Year()),
			"compliance_text": "This is a computer generated invoice. No signature is necessary.",
			"website":         "revpay.co.ke", "support_email": "support@revpay.co.ke", "support_phone": "+254 700 000 000",
		},
	}
	if inv.TransactionType == "refund" {
		out["original_cu_invoice_no"] = inv.OriginalReceiptNo
	}
	if inv.TransactionType == "purchase" {
		out["seller"] = map[string]any{"name": inv.CustomerName, "tin": or(inv.CustomerTIN, "N/A"),
			"invoice_no": inv.SupplierInvoiceNo}
	}
	return out
}

// copyNotice is the text KRA requires below the totals of copies, training
// and proforma receipts (TIS spec 11).
func copyNotice(inv model.Invoice) string {
	if Notice(inv) != "" {
		return "THIS IS NOT AN OFFICIAL RECEIPT"
	}
	return ""
}

var printTmpl = template.Must(template.New("receipt").Funcs(template.FuncMap{
	"money":   func(d decimal.Decimal) string { return d.StringFixed(2) },
	"qty":     func(d decimal.Decimal) string { return d.String() },
	"add":     func(a, b decimal.Decimal) decimal.Decimal { return a.Add(b) },
	"taxmark": ItemTaxLabel,
}).Parse(`<!DOCTYPE html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<title>{{.Title}} {{.Inv.InvoiceNo}}</title>
<style>
 @import url('https://fonts.googleapis.com/css2?family=Lexend:wght@300..800&display=swap');
 body{font-family:Lexend,-apple-system,Segoe UI,Roboto,Helvetica,Arial,sans-serif;color:#111;max-width:420px;margin:24px auto;padding:0 16px;font-size:14px;position:relative}
 h1{font-size:18px;margin:0}h2{font-size:15px;margin:8px 0 0;letter-spacing:.04em}.muted{color:#666}.center{text-align:center}
 table{width:100%;border-collapse:collapse;margin:8px 0}td,th{padding:3px 0;text-align:left;vertical-align:top}th{border-bottom:1px solid #111;font-size:12px}
 .num{text-align:right;font-variant-numeric:tabular-nums}.total td{border-top:1px solid #111;font-weight:700;font-size:16px}
 .notice{color:#c00;font-weight:800;font-size:28px;text-align:center;margin:8px 0}
 .watermark{position:fixed;top:40%;left:0;right:0;text-align:center;font-size:96px;font-weight:800;color:rgba(200,0,0,.08);transform:rotate(-30deg);pointer-events:none}
 .scu{font-size:12px}.scu b{letter-spacing:.04em}.mono{font-family:ui-monospace,Menlo,monospace;word-break:break-all}
 hr{border:0;border-top:1px dashed #999;margin:10px 0}
 @media print{body{margin:0}}
</style></head><body>
{{if .Notice}}<div class="watermark">{{.Notice}}</div>{{end}}
<div class="center"><h1>{{.Company.CompanyName}}</h1>
<div class="muted">{{.Company.BusinessAddress}}</div><div class="muted">PIN: {{.Company.TIN}}</div>
<h2>{{.Title}}</h2>
{{if eq .Inv.TransactionType "refund"}}<div>ORIGINAL CU INVOICE NO.: <b>{{.Inv.OriginalReceiptNo}}</b></div>
<div class="muted">Credit note is approved only for the original sales receipt</div>{{end}}</div>
{{if .Notice}}<div class="notice">{{.Notice}}</div>{{end}}
<hr>
{{if eq .Inv.TransactionType "purchase"}}<div>Seller: <b>{{.Inv.CustomerName}}</b>{{if .Inv.CustomerTIN}} · PIN {{.Inv.CustomerTIN}}{{end}}</div>
{{if .Inv.SupplierInvoiceNo}}<div>Seller's invoice: {{.Inv.SupplierInvoiceNo}}</div>{{end}}
{{else}}{{if .Inv.CustomerTIN}}<div>Buyer PIN: <b>{{.Inv.CustomerTIN}}</b></div>{{end}}
{{if .Inv.CustomerName}}<div>Buyer: {{.Inv.CustomerName}}</div>{{end}}{{end}}
<table><tbody>
{{range .Inv.Items}}<tr><td colspan="2">{{.ItemName}}</td></tr>
<tr><td class="muted">{{money .UnitPrice}} × {{qty .Quantity}}</td><td class="num">{{if $.Credit}}-{{end}}{{money (add .TotalPrice .TaxAmount)}} {{taxmark .TaxType}}</td></tr>{{end}}
</tbody></table>
<table><tbody>
<tr><td>TOTAL WITHOUT TAX</td><td class="num">{{.Sign}}{{money .Taxable}}</td></tr>
<tr><td>TOTAL TAX</td><td class="num">{{.Sign}}{{money .Inv.TaxAmount}}</td></tr>
<tr class="total"><td>TOTAL ({{.Inv.Currency}})</td><td class="num">{{.Sign}}{{money .Inv.TotalAmount}}</td></tr>
<tr><td>{{.Payment}}</td><td class="num">{{.Sign}}{{money .Inv.TotalAmount}}</td></tr>
<tr><td>ITEMS NUMBER</td><td class="num">{{len .Inv.Items}}</td></tr>
</tbody></table>
{{if .Notice}}<div class="notice">THIS IS NOT AN OFFICIAL RECEIPT</div>{{end}}
<hr>
<table><thead><tr><th>Rate</th><th class="num">Taxable amount</th><th class="num">VAT</th></tr></thead><tbody>
{{range .Taxes}}<tr><td>{{.Label}}</td><td class="num">{{money .Taxable}}</td><td class="num">{{money .Tax}}</td></tr>{{end}}
</tbody></table>
<hr>
<div class="scu">{{if .Signed}}<b>SCU INFORMATION</b><br>
Date: {{.SCU.Date}} &nbsp; Time: {{.SCU.Time}}<br>
SCU ID: <span class="mono">{{.SCU.ID}}</span><br>
CU INVOICE NO.: <span class="mono">{{.SCU.InvoiceNo}}</span><br>
Receipt counter: {{.SCU.Counter}}<br>
Internal data: <span class="mono">{{.SCU.InternalData}}</span><br>
Receipt signature: <span class="mono">{{.SCU.Signature}}</span>
{{else}}<b>KRA</b><br>{{.Status}}{{end}}</div>
{{if .QR}}<div class="center" style="margin-top:10px"><img alt="KRA receipt QR code" width="160" height="160" src="data:image/png;base64,{{.QR}}"></div>{{end}}
<hr>
<div class="scu"><b>TIS INFORMATION</b><br>RECEIPT NUMBER: {{.Inv.InvoiceNo}}<br>DATE: {{.TISDate}} &nbsp; TIME: {{.TISTime}}</div>
<hr>
<p class="center muted">THANK YOU</p>
</body></html>`))

// HTML is a printable receipt page.
func HTML(inv model.Invoice, c model.Company) ([]byte, error) {
	qr := ""
	if png, err := QRPNG(inv, 256); err == nil {
		qr = base64.StdEncoding.EncodeToString(png)
	}
	scu, signed := SCUInfo(inv)
	sign := ""
	if inv.TransactionType == "refund" {
		sign = "-" // credit notes carry negative amounts
	}
	var buf bytes.Buffer
	err := printTmpl.Execute(&buf, map[string]any{
		"Inv": inv, "Company": c, "Title": Title(inv), "Notice": Notice(inv), "Credit": inv.TransactionType == "refund", "Sign": sign,
		"Taxable": inv.TotalAmount.Sub(inv.TaxAmount), "Payment": strings.ToUpper(or(model.PaymentTypeLabels[inv.PaymentType], inv.PaymentType)),
		"Taxes": TaxTable(inv), "SCU": scu, "Signed": signed, "Status": pending(inv), "QR": template.URL(qr),
		"TISDate": inv.TransactionDate.In(Nairobi).Format("02/01/2006"), "TISTime": inv.TransactionDate.In(Nairobi).Format("15:04:05"),
	})
	return buf.Bytes(), err
}
