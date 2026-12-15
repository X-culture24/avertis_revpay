package receipt

import (
	"bytes"
	"strings"
	"testing"

	"github.com/X-culture24/avertis_revpay/backend/internal/model"
	"github.com/shopspring/decimal"
)

func TestPDFUsesLexend(t *testing.T) {
	out, err := PDF(model.Invoice{InvoiceNo: "INV-1"}, model.Company{CompanyName: "Café Ltd", TIN: "P000000000A"})
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(out, []byte("%PDF")) || !bytes.Contains(out, []byte("/FontName /utf8lexend")) {
		t.Fatalf("PDF does not embed Lexend (%d bytes)", len(out))
	}
}

func TestTISLayoutRules(t *testing.T) {
	if got := Dashed("EAHSAV6ECUUXSY6PCCJYAUP6MI"); got != "EAHS-AV6E-CUUX-SY6P-CCJY-AUP6-MI" {
		t.Errorf("dashed %s", got)
	}
	d := func(s string) decimal.Decimal { return decimal.RequireFromString(s) }
	inv := model.Invoice{TransactionType: "sale", ReceiptType: "normal", SCUID: "KRACU0100000001", SCUReceiptNo: 152, SCUTotalReceiptNo: 1012,
		Items: []model.InvoiceItem{{TaxType: "A", TotalPrice: d("1000")}, {TaxType: "B", TotalPrice: d("100"), TaxAmount: d("16")}}}
	if CUInvoiceNo(inv) != "KRACU0100000001/152" || Label(inv) != "NS" {
		t.Errorf("CU invoice %s label %s", CUInvoiceNo(inv), Label(inv))
	}
	var labels []string
	for _, r := range TaxTable(inv) {
		labels = append(labels, r.Label)
	}
	// Rates above zero always (16%, 8%); zero rates only when used (EX).
	if strings.Join(labels, ",") != "EX,16%,8%" {
		t.Errorf("tax table %v", labels)
	}
	inv.TransactionType = "refund"
	if Label(inv) != "NC" || Title(inv) != "CREDIT NOTE" {
		t.Errorf("credit note %s %s", Label(inv), Title(inv))
	}
	inv.IsCopy = true
	if Label(inv) != "CC" || Notice(inv) != "COPY" {
		t.Errorf("copy %s %s", Label(inv), Notice(inv))
	}
	inv = model.Invoice{ReceiptSignature: "V249J39CFJ48HE2W"}
	if got := QRData(inv, model.Device{TIN: "P051234567X", BhfID: "00"}); got != QRBase+"P051234567X00V249J39CFJ48HE2W" {
		t.Errorf("QR %s", got)
	}
	if QRData(model.Invoice{}, model.Device{}) != "" {
		t.Error("no QR code before KRA signs the receipt")
	}
}
