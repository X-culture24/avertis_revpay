package api

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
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
	"github.com/X-culture24/avertis_revpay/backend/internal/worker"
	"github.com/google/uuid"
)

type env struct {
	t      *testing.T
	srv    *httptest.Server
	bearer string
}

func (e env) call(method, path, auth string, body any) (int, map[string]any) {
	e.t.Helper()
	var rd io.Reader
	ct := "application/json"
	switch b := body.(type) {
	case nil:
	case *bytes.Buffer:
		rd = b
		ct = ""
	default:
		raw, _ := json.Marshal(b)
		rd = bytes.NewReader(raw)
	}
	req, _ := http.NewRequest(method, e.srv.URL+path, rd)
	if ct != "" {
		req.Header.Set("Content-Type", ct)
	}
	if auth != "" {
		req.Header.Set("Authorization", "Bearer "+auth)
	}
	return e.do(req)
}

func (e env) do(req *http.Request) (int, map[string]any) {
	e.t.Helper()
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer res.Body.Close()
	out := map[string]any{}
	_ = json.NewDecoder(res.Body).Decode(&out)
	return res.StatusCode, out
}

func (e env) upload(path, name, content string) (int, map[string]any) {
	e.t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, _ := mw.CreateFormFile("file", name)
	_, _ = fw.Write([]byte(content))
	_ = mw.Close()
	req, _ := http.NewRequest("POST", e.srv.URL+path, &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+e.bearer)
	return e.do(req)
}

func data(m map[string]any) map[string]any { d, _ := m["data"].(map[string]any); return d }

// TestIntegrations needs a scratch database: TEST_DATABASE_URL=postgres://… go test ./...
func TestIntegrations(t *testing.T) {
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

	// A business with a user and an active OSCU device.
	tin := "I" + strings.ToUpper(uuid.NewString()[:10])
	email := strings.ToLower(tin) + "@example.com"
	c, err := st.CreateCompany(ctx, pool, model.Company{CompanyName: "Integration test", TIN: tin, ContactPerson: "T",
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
	tok, err := issuer.Issue(ctx, u.ID)
	if err != nil {
		t.Fatal(err)
	}
	e := env{t: t, srv: srv, bearer: tok.Access}

	// API keys: made in the app, shown once, then usable by other systems.
	code, out := e.call("POST", "/api/mobile/api-keys/", e.bearer, map[string]any{"name": "Till 1"})
	key, _ := data(out)["key"].(string)
	if code != 201 || !strings.HasPrefix(key, "rvp_test_") {
		t.Fatalf("create key: %d %v", code, out)
	}
	if code, _ := e.call("GET", "/api/v1/", "", nil); code != 401 {
		t.Fatalf("no key: %d", code)
	}
	if code, _ := e.call("GET", "/api/v1/", "rvp_test_wrong", nil); code != 401 {
		t.Fatalf("wrong key: %d", code)
	}
	if code, out := e.call("GET", "/api/v1/", key, nil); code != 200 || data(out)["tin"] != tin {
		t.Fatalf("v1 root: %d %v", code, out)
	}

	// Webhook pointing at a local receiver (private addresses are allowed in this test only).
	got := make(chan *http.Request, 20)
	bodies := make(chan []byte, 20)
	recv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		got <- r
		bodies <- b
	}))
	defer recv.Close()
	if code, _ := e.call("PUT", "/api/mobile/webhook/", e.bearer, map[string]any{"url": "http://127.0.0.1:9/x"}); code != 400 {
		t.Fatalf("private webhook accepted: %d", code)
	}
	whSecret := "whsec_test"
	if err := st.SetWebhook(ctx, c.ID, recv.URL, whSecret, true); err != nil {
		t.Fatal(err)
	}

	// One invoice, sent twice with the same reference: one invoice only.
	inv := map[string]any{"external_ref": "POS-1", "customer_name": "Chebet Cafe", "payment_type": "CARD",
		"items": []map[string]any{{"item_name": "Milk 500ml", "quantity": 12, "unit_price": "55", "tax_type": "A"}}}
	code, out = e.call("POST", "/api/v1/invoices", key, inv)
	first := data(out)
	if code != 201 || first["status"] != "confirmed" || first["external_ref"] != "POS-1" || first["source"] != "api" {
		t.Fatalf("v1 create: %d %v", code, out)
	}
	code, out = e.call("POST", "/api/v1/invoices", key, inv)
	if code != 200 || out["duplicate"] != true || data(out)["id"] != first["id"] {
		t.Fatalf("v1 replay: %d %v", code, out)
	}
	if code, out := e.call("GET", "/api/v1/invoices/ref/POS-1", key, nil); code != 200 || data(out)["id"] != first["id"] {
		t.Fatalf("by ref: %d %v", code, out)
	}

	// The confirmed invoice reaches the webhook, signed.
	wh := &worker.Webhooks{Store: st, Log: log, AllowPrivate: true}
	wh.Drain(ctx)
	select {
	case r := <-got:
		body := <-bodies
		var ts int64
		var sig string
		fmt.Sscanf(strings.Replace(r.Header.Get("Revpay-Signature"), ",v1=", " ", 1), "t=%d %s", &ts, &sig)
		mac := hmac.New(sha256.New, []byte(whSecret))
		fmt.Fprintf(mac, "%d.%s", ts, body)
		if r.Header.Get("Revpay-Event") != "invoice.confirmed" || sig != hex.EncodeToString(mac.Sum(nil)) {
			t.Fatalf("webhook headers %v", r.Header)
		}
		var ev map[string]any
		_ = json.Unmarshal(body, &ev)
		if d, _ := ev["data"].(map[string]any); d["external_ref"] != "POS-1" || d["receipt_no"] == "" {
			t.Fatalf("webhook body %s", body)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no webhook delivered")
	}

	// Credit note by the caller's reference.
	code, out = e.call("POST", "/api/v1/invoices", key, map[string]any{"external_ref": "POS-1-R", "transaction_type": "refund",
		"original_external_ref": "POS-1", "refund_reason": "06",
		"items": []map[string]any{{"item_name": "Milk 500ml", "quantity": 2, "unit_price": "55", "tax_type": "A"}}})
	if code != 201 || data(out)["original_invoice_id"] != first["id"] {
		t.Fatalf("credit by ref: %d %v", code, out)
	}

	// Batch: two new, one repeat, one invalid, one without reference.
	code, out = e.call("POST", "/api/v1/invoices/batch", key, map[string]any{"invoices": []any{
		map[string]any{"external_ref": "POS-2", "items": []map[string]any{{"item_name": "Bread", "quantity": 1, "unit_price": "60"}}},
		map[string]any{"external_ref": "POS-3", "items": []map[string]any{{"item_name": "Sugar", "quantity": 2, "unit_price": "170"}}},
		inv,
		map[string]any{"external_ref": "POS-4", "items": []map[string]any{{"item_name": "", "quantity": 1, "unit_price": "1"}}},
		map[string]any{"items": []map[string]any{{"item_name": "X", "quantity": 1, "unit_price": "1"}}},
	}})
	if code != 207 || out["accepted"].(float64) != 2 || out["duplicates"].(float64) != 1 || out["errors"].(float64) != 2 {
		t.Fatalf("batch: %d %v", code, out)
	}
	if r := out["results"].([]any)[0].(map[string]any); r["invoice"].(map[string]any)["status"] != "retry" &&
		r["invoice"].(map[string]any)["status"] != "pending" {
		t.Fatalf("batch invoices should be queued: %v", r)
	}

	// Import from the app: preview, then issue; uploading again issues nothing.
	csvFile := "reference,customer_name,payment_type,item_name,quantity,unit_price,tax_type\n" +
		"IMP-1,Kipchoge Hardware,CASH,Cement,2,850,A\nIMP-1,Kipchoge Hardware,CASH,Nails 1kg,3,\"1,200.00\",A\n" +
		"IMP-2,,MOBILE,Paint,1,abc,A\nIMP-3,,CASH,Sand,1,500,C\nPOS-1,,CASH,Milk,1,55,A\n"
	code, out = e.upload("/api/mobile/invoices/import/", "sales.csv", csvFile)
	d := data(out)
	if code != 200 || d["dry_run"] != true || d["ready"].(float64) != 2 || d["errors"].(float64) != 1 || d["duplicates"].(float64) != 1 || d["total"] != "6648" {
		t.Fatalf("import preview: %d %v", code, out)
	}
	if n, _ := st.InvoiceByRef(ctx, pool, c.ID, "IMP-1"); n.ID != uuid.Nil {
		t.Fatal("dry run issued an invoice")
	}
	code, out = e.upload("/api/mobile/invoices/import/?dry_run=false", "sales.csv", csvFile)
	if d := data(out); code != 200 || d["issued"].(float64) != 2 || d["total"] != "6648" {
		t.Fatalf("import: %d %v", code, out)
	}
	imp, err := st.InvoiceByRef(ctx, pool, c.ID, "IMP-1")
	if err != nil || len(imp.Items) != 2 || imp.Source != "import" || imp.TotalAmount.StringFixed(2) != "6148.00" {
		t.Fatalf("imported invoice %+v %v", imp, err)
	}
	if code, out := e.upload("/api/mobile/invoices/import/?dry_run=false", "sales.csv", csvFile); code != 200 || data(out)["issued"].(float64) != 0 {
		t.Fatalf("re-import issued again: %v", out)
	}

	// Items: import a sheet, then the API updates one by code.
	code, out = e.upload("/api/mobile/items/import/?dry_run=false", "items.csv",
		"item_code;item_name;unit_price;tax_type\nMLK500;Milk 500ml;55;A\nMAIZE2;Maize flour 2kg;180;C\nBAD;Bad;1;Z\n")
	if d := data(out); code != 200 || d["added"].(float64) != 2 || len(d["row_errors"].([]any)) != 1 {
		t.Fatalf("items import: %d %v", code, out)
	}
	code, out = e.call("PUT", "/api/v1/items", key, map[string]any{"items": []map[string]any{{"item_code": "MLK500", "item_name": "Milk 500ml", "unit_price": "60", "tax_type": "A"}}})
	if d := data(out); code != 200 || d["updated"].(float64) != 1 {
		t.Fatalf("items put: %d %v", code, out)
	}
	items, _ := st.Items(ctx, c.ID, "MLK500")
	if len(items) != 1 || items[0].DefaultPrice.StringFixed(2) != "60.00" {
		t.Fatalf("items %v", items)
	}

	// Revoked keys stop working.
	code, out = e.call("GET", "/api/mobile/api-keys/", e.bearer, nil)
	id := out["data"].([]any)[0].(map[string]any)["id"].(string)
	if code, _ := e.call("DELETE", "/api/mobile/api-keys/"+id+"/", e.bearer, nil); code != 200 {
		t.Fatalf("revoke: %d", code)
	}
	if code, _ := e.call("GET", "/api/v1/", key, nil); code != 401 {
		t.Fatalf("revoked key still works: %d", code)
	}
	// The Excel template uploads as it is.
	req, _ := http.NewRequest("GET", srv.URL+"/api/mobile/templates/invoices.xlsx", nil)
	req.Header.Set("Authorization", "Bearer "+e.bearer)
	res, err := http.DefaultClient.Do(req)
	if err != nil || res.StatusCode != 200 {
		t.Fatalf("template: %v", err)
	}
	xlsx, _ := io.ReadAll(res.Body)
	res.Body.Close()
	code, out = e.upload("/api/mobile/invoices/import/", "template.xlsx", string(xlsx))
	if d := data(out); code != 200 || d["ready"].(float64) != 2 || d["errors"].(float64) != 0 {
		t.Fatalf("xlsx template import: %d %v", code, out)
	}

	// Templates download.
	if res, err := http.Get(srv.URL + "/api/v1/openapi.yaml"); err != nil || res.StatusCode != 200 {
		t.Fatal("openapi")
	}
}
