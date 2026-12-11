package receipt

import (
	"bytes"
	"testing"

	"github.com/X-culture24/avertis_revpay/backend/internal/model"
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
