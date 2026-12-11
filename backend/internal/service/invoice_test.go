package service

import (
	"testing"

	"github.com/shopspring/decimal"
)

func d(s string) decimal.Decimal { return decimal.RequireFromString(s) }

func TestBuildInvoiceTotals(t *testing.T) {
	inv, err := buildInvoice(NewInvoice{Items: []NewItem{
		{ItemName: "Sugar", Quantity: d("2"), UnitPrice: d("150"), TaxType: "A"},  // 300 + 48
		{ItemName: "Milk", Quantity: d("3"), UnitPrice: d("55.50"), TaxType: "b"}, // 166.50 + 13.32
		{ItemName: "Bread", Quantity: d("1.5"), UnitPrice: d("60"), TaxType: "C"}, // 90 + 0
	}})
	if err != nil {
		t.Fatal(err)
	}
	if !inv.TotalAmount.Equal(d("617.82")) || !inv.TaxAmount.Equal(d("61.32")) {
		t.Fatalf("total %s tax %s, want 617.82 / 61.32", inv.TotalAmount, inv.TaxAmount)
	}
	if inv.Items[1].TaxType != "B" || !inv.Items[1].TaxRate.Equal(d("8")) {
		t.Fatalf("tax type not normalised: %+v", inv.Items[1])
	}
	if inv.PaymentType != "CASH" || inv.ReceiptType != "normal" || inv.TransactionType != "sale" || inv.Currency != "KES" {
		t.Fatalf("defaults: %+v", inv)
	}
}

func TestBuildInvoiceRejects(t *testing.T) {
	cases := map[string]NewInvoice{
		"no items":     {},
		"zero qty":     {Items: []NewItem{{ItemName: "x", Quantity: d("0"), UnitPrice: d("1")}}},
		"neg price":    {Items: []NewItem{{ItemName: "x", Quantity: d("1"), UnitPrice: d("-1")}}},
		"bad tax":      {Items: []NewItem{{ItemName: "x", Quantity: d("1"), UnitPrice: d("1"), TaxType: "Z"}}},
		"4dp qty":      {Items: []NewItem{{ItemName: "x", Quantity: d("1.0001"), UnitPrice: d("1")}}},
		"copy no orig": {IsCopy: true, Items: []NewItem{{ItemName: "x", Quantity: d("1"), UnitPrice: d("1")}}},
		"orig no copy": {OriginalReceiptNo: "R1", Items: []NewItem{{ItemName: "x", Quantity: d("1"), UnitPrice: d("1")}}},
		"bad pay":      {PaymentType: "BITCOIN", Items: []NewItem{{ItemName: "x", Quantity: d("1"), UnitPrice: d("1")}}},
		"free sale":    {Items: []NewItem{{ItemName: "x", Quantity: d("1"), UnitPrice: d("0")}}},
		"bad cust pin": {CustomerTIN: "12", Items: []NewItem{{ItemName: "x", Quantity: d("1"), UnitPrice: d("1")}}},
	}
	for name, in := range cases {
		if _, err := buildInvoice(in); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	total := d("1.18")
	if _, err := buildInvoice(NewInvoice{TotalAmount: &total, Items: []NewItem{{ItemName: "x", Quantity: d("1"), UnitPrice: d("1"), TaxType: "A"}}}); err == nil {
		t.Error("total off by 2 cents accepted (want 1.16)")
	}
}

func TestBackoff(t *testing.T) {
	want := []string{"1m0s", "2m0s", "4m0s", "8m0s", "16m0s", "32m0s", "1h0m0s", "1h0m0s"}
	for i, w := range want {
		if got := Backoff(i + 1).String(); got != w {
			t.Errorf("attempt %d: %s, want %s", i+1, got, w)
		}
	}
}
