package receipt

import (
	"bytes"
	_ "embed"
	"fmt"
	"time"

	"github.com/X-culture24/avertis_revpay/backend/internal/model"
	"github.com/go-pdf/fpdf"
	"github.com/xuri/excelize/v2"
)

// PDF is the invoice as an A4 PDF with the KRA QR code.
func PDF(inv model.Invoice, c model.Company) ([]byte, error) {
	pdf := fpdf.New("P", "mm", "A4", "")
	pdf.AddUTF8FontFromBytes(font, "", lexendRegular)
	pdf.AddUTF8FontFromBytes(font, "B", lexendBold)
	pdf.AddUTF8FontFromBytes(font, "I", lexendRegular) // Lexend has no italic
	pdf.AddUTF8FontFromBytes(font, "BI", lexendBold)
	tr := func(s string) string { return s } // UTF-8 fonts take text as is
	pdf.SetTitle("Invoice "+inv.InvoiceNo, true)
	pdf.SetMargins(15, 15, 15)
	pdf.AddPage()

	pdf.SetFont(font, "B", 16)
	pdf.CellFormat(0, 8, tr(c.CompanyName), "", 1, "L", false, 0, "")
	pdf.SetFont(font, "", 9)
	pdf.SetTextColor(90, 90, 90)
	pdf.MultiCell(110, 4.5, tr(fmt.Sprintf("%s\nPIN: %s   Tel: %s\n%s", c.BusinessAddress, c.TIN, c.ContactPhone, c.ContactEmail)), "", "L", false)
	pdf.SetTextColor(0, 0, 0)

	if png, err := QRPNG(inv, 300); err == nil {
		pdf.RegisterImageOptionsReader("qr", fpdf.ImageOptions{ImageType: "PNG"}, bytes.NewReader(png))
		pdf.ImageOptions("qr", 160, 12, 35, 35, false, fpdf.ImageOptions{ImageType: "PNG"}, 0, "")
	}

	pdf.SetY(52)
	pdf.SetFont(font, "B", 13)
	title := "TAX INVOICE"
	if inv.IsCopy {
		title = "COPY - NOT AN OFFICIAL RECEIPT"
		pdf.SetTextColor(200, 0, 0)
	}
	pdf.CellFormat(0, 8, title, "", 1, "L", false, 0, "")
	pdf.SetTextColor(0, 0, 0)

	pdf.SetFont(font, "", 10)
	receipt := or(inv.ReceiptNo, "Pending KRA approval")
	rows := [][2]string{
		{"Invoice number", inv.InvoiceNo}, {"KRA receipt number", receipt},
		{"Date", inv.TransactionDate.In(Nairobi).Format(dateLayout)},
		{"Customer", or(inv.CustomerName, "Walk-in Customer")}, {"Customer PIN", or(inv.CustomerTIN, "N/A")},
		{"Payment", or(model.PaymentTypeLabels[inv.PaymentType], inv.PaymentType)}, {"Status", inv.Status},
	}
	for _, r := range rows {
		pdf.SetFont(font, "", 10)
		pdf.CellFormat(45, 6, r[0], "", 0, "L", false, 0, "")
		pdf.SetFont(font, "B", 10)
		pdf.CellFormat(0, 6, tr(r[1]), "", 1, "L", false, 0, "")
	}
	pdf.Ln(4)

	widths := []float64{70, 18, 28, 14, 25, 25}
	heads := []string{"Item", "Qty", "Unit price", "Tax", "Tax amount", "Total"}
	pdf.SetFont(font, "B", 9)
	pdf.SetFillColor(240, 240, 240)
	for i, h := range heads {
		align := "R"
		if i == 0 {
			align = "L"
		}
		pdf.CellFormat(widths[i], 7, h, "B", 0, align, true, 0, "")
	}
	pdf.Ln(-1)
	pdf.SetFont(font, "", 9)
	for _, it := range inv.Items {
		name := it.ItemName
		if len(name) > 45 {
			name = name[:44] + "…"
		}
		cells := []string{tr(name), it.Quantity.String(), it.UnitPrice.StringFixed(2), it.TaxType,
			it.TaxAmount.StringFixed(2), it.TotalPrice.Add(it.TaxAmount).StringFixed(2)}
		for i, v := range cells {
			align := "R"
			if i == 0 {
				align = "L"
			}
			pdf.CellFormat(widths[i], 6, v, "", 0, align, false, 0, "")
		}
		pdf.Ln(-1)
	}
	pdf.Ln(2)
	total := func(label, v string, bold bool) {
		style := ""
		if bold {
			style = "B"
		}
		pdf.SetFont(font, style, 10)
		pdf.CellFormat(130, 6, "", "", 0, "", false, 0, "")
		pdf.CellFormat(25, 6, label, "", 0, "L", false, 0, "")
		pdf.CellFormat(25, 6, v, "", 1, "R", false, 0, "")
	}
	total("Taxable", inv.TotalAmount.Sub(inv.TaxAmount).StringFixed(2), false)
	total("VAT", inv.TaxAmount.StringFixed(2), false)
	total("TOTAL "+inv.Currency, inv.TotalAmount.StringFixed(2), true)

	pdf.Ln(6)
	pdf.SetFont(font, "B", 9)
	pdf.CellFormat(0, 5, "SCU information", "", 1, "L", false, 0, "")
	pdf.SetFont(font, "", 7)
	serial := ""
	if inv.Device != nil {
		serial = inv.Device.SerialNumber
	}
	pdf.MultiCell(0, 3.5, fmt.Sprintf("Device: %s\nInternal data: %s\nSignature: %s", serial,
		or(inv.InternalData, "Pending KRA approval"), or(inv.ReceiptSignature, "Pending")), "", "L", false)
	pdf.Ln(4)
	pdf.SetFont(font, "I", 8)
	pdf.SetTextColor(110, 110, 110)
	pdf.CellFormat(0, 5, "This is a computer generated invoice. No signature is necessary.", "", 1, "C", false, 0, "")

	var buf bytes.Buffer
	if err := pdf.Output(&buf); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// Excel is the invoice list as a spreadsheet.
func Excel(list []model.Invoice) ([]byte, error) {
	x := excelize.NewFile()
	defer x.Close()
	const sheet = "Invoices"
	x.SetSheetName("Sheet1", sheet)
	heads := []any{"Invoice number", "Date (EAT)", "Customer", "Customer PIN", "Amount (KES)", "Tax (KES)", "Payment", "Status", "KRA receipt number"}
	_ = x.SetSheetRow(sheet, "A1", &heads)
	style, _ := x.NewStyle(&excelize.Style{Font: &excelize.Font{Family: "Lexend", Bold: true, Color: "FFFFFF"},
		Fill: excelize.Fill{Type: "pattern", Color: []string{"111111"}, Pattern: 1}})
	_ = x.SetCellStyle(sheet, "A1", "I1", style)
	money, _ := x.NewStyle(&excelize.Style{NumFmt: 4, Font: &excelize.Font{Family: "Lexend"}}) // #,##0.00
	for i, v := range list {
		amount, _ := v.TotalAmount.Float64()
		tax, _ := v.TaxAmount.Float64()
		row := []any{v.InvoiceNo, v.CreatedAt.In(Nairobi).Format("2006-01-02 15:04:05"), v.CustomerName, v.CustomerTIN,
			amount, tax, v.PaymentType, v.Status, or(v.ReceiptNo, "N/A")}
		cell, _ := excelize.CoordinatesToCellName(1, i+2)
		_ = x.SetSheetRow(sheet, cell, &row)
	}
	if n := len(list); n > 0 {
		_ = x.SetCellStyle(sheet, "E2", fmt.Sprintf("F%d", n+1), money)
	}
	for col, w := range map[string]float64{"A": 34, "B": 20, "C": 28, "D": 15, "E": 14, "F": 12, "G": 10, "H": 11, "I": 24} {
		_ = x.SetColWidth(sheet, col, col, w)
	}
	_ = x.SetPanes(sheet, &excelize.Panes{Freeze: true, YSplit: 1, TopLeftCell: "A2", ActivePane: "bottomLeft"})
	buf, err := x.WriteToBuffer()
	if err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// ExportName is the spreadsheet file name.
func ExportName(now time.Time) string {
	return "invoices_" + now.In(Nairobi).Format("20060102_150405") + ".xlsx"
}

// Lexend, the app's typeface (SIL Open Font License, see fonts/Lexend-OFL.txt).
const font = "Lexend"

//go:embed fonts/Lexend-Regular.ttf
var lexendRegular []byte

//go:embed fonts/Lexend-Bold.ttf
var lexendBold []byte
