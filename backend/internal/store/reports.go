package store

import (
	"context"
	"encoding/json"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"
)

// ---- dashboard ----

type Stats struct {
	TotalInvoices      int             `json:"total_invoices"`
	SuccessfulInvoices int             `json:"successful_invoices"`
	FailedInvoices     int             `json:"failed_invoices"`
	PendingInvoices    int             `json:"pending_invoices"` // pending, sent or retry
	TotalRevenue       decimal.Decimal `json:"-"`
	TotalTax           decimal.Decimal `json:"-"`
	MonthRevenue       decimal.Decimal `json:"-"`
	TodayInvoices      int             `json:"today_invoices"`
	DevicesTotal       int             `json:"devices_total"`
	DevicesActive      int             `json:"devices_active"`
	DevicesPending     int             `json:"devices_pending"`
	DevicesFailed      int             `json:"devices_failed"`
	DeviceTypes        []string        `json:"-"`
	LastSync           *time.Time      `json:"last_sync"`
}

// Stats sums the company's invoices (revenue from confirmed invoices only)
// and devices. monthStart and dayStart are in the company's time zone.
func (s *Store) Stats(ctx context.Context, companyID uuid.UUID, monthStart, dayStart time.Time) (Stats, error) {
	var st Stats
	err := s.Pool.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE status='confirmed'), count(*) FILTER (WHERE status='failed'),
		count(*) FILTER (WHERE status IN ('pending','sent','retry')),
		coalesce(sum(CASE WHEN transaction_type='refund' THEN -total_amount ELSE total_amount END) FILTER (WHERE status='confirmed'),0), coalesce(sum(CASE WHEN transaction_type='refund' THEN -tax_amount ELSE tax_amount END) FILTER (WHERE status='confirmed'),0),
		coalesce(sum(CASE WHEN transaction_type='refund' THEN -total_amount ELSE total_amount END) FILTER (WHERE status='confirmed' AND created_at >= $2),0),
		count(*) FILTER (WHERE created_at >= $3)
		FROM kra_invoices WHERE company_id=$1 AND transaction_type<>'purchase'`, companyID, monthStart, dayStart).Scan(
		&st.TotalInvoices, &st.SuccessfulInvoices, &st.FailedInvoices, &st.PendingInvoices,
		&st.TotalRevenue, &st.TotalTax, &st.MonthRevenue, &st.TodayInvoices)
	if err != nil {
		return st, err
	}
	err = s.Pool.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE status='active'), count(*) FILTER (WHERE status='pending'),
		count(*) FILTER (WHERE status='failed'), coalesce(array_agg(DISTINCT device_type) FILTER (WHERE device_type IS NOT NULL), '{}'),
		max(last_sync) FROM kra_devices WHERE company_id=$1`, companyID).Scan(
		&st.DevicesTotal, &st.DevicesActive, &st.DevicesPending, &st.DevicesFailed, &st.DeviceTypes, &st.LastSync)
	return st, err
}

// ---- report summary ----

type DayTotal struct {
	Day      string          `json:"day"` // YYYY-MM-DD, EAT
	Invoices int             `json:"invoices"`
	Revenue  decimal.Decimal `json:"-"`
	Tax      decimal.Decimal `json:"-"`
}

type GroupTotal struct {
	Key      string          `json:"key"`
	Invoices int             `json:"invoices"`
	Amount   decimal.Decimal `json:"-"`
}

type ItemTotal struct {
	Name     string          `json:"name"`
	Quantity decimal.Decimal `json:"-"`
	Revenue  decimal.Decimal `json:"-"`
}

type Summary struct {
	Invoices  int
	Confirmed int
	Failed    int
	Pending   int
	Revenue   decimal.Decimal // confirmed, incl. tax
	Tax       decimal.Decimal
	Average   decimal.Decimal
	ByDay     []DayTotal
	ByStatus  []GroupTotal
	ByPayment []GroupTotal // confirmed
	ByTaxType []GroupTotal // confirmed, tax amount
	TopItems  []ItemTotal  // confirmed
}

// Summary totals the company's invoices created in [from, to).
func (s *Store) Summary(ctx context.Context, companyID uuid.UUID, from, to time.Time) (Summary, error) {
	var x Summary
	err := s.Pool.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE status='confirmed'), count(*) FILTER (WHERE status='failed'),
		count(*) FILTER (WHERE status IN ('pending','sent','retry')),
		coalesce(sum(CASE WHEN transaction_type='refund' THEN -total_amount ELSE total_amount END) FILTER (WHERE status='confirmed'),0), coalesce(sum(CASE WHEN transaction_type='refund' THEN -tax_amount ELSE tax_amount END) FILTER (WHERE status='confirmed'),0),
		coalesce(avg(total_amount) FILTER (WHERE status='confirmed' AND transaction_type<>'refund'),0)
		FROM kra_invoices WHERE company_id=$1 AND transaction_type<>'purchase' AND created_at >= $2 AND created_at < $3`, companyID, from, to).Scan(
		&x.Invoices, &x.Confirmed, &x.Failed, &x.Pending, &x.Revenue, &x.Tax, &x.Average)
	if err != nil {
		return x, err
	}
	x.Average = x.Average.Round(2)
	rows, err := s.Pool.Query(ctx, `SELECT to_char(created_at AT TIME ZONE 'Africa/Nairobi', 'YYYY-MM-DD'), count(*),
		coalesce(sum(CASE WHEN transaction_type='refund' THEN -total_amount ELSE total_amount END) FILTER (WHERE status='confirmed'),0), coalesce(sum(CASE WHEN transaction_type='refund' THEN -tax_amount ELSE tax_amount END) FILTER (WHERE status='confirmed'),0)
		FROM kra_invoices WHERE company_id=$1 AND transaction_type<>'purchase' AND created_at >= $2 AND created_at < $3 GROUP BY 1 ORDER BY 1`, companyID, from, to)
	if err != nil {
		return x, err
	}
	if x.ByDay, err = pgx.CollectRows(rows, pgx.RowToStructByPos[DayTotal]); err != nil {
		return x, err
	}
	group := func(sql string) ([]GroupTotal, error) {
		rows, err := s.Pool.Query(ctx, sql, companyID, from, to)
		if err != nil {
			return nil, err
		}
		return pgx.CollectRows(rows, pgx.RowToStructByPos[GroupTotal])
	}
	if x.ByStatus, err = group(`SELECT status, count(*), coalesce(sum(total_amount),0) FROM kra_invoices
		WHERE company_id=$1 AND transaction_type<>'purchase' AND created_at >= $2 AND created_at < $3 GROUP BY 1 ORDER BY 2 DESC`); err != nil {
		return x, err
	}
	if x.ByPayment, err = group(`SELECT payment_type, count(*), coalesce(sum(CASE WHEN transaction_type='refund' THEN -total_amount ELSE total_amount END),0) FROM kra_invoices
		WHERE company_id=$1 AND transaction_type<>'purchase' AND created_at >= $2 AND created_at < $3 AND status='confirmed' GROUP BY 1 ORDER BY 3 DESC`); err != nil {
		return x, err
	}
	if x.ByTaxType, err = group(`SELECT it.tax_type, count(DISTINCT i.id), coalesce(sum(CASE WHEN i.transaction_type='refund' THEN -it.tax_amount ELSE it.tax_amount END),0)
		FROM kra_invoice_items it JOIN kra_invoices i ON i.id=it.invoice_id
		WHERE i.company_id=$1 AND i.transaction_type<>'purchase' AND i.created_at >= $2 AND i.created_at < $3 AND i.status='confirmed' GROUP BY 1 ORDER BY 1`); err != nil {
		return x, err
	}
	rows, err = s.Pool.Query(ctx, `SELECT it.item_name, sum(CASE WHEN i.transaction_type='refund' THEN -it.quantity ELSE it.quantity END),
		sum(CASE WHEN i.transaction_type='refund' THEN -(it.total_price + it.tax_amount) ELSE it.total_price + it.tax_amount END)
		FROM kra_invoice_items it JOIN kra_invoices i ON i.id=it.invoice_id
		WHERE i.company_id=$1 AND i.transaction_type<>'purchase' AND i.created_at >= $2 AND i.created_at < $3 AND i.status='confirmed'
		GROUP BY 1 ORDER BY 3 DESC LIMIT 10`, companyID, from, to)
	if err != nil {
		return x, err
	}
	x.TopItems, err = pgx.CollectRows(rows, pgx.RowToStructByPos[ItemTotal])
	return x, err
}

// ---- compliance reports ----

type Report struct {
	ID                 uuid.UUID       `json:"id"`
	ReportType         string          `json:"report_type"`
	PeriodStart        time.Time       `json:"period_start"`
	PeriodEnd          time.Time       `json:"period_end"`
	TotalInvoices      int             `json:"total_invoices"`
	SuccessfulInvoices int             `json:"successful_invoices"`
	FailedInvoices     int             `json:"failed_invoices"`
	TotalValue         decimal.Decimal `json:"-"`
	TotalTax           decimal.Decimal `json:"-"`
	KRAAcknowledgments int             `json:"kra_acknowledgments"`
	DetailedData       json.RawMessage `json:"detailed_data"`
	CreatedAt          time.Time       `json:"created_at"`
}

const reportCols = `id, report_type, period_start, period_end, total_invoices, successful_invoices, failed_invoices,
	total_value, total_tax, kra_acknowledgments, detailed_data, created_at`

func (s *Store) Reports(ctx context.Context, companyID uuid.UUID, reportType string) ([]Report, error) {
	rows, err := s.Pool.Query(ctx, `SELECT `+reportCols+` FROM revpay_compliance_reports
		WHERE company_id=$1 AND ($2='' OR report_type=$2) ORDER BY created_at DESC LIMIT 200`, companyID, reportType)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Report])
}

// GenerateReport stores (or refreshes) a compliance report for the period.
func (s *Store) GenerateReport(ctx context.Context, companyID uuid.UUID, reportType string, from, to time.Time) (Report, error) {
	rows, err := s.Pool.Query(ctx, `WITH inv AS (
			SELECT count(*) n, count(*) FILTER (WHERE status='confirmed') ok, count(*) FILTER (WHERE status='failed') bad,
				coalesce(sum(CASE WHEN transaction_type='refund' THEN -total_amount ELSE total_amount END) FILTER (WHERE status='confirmed'),0) val, coalesce(sum(CASE WHEN transaction_type='refund' THEN -tax_amount ELSE tax_amount END) FILTER (WHERE status='confirmed'),0) tax
			FROM kra_invoices WHERE company_id=$1 AND transaction_type<>'purchase' AND created_at >= $3 AND created_at <= $4),
		ack AS (SELECT count(*) n FROM kra_api_logs WHERE company_id=$1 AND request_type='sales' AND status_code=200
			AND created_at >= $3 AND created_at <= $4)
		INSERT INTO revpay_compliance_reports (id, company_id, report_type, period_start, period_end, total_invoices,
			successful_invoices, failed_invoices, total_value, total_tax, kra_acknowledgments, detailed_data)
		SELECT $5, $1, $2, $3, $4, inv.n, inv.ok, inv.bad, inv.val, inv.tax, ack.n,
			jsonb_build_object('success_rate', CASE WHEN inv.n > 0 THEN round(100.0*inv.ok/inv.n, 2) ELSE 0 END, 'generated_at', now())
		FROM inv, ack
		ON CONFLICT (company_id, report_type, period_start) DO UPDATE SET period_end=EXCLUDED.period_end,
			total_invoices=EXCLUDED.total_invoices, successful_invoices=EXCLUDED.successful_invoices,
			failed_invoices=EXCLUDED.failed_invoices, total_value=EXCLUDED.total_value, total_tax=EXCLUDED.total_tax,
			kra_acknowledgments=EXCLUDED.kra_acknowledgments, detailed_data=EXCLUDED.detailed_data, updated_at=now()
		RETURNING `+reportCols, companyID, reportType, from, to, uuid.New())
	if err != nil {
		return Report{}, err
	}
	return pgx.CollectExactlyOneRow(rows, pgx.RowToStructByPos[Report])
}

// ---- item catalogue ----

type Item struct {
	ID            uuid.UUID        `json:"id"`
	ItemCode      string           `json:"item_code"`
	ItemName      string           `json:"item_name"`
	ItemType      string           `json:"item_type"`
	TaxType       string           `json:"tax_type"`
	DefaultPrice  *decimal.Decimal `json:"default_price"`
	UnitOfMeasure string           `json:"unit_of_measure"`
	Description   string           `json:"description"`
	Category      string           `json:"category"`
}

const itemCols = `id, item_code, item_name, item_type, tax_type, default_price, unit_of_measure, description, category`

// Items are the company's own items and the shared catalogue; a company item
// hides a shared one with the same code.
func (s *Store) Items(ctx context.Context, companyID uuid.UUID, search string) ([]Item, error) {
	rows, err := s.Pool.Query(ctx, `SELECT `+itemCols+` FROM kra_item_master m WHERE is_active
		AND (company_id=$2 OR (company_id IS NULL AND NOT EXISTS (
			SELECT 1 FROM kra_item_master o WHERE o.company_id=$2 AND o.item_code=m.item_code)))
		AND ($1='' OR item_name ILIKE '%'||$1||'%' OR item_code ILIKE '%'||$1||'%' OR category ILIKE '%'||$1||'%')
		ORDER BY item_name LIMIT 1000`, search, companyID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Item])
}

// CreateItem adds an item to the company's catalogue, or to the shared one
// when companyID is nil.
func (s *Store) CreateItem(ctx context.Context, companyID *uuid.UUID, it Item) (Item, error) {
	rows, err := s.Pool.Query(ctx, `INSERT INTO kra_item_master (id, item_code, item_name, item_type, tax_type, default_price,
		unit_of_measure, description, category, company_id) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10) RETURNING `+itemCols,
		uuid.New(), it.ItemCode, it.ItemName, it.ItemType, it.TaxType, it.DefaultPrice, it.UnitOfMeasure, it.Description, it.Category, companyID)
	if err != nil {
		return Item{}, err
	}
	return pgx.CollectExactlyOneRow(rows, pgx.RowToStructByPos[Item])
}

// ---- VSCU ----

type VSCUStatus struct {
	Devices        int        `json:"vscu_devices"`
	ActiveDevices  int        `json:"active_vscu_devices"`
	Pending        int        `json:"pending_invoices"`
	RetryQueueSize int        `json:"retry_queue_size"`
	LastSync       *time.Time `json:"last_sync"`
}

func (s *Store) VSCUStatus(ctx context.Context, companyID uuid.UUID) (VSCUStatus, error) {
	var v VSCUStatus
	err := s.Pool.QueryRow(ctx, `SELECT
		(SELECT count(*) FROM kra_devices WHERE company_id=$1 AND device_type='vscu'),
		(SELECT count(*) FROM kra_devices WHERE company_id=$1 AND device_type='vscu' AND status='active'),
		(SELECT count(*) FROM kra_invoices i JOIN kra_devices d ON d.id=i.device_id WHERE i.company_id=$1 AND i.transaction_type<>'purchase' AND d.device_type='vscu' AND i.status='pending'),
		(SELECT count(*) FROM kra_retry_queue q JOIN kra_invoices i ON i.id=q.invoice_id WHERE i.company_id=$1 AND i.transaction_type<>'purchase' AND q.status='pending'),
		(SELECT max(last_sync) FROM kra_devices WHERE company_id=$1 AND device_type='vscu')`, companyID).Scan(
		&v.Devices, &v.ActiveDevices, &v.Pending, &v.RetryQueueSize, &v.LastSync)
	return v, err
}

// SyncVSCU stamps the company's active VSCU devices as synced and puts their
// pending invoices in the queue now. It returns devices synced and invoices queued.
func (s *Store) SyncVSCU(ctx context.Context, companyID uuid.UUID) (int, int, error) {
	var devices, queued int
	err := s.InTx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE kra_devices SET last_sync=now(), updated_at=now()
			WHERE company_id=$1 AND device_type='vscu' AND status='active'`, companyID)
		if err != nil {
			return err
		}
		devices = int(tag.RowsAffected())
		tag, err = tx.Exec(ctx, `UPDATE kra_retry_queue q SET next_retry=now(), updated_at=now() FROM kra_invoices i
			JOIN kra_devices d ON d.id=i.device_id WHERE q.invoice_id=i.id AND i.company_id=$1 AND d.device_type='vscu'
			AND q.status='pending'`, companyID)
		queued = int(tag.RowsAffected())
		return err
	})
	return devices, queued, err
}

// ---- notification state ----

func (s *Store) MarkRead(ctx context.Context, companyID, id uuid.UUID) error {
	tag, err := s.Pool.Exec(ctx, `UPDATE notification_logs SET status='delivered', delivered_at=now(), updated_at=now()
		WHERE company_id=$1 AND id=$2`, companyID, id)
	if err == nil && tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return err
}

func (s *Store) MarkAllRead(ctx context.Context, companyID uuid.UUID) (int64, error) {
	tag, err := s.Pool.Exec(ctx, `UPDATE notification_logs SET status='delivered', delivered_at=now(), updated_at=now()
		WHERE company_id=$1 AND status<>'delivered'`, companyID)
	return tag.RowsAffected(), err
}

func (s *Store) DeleteNotification(ctx context.Context, companyID, id uuid.UUID) error {
	tag, err := s.Pool.Exec(ctx, `DELETE FROM notification_logs WHERE company_id=$1 AND id=$2`, companyID, id)
	if err == nil && tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return err
}

func (s *Store) ClearNotifications(ctx context.Context, companyID uuid.UUID) (int64, error) {
	tag, err := s.Pool.Exec(ctx, `DELETE FROM notification_logs WHERE company_id=$1`, companyID)
	return tag.RowsAffected(), err
}

// NotificationSettings are the company's saved choices over the defaults.
func (s *Store) NotificationSettings(ctx context.Context, companyID uuid.UUID) (map[string]bool, error) {
	out := map[string]bool{"push_enabled": true, "email_enabled": true, "invoice_notifications": true,
		"sync_notifications": true, "compliance_notifications": true, "system_notifications": true}
	var raw []byte
	if err := s.Pool.QueryRow(ctx, `SELECT notification_settings FROM revpay_companies WHERE id=$1`, companyID).Scan(&raw); err != nil {
		return out, notFound(err)
	}
	saved := map[string]bool{}
	_ = json.Unmarshal(raw, &saved)
	for k, v := range saved {
		if _, known := out[k]; known {
			out[k] = v
		}
	}
	return out, nil
}

func (s *Store) SaveNotificationSettings(ctx context.Context, companyID uuid.UUID, settings map[string]bool) error {
	b, _ := json.Marshal(settings)
	_, err := s.Pool.Exec(ctx, `UPDATE revpay_companies SET notification_settings=$2, updated_at=now() WHERE id=$1`, companyID, b)
	return err
}

// UpsertItems adds the company's items or updates those with the same code,
// in one transaction. It returns how many were added and how many updated.
func (s *Store) UpsertItems(ctx context.Context, companyID uuid.UUID, items []Item) (added, updated int, err error) {
	err = s.InTx(ctx, func(tx pgx.Tx) error {
		for _, it := range items {
			var inserted bool
			if err := tx.QueryRow(ctx, `INSERT INTO kra_item_master (id, company_id, item_code, item_name, tax_type, default_price,
				unit_of_measure, category, description) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)
				ON CONFLICT (company_id, item_code) WHERE company_id IS NOT NULL DO UPDATE SET item_name=EXCLUDED.item_name,
					tax_type=EXCLUDED.tax_type, default_price=EXCLUDED.default_price, unit_of_measure=EXCLUDED.unit_of_measure,
					category=EXCLUDED.category, description=EXCLUDED.description, is_active=TRUE, updated_at=now()
				RETURNING xmax = 0`,
				uuid.New(), companyID, it.ItemCode, it.ItemName, it.TaxType, it.DefaultPrice, it.UnitOfMeasure, it.Category, it.Description,
			).Scan(&inserted); err != nil {
				return err
			}
			if inserted {
				added++
			} else {
				updated++
			}
		}
		return nil
	})
	return added, updated, err
}
