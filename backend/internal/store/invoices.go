package store

import (
	"context"
	"time"

	"github.com/X-culture24/avertis_revpay/backend/internal/model"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"
)

const invoiceCols = `i.id, i.invoice_no, coalesce(i.receipt_no,''), i.device_id, i.company_id, i.tin, i.total_amount, i.tax_amount,
	i.currency, i.customer_tin, i.customer_name, i.payment_type, i.receipt_type, i.transaction_type, coalesce(i.qr_code_data,''),
	i.is_copy, coalesce(i.original_receipt_no,''), coalesce(i.internal_data,''), coalesce(i.receipt_signature,''), i.synced_at,
	coalesce(i.error_message,''), i.status, i.transaction_date, i.retry_count, i.created_at, i.updated_at,
	i.original_invoice_id, i.refund_reason, i.external_ref, i.source, coalesce(i.kra_invc_no,0), coalesce(i.scu_receipt_no,0),
	coalesce(i.scu_total_receipt_no,0), i.scu_datetime, i.scu_id, i.supplier_invoice_no, coalesce(i.original_kra_invc_no,0)`

func scanInvoice(r pgx.Row) (model.Invoice, error) {
	var v model.Invoice
	err := r.Scan(&v.ID, &v.InvoiceNo, &v.ReceiptNo, &v.DeviceID, &v.CompanyID, &v.TIN, &v.TotalAmount, &v.TaxAmount,
		&v.Currency, &v.CustomerTIN, &v.CustomerName, &v.PaymentType, &v.ReceiptType, &v.TransactionType, &v.QRCodeData,
		&v.IsCopy, &v.OriginalReceiptNo, &v.InternalData, &v.ReceiptSignature, &v.SyncedAt,
		&v.ErrorMessage, &v.Status, &v.TransactionDate, &v.RetryCount, &v.CreatedAt, &v.UpdatedAt,
		&v.OriginalInvoiceID, &v.RefundReason, &v.ExternalRef, &v.Source, &v.KRAInvcNo, &v.SCUReceiptNo,
		&v.SCUTotalReceiptNo, &v.SCUDateTime, &v.SCUID, &v.SupplierInvoiceNo, &v.OriginalKRAInvcNo)
	return v, notFound(err)
}

// InvoiceFilter narrows the invoice list.
type InvoiceFilter struct {
	Status      string
	ExternalRef string
	Search      string // invoice no, receipt no or customer name
	From        *time.Time
	To          *time.Time
}

func (f InvoiceFilter) where(companyID uuid.UUID) (string, []any) {
	return `i.company_id=$1 AND ($2='' OR i.status=$2)
		AND ($3='' OR i.invoice_no ILIKE '%'||$3||'%' OR i.receipt_no ILIKE '%'||$3||'%' OR i.customer_name ILIKE '%'||$3||'%')
		AND ($4::timestamptz IS NULL OR i.created_at >= $4) AND ($5::timestamptz IS NULL OR i.created_at < $5)
		AND ($6='' OR i.external_ref=$6)`,
		[]any{companyID, f.Status, f.Search, f.From, f.To, f.ExternalRef}
}

// Invoices returns one page of the company's invoices, newest first, with
// their items and device, and the number matching.
func (s *Store) Invoices(ctx context.Context, companyID uuid.UUID, f InvoiceFilter, limit, offset int) ([]model.Invoice, int, error) {
	where, args := f.where(companyID)
	var total int
	if err := s.Pool.QueryRow(ctx, `SELECT count(*) FROM kra_invoices i WHERE `+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	q := `SELECT ` + invoiceCols + ` FROM kra_invoices i WHERE ` + where + ` ORDER BY i.created_at DESC, i.id`
	if limit > 0 {
		q += ` LIMIT $7 OFFSET $8`
		args = append(args, limit, offset)
	}
	rows, err := s.Pool.Query(ctx, q, args...)
	if err != nil {
		return nil, 0, err
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (model.Invoice, error) { return scanInvoice(r) })
	if err != nil {
		return nil, 0, err
	}
	if err := s.attach(ctx, s.Pool, list); err != nil {
		return nil, 0, err
	}
	return list, total, nil
}

// InvoiceByRef is the company's invoice with the caller's reference.
func (s *Store) InvoiceByRef(ctx context.Context, db DB, companyID uuid.UUID, ref string) (model.Invoice, error) {
	var id uuid.UUID
	err := db.QueryRow(ctx, `SELECT id FROM kra_invoices WHERE company_id=$1 AND external_ref=$2 AND external_ref<>''`, companyID, ref).Scan(&id)
	if err != nil {
		return model.Invoice{}, notFound(err)
	}
	return s.Invoice(ctx, db, companyID, id)
}

// Invoice is one of the company's invoices with items and device.
func (s *Store) Invoice(ctx context.Context, db DB, companyID, id uuid.UUID) (model.Invoice, error) {
	v, err := scanInvoice(db.QueryRow(ctx, `SELECT `+invoiceCols+` FROM kra_invoices i WHERE i.company_id=$1 AND i.id=$2`, companyID, id))
	if err != nil {
		return v, err
	}
	list := []model.Invoice{v}
	err = s.attach(ctx, db, list)
	return list[0], err
}

// InvoiceByID loads an invoice without a company check (background work).
func (s *Store) InvoiceByID(ctx context.Context, db DB, id uuid.UUID, lock bool) (model.Invoice, error) {
	q := `SELECT ` + invoiceCols + ` FROM kra_invoices i WHERE i.id=$1`
	if lock {
		q += ` FOR UPDATE`
	}
	v, err := scanInvoice(db.QueryRow(ctx, q, id))
	if err != nil {
		return v, err
	}
	list := []model.Invoice{v}
	err = s.attach(ctx, db, list)
	return list[0], err
}

// attach loads items and devices for the invoices.
func (s *Store) attach(ctx context.Context, db DB, list []model.Invoice) error {
	if len(list) == 0 {
		return nil
	}
	ids := make([]uuid.UUID, len(list))
	devIDs := []uuid.UUID{}
	index := map[uuid.UUID]int{}
	for i, v := range list {
		ids[i] = v.ID
		index[v.ID] = i
		list[i].Items = []model.InvoiceItem{}
		devIDs = append(devIDs, v.DeviceID)
	}
	rows, err := db.Query(ctx, `SELECT invoice_id, id, item_code, item_name, quantity, unit_price, total_price, tax_type,
		tax_rate, tax_amount, unit_of_measure FROM kra_invoice_items WHERE invoice_id = ANY($1) ORDER BY created_at, id`, ids)
	if err != nil {
		return err
	}
	for rows.Next() {
		var inv uuid.UUID
		var it model.InvoiceItem
		if err := rows.Scan(&inv, &it.ID, &it.ItemCode, &it.ItemName, &it.Quantity, &it.UnitPrice, &it.TotalPrice,
			&it.TaxType, &it.TaxRate, &it.TaxAmount, &it.UnitOfMeasure); err != nil {
			rows.Close()
			return err
		}
		i := index[inv]
		list[i].Items = append(list[i].Items, it)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	rows, err = db.Query(ctx, `SELECT `+deviceCols+` FROM kra_devices WHERE id = ANY($1)`, devIDs)
	if err != nil {
		return err
	}
	devices := map[uuid.UUID]*model.Device{}
	for rows.Next() {
		d, err := s.scanDevice(rows)
		if err != nil {
			rows.Close()
			return err
		}
		devices[d.ID] = &d
	}
	rows.Close()
	for i := range list {
		list[i].Device = devices[list[i].DeviceID]
	}
	return rows.Err()
}

// CreateInvoice inserts the invoice and its items.
func (s *Store) CreateInvoice(ctx context.Context, db DB, v *model.Invoice) error {
	v.ID = uuid.New()
	err := db.QueryRow(ctx, `INSERT INTO kra_invoices (id, invoice_no, device_id, company_id, tin, total_amount, tax_amount,
		currency, customer_tin, customer_name, payment_type, receipt_type, transaction_type, is_copy, original_receipt_no,
		status, transaction_date, original_invoice_id, refund_reason, external_ref, source, kra_invc_no, supplier_invoice_no,
		original_kra_invc_no)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,NULLIF($15,''),'pending',$16,$17,$18,$19,$20,$21,$22,NULLIF($23,0))
		RETURNING created_at, updated_at`,
		v.ID, v.InvoiceNo, v.DeviceID, v.CompanyID, v.TIN, v.TotalAmount, v.TaxAmount, v.Currency, v.CustomerTIN,
		v.CustomerName, v.PaymentType, v.ReceiptType, v.TransactionType, v.IsCopy, v.OriginalReceiptNo, v.TransactionDate,
		v.OriginalInvoiceID, v.RefundReason, v.ExternalRef, v.Source, v.KRAInvcNo, v.SupplierInvoiceNo, v.OriginalKRAInvcNo,
	).Scan(&v.CreatedAt, &v.UpdatedAt)
	if err != nil {
		return err
	}
	v.Status = "pending"
	for i := range v.Items {
		it := &v.Items[i]
		it.ID = uuid.New()
		if _, err := db.Exec(ctx, `INSERT INTO kra_invoice_items (id, invoice_id, item_code, item_name, quantity, unit_price,
			total_price, tax_type, tax_rate, tax_amount, unit_of_measure) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)`,
			it.ID, v.ID, it.ItemCode, it.ItemName, it.Quantity, it.UnitPrice, it.TotalPrice, it.TaxType, it.TaxRate,
			it.TaxAmount, it.UnitOfMeasure); err != nil {
			return err
		}
	}
	return nil
}

// CreditedTotal locks the sale invoice and returns the total of the credit
// notes already issued against it (failed ones do not count).
func (s *Store) CreditedTotal(ctx context.Context, db DB, saleID uuid.UUID) (decimal.Decimal, error) {
	if _, err := db.Exec(ctx, `SELECT 1 FROM kra_invoices WHERE id=$1 FOR UPDATE`, saleID); err != nil {
		return decimal.Zero, err
	}
	var total decimal.Decimal
	err := db.QueryRow(ctx, `SELECT coalesce(sum(total_amount),0) FROM kra_invoices
		WHERE original_invoice_id=$1 AND transaction_type='refund' AND status <> 'failed'`, saleID).Scan(&total)
	return total, err
}

// SaveKRAResult records what KRA said about an invoice.
func (s *Store) SaveKRAResult(ctx context.Context, db DB, v *model.Invoice) error {
	return db.QueryRow(ctx, `UPDATE kra_invoices SET receipt_no=NULLIF($2,''), internal_data=NULLIF($3,''),
		receipt_signature=NULLIF($4,''), qr_code_data=NULLIF($5,''), status=$6, error_message=NULLIF($7,''),
		synced_at=$8, retry_count=$9, scu_receipt_no=NULLIF($10,0), scu_total_receipt_no=NULLIF($11,0), scu_datetime=$12,
		scu_id=$13, updated_at=now() WHERE id=$1 RETURNING updated_at`,
		v.ID, v.ReceiptNo, v.InternalData, v.ReceiptSignature, v.QRCodeData, v.Status, v.ErrorMessage, v.SyncedAt, v.RetryCount,
		v.SCUReceiptNo, v.SCUTotalReceiptNo, v.SCUDateTime, v.SCUID,
	).Scan(&v.UpdatedAt)
}

// ---- retry queue ----

// QueueRetry puts the invoice in the retry queue to run at next, or moves
// its pending entry to that time.
func (s *Store) QueueRetry(ctx context.Context, db DB, invoiceID uuid.UUID, next time.Time, reason string) error {
	tag, err := db.Exec(ctx, `UPDATE kra_retry_queue SET next_retry=$2, error_details=$3, status='pending', updated_at=now()
		WHERE invoice_id=$1 AND status IN ('pending','processing','failed')`, invoiceID, next, reason)
	if err != nil || tag.RowsAffected() > 0 {
		return err
	}
	_, err = db.Exec(ctx, `INSERT INTO kra_retry_queue (id, invoice_id, task_type, next_retry, error_details)
		VALUES ($1,$2,'sales_retry',$3,$4)`, uuid.New(), invoiceID, next, reason)
	return err
}

// RetryJob is a due retry-queue entry.
type RetryJob struct {
	ID        uuid.UUID
	InvoiceID uuid.UUID
	Attempts  int
}

// ClaimRetries marks up to n due entries as processing and returns them.
// SKIP LOCKED lets several workers run side by side.
func (s *Store) ClaimRetries(ctx context.Context, n int) ([]RetryJob, error) {
	rows, err := s.Pool.Query(ctx, `UPDATE kra_retry_queue SET status='processing', attempt_count=attempt_count+1, updated_at=now()
		WHERE id IN (SELECT id FROM kra_retry_queue WHERE status='pending' AND next_retry <= now()
			ORDER BY next_retry LIMIT $1 FOR UPDATE SKIP LOCKED)
		RETURNING id, invoice_id, attempt_count`, n)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[RetryJob])
}

// FinishRetry sets an entry's outcome: completed, failed, or pending again
// at next.
func (s *Store) FinishRetry(ctx context.Context, db DB, id uuid.UUID, status string, next *time.Time, details string) error {
	_, err := db.Exec(ctx, `UPDATE kra_retry_queue SET status=$2, next_retry=COALESCE($3, next_retry),
		error_details=$4, updated_at=now() WHERE id=$1`, id, status, next, details)
	return err
}

// RecoverStaleRetries puts entries stuck in processing (a worker stopped
// mid-way) back in the queue.
func (s *Store) RecoverStaleRetries(ctx context.Context, olderThan time.Duration) error {
	_, err := s.Pool.Exec(ctx, `UPDATE kra_retry_queue SET status='pending', updated_at=now()
		WHERE status='processing' AND updated_at < now() - $1::interval`, olderThan.String())
	return err
}
