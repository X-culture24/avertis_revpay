package api

import (
	"context"
	"io"
	"log/slog"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/X-culture24/avertis_revpay/backend/internal/auth"
	"github.com/X-culture24/avertis_revpay/backend/internal/db"
	"github.com/X-culture24/avertis_revpay/backend/internal/kra"
	"github.com/X-culture24/avertis_revpay/backend/internal/model"
	"github.com/X-culture24/avertis_revpay/backend/internal/secret"
	"github.com/X-culture24/avertis_revpay/backend/internal/service"
	"github.com/X-culture24/avertis_revpay/backend/internal/store"
	"github.com/google/uuid"
	"github.com/shopspring/decimal"
)

func num(v any) float64 {
	switch x := v.(type) {
	case float64:
		return x
	case string:
		f, _ := decimal.RequireFromString(x).Float64()
		return f
	}
	return -1
}

// TestTISReports covers KRA's TIS rules: no receipt before KRA answers
// (section 10) and the X, Z and PLU reports (sections 15 to 18).
func TestTISReports(t *testing.T) {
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
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	svc := &service.Service{Store: st, KRA: kra.NewMock(pool), Log: log}
	issuer := &auth.Issuer{DB: pool, Key: []byte("test-secret-key-test-secret-key!"), AccessTTL: time.Hour, RefreshTTL: time.Hour}
	a := &API{Store: st, Service: svc, Log: log, Tokens: issuer, MockKRA: true, Version: "test"}
	srv := httptest.NewServer(a.Router())
	defer srv.Close()

	tin := "Z" + strings.ToUpper(uuid.NewString()[:10])
	email := strings.ToLower(tin) + "@example.com"
	c, err := st.CreateCompany(ctx, pool, model.Company{CompanyName: "Mama Mboga Ltd", TIN: tin, ContactPerson: "T",
		ContactEmail: email, ContactPhone: "1", BusinessAddress: "a", Status: "active"})
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Exec(ctx, `DELETE FROM revpay_companies WHERE id=$1`, c.ID)
	hash, _ := auth.HashPassword("x-Password-1")
	u, err := st.CreateUser(ctx, pool, email, hash, "Test", "User")
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Exec(ctx, `DELETE FROM auth_user WHERE id=$1`, u.ID)
	if _, err := svc.RegisterDevice(ctx, c, service.NewDevice{}); err != nil {
		t.Fatal(err)
	}
	tok, _ := issuer.Issue(ctx, u.ID)
	e := env{t: t, srv: srv, bearer: tok.Access}
	get := func(path string) map[string]any {
		t.Helper()
		code, out := e.call("GET", "/api/mobile"+path, e.bearer, nil)
		if code != 200 {
			t.Fatalf("GET %s: %d %v", path, code, out)
		}
		return data(out)
	}
	issue := func(in service.NewInvoice) model.Invoice {
		t.Helper()
		inv, err := svc.CreateInvoice(ctx, c, in)
		if err != nil || inv.Status != "confirmed" {
			t.Fatalf("invoice %s, %v", inv.Status, err)
		}
		return inv
	}
	line := func(name, price, tax string) []service.NewItem {
		return []service.NewItem{{ItemCode: strings.ToUpper(name[:3]), ItemName: name, Quantity: decimal.NewFromInt(2),
			UnitPrice: decimal.RequireFromString(price), TaxType: tax}}
	}

	// Sales: 2 × 500 at 16% by card (1160), 2 × 50 exempt in cash (100).
	sale := issue(service.NewInvoice{PaymentType: "CARD", Items: line("Sugar 2kg", "500", "B")})
	issue(service.NewInvoice{PaymentType: "CASH", Items: line("Maize flour", "50", "A")})
	// A credit note for half the sugar, a copy, and a reverse invoice: none are normal sales.
	issue(service.NewInvoice{TransactionType: "refund", OriginalInvoiceID: &sale.ID, RefundReason: "06", PaymentType: "CARD",
		Items: []service.NewItem{{ItemCode: "SUG", ItemName: "Sugar 2kg", Quantity: decimal.NewFromInt(1), UnitPrice: decimal.NewFromInt(500), TaxType: "B"}}})
	issue(service.NewInvoice{IsCopy: true, OriginalReceiptNo: sale.ReceiptNo, Items: line("Sugar 2kg", "500", "B")})
	issue(service.NewInvoice{TransactionType: "purchase", CustomerName: "Wanjiku Farm", Items: line("Maize 90kg", "3200", "A")})

	// Section 10: no receipt while KRA has not answered.
	pending := issue(service.NewInvoice{Items: line("Bread", "60", "B")})
	pool.Exec(ctx, `UPDATE kra_invoices SET status='pending' WHERE id=$1`, pending.ID)
	for _, p := range []string{"receipt/", "receipt/print/", "pdf/"} {
		if code, out := e.call("GET", "/api/mobile/invoices/"+pending.ID.String()+"/"+p, e.bearer, nil); code != 409 || out["code"] != "receipt_not_ready" {
			t.Fatalf("%s of a pending invoice: %d %v", p, code, out)
		}
	}
	if code, _ := e.call("GET", "/api/mobile/invoices/"+sale.ID.String()+"/receipt/", e.bearer, nil); code != 200 {
		t.Fatalf("receipt of a confirmed sale: %d", code)
	}

	// X report: everything so far, since there is no Z yet.
	x := get("/reports/x/")
	r := x["report"].(map[string]any)
	group := func(k string) (float64, float64) {
		g := r[k].(map[string]any)
		return num(g["count"]), num(g["amount"])
	}
	if x["title"] != "X DAILY REPORT" || x["tin"] != tin || r["period_start"] != nil {
		t.Fatalf("X header %v", x)
	}
	if n, amt := group("sales"); n != 2 || amt != 1260 {
		t.Fatalf("NS %v %v, want 2 / 1260", n, amt)
	}
	if n, amt := group("credit_notes"); n != 1 || amt != 580 {
		t.Fatalf("NC %v %v, want 1 / 580", n, amt)
	}
	if n, amt := group("copies"); n != 1 || amt != 1160 {
		t.Fatalf("copies %v %v", n, amt)
	}
	if n, _ := group("reverse_invoices"); n != 1 {
		t.Fatalf("reverse invoices %v", n)
	}
	if num(r["incomplete_sales"]) != 1 || num(r["items_sold"]) != 4 {
		t.Fatalf("incomplete %v items %v", r["incomplete_sales"], r["items_sold"])
	}
	lines := r["tax_lines"].([]any)
	b := lines[1].(map[string]any)
	if len(lines) != 2 || b["tax_type"] != "B" || num(b["sales_taxable"]) != 1000 || num(b["sales_tax"]) != 160 ||
		num(b["credit_taxable"]) != 500 || num(b["credit_tax"]) != 80 {
		t.Fatalf("tax lines %v", lines)
	}
	pays := r["payments"].([]any)
	card := pays[0].(map[string]any)
	if len(pays) != 2 || card["payment_type"] != "CARD" || num(card["sales"]) != 1160 || num(card["credit_notes"]) != 580 {
		t.Fatalf("payments %v", pays)
	}

	// Z report 1 closes the period; the next X starts empty.
	code, out := e.call("POST", "/api/mobile/reports/z/", e.bearer, nil)
	z1 := data(out)
	if code != 201 || z1["title"] != "Z DAILY REPORT" || num(z1["report"].(map[string]any)["number"]) != 1 {
		t.Fatalf("Z: %d %v", code, out)
	}
	if n, _ := func() (float64, float64) { r = get("/reports/x/")["report"].(map[string]any); return group("sales") }(); n != 0 {
		t.Fatalf("X after Z still shows %v sales", n)
	}
	issue(service.NewInvoice{Items: line("Bread", "60", "B")})
	code, out = e.call("POST", "/api/mobile/reports/z/", e.bearer, nil)
	r = data(out)["report"].(map[string]any)
	if n, amt := group("sales"); code != 201 || num(r["number"]) != 2 || n != 1 || amt != 139.2 || r["period_start"] == nil {
		t.Fatalf("Z2: %d %v", code, r)
	}
	list := e.callList("/api/mobile/reports/z/")
	if len(list) != 2 {
		t.Fatalf("Z list %d", len(list))
	}
	id := list[1].(map[string]any)["report"].(map[string]any)["id"].(string)
	if num(get("/reports/z/" + id + "/")["report"].(map[string]any)["number"]) != 1 {
		t.Fatal("Z 1 by id")
	}

	// PLU: today's items, net of credit notes; no stock is kept.
	plu := get("/reports/plu/")
	var sugar map[string]any
	for _, it := range plu["items"].([]any) {
		if m := it.(map[string]any); m["item_name"] == "Sugar 2kg" {
			sugar = m
		}
	}
	if plu["title"] != "PLU REPORT" || sugar == nil || num(sugar["quantity_sold"]) != 2 || num(sugar["quantity_returned"]) != 1 ||
		num(sugar["amount"]) != 580 || sugar["remaining_stock"] != nil {
		t.Fatalf("PLU %v", plu)
	}
}

func (e env) callList(path string) []any {
	e.t.Helper()
	code, out := e.call("GET", path, e.bearer, nil)
	list, _ := out["data"].([]any)
	if code != 200 {
		e.t.Fatalf("GET %s: %d", path, code)
	}
	return list
}
