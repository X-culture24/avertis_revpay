package api

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/X-culture24/avertis_revpay/backend/internal/model"
	"github.com/X-culture24/avertis_revpay/backend/internal/receipt"
	"github.com/X-culture24/avertis_revpay/backend/internal/service"
	"github.com/X-culture24/avertis_revpay/backend/internal/store"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"
)

func monthStart(t time.Time) time.Time {
	t = t.In(receipt.Nairobi)
	return time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, receipt.Nairobi)
}

func dayStart(t time.Time) time.Time {
	t = t.In(receipt.Nairobi)
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, receipt.Nairobi)
}

// ---- dashboard ----

func (a *API) dashboard(w http.ResponseWriter, r *http.Request) {
	c := companyFrom(r)
	now := time.Now()
	st, err := a.Store.Stats(r.Context(), c.ID, monthStart(now), dayStart(now))
	if err != nil {
		a.serverError(w, r, err)
		return
	}
	rate := 0.0
	if st.TotalInvoices > 0 {
		rate = float64(int(10000*float64(st.SuccessfulInvoices)/float64(st.TotalInvoices))) / 100
	}
	mode := "none"
	switch len(st.DeviceTypes) {
	case 0:
	case 1:
		mode = st.DeviceTypes[0]
	default:
		mode = "mixed"
	}
	ok(w, map[string]any{
		"total_invoices": st.TotalInvoices, "successful_invoices": st.SuccessfulInvoices,
		"failed_invoices": st.FailedInvoices, "pending_invoices": st.PendingInvoices, "today_invoices": st.TodayInvoices,
		"total_revenue": money(st.TotalRevenue), "total_tax": money(st.TotalTax), "month_revenue": money(st.MonthRevenue),
		"success_rate": rate, "integration_mode": mode, "last_sync": isoOrNil(st.LastSync),
		"devices": map[string]any{"total": st.DevicesTotal, "active": st.DevicesActive, "pending": st.DevicesPending, "failed": st.DevicesFailed},
		"company": companyView(c),
	})
}

// ---- profile ----

func (a *API) profile(w http.ResponseWriter, r *http.Request) {
	c := companyFrom(r)
	ok(w, map[string]any{"user": userView(userFrom(r), nil), "company": companyView(c)})
}

// PATCH /company/profile/ {full_name, company_name, contact_phone, business_address}
// The KRA PIN cannot be changed here: devices and invoices are registered
// under it.
func (a *API) updateProfile(w http.ResponseWriter, r *http.Request) {
	var in struct {
		FullName        *string `json:"full_name"`
		CompanyName     *string `json:"company_name"`
		ContactPhone    *string `json:"contact_phone"`
		BusinessAddress *string `json:"business_address"`
	}
	if !decode(w, r, &in) {
		return
	}
	fields := map[string]string{}
	trim := func(p *string, key string, max int) *string {
		if p == nil {
			return nil
		}
		v := strings.TrimSpace(*p)
		if v == "" {
			fields[key] = "Required"
		} else if len(v) > max {
			fields[key] = "Too long"
		}
		return &v
	}
	name := trim(in.FullName, "full_name", 100)
	patch := store.CompanyPatch{Name: trim(in.CompanyName, "company_name", 200),
		Phone: trim(in.ContactPhone, "contact_phone", 20), Address: trim(in.BusinessAddress, "business_address", 500)}
	if len(fields) > 0 {
		a.problem(w, r, &service.Problem{Status: 400, Message: "Please correct the highlighted fields.", Fields: fields})
		return
	}
	u, c := userFrom(r), companyFrom(r)
	err := a.Store.InTx(r.Context(), func(tx pgx.Tx) error {
		if name != nil {
			first, last, _ := strings.Cut(strings.Join(strings.Fields(*name), " "), " ")
			if err := a.Store.UpdateUserName(r.Context(), tx, u.ID, first, last); err != nil {
				return err
			}
			u.FirstName, u.LastName = first, last
		}
		var err error
		c, err = a.Store.UpdateCompany(r.Context(), tx, c.ID, patch)
		return err
	})
	if err != nil {
		a.problem(w, r, err)
		return
	}
	okMsg(w, map[string]any{"user": userView(u, nil), "company": companyView(c)}, "Profile updated")
}

// ---- devices ----

func (a *API) devices(w http.ResponseWriter, r *http.Request) {
	list, err := a.Store.Devices(r.Context(), companyFrom(r).ID)
	if err != nil {
		a.serverError(w, r, err)
		return
	}
	out := make([]map[string]any, 0, len(list))
	for _, d := range list {
		out = append(out, deviceView(d))
	}
	ok(w, out)
}

func (a *API) device(w http.ResponseWriter, r *http.Request) {
	id, good := pathID(w, r)
	if !good {
		return
	}
	d, err := a.Store.Device(r.Context(), a.Store.Pool, companyFrom(r).ID, id)
	if err != nil {
		a.problem(w, r, err)
		return
	}
	ok(w, deviceView(d))
}

func (a *API) createDevice(w http.ResponseWriter, r *http.Request) {
	var in struct {
		SerialNumber    string `json:"serial_number"`
		DeviceName      string `json:"device_name"`
		DeviceType      string `json:"device_type"`
		IntegrationType string `json:"integration_type"`
		BhfID           string `json:"bhf_id"`
		POSVersion      string `json:"pos_version"`
	}
	if !decode(w, r, &in) {
		return
	}
	if len(in.DeviceName) > 100 || len(in.POSVersion) > 20 || len(in.IntegrationType) > 20 {
		fail(w, 400, "Device name, POS version or integration type is too long.", "invalid")
		return
	}
	d, err := a.Service.RegisterDevice(r.Context(), companyFrom(r), service.NewDevice{SerialNumber: strings.TrimSpace(in.SerialNumber),
		DeviceName: strings.TrimSpace(in.DeviceName), DeviceType: in.DeviceType, IntegrationType: in.IntegrationType,
		BhfID: strings.TrimSpace(in.BhfID), POSVersion: strings.TrimSpace(in.POSVersion)})
	var p *service.Problem
	if errors.As(err, &p) && p.Code == "kra_init_failed" && d.SerialNumber != "" {
		// Saved but KRA said no: report both.
		writeJSON(w, 201, map[string]any{"success": true, "data": deviceView(d),
			"message": "Device saved, but KRA did not register it: " + p.Message, "warning": p.Message})
		return
	}
	if err != nil {
		a.problem(w, r, err)
		return
	}
	created(w, deviceView(d), "Device registered with KRA")
}

func (a *API) updateDevice(w http.ResponseWriter, r *http.Request) {
	id, good := pathID(w, r)
	if !good {
		return
	}
	var in struct {
		DeviceName *string `json:"device_name"`
		POSVersion *string `json:"pos_version"`
	}
	if !decode(w, r, &in) {
		return
	}
	if in.DeviceName != nil {
		v := strings.TrimSpace(*in.DeviceName)
		if v == "" || len(v) > 100 {
			fail(w, 400, "Device name must be 1–100 characters.", "invalid")
			return
		}
		in.DeviceName = &v
	}
	if in.POSVersion != nil && len(*in.POSVersion) > 20 {
		fail(w, 400, "POS version is too long.", "invalid")
		return
	}
	d, err := a.Store.UpdateDevice(r.Context(), companyFrom(r).ID, id, store.DeviceUpdate{Name: in.DeviceName, POSVersion: in.POSVersion})
	if err != nil {
		a.problem(w, r, err)
		return
	}
	okMsg(w, deviceView(d), "Device updated")
}

func (a *API) deleteDevice(w http.ResponseWriter, r *http.Request) {
	id, good := pathID(w, r)
	if !good {
		return
	}
	c := companyFrom(r)
	var n int
	if err := a.Store.Pool.QueryRow(r.Context(), `SELECT count(*) FROM kra_invoices WHERE company_id=$1 AND device_id=$2`, c.ID, id).Scan(&n); err != nil {
		a.serverError(w, r, err)
		return
	}
	if n > 0 {
		fail(w, 409, fmt.Sprintf("This device has issued %d invoices and must be kept for KRA records.", n), "device_has_invoices")
		return
	}
	if err := a.Store.DeleteDevice(r.Context(), c.ID, id); err != nil {
		a.problem(w, r, err)
		return
	}
	okMsg(w, nil, "Device removed")
}

func (a *API) syncDevice(w http.ResponseWriter, r *http.Request) {
	id, good := pathID(w, r)
	if !good {
		return
	}
	c := companyFrom(r)
	d, err := a.Store.Device(r.Context(), a.Store.Pool, c.ID, id)
	if err != nil {
		a.problem(w, r, err)
		return
	}
	res, err := a.Service.SyncDevice(r.Context(), c, d)
	if err != nil {
		a.problem(w, r, err)
		return
	}
	writeJSON(w, 200, map[string]any{"success": true, "message": res.Message,
		"data": map[string]any{"device": deviceView(res.Device), "kra_status": res.KRAStatus}})
}

// POST /devices/activate/ {serial_number} (or {id})
func (a *API) activateDevice(w http.ResponseWriter, r *http.Request) {
	var in struct {
		SerialNumber string `json:"serial_number"`
	}
	if !decode(w, r, &in) {
		return
	}
	c := companyFrom(r)
	d, err := a.Store.DeviceBySerial(r.Context(), c.ID, strings.TrimSpace(in.SerialNumber))
	if err != nil {
		a.problem(w, r, err)
		return
	}
	if d.Status == "active" && (d.HasCMCKey() || d.DeviceType == "vscu") {
		okMsg(w, deviceView(d), "Device is already active")
		return
	}
	d, err = a.Service.ActivateDevice(r.Context(), c, d)
	if err != nil {
		a.problem(w, r, err)
		return
	}
	okMsg(w, deviceView(d), "Device activated with KRA")
}

// ---- invoices ----

func parseDay(s string, end bool) (*time.Time, error) {
	if s == "" {
		return nil, nil
	}
	t, err := time.ParseInLocation("2006-01-02", s, receipt.Nairobi)
	if err != nil {
		return nil, err
	}
	if end {
		t = t.AddDate(0, 0, 1)
	}
	return &t, nil
}

// GET /invoices/?page=1&limit=20&status=&search=&from=YYYY-MM-DD&to=YYYY-MM-DD
func (a *API) invoices(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	page, _ := strconv.Atoi(q.Get("page"))
	limit, _ := strconv.Atoi(q.Get("limit"))
	if page < 1 {
		page = 1
	}
	if limit < 1 || limit > 100 {
		limit = 20
	}
	f := store.InvoiceFilter{Status: q.Get("status"), Search: strings.TrimSpace(q.Get("search")), ExternalRef: strings.TrimSpace(q.Get("external_ref"))}
	var err error
	if f.From, err = parseDay(q.Get("from"), false); err == nil {
		f.To, err = parseDay(q.Get("to"), true)
	}
	if err != nil {
		fail(w, 400, "Dates must be YYYY-MM-DD.", "invalid")
		return
	}
	list, total, err := a.Store.Invoices(r.Context(), companyFrom(r).ID, f, limit, (page-1)*limit)
	if err != nil {
		a.serverError(w, r, err)
		return
	}
	out := make([]map[string]any, 0, len(list))
	for _, v := range list {
		out = append(out, invoiceView(v))
	}
	writeJSON(w, 200, map[string]any{"success": true, "data": out, "count": total, "page": page, "limit": limit,
		"has_more": page*limit < total})
}

func (a *API) invoice(w http.ResponseWriter, r *http.Request) {
	id, good := pathID(w, r)
	if !good {
		return
	}
	v, err := a.Store.Invoice(r.Context(), a.Store.Pool, companyFrom(r).ID, id)
	if err != nil {
		a.problem(w, r, err)
		return
	}
	ok(w, invoiceView(v))
}

type invoiceIn struct {
	CustomerName      string     `json:"customer_name"`
	CustomerTIN       string     `json:"customer_tin"`
	PaymentType       string     `json:"payment_type"`
	ReceiptType       string     `json:"receipt_type"`
	TransactionType   string     `json:"transaction_type"`
	Currency          string     `json:"currency"`
	IsCopy            bool       `json:"is_copy"`
	OriginalReceiptNo string     `json:"original_receipt_no"`
	OriginalInvoiceID *uuid.UUID `json:"original_invoice_id"`
	RefundReason      string     `json:"refund_reason"`
	SupplierInvoiceNo string     `json:"supplier_invoice_no"`
	// Reverse invoices may name the seller as supplier_* instead.
	SupplierName    string          `json:"supplier_name"`
	SupplierTIN     string          `json:"supplier_tin"`
	TransactionDate *time.Time      `json:"transaction_date"`
	TotalAmount     flexDecimal     `json:"total_amount"`
	Items           []invoiceItemIn `json:"items"`
}

type invoiceItemIn struct {
	ItemCode      string      `json:"item_code"`
	ItemName      string      `json:"item_name"`
	Quantity      flexDecimal `json:"quantity"`
	UnitPrice     flexDecimal `json:"unit_price"`
	TaxType       string      `json:"tax_type"`
	UnitOfMeasure string      `json:"unit_of_measure"`
}

func (in invoiceIn) toNew() service.NewInvoice {
	n := service.NewInvoice{CustomerName: in.CustomerName, CustomerTIN: in.CustomerTIN, PaymentType: in.PaymentType,
		ReceiptType: in.ReceiptType, TransactionType: in.TransactionType, Currency: in.Currency, IsCopy: in.IsCopy,
		OriginalReceiptNo: in.OriginalReceiptNo, TransactionDate: in.TransactionDate,
		OriginalInvoiceID: in.OriginalInvoiceID, RefundReason: in.RefundReason, SupplierInvoiceNo: in.SupplierInvoiceNo}
	if n.CustomerName == "" {
		n.CustomerName = in.SupplierName
	}
	if n.CustomerTIN == "" {
		n.CustomerTIN = in.SupplierTIN
	}
	if in.TotalAmount.Set {
		n.TotalAmount = &in.TotalAmount.Decimal
	}
	for _, it := range in.Items {
		n.Items = append(n.Items, service.NewItem{ItemCode: it.ItemCode, ItemName: it.ItemName, Quantity: it.Quantity.Decimal,
			UnitPrice: it.UnitPrice.Decimal, TaxType: it.TaxType, UnitOfMeasure: it.UnitOfMeasure})
	}
	return n
}

func (a *API) createInvoice(w http.ResponseWriter, r *http.Request) {
	var in invoiceIn
	if !decode(w, r, &in) {
		return
	}
	v, err := a.Service.CreateInvoice(r.Context(), companyFrom(r), in.toNew())
	if err != nil {
		a.problem(w, r, err)
		return
	}
	writeJSON(w, 201, map[string]any{"success": true, "data": invoiceView(v), "kra_status": v.Status,
		"message": statusMessage(v)})
}

func (a *API) resync(w http.ResponseWriter, r *http.Request) {
	id, good := pathID(w, r)
	if !good {
		return
	}
	v, err := a.Service.Resync(r.Context(), companyFrom(r), id)
	if err != nil {
		a.problem(w, r, err)
		return
	}
	okMsg(w, map[string]any{"id": v.ID, "invoice_no": v.InvoiceNo, "status": v.Status, "retry_count": v.RetryCount},
		"Invoice queued to resend to KRA")
}

func (a *API) retryAll(w http.ResponseWriter, r *http.Request) {
	n, err := a.Service.RetryAllFailed(r.Context(), companyFrom(r))
	if err != nil {
		a.serverError(w, r, err)
		return
	}
	msg := "No failed invoices to retry"
	if n > 0 {
		msg = fmt.Sprintf("%d invoice(s) queued to resend to KRA", n)
	}
	okMsg(w, map[string]any{"count": n}, msg)
}

func (a *API) loadInvoice(w http.ResponseWriter, r *http.Request) (model.Invoice, bool) {
	id, good := pathID(w, r)
	if !good {
		return model.Invoice{}, false
	}
	v, err := a.Store.Invoice(r.Context(), a.Store.Pool, companyFrom(r).ID, id)
	if err != nil {
		a.problem(w, r, err)
		return v, false
	}
	return v, true
}

// loadIssued loads an invoice whose receipt may be shown. KRA's TIS
// specification (section 10) forbids a receipt of any type before the SCU
// has answered, so until KRA confirms the invoice there is no receipt.
func (a *API) loadIssued(w http.ResponseWriter, r *http.Request) (model.Invoice, bool) {
	v, good := a.loadInvoice(w, r)
	if good && !receipt.Issuable(v) {
		fail(w, http.StatusConflict, "KRA has not confirmed this invoice yet, so there is no receipt to show. "+
			"It will be ready once KRA approves it.", "receipt_not_ready")
		return v, false
	}
	return v, good
}

func (a *API) receipt(w http.ResponseWriter, r *http.Request) {
	if v, good := a.loadIssued(w, r); good {
		ok(w, receipt.Mobile(v, companyFrom(r)))
	}
}

func (a *API) receiptPrint(w http.ResponseWriter, r *http.Request) {
	v, good := a.loadIssued(w, r)
	if !good {
		return
	}
	page, err := receipt.HTML(v, companyFrom(r))
	if err != nil {
		a.serverError(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; img-src data:; style-src 'unsafe-inline'")
	_, _ = w.Write(page)
}

func attachment(w http.ResponseWriter, contentType, name string, body []byte) {
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, strings.NewReplacer(`"`, "", "\\", "").Replace(name)))
	w.Header().Set("Content-Length", strconv.Itoa(len(body)))
	_, _ = w.Write(body)
}

func (a *API) invoicePDF(w http.ResponseWriter, r *http.Request) {
	v, good := a.loadIssued(w, r)
	if !good {
		return
	}
	pdf, err := receipt.PDF(v, companyFrom(r))
	if err != nil {
		a.serverError(w, r, err)
		return
	}
	attachment(w, "application/pdf", "invoice_"+v.InvoiceNo+".pdf", pdf)
}

// POST /invoices/export-excel/ {date_range: {start, end}} (YYYY-MM-DD, optional)
func (a *API) exportExcel(w http.ResponseWriter, r *http.Request) {
	var in struct {
		DateRange *struct{ Start, End string } `json:"date_range"`
		Status    string                       `json:"status"`
	}
	if r.ContentLength != 0 && !decode(w, r, &in) {
		return
	}
	f := store.InvoiceFilter{Status: in.Status}
	if in.DateRange != nil {
		var err error
		if f.From, err = parseDay(in.DateRange.Start, false); err == nil {
			f.To, err = parseDay(in.DateRange.End, true)
		}
		if err != nil {
			fail(w, 400, "Dates must be YYYY-MM-DD.", "invalid")
			return
		}
	}
	list, _, err := a.Store.Invoices(r.Context(), companyFrom(r).ID, f, 50000, 0)
	if err != nil {
		a.serverError(w, r, err)
		return
	}
	file, err := receipt.Excel(list)
	if err != nil {
		a.serverError(w, r, err)
		return
	}
	attachment(w, "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", receipt.ExportName(time.Now()), file)
}

// ---- items ----

func (a *API) items(w http.ResponseWriter, r *http.Request) {
	list, err := a.Store.Items(r.Context(), companyFrom(r).ID, strings.TrimSpace(r.URL.Query().Get("search")))
	if err != nil {
		a.serverError(w, r, err)
		return
	}
	ok(w, list)
}

func (a *API) createItem(w http.ResponseWriter, r *http.Request) {
	var in struct {
		store.Item
		DefaultPrice flexDecimal `json:"default_price"`
		Shared       bool        `json:"shared"`
	}
	if !decode(w, r, &in) {
		return
	}
	it := in.Item
	it.ItemCode, it.ItemName = strings.TrimSpace(it.ItemCode), strings.TrimSpace(it.ItemName)
	it.TaxType = strings.ToUpper(strings.TrimSpace(it.TaxType))
	if _, known := model.TaxRates[it.TaxType]; !known || it.ItemCode == "" || it.ItemName == "" ||
		len(it.ItemCode) > 50 || len(it.ItemName) > 200 {
		fail(w, 400, "Item code (≤50), name (≤200) and tax type (A–E) are required.", "invalid")
		return
	}
	if in.DefaultPrice.Set {
		if in.DefaultPrice.IsNegative() {
			fail(w, 400, "Price cannot be negative.", "invalid")
			return
		}
		p := in.DefaultPrice.Round(2)
		it.DefaultPrice = &p
	}
	// Staff may add to the shared catalogue with "shared": true.
	var owner *uuid.UUID
	if !(in.Shared && isStaff(r)) {
		id := companyFrom(r).ID
		owner = &id
	}
	saved, err := a.Store.CreateItem(r.Context(), owner, it)
	if err != nil {
		if strings.Contains(err.Error(), "23505") {
			fail(w, 409, "An item with this code already exists.", "duplicate")
			return
		}
		a.serverError(w, r, err)
		return
	}
	created(w, saved, "Item added")
}

// ---- reports ----

func reportView(x store.Report) map[string]any {
	return map[string]any{"id": x.ID, "report_type": x.ReportType, "period_start": x.PeriodStart, "period_end": x.PeriodEnd,
		"total_invoices": x.TotalInvoices, "successful_invoices": x.SuccessfulInvoices, "failed_invoices": x.FailedInvoices,
		"total_value": money(x.TotalValue), "total_tax": money(x.TotalTax), "kra_acknowledgments": x.KRAAcknowledgments,
		"detailed_data": x.DetailedData, "created_at": x.CreatedAt}
}

func (a *API) reports(w http.ResponseWriter, r *http.Request) {
	list, err := a.Store.Reports(r.Context(), companyFrom(r).ID, r.URL.Query().Get("report_type"))
	if err != nil {
		a.serverError(w, r, err)
		return
	}
	out := make([]map[string]any, 0, len(list))
	for _, x := range list {
		out = append(out, reportView(x))
	}
	ok(w, out)
}

var reportTypes = map[string]bool{"daily": true, "weekly": true, "monthly": true, "quarterly": true}

// POST /reports/generate/ {report_type, start_date, end_date} (RFC 3339)
func (a *API) generateReport(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ReportType string    `json:"report_type"`
		StartDate  time.Time `json:"start_date"`
		EndDate    time.Time `json:"end_date"`
	}
	if !decode(w, r, &in) {
		return
	}
	if in.ReportType == "" {
		in.ReportType = "daily"
	}
	if !reportTypes[in.ReportType] || in.StartDate.IsZero() || in.EndDate.IsZero() || in.EndDate.Before(in.StartDate) {
		fail(w, 400, "report_type (daily, weekly, monthly, quarterly), start_date and end_date are required.", "invalid")
		return
	}
	x, err := a.Store.GenerateReport(r.Context(), companyFrom(r).ID, in.ReportType, in.StartDate, in.EndDate)
	if err != nil {
		a.serverError(w, r, err)
		return
	}
	created(w, reportView(x), "Report generated")
}

// GET /reports/summary/?period=today|week|month|year or ?from=&to= (YYYY-MM-DD)
func (a *API) reportSummary(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	now := time.Now()
	to := dayStart(now).AddDate(0, 0, 1)
	var from time.Time
	switch q.Get("period") {
	case "today":
		from = dayStart(now)
	case "week":
		from = dayStart(now).AddDate(0, 0, -6)
	case "year":
		from = dayStart(now).AddDate(-1, 0, 1)
	case "", "month":
		from = dayStart(now).AddDate(0, 0, -29)
	default:
		fail(w, 400, "period must be today, week, month or year.", "invalid")
		return
	}
	if q.Get("from") != "" || q.Get("to") != "" {
		f, err1 := parseDay(q.Get("from"), false)
		t, err2 := parseDay(q.Get("to"), true)
		if err1 != nil || err2 != nil || f == nil || t == nil || !t.After(*f) {
			fail(w, 400, "from and to must be YYYY-MM-DD, from before to.", "invalid")
			return
		}
		from, to = *f, *t
	}
	x, err := a.Store.Summary(r.Context(), companyFrom(r).ID, from, to)
	if err != nil {
		a.serverError(w, r, err)
		return
	}
	days := make([]map[string]any, 0, len(x.ByDay))
	for _, d := range x.ByDay {
		days = append(days, map[string]any{"day": d.Day, "invoices": d.Invoices, "revenue": money(d.Revenue), "tax": money(d.Tax)})
	}
	groups := func(g []store.GroupTotal) []map[string]any {
		out := make([]map[string]any, 0, len(g))
		for _, x := range g {
			out = append(out, map[string]any{"key": x.Key, "invoices": x.Invoices, "amount": money(x.Amount)})
		}
		return out
	}
	items := make([]map[string]any, 0, len(x.TopItems))
	for _, it := range x.TopItems {
		q, _ := it.Quantity.Float64()
		items = append(items, map[string]any{"name": it.Name, "quantity": q, "revenue": money(it.Revenue)})
	}
	rate := decimal.Zero
	if x.Invoices > 0 {
		rate = decimal.NewFromInt(int64(x.Confirmed)).Mul(decimal.NewFromInt(100)).Div(decimal.NewFromInt(int64(x.Invoices))).Round(1)
	}
	ok(w, map[string]any{
		"from": from.Format("2006-01-02"), "to": to.AddDate(0, 0, -1).Format("2006-01-02"),
		"invoices": x.Invoices, "confirmed": x.Confirmed, "failed": x.Failed, "pending": x.Pending,
		"success_rate": rate.InexactFloat64(), "revenue": money(x.Revenue), "tax": money(x.Tax), "net": money(x.Revenue.Sub(x.Tax)),
		"average_invoice": money(x.Average), "by_day": days, "by_status": groups(x.ByStatus),
		"by_payment_type": groups(x.ByPayment), "by_tax_type": groups(x.ByTaxType), "top_items": items,
	})
}

// ---- VSCU ----

func (a *API) vscuStatus(w http.ResponseWriter, r *http.Request) {
	v, err := a.Store.VSCUStatus(r.Context(), companyFrom(r).ID)
	if err != nil {
		a.serverError(w, r, err)
		return
	}
	ok(w, v)
}

func (a *API) vscuSync(w http.ResponseWriter, r *http.Request) {
	devices, queued, err := a.Store.SyncVSCU(r.Context(), companyFrom(r).ID)
	if err != nil {
		a.serverError(w, r, err)
		return
	}
	if devices == 0 {
		fail(w, 400, "No active VSCU devices.", "no_vscu_devices")
		return
	}
	okMsg(w, map[string]any{"synced_devices": devices, "queued_invoices": queued},
		fmt.Sprintf("%d VSCU device(s) synced; %d invoice(s) sending to KRA", devices, queued))
}

// ---- notifications ----

func (a *API) notifications(w http.ResponseWriter, r *http.Request) {
	list, err := a.Store.Notifications(r.Context(), companyFrom(r).ID)
	if err != nil {
		a.serverError(w, r, err)
		return
	}
	unread := 0
	for _, n := range list {
		if !n.Read {
			unread++
		}
	}
	ok(w, map[string]any{"notifications": list, "unread_count": unread})
}

func (a *API) markRead(w http.ResponseWriter, r *http.Request) {
	id, good := pathID(w, r)
	if !good {
		return
	}
	if err := a.Store.MarkRead(r.Context(), companyFrom(r).ID, id); err != nil {
		a.problem(w, r, err)
		return
	}
	okMsg(w, nil, "Marked as read")
}

func (a *API) markAllRead(w http.ResponseWriter, r *http.Request) {
	n, err := a.Store.MarkAllRead(r.Context(), companyFrom(r).ID)
	if err != nil {
		a.serverError(w, r, err)
		return
	}
	okMsg(w, map[string]any{"count": n}, fmt.Sprintf("%d notification(s) marked as read", n))
}

func (a *API) deleteNotification(w http.ResponseWriter, r *http.Request) {
	id, good := pathID(w, r)
	if !good {
		return
	}
	if err := a.Store.DeleteNotification(r.Context(), companyFrom(r).ID, id); err != nil {
		a.problem(w, r, err)
		return
	}
	okMsg(w, nil, "Notification deleted")
}

func (a *API) clearNotifications(w http.ResponseWriter, r *http.Request) {
	n, err := a.Store.ClearNotifications(r.Context(), companyFrom(r).ID)
	if err != nil {
		a.serverError(w, r, err)
		return
	}
	okMsg(w, map[string]any{"count": n}, fmt.Sprintf("%d notification(s) cleared", n))
}

func (a *API) notificationSettings(w http.ResponseWriter, r *http.Request) {
	s, err := a.Store.NotificationSettings(r.Context(), companyFrom(r).ID)
	if err != nil {
		a.problem(w, r, err)
		return
	}
	ok(w, map[string]any{"settings": s})
}

// POST /notifications/settings/ {settings: {name: bool}}; unknown names are ignored.
func (a *API) saveNotificationSettings(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Settings map[string]bool `json:"settings"`
	}
	if !decode(w, r, &in) {
		return
	}
	c := companyFrom(r)
	cur, err := a.Store.NotificationSettings(r.Context(), c.ID)
	if err != nil {
		a.problem(w, r, err)
		return
	}
	for k, v := range in.Settings {
		if _, known := cur[k]; known {
			cur[k] = v
		}
	}
	if err := a.Store.SaveNotificationSettings(r.Context(), c.ID, cur); err != nil {
		a.serverError(w, r, err)
		return
	}
	okMsg(w, map[string]any{"settings": cur}, "Notification settings saved")
}
