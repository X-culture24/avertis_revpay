package receipt

import (
	"bytes"
	_ "embed"
	"fmt"
	"strings"
	"time"

	"github.com/X-culture24/avertis_revpay/backend/internal/model"
	"github.com/go-pdf/fpdf"
	"github.com/xuri/excelize/v2"
)

// PDF is the invoice as an A4 PDF laid out as KRA's TIS specification
// prescribes: business, title, buyer, items with their tax designation,
// totals, the tax table A-E, the SCU information with the QR code, and the
// TIS information.
func PDF(inv model.Invoice, c model.Company) ([]byte, error) {
	pdf := fpdf.New("P", "mm", "A4", "")
	pdf.AddUTF8FontFromBytes(font, "", lexendRegular)
	pdf.AddUTF8FontFromBytes(font, "B", lexendBold)
	pdf.AddUTF8FontFromBytes(font, "I", lexendRegular) // Lexend has no italic
	pdf.AddUTF8FontFromBytes(font, "BI", lexendBold)
	pdf.SetTitle(Title(inv)+" "+inv.InvoiceNo, true)
	pdf.SetMargins(15, 15, 15)
	notice := Notice(inv)
	pdf.SetHeaderFunc(func() {
		if notice == "" {
			return
		}
		// Watermark on copies, training and proforma receipts (TIS spec 11).
		pdf.SetFont(font, "B", 90)
		pdf.SetTextColor(245, 215, 215)
		pdf.TransformBegin()
		pdf.TransformRotate(30, 105, 150)
		pdf.Text(40, 170, notice)
		pdf.TransformEnd()
		pdf.SetTextColor(0, 0, 0)
	})
	pdf.AddPage()
	sign := ""
	if inv.TransactionType == "refund" {
		sign = "-"
	}

	pdf.SetFont(font, "B", 16)
	pdf.CellFormat(0, 8, c.CompanyName, "", 1, "L", false, 0, "")
	pdf.SetFont(font, "", 9)
	pdf.SetTextColor(90, 90, 90)
	pdf.MultiCell(120, 4.5, fmt.Sprintf("%s\nPIN: %s", c.BusinessAddress, c.TIN), "", "L", false)
	pdf.SetTextColor(0, 0, 0)

	pdf.Ln(3)
	pdf.SetFont(font, "B", 14)
	pdf.CellFormat(0, 8, Title(inv), "", 1, "L", false, 0, "")
	if notice != "" {
		pdf.SetFont(font, "B", 20)
		pdf.SetTextColor(200, 0, 0)
		pdf.CellFormat(0, 10, notice, "", 1, "L", false, 0, "")
		pdf.SetTextColor(0, 0, 0)
	}

	pdf.SetFont(font, "", 10)
	rows := [][2]string{}
	switch inv.TransactionType {
	case "refund":
		rows = append(rows, [2]string{"Original CU invoice no.", inv.OriginalReceiptNo})
	case "purchase":
		rows = append(rows, [2]string{"Seller", or(inv.CustomerName, "N/A")}, [2]string{"Seller PIN", or(inv.CustomerTIN, "N/A")})
		if inv.SupplierInvoiceNo != "" {
			rows = append(rows, [2]string{"Seller's invoice no.", inv.SupplierInvoiceNo})
		}
	}
	if inv.TransactionType != "purchase" {
		if inv.CustomerName != "" {
			rows = append(rows, [2]string{"Buyer", inv.CustomerName})
		}
		if inv.CustomerTIN != "" {
			rows = append(rows, [2]string{"Buyer PIN", inv.CustomerTIN})
		}
	}
	for _, r := range rows {
		pdf.SetFont(font, "", 10)
		pdf.CellFormat(50, 6, r[0], "", 0, "L", false, 0, "")
		pdf.SetFont(font, "B", 10)
		pdf.CellFormat(0, 6, r[1], "", 1, "L", false, 0, "")
	}
	pdf.Ln(3)

	widths := []float64{78, 20, 28, 16, 38}
	heads := []string{"Item", "Qty", "Unit price", "Tax", "Total"}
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
		if len(name) > 50 {
			name = name[:49] + "…"
		}
		cells := []string{name, it.Quantity.String(), it.UnitPrice.StringFixed(2), ItemTaxLabel(it.TaxType),
			sign + it.TotalPrice.Add(it.TaxAmount).StringFixed(2)}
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
		pdf.CellFormat(105, 6, "", "", 0, "", false, 0, "")
		pdf.CellFormat(45, 6, label, "", 0, "L", false, 0, "")
		pdf.CellFormat(30, 6, v, "", 1, "R", false, 0, "")
	}
	total("Total without tax", sign+inv.TotalAmount.Sub(inv.TaxAmount).StringFixed(2), false)
	total("Total tax", sign+inv.TaxAmount.StringFixed(2), false)
	total("TOTAL "+inv.Currency, sign+inv.TotalAmount.StringFixed(2), true)
	total(strings.ToUpper(or(model.PaymentTypeLabels[inv.PaymentType], inv.PaymentType)), sign+inv.TotalAmount.StringFixed(2), false)
	total("Items number", fmt.Sprint(len(inv.Items)), false)
	if notice != "" {
		pdf.SetFont(font, "B", 20)
		pdf.SetTextColor(200, 0, 0)
		pdf.CellFormat(0, 12, "THIS IS NOT AN OFFICIAL RECEIPT", "", 1, "C", false, 0, "")
		pdf.SetTextColor(0, 0, 0)
	}

	// Tax table (TIS spec 6.21-6.22).
	pdf.Ln(3)
	pdf.SetFont(font, "B", 9)
	for i, h := range []string{"Rate", "Taxable amount", "VAT"} {
		align := "R"
		if i == 0 {
			align = "L"
		}
		pdf.CellFormat([]float64{40, 40, 40}[i], 6, h, "B", 0, align, true, 0, "")
	}
	pdf.Ln(-1)
	pdf.SetFont(font, "", 9)
	for _, r := range TaxTable(inv) {
		pdf.CellFormat(40, 5.5, r.Label, "", 0, "L", false, 0, "")
		pdf.CellFormat(40, 5.5, r.Taxable.StringFixed(2), "", 0, "R", false, 0, "")
		pdf.CellFormat(40, 5.5, r.Tax.StringFixed(2), "", 1, "R", false, 0, "")
	}

	// SCU information (TIS spec 6.23) with the QR code beside it.
	pdf.Ln(5)
	y := pdf.GetY()
	pdf.SetFont(font, "B", 10)
	if scu, ok := SCUInfo(inv); ok {
		pdf.CellFormat(0, 6, "SCU INFORMATION", "", 1, "L", false, 0, "")
		pdf.SetFont(font, "", 9)
		pdf.MultiCell(120, 5, fmt.Sprintf("Date: %s   Time: %s\nSCU ID: %s\nCU INVOICE NO.: %s\nReceipt counter: %s\nInternal data:\n%s\nReceipt signature:\n%s",
			scu.Date, scu.Time, scu.ID, scu.InvoiceNo, scu.Counter, scu.InternalData, scu.Signature), "", "L", false)
	} else {
		pdf.CellFormat(0, 6, "KRA", "", 1, "L", false, 0, "")
		pdf.SetFont(font, "", 9)
		pdf.CellFormat(0, 5, pending(inv), "", 1, "L", false, 0, "")
	}
	if png, err := QRPNG(inv, 300); err == nil {
		pdf.RegisterImageOptionsReader("qr", fpdf.ImageOptions{ImageType: "PNG"}, bytes.NewReader(png))
		pdf.ImageOptions("qr", 150, y, 40, 40, false, fpdf.ImageOptions{ImageType: "PNG"}, 0, "")
		if pdf.GetY() < y+42 {
			pdf.SetY(y + 42)
		}
	}

	pdf.Ln(4)
	pdf.SetFont(font, "B", 10)
	pdf.CellFormat(0, 6, "TIS INFORMATION", "", 1, "L", false, 0, "")
	pdf.SetFont(font, "", 9)
	pdf.MultiCell(0, 5, fmt.Sprintf("Receipt number: %s\nDate: %s   Time: %s", inv.InvoiceNo,
		inv.TransactionDate.In(Nairobi).Format("02/01/2006"), inv.TransactionDate.In(Nairobi).Format("15:04:05")), "", "L", false)
	pdf.Ln(4)
	pdf.SetFont(font, "", 8)
	pdf.SetTextColor(110, 110, 110)
	pdf.CellFormat(0, 5, "THANK YOU", "", 1, "C", false, 0, "")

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
	heads := []any{"Invoice number", "Date (EAT)", "Type", "Customer or seller", "PIN", "Amount (KES)", "Tax (KES)", "Payment", "Status", "CU invoice number"}
	_ = x.SetSheetRow(sheet, "A1", &heads)
	style, _ := x.NewStyle(&excelize.Style{Font: &excelize.Font{Family: "Lexend", Bold: true, Color: "FFFFFF"},
		Fill: excelize.Fill{Type: "pattern", Color: []string{"111111"}, Pattern: 1}})
	_ = x.SetCellStyle(sheet, "A1", "J1", style)
	money, _ := x.NewStyle(&excelize.Style{NumFmt: 4, Font: &excelize.Font{Family: "Lexend"}}) // #,##0.00
	for i, v := range list {
		amount, _ := v.TotalAmount.Float64()
		tax, _ := v.TaxAmount.Float64()
		if v.TransactionType == "refund" {
			amount, tax = -amount, -tax
		}
		kind := map[string]string{"sale": "Sale", "refund": "Credit note", "purchase": "Reverse invoice"}[v.TransactionType]
		row := []any{v.InvoiceNo, v.CreatedAt.In(Nairobi).Format("2006-01-02 15:04:05"), or(kind, v.TransactionType), v.CustomerName, v.CustomerTIN,
			amount, tax, v.PaymentType, v.Status, or(v.ReceiptNo, "N/A")}
		cell, _ := excelize.CoordinatesToCellName(1, i+2)
		_ = x.SetSheetRow(sheet, cell, &row)
	}
	if n := len(list); n > 0 {
		_ = x.SetCellStyle(sheet, "F2", fmt.Sprintf("G%d", n+1), money)
	}
	for col, w := range map[string]float64{"A": 34, "B": 20, "C": 15, "D": 28, "E": 15, "F": 14, "G": 12, "H": 10, "I": 11, "J": 26} {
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
