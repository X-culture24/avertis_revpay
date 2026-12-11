package service

import (
	"context"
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

// fakeKRA fails sales while down is true.
type fakeKRA struct {
	down  bool
	sends int
}

func (f *fakeKRA) Mock() bool { return true }
func (f *fakeKRA) InitDevice(_ context.Context, _ uuid.UUID, tin, _, serial, _ string) (kra.InitResult, error) {
	return kra.InitResult{CMCKey: "CMC-" + serial}, nil
}
func (f *fakeKRA) VerifyDevice(context.Context, model.Device) bool { return !f.down }
func (f *fakeKRA) SendSale(_ context.Context, inv model.Invoice, _ model.Device, _ bool) kra.SaleResult {
	f.sends++
	if f.down {
		return kra.SaleResult{ErrorMessage: "KRA API connection error", Retryable: true}
	}
	return kra.SaleResult{OK: true, ReceiptNo: "R-" + inv.InvoiceNo, InternalData: "I", Signature: "S"}
}

// TestRetryFlow needs a scratch database: TEST_DATABASE_URL=postgres://… go test ./...
func TestRetryFlow(t *testing.T) {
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

	tin := "T" + uuid.NewString()[:10]
	c, err := st.CreateCompany(ctx, pool, model.Company{CompanyName: "Test", TIN: tin, ContactPerson: "T",
		ContactEmail: tin + "@example.com", ContactPhone: "1", BusinessAddress: "a", Status: "pending"})
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Exec(ctx, `DELETE FROM revpay_companies WHERE id=$1`, c.ID)
	dev, err := svc.RegisterDevice(ctx, c, NewDevice{})
	if err != nil || dev.Status != "active" || dev.CMCKey == "" {
		t.Fatalf("device %+v, %v", dev, err)
	}

	fake.down = true
	inv, err := svc.CreateInvoice(ctx, c, NewInvoice{Items: []NewItem{{ItemName: "x", Quantity: decimal.NewFromInt(1), UnitPrice: decimal.NewFromInt(100)}}})
	if err != nil {
		t.Fatal(err)
	}
	if inv.Status != "retry" {
		t.Fatalf("status %s, want retry", inv.Status)
	}
	// Run the queue as the worker would, moving the clock past each backoff.
	for attempt := 1; attempt <= MaxAttempts+1; attempt++ {
		pool.Exec(ctx, `UPDATE kra_retry_queue SET next_retry=now() - interval '1 second' WHERE invoice_id=$1 AND status='pending'`, inv.ID)
		jobs, err := st.ClaimRetries(ctx, 10)
		if err != nil {
			t.Fatal(err)
		}
		for _, j := range jobs {
			if j.InvoiceID != inv.ID {
				continue
			}
			if err := svc.ProcessRetry(ctx, j); err != nil {
				t.Fatal(err)
			}
		}
	}
	got, _ := st.Invoice(ctx, pool, c.ID, inv.ID)
	var rows, attempts int
	var qstatus string
	pool.QueryRow(ctx, `SELECT count(*), max(attempt_count), max(status) FROM kra_retry_queue WHERE invoice_id=$1`, inv.ID).Scan(&rows, &attempts, &qstatus)
	if got.Status != "failed" || rows != 1 || attempts != MaxAttempts || qstatus != "failed" {
		t.Fatalf("after outage: invoice %s, queue rows %d attempts %d status %s (want failed, 1, %d, failed)", got.Status, rows, attempts, qstatus, MaxAttempts)
	}
	if fake.sends != MaxAttempts+1 { // first send + 5 retries
		t.Fatalf("sends %d", fake.sends)
	}

	// KRA is back: a manual resync gets it through.
	fake.down = false
	if _, err := svc.Resync(ctx, c, inv.ID); err != nil {
		t.Fatal(err)
	}
	jobs, _ := st.ClaimRetries(ctx, 10)
	for _, j := range jobs {
		if j.InvoiceID == inv.ID {
			if err := svc.ProcessRetry(ctx, j); err != nil {
				t.Fatal(err)
			}
		}
	}
	got, _ = st.Invoice(ctx, pool, c.ID, inv.ID)
	if got.Status != "confirmed" || got.ReceiptNo == "" || got.QRCodeData == "" {
		t.Fatalf("after resync: %s %q", got.Status, got.ReceiptNo)
	}
	var n int
	pool.QueryRow(ctx, `SELECT count(*) FROM notification_logs WHERE company_id=$1`, c.ID).Scan(&n)
	if n != 1 {
		t.Fatalf("notifications %d, want 1 (the rejection)", n)
	}

	// Invoice numbers run on per device per day.
	inv2, err := svc.CreateInvoice(ctx, c, NewInvoice{Items: []NewItem{{ItemName: "y", Quantity: decimal.NewFromInt(1), UnitPrice: decimal.NewFromInt(5)}}})
	if err != nil || inv2.InvoiceNo[len(inv2.InvoiceNo)-6:] != "000002" {
		t.Fatalf("second invoice %q, %v", inv2.InvoiceNo, err)
	}
}
