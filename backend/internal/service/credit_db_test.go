package service

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"testing"
	"time"

	"github.com/X-culture24/avertis_revpay/backend/internal/db"
	"github.com/X-culture24/avertis_revpay/backend/internal/kra"
	"github.com/X-culture24/avertis_revpay/backend/internal/model"
	"github.com/X-culture24/avertis_revpay/backend/internal/secret"
	"github.com/X-culture24/avertis_revpay/backend/internal/store"
	"github.com/google/uuid"
	"github.com/shopspring/decimal"
)

// TestCreditNotes needs a scratch database: TEST_DATABASE_URL=postgres://… go test ./...
func TestCreditNotes(t *testing.T) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	pool, err := db.Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	if err := db.Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	box, _ := secret.New("IcBAMfaCjiVrVuGCZ07aC4bRN0Rb0Nu1dBUz9mEL6uI=")
	st := &store.Store{Pool: pool, Box: box}
	fake := &fakeKRA{}
	now := time.Now()
	svc := &Service{Store: st, KRA: fake, Log: slog.New(slog.NewTextHandler(io.Discard, nil)), Now: func() time.Time { return now }}

	tin := "C" + uuid.NewString()[:10]
	c, err := st.CreateCompany(ctx, pool, model.Company{CompanyName: "Credit test", TIN: tin, ContactPerson: "T",
		ContactEmail: tin + "@example.com", ContactPhone: "1", BusinessAddress: "a", Status: "pending"})
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Exec(ctx, `DELETE FROM revpay_companies WHERE id=$1`, c.ID)
	if _, err := svc.RegisterDevice(ctx, c, NewDevice{}); err != nil {
		t.Fatal(err)
	}
	item := func(price int64) []NewItem {
		return []NewItem{{ItemName: "Cement", Quantity: decimal.NewFromInt(1), UnitPrice: decimal.NewFromInt(price), TaxType: "C"}}
	}
	problem := func(err error) string {
		var p *Problem
		if !errors.As(err, &p) {
			t.Fatalf("want a Problem, got %v", err)
		}
		return p.Message
	}

	sale, err := svc.CreateInvoice(ctx, c, NewInvoice{CustomerName: "Kipchoge Hardware", Items: item(1000)})
	if err != nil || sale.Status != "confirmed" {
		t.Fatalf("sale %s, %v", sale.Status, err)
	}

	// A credit note needs the sale and a KRA reason.
	if _, err := svc.CreateInvoice(ctx, c, NewInvoice{TransactionType: "refund", Items: item(100)}); err == nil {
		t.Fatal("credit note without original accepted")
	}
	if _, err := svc.CreateInvoice(ctx, c, NewInvoice{TransactionType: "refund", OriginalInvoiceID: &sale.ID, RefundReason: "99", Items: item(100)}); err == nil {
		t.Fatal("unknown refund reason accepted")
	}
	// A sale cannot carry a refund reason.
	if _, err := svc.CreateInvoice(ctx, c, NewInvoice{RefundReason: "06", Items: item(100)}); err == nil {
		t.Fatal("sale with refund reason accepted")
	}

	// Partial credit, then more than is left is refused.
	cn, err := svc.CreateInvoice(ctx, c, NewInvoice{TransactionType: "refund", OriginalInvoiceID: &sale.ID, RefundReason: "06", Items: item(600)})
	if err != nil {
		t.Fatal(err)
	}
	if cn.Status != "confirmed" || cn.OriginalReceiptNo != sale.ReceiptNo || cn.OriginalKRAInvcNo != sale.KRAInvcNo ||
		fake.last.OriginalKRAInvcNo != sale.KRAInvcNo || cn.KRAInvcNo != sale.KRAInvcNo+1 || cn.CustomerName != "Kipchoge Hardware" ||
		cn.OriginalInvoiceID == nil || *cn.OriginalInvoiceID != sale.ID || cn.RefundReason != "06" {
		t.Fatalf("credit note %+v", cn)
	}
	_, err = svc.CreateInvoice(ctx, c, NewInvoice{TransactionType: "refund", OriginalInvoiceID: &sale.ID, RefundReason: "06", Items: item(500)})
	if err == nil {
		t.Fatal("over-credit accepted")
	}
	t.Log(problem(err))
	if _, err := svc.CreateInvoice(ctx, c, NewInvoice{TransactionType: "refund", OriginalInvoiceID: &sale.ID, RefundReason: "01", Items: item(400)}); err != nil {
		t.Fatalf("crediting exactly what is left: %v", err)
	}

	// A credit note cannot be credited.
	if _, err := svc.CreateInvoice(ctx, c, NewInvoice{TransactionType: "refund", OriginalInvoiceID: &cn.ID, RefundReason: "06", Items: item(1)}); err == nil {
		t.Fatal("credit of a credit note accepted")
	}

	// KRA payload: receipt type R pointing at the sale.
	p := kra.SalesPayload(cn, model.Device{})
	if p["rcptTyCd"] != "R" || p["orgInvcNo"] != sale.KRAInvcNo || p["rfdRsnCd"] != "06" {
		t.Fatalf("payload %v %v %v", p["rcptTyCd"], p["orgInvcNo"], p["rfdRsnCd"])
	}

	// Revenue nets out: 1000 sold, 1000 credited.
	st2, err := st.Stats(ctx, c.ID, now.Add(-time.Hour), now.Add(-time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if !st2.TotalRevenue.IsZero() {
		t.Fatalf("revenue %s, want 0", st2.TotalRevenue)
	}
}
