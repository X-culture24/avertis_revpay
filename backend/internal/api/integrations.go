package api

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/csv"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/X-culture24/avertis_revpay/backend/internal/model"
	"github.com/X-culture24/avertis_revpay/backend/internal/service"
	"github.com/X-culture24/avertis_revpay/backend/internal/store"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/xuri/excelize/v2"
)

//go:embed openapi.yaml
var openAPISpec []byte

func isStaff(r *http.Request) bool { return userFrom(r).IsStaff }

// ---- /api/v1: for other systems, authenticated with an API key ----

func (a *API) v1(r chi.Router) {
	r.Get("/api/v1/openapi.yaml", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/yaml")
		_, _ = w.Write(openAPISpec)
	})
	r.Route("/api/v1", func(r chi.Router) {
		r.Use(a.requireAPIKey)
		r.Get("/", a.v1Root)
		r.Get("/invoices", a.invoices)
		r.Post("/invoices", a.v1CreateInvoice)
		r.Post("/invoices/batch", a.v1Batch)
		r.Get("/invoices/{id}", a.invoice)
		r.Get("/invoices/ref/{ref}", a.v1InvoiceByRef)
		r.Post("/invoices/{id}/resend", a.resync)
		r.Get("/items", a.items)
		r.Put("/items", a.v1PutItems)
	})
}

// limiter allows each API key a burst of 60 requests, refilled at 10 a second.
type limiter struct {
	mu      sync.Mutex
	buckets map[uuid.UUID]*bucket
}

type bucket struct {
	tokens float64
	at     time.Time
}

func (l *limiter) allow(id uuid.UUID) bool {
	const rate, burst = 10.0, 60.0
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.buckets == nil {
		l.buckets = map[uuid.UUID]*bucket{}
	}
	now := time.Now()
	b := l.buckets[id]
	if b == nil {
		b = &bucket{tokens: burst, at: now}
		l.buckets[id] = b
	}
	b.tokens = min(burst, b.tokens+now.Sub(b.at).Seconds()*rate)
	b.at = now
	if b.tokens < 1 {
		return false
	}
	b.tokens--
	return true
}

var rateLimits limiter

func (a *API) requireAPIKey(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := r.Header.Get("X-API-Key")
		if key == "" {
			key, _ = strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		}
		key = strings.TrimSpace(key)
		if !strings.HasPrefix(key, "rvp_") {
			fail(w, 401, "Send your API key in the Authorization header: Bearer rvp_…", "not_authenticated")
			return
		}
		k, err := a.Store.APIKeyByHash(r.Context(), service.HashKey(key))
		if errors.Is(err, store.ErrNotFound) {
			fail(w, 401, "This API key is not valid or has been revoked.", "invalid_api_key")
			return
		}
		if err != nil {
			a.serverError(w, r, err)
			return
		}
		if !rateLimits.allow(k.ID) {
			w.Header().Set("Retry-After", "1")
			fail(w, 429, "Too many requests. Slow down, or use /invoices/batch.", "rate_limited")
			return
		}
		c, err := a.Store.CompanyByID(r.Context(), k.CompanyID)
		if err != nil {
			a.problem(w, r, err)
			return
		}
		if c.Status == "suspended" || c.Status == "inactive" {
			fail(w, 403, "This business account is "+c.Status+".", "company_"+c.Status)
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), companyKey, c)))
	})
}

func (a *API) v1Root(w http.ResponseWriter, r *http.Request) {
	c := companyFrom(r)
	ok(w, map[string]any{"business": c.CompanyName, "tin": c.TIN, "kra_mode": a.kraMode(),
		"sandbox": c.IsSandbox || !productionKRA, "docs": "/api/v1/openapi.yaml"})
}

type v1InvoiceIn struct {
	invoiceIn
	ExternalRef         string `json:"external_ref"`
	OriginalExternalRef string `json:"original_external_ref"`
}

func (in v1InvoiceIn) toNew(deferSend bool) service.NewInvoice {
	n := in.invoiceIn.toNew()
	n.ExternalRef, n.OriginalExternalRef, n.Source, n.Defer = in.ExternalRef, in.OriginalExternalRef, "api", deferSend
	return n
}

// v1CreateInvoice issues one invoice. ?wait=false queues it instead of
// waiting for KRA. A repeated external_ref returns the first invoice with
// status 200 and Idempotent-Replayed: true.
func (a *API) v1CreateInvoice(w http.ResponseWriter, r *http.Request) {
	var in v1InvoiceIn
	if !decode(w, r, &in) {
		return
	}
	v, dup, err := a.Service.Issue(r.Context(), companyFrom(r), in.toNew(r.URL.Query().Get("wait") == "false"))
	if err != nil {
		a.problem(w, r, err)
		return
	}
	status := 201
	if dup {
		status = 200
		w.Header().Set("Idempotent-Replayed", "true")
	}
	writeJSON(w, status, map[string]any{"success": true, "duplicate": dup, "data": invoiceView(v), "message": statusMessage(v)})
}

// v1Batch takes up to 500 invoices. Each is checked and saved on its own
// and queued for KRA; the answer lists every invoice's outcome in order.
func (a *API) v1Batch(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 16<<20)
	var in struct {
		Invoices []v1InvoiceIn `json:"invoices"`
	}
	if !decodeLimit(w, r, &in) {
		return
	}
	if len(in.Invoices) == 0 || len(in.Invoices) > 500 {
		fail(w, 400, "Send between 1 and 500 invoices.", "invalid")
		return
	}
	c := companyFrom(r)
	results := make([]map[string]any, 0, len(in.Invoices))
	counts := map[string]int{}
	for i, x := range in.Invoices {
		res := map[string]any{"index": i, "external_ref": x.ExternalRef}
		if strings.TrimSpace(x.ExternalRef) == "" {
			res["status"], res["error"] = "error", map[string]any{"message": "external_ref is required in a batch, so it can be safely resent"}
		} else if v, dup, err := a.Service.Issue(r.Context(), c, x.toNew(true)); err != nil {
			var p *service.Problem
			if !errors.As(err, &p) {
				a.serverError(w, r, err)
				return
			}
			res["status"], res["error"] = "error", map[string]any{"message": p.Message, "code": p.Code, "fields": p.Fields}
		} else {
			res["status"], res["invoice"] = "accepted", invoiceView(v)
			if dup {
				res["status"] = "duplicate"
			}
		}
		counts[res["status"].(string)]++
		results = append(results, res)
	}
	writeJSON(w, 207, map[string]any{"success": counts["error"] == 0, "accepted": counts["accepted"],
		"duplicates": counts["duplicate"], "errors": counts["error"], "results": results})
}

func (a *API) v1InvoiceByRef(w http.ResponseWriter, r *http.Request) {
	v, err := a.Store.InvoiceByRef(r.Context(), a.Store.Pool, companyFrom(r).ID, chi.URLParam(r, "ref"))
	if err != nil {
		a.problem(w, r, err)
		return
	}
	ok(w, invoiceView(v))
}

// v1PutItems adds or updates up to 1000 items by code.
func (a *API) v1PutItems(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 8<<20)
	var in struct {
		Items []struct {
			ItemCode      string      `json:"item_code"`
			ItemName      string      `json:"item_name"`
			UnitPrice     flexDecimal `json:"unit_price"`
			TaxType       string      `json:"tax_type"`
			UnitOfMeasure string      `json:"unit_of_measure"`
			Category      string      `json:"category"`
		} `json:"items"`
	}
	if !decodeLimit(w, r, &in) {
		return
	}
	if len(in.Items) == 0 || len(in.Items) > 1000 {
		fail(w, 400, "Send between 1 and 1000 items.", "invalid")
		return
	}
	t := service.Sheet{Header: service.ItemColumns}
	for _, it := range in.Items {
		price := ""
		if it.UnitPrice.Set {
			price = it.UnitPrice.String()
		}
		t.Rows = append(t.Rows, []string{it.ItemCode, it.ItemName, price, it.TaxType, it.UnitOfMeasure, it.Category})
	}
	res, err := a.Service.ImportItems(r.Context(), companyFrom(r), t, false)
	if err != nil {
		a.problem(w, r, err)
		return
	}
	ok(w, res)
}

// decodeLimit is decode for bodies whose size limit is already set.
func decodeLimit(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := jsonDecoder(r.Body).Decode(v); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			fail(w, 413, "The request is too large.", "too_large")
			return false
		}
		fail(w, 400, "The request body is not valid JSON.", "invalid_json")
		return false
	}
	return true
}

// ---- imports (app) ----

// readSheet reads the uploaded "file": CSV (comma or semicolon) or Excel.
func readSheet(w http.ResponseWriter, r *http.Request) (service.Sheet, bool) {
	r.Body = http.MaxBytesReader(w, r.Body, 10<<20)
	f, hdr, err := r.FormFile("file")
	if err != nil {
		fail(w, 400, "Attach the file as 'file' (CSV or Excel, at most 10 MB).", "invalid")
		return service.Sheet{}, false
	}
	defer f.Close()
	data, err := io.ReadAll(f)
	if err != nil {
		fail(w, 413, "The file is too large (at most 10 MB).", "too_large")
		return service.Sheet{}, false
	}
	var rows [][]string
	name := strings.ToLower(hdr.Filename)
	if bytes.HasPrefix(data, []byte("PK")) || strings.HasSuffix(name, ".xlsx") {
		x, err := excelize.OpenReader(bytes.NewReader(data))
		if err != nil {
			fail(w, 400, "This Excel file could not be read. Save it as .xlsx or CSV.", "invalid")
			return service.Sheet{}, false
		}
		defer x.Close()
		rows, err = x.GetRows(x.GetSheetName(0))
		if err != nil {
			fail(w, 400, "This Excel file could not be read.", "invalid")
			return service.Sheet{}, false
		}
	} else {
		data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
		if !utf8.Valid(data) {
			fail(w, 400, "Save the CSV as UTF-8.", "invalid")
			return service.Sheet{}, false
		}
		cr := csv.NewReader(bytes.NewReader(data))
		first, _, _ := strings.Cut(string(data), "\n")
		if strings.Count(first, ";") > strings.Count(first, ",") {
			cr.Comma = ';'
		}
		cr.FieldsPerRecord = -1
		rows, err = cr.ReadAll()
		if err != nil {
			fail(w, 400, "The CSV could not be read: "+err.Error(), "invalid")
			return service.Sheet{}, false
		}
	}
	if len(rows) < 2 {
		fail(w, 400, "The file has no rows under the header.", "invalid")
		return service.Sheet{}, false
	}
	return service.Sheet{Header: rows[0], Rows: rows[1:]}, true
}

func (a *API) importInvoices(w http.ResponseWriter, r *http.Request) {
	t, good := readSheet(w, r)
	if !good {
		return
	}
	res, err := a.Service.ImportInvoices(r.Context(), companyFrom(r), t, r.URL.Query().Get("dry_run") != "false")
	if err != nil {
		a.problem(w, r, err)
		return
	}
	ok(w, res)
}

func (a *API) importItems(w http.ResponseWriter, r *http.Request) {
	t, good := readSheet(w, r)
	if !good {
		return
	}
	res, err := a.Service.ImportItems(r.Context(), companyFrom(r), t, r.URL.Query().Get("dry_run") != "false")
	if err != nil {
		a.problem(w, r, err)
		return
	}
	ok(w, res)
}

// template serves invoices.csv, invoices.xlsx, items.csv or items.xlsx with
// the columns and two example rows.
func (a *API) template(w http.ResponseWriter, r *http.Request) {
	name := chi.URLParam(r, "name")
	kind, ext, _ := strings.Cut(name, ".")
	var rows [][]string
	switch kind {
	case "invoices":
		rows = [][]string{service.InvoiceColumns,
			{"POS-1001", "Chebet Cafe", "P051234567X", "CARD", "MLK500", "Milk 500ml", "12", "55.00", "A", "PCS"},
			{"POS-1001", "Chebet Cafe", "P051234567X", "CARD", "BRD400", "Bread 400g", "6", "60.00", "A", "PCS"},
			{"POS-1002", "", "", "CASH", "SUG2", "Sugar 2kg", "1", "340.00", "A", "PCS"}}
	case "items":
		rows = [][]string{service.ItemColumns,
			{"MLK500", "Milk 500ml", "55.00", "A", "PCS", "Dairy"},
			{"MAIZE2", "Maize flour 2kg", "180.00", "C", "PCS", "Flour"}}
	default:
		fail(w, 404, "Not found", "not_found")
		return
	}
	w.Header().Set("Content-Disposition", `attachment; filename="revpay-`+name+`"`)
	switch ext {
	case "csv":
		w.Header().Set("Content-Type", "text/csv; charset=utf-8")
		cw := csv.NewWriter(w)
		_ = cw.WriteAll(rows)
	case "xlsx":
		x := excelize.NewFile()
		defer x.Close()
		sheet := x.GetSheetName(0)
		bold, _ := x.NewStyle(&excelize.Style{Font: &excelize.Font{Bold: true}})
		for i, row := range rows {
			cellName, _ := excelize.CoordinatesToCellName(1, i+1)
			vals := make([]any, len(row))
			for j, v := range row {
				vals[j] = v
			}
			_ = x.SetSheetRow(sheet, cellName, &vals)
		}
		end, _ := excelize.CoordinatesToCellName(len(rows[0]), 1)
		_ = x.SetCellStyle(sheet, "A1", end, bold)
		_ = x.SetColWidth(sheet, "A", "J", 16)
		w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
		_ = x.Write(w)
	default:
		fail(w, 404, "Not found", "not_found")
	}
}

// ---- API keys and webhook (app settings) ----

func (a *API) listAPIKeys(w http.ResponseWriter, r *http.Request) {
	keys, err := a.Store.APIKeys(r.Context(), companyFrom(r).ID)
	if err != nil {
		a.serverError(w, r, err)
		return
	}
	ok(w, keys)
}

func (a *API) createAPIKey(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name string `json:"name"`
	}
	if !decode(w, r, &in) {
		return
	}
	c := companyFrom(r)
	k, key, err := a.Service.CreateAPIKey(r.Context(), c, userFrom(r).ID, in.Name, c.IsSandbox || !productionKRA)
	if err != nil {
		a.problem(w, r, err)
		return
	}
	created(w, map[string]any{"key": key, "api_key": k}, "Copy the key now: it will not be shown again.")
}

func (a *API) revokeAPIKey(w http.ResponseWriter, r *http.Request) {
	id, good := pathID(w, r)
	if !good {
		return
	}
	if err := a.Store.RevokeAPIKey(r.Context(), companyFrom(r).ID, id); err != nil {
		a.problem(w, r, err)
		return
	}
	okMsg(w, nil, "API key revoked")
}

func (a *API) webhookView(r *http.Request, c model.Company) (map[string]any, error) {
	wh, err := a.Store.Webhook(r.Context(), c.ID)
	if errors.Is(err, store.ErrNotFound) {
		return map[string]any{"configured": false, "deliveries": []any{}}, nil
	}
	if err != nil {
		return nil, err
	}
	deliveries, err := a.Store.Deliveries(r.Context(), c.ID, 20)
	if err != nil {
		return nil, err
	}
	hint := ""
	if len(wh.Secret) > 10 {
		hint = wh.Secret[:10] + "…"
	}
	return map[string]any{"configured": true, "url": wh.URL, "enabled": wh.Enabled, "secret_hint": hint,
		"updated_at": wh.UpdatedAt, "deliveries": deliveries}, nil
}

func (a *API) getWebhook(w http.ResponseWriter, r *http.Request) {
	v, err := a.webhookView(r, companyFrom(r))
	if err != nil {
		a.serverError(w, r, err)
		return
	}
	ok(w, v)
}

func (a *API) putWebhook(w http.ResponseWriter, r *http.Request) {
	var in struct {
		URL          string `json:"url"`
		Enabled      *bool  `json:"enabled"`
		RotateSecret bool   `json:"rotate_secret"`
	}
	if !decode(w, r, &in) {
		return
	}
	enabled := in.Enabled == nil || *in.Enabled
	c := companyFrom(r)
	secret, err := a.Service.SetWebhook(r.Context(), c, in.URL, enabled, in.RotateSecret)
	if err != nil {
		a.problem(w, r, err)
		return
	}
	v, err := a.webhookView(r, c)
	if err != nil {
		a.serverError(w, r, err)
		return
	}
	msg := "Webhook saved"
	if secret != "" {
		v["secret"] = secret
		msg = "Webhook saved. Copy the signing secret now: it will not be shown again."
	}
	okMsg(w, v, msg)
}

func (a *API) deleteWebhook(w http.ResponseWriter, r *http.Request) {
	if err := a.Store.DeleteWebhook(r.Context(), companyFrom(r).ID); err != nil {
		a.serverError(w, r, err)
		return
	}
	okMsg(w, nil, "Webhook removed")
}

func (a *API) testWebhook(w http.ResponseWriter, r *http.Request) {
	c := companyFrom(r)
	body := map[string]any{"id": uuid.NewString(), "event": "ping", "created_at": time.Now().UTC(),
		"data": map[string]any{"business": c.CompanyName, "message": "Test event from Revpay"}}
	queued, err := a.Store.EnqueueWebhook(r.Context(), a.Store.Pool, c.ID, "ping", nil, body, true)
	if err != nil {
		a.serverError(w, r, err)
		return
	}
	if !queued {
		fail(w, 400, "Set a webhook URL first.", "invalid")
		return
	}
	okMsg(w, nil, "Test event queued; it is sent within a few seconds.")
}
