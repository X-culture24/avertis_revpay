// Package receipt formats invoices as KRA receipts: the QR payload, the data
// the app shows, a printable HTML page, a PDF, and the Excel export.
package receipt

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"html/template"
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

// QRData is the KRA receipt QR payload:
// TIN|Invoice_No|Receipt_No|Total|YYYYMMDDHHMMSS|Device_Serial[|Customer_TIN]
func QRData(inv model.Invoice, d model.Device) string {
	receipt := inv.ReceiptNo
	if receipt == "" {
		receipt = "PENDING"
	}
	s := fmt.Sprintf("%s|%s|%s|%s|%s|%s", inv.TIN, inv.InvoiceNo, receipt, inv.TotalAmount.StringFixed(2),
		inv.TransactionDate.In(Nairobi).Format("20060102150405"), d.SerialNumber)
	if inv.CustomerTIN != "" {
		s += "|" + inv.CustomerTIN
	}
	return s
}

// QRPNG renders the invoice's QR code.
func QRPNG(inv model.Invoice, size int) ([]byte, error) {
	data := inv.QRCodeData
	if data == "" && inv.Device != nil {
		data = QRData(inv, *inv.Device)
	}
	return qrcode.Encode(data, qrcode.Low, size)
}

func f(d decimal.Decimal) float64 { v, _ := d.Float64(); return v }

func or(s, def string) string {
	if s == "" {
		return def
	}
	return s
}

// TaxByType sums tax per tax type.
func TaxByType(inv model.Invoice) map[string]decimal.Decimal {
	out := map[string]decimal.Decimal{}
	for _, it := range inv.Items {
		out[it.TaxType] = out[it.TaxType].Add(it.TaxAmount)
	}
	return out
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
			"tax_type": it.TaxType, "tax_rate": f(it.TaxRate), "tax_amount": f(it.TaxAmount),
			"total_amount": f(it.TotalPrice.Add(it.TaxAmount)), "unit_of_measure": it.UnitOfMeasure,
		})
	}
	qrImage := ""
	if png, err := QRPNG(inv, 256); err == nil {
		qrImage = base64.StdEncoding.EncodeToString(png)
	}
	payLabel := or(model.PaymentTypeLabels[inv.PaymentType], inv.PaymentType)
	return map[string]any{
		"store_information": map[string]any{"name": c.CompanyName, "address": c.BusinessAddress, "tin": c.TIN,
			"phone": c.ContactPhone, "email": c.ContactEmail},
		"transaction": map[string]any{"date": inv.TransactionDate.In(Nairobi).Format(dateLayout), "invoice_no": inv.InvoiceNo,
			"receipt_no": or(inv.ReceiptNo, "Pending"), "payment_type": payLabel, "currency": inv.Currency, "status": inv.Status},
		"tax_information": map[string]any{"taxable_amount": f(inv.TotalAmount.Sub(inv.TaxAmount)),
			"tax_a": f(tax["A"]), "tax_b": f(tax["B"]), "tax_c": f(tax["C"]), "tax_d": f(tax["D"]), "tax_e": f(tax["E"]),
			"total_tax": f(inv.TaxAmount), "total_amount": f(inv.TotalAmount)},
		"payment": map[string]any{"method": payLabel, "amount": f(inv.TotalAmount)},
		"scu_information": map[string]any{"device_serial": d.SerialNumber, "device_type": d.DeviceTypeLabel(),
			"internal_data": or(inv.InternalData, "Pending KRA approval"), "receipt_signature": or(inv.ReceiptSignature, "Pending"),
			"qr_code": inv.QRCodeData},
		"invoice_information": map[string]any{"invoice_no": inv.InvoiceNo, "receipt_no": or(inv.ReceiptNo, "Pending"),
			"issue_date": inv.CreatedAt.In(Nairobi).Format(dateLayout), "transaction_date": inv.TransactionDate.In(Nairobi).Format(dateLayout)},
		"items":         items,
		"customer":      map[string]any{"name": or(inv.CustomerName, "Walk-in Customer"), "tin": or(inv.CustomerTIN, "N/A")},
		"is_copy":       inv.IsCopy,
		"copy_notice":   copyNotice(inv),
		"qr_code_image": qrImage,
		"footer": map[string]any{
			"company_name":    fmt.Sprintf("©%d Revpay Connect Ltd. All rights reserved", time.Now().Year()),
			"compliance_text": "This is a computer generated invoice. No signature is necessary.",
			"website":         "revpay.co.ke", "support_email": "support@revpay.co.ke", "support_phone": "+254 700 000 000",
		},
	}
}

// copyNotice is the watermark KRA requires on copy receipts.
func copyNotice(inv model.Invoice) string {
	if inv.IsCopy {
		return "THIS IS NOT AN OFFICIAL RECEIPT - COPY ONLY"
	}
	return ""
}

var printTmpl = template.Must(template.New("receipt").Funcs(template.FuncMap{
	"money": func(d decimal.Decimal) string { return d.StringFixed(2) },
	"qty":   func(d decimal.Decimal) string { return d.String() },
	"add":   func(a, b decimal.Decimal) decimal.Decimal { return a.Add(b) },
}).Parse(`<!DOCTYPE html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<title>Receipt {{.Inv.InvoiceNo}}</title>
<style>
 @import url('https://fonts.googleapis.com/css2?family=Lexend:wght@300..800&display=swap');
 body{font-family:Lexend,-apple-system,Segoe UI,Roboto,Helvetica,Arial,sans-serif;color:#111;max-width:420px;margin:24px auto;padding:0 16px;font-size:14px}
 h1{font-size:18px;margin:0}.muted{color:#666}.center{text-align:center}
 table{width:100%;border-collapse:collapse;margin:12px 0}td,th{padding:4px 0;text-align:left}th{border-bottom:1px solid #111}
 .num{text-align:right;font-variant-numeric:tabular-nums}.total td{border-top:1px solid #111;font-weight:700}
 .copy{border:2px solid #c00;color:#c00;padding:6px;text-align:center;font-weight:700;margin:12px 0}
 .scu{font-size:11px;word-break:break-all}hr{border:0;border-top:1px dashed #999;margin:12px 0}
 @media print{body{margin:0}}
</style></head><body>
<div class="center"><h1>{{.Company.CompanyName}}</h1>
<div class="muted">{{.Company.BusinessAddress}}</div><div class="muted">PIN: {{.Company.TIN}} · {{.Company.ContactPhone}}</div></div>
{{if .Copy}}<div class="copy">{{.Copy}}</div>{{end}}
<hr>
<div>Invoice: <b>{{.Inv.InvoiceNo}}</b></div>
<div>Receipt: <b>{{if .Inv.ReceiptNo}}{{.Inv.ReceiptNo}}{{else}}Pending{{end}}</b></div>
<div>Date: {{.Date}}</div>
<div>Customer: {{if .Inv.CustomerName}}{{.Inv.CustomerName}}{{else}}Walk-in Customer{{end}}{{if .Inv.CustomerTIN}} · PIN {{.Inv.CustomerTIN}}{{end}}</div>
<table><thead><tr><th>Item</th><th class="num">Qty</th><th class="num">Price</th><th class="num">Total</th></tr></thead><tbody>
{{range .Inv.Items}}<tr><td>{{.ItemName}} <span class="muted">({{.TaxType}})</span></td><td class="num">{{qty .Quantity}}</td>
<td class="num">{{money .UnitPrice}}</td><td class="num">{{money (add .TotalPrice .TaxAmount)}}</td></tr>{{end}}
</tbody><tfoot>
<tr><td colspan="3">Taxable amount</td><td class="num">{{money .Taxable}}</td></tr>
<tr><td colspan="3">VAT</td><td class="num">{{money .Inv.TaxAmount}}</td></tr>
<tr class="total"><td colspan="3">TOTAL ({{.Inv.Currency}})</td><td class="num">{{money .Inv.TotalAmount}}</td></tr>
<tr><td colspan="3">Paid by</td><td class="num">{{.Payment}}</td></tr>
</tfoot></table>
<hr>
<div class="scu"><b>SCU information</b><br>Device: {{.Serial}}<br>
Internal data: {{if .Inv.InternalData}}{{.Inv.InternalData}}{{else}}Pending KRA approval{{end}}<br>
Signature: {{if .Inv.ReceiptSignature}}{{.Inv.ReceiptSignature}}{{else}}Pending{{end}}</div>
{{if .QR}}<div class="center"><img alt="KRA receipt QR code" width="160" height="160" src="data:image/png;base64,{{.QR}}"></div>{{end}}
<p class="center muted">This is a computer generated invoice. No signature is necessary.</p>
</body></html>`))

// HTML is a printable receipt page.
func HTML(inv model.Invoice, c model.Company) ([]byte, error) {
	serial := ""
	if inv.Device != nil {
		serial = inv.Device.SerialNumber
	}
	qr := ""
	if png, err := QRPNG(inv, 256); err == nil {
		qr = base64.StdEncoding.EncodeToString(png)
	}
	var buf bytes.Buffer
	err := printTmpl.Execute(&buf, map[string]any{
		"Inv": inv, "Company": c, "Copy": copyNotice(inv), "Date": inv.TransactionDate.In(Nairobi).Format(dateLayout),
		"Taxable": inv.TotalAmount.Sub(inv.TaxAmount), "Payment": or(model.PaymentTypeLabels[inv.PaymentType], inv.PaymentType),
		"Serial": serial, "QR": template.URL(qr),
	})
	return buf.Bytes(), err
}
