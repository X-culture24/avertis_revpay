package store

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"
)

// TIS daily reports, as KRA's TIS specification v2.0 requires them:
// X (section 15), Z (section 16) and PLU (section 18). Reverse invoices are
// purchases, not sales, so they count in none of the sales figures.

// TISGroup is a count of receipts and their amount, tax included.
type TISGroup struct {
	Count  int             `json:"count"`
	Amount decimal.Decimal `json:"amount"`
}

// TISTaxLine is one tax rate, split between sales (NS) and credit notes (NC).
type TISTaxLine struct {
	TaxType       string          `json:"tax_type"`
	Rate          decimal.Decimal `json:"rate"`
	SalesTaxable  decimal.Decimal `json:"sales_taxable"`
	SalesTax      decimal.Decimal `json:"sales_tax"`
	CreditTaxable decimal.Decimal `json:"credit_taxable"`
	CreditTax     decimal.Decimal `json:"credit_tax"`
}

// TISPayment is the amount taken by one means of payment.
type TISPayment struct {
	PaymentType string          `json:"payment_type"`
	Sales       decimal.Decimal `json:"sales"`
	CreditNotes decimal.Decimal `json:"credit_notes"`
}

// TISReport is an X or Z daily report (sections 15.1 and 16.1).
type TISReport struct {
	ID              *uuid.UUID      `json:"id,omitempty"`
	Kind            string          `json:"kind"` // X or Z
	Number          int             `json:"number,omitempty"`
	GeneratedAt     time.Time       `json:"generated_at"`
	PeriodStart     *time.Time      `json:"period_start"` // nil: since the first receipt
	PeriodEnd       time.Time       `json:"period_end"`
	Sales           TISGroup        `json:"sales"`        // NS
	CreditNotes     TISGroup        `json:"credit_notes"` // NC
	TaxLines        []TISTaxLine    `json:"tax_lines"`
	OpeningDeposit  decimal.Decimal `json:"opening_deposit"`
	ItemsSold       decimal.Decimal `json:"items_sold"`
	Copies          TISGroup        `json:"copies"`   // CS, CC
	Training        TISGroup        `json:"training"` // TS, TC
	Proforma        TISGroup        `json:"proforma"` // PS
	Payments        []TISPayment    `json:"payments"`
	Discounts       decimal.Decimal `json:"discounts"`
	OtherReductions decimal.Decimal `json:"other_reductions"`
	IncompleteSales int             `json:"incomplete_sales"`
	ReverseInvoices TISGroup        `json:"reverse_invoices"`
}

// periodFilter selects a company's invoices created in (start, end].
const periodFilter = `company_id=$1 AND ($2::timestamptz IS NULL OR created_at > $2) AND created_at <= $3`

// tisReport computes the figures for the period (start, end].
func tisReport(ctx context.Context, q DB, companyID uuid.UUID, start *time.Time, end time.Time) (TISReport, error) {
	r := TISReport{GeneratedAt: time.Now(), PeriodStart: start, PeriodEnd: end, TaxLines: []TISTaxLine{}, Payments: []TISPayment{}}
	// Normal receipts are those KRA confirmed, neither copies nor training or proforma.
	err := q.QueryRow(ctx, `SELECT
			count(*) FILTER (WHERE n AND transaction_type='sale'), coalesce(sum(total_amount) FILTER (WHERE n AND transaction_type='sale'),0),
			count(*) FILTER (WHERE n AND transaction_type='refund'), coalesce(sum(total_amount) FILTER (WHERE n AND transaction_type='refund'),0),
			count(*) FILTER (WHERE c), coalesce(sum(total_amount) FILTER (WHERE c),0),
			count(*) FILTER (WHERE receipt_type='training'), coalesce(sum(total_amount) FILTER (WHERE receipt_type='training'),0),
			count(*) FILTER (WHERE receipt_type='proforma'), coalesce(sum(total_amount) FILTER (WHERE receipt_type='proforma'),0),
			count(*) FILTER (WHERE status<>'confirmed' AND transaction_type<>'purchase'),
			count(*) FILTER (WHERE transaction_type='purchase' AND status='confirmed'),
			coalesce(sum(total_amount) FILTER (WHERE transaction_type='purchase' AND status='confirmed'),0)
		FROM (SELECT *, status='confirmed' AND receipt_type='normal' AND NOT is_copy AS n,
				status='confirmed' AND (is_copy OR receipt_type='copy') AS c
			FROM kra_invoices WHERE `+periodFilter+`) i`, companyID, start, end).Scan(
		&r.Sales.Count, &r.Sales.Amount, &r.CreditNotes.Count, &r.CreditNotes.Amount, &r.Copies.Count, &r.Copies.Amount,
		&r.Training.Count, &r.Training.Amount, &r.Proforma.Count, &r.Proforma.Amount, &r.IncompleteSales,
		&r.ReverseInvoices.Count, &r.ReverseInvoices.Amount)
	if err != nil {
		return r, err
	}
	const normal = `i.status='confirmed' AND i.receipt_type='normal' AND NOT i.is_copy AND i.transaction_type IN ('sale','refund')`
	rows, err := q.Query(ctx, `SELECT it.tax_type, max(it.tax_rate),
			coalesce(sum(it.total_price) FILTER (WHERE i.transaction_type='sale'),0), coalesce(sum(it.tax_amount) FILTER (WHERE i.transaction_type='sale'),0),
			coalesce(sum(it.total_price) FILTER (WHERE i.transaction_type='refund'),0), coalesce(sum(it.tax_amount) FILTER (WHERE i.transaction_type='refund'),0)
		FROM kra_invoice_items it JOIN kra_invoices i ON i.id=it.invoice_id
		WHERE i.company_id=$1 AND ($2::timestamptz IS NULL OR i.created_at > $2) AND i.created_at <= $3 AND `+normal+`
		GROUP BY it.tax_type ORDER BY it.tax_type`, companyID, start, end)
	if err != nil {
		return r, err
	}
	if r.TaxLines, err = pgx.CollectRows(rows, pgx.RowToStructByPos[TISTaxLine]); err != nil {
		return r, err
	}
	rows, err = q.Query(ctx, `SELECT payment_type,
			coalesce(sum(total_amount) FILTER (WHERE transaction_type='sale'),0), coalesce(sum(total_amount) FILTER (WHERE transaction_type='refund'),0)
		FROM kra_invoices i WHERE `+periodFilter+` AND `+normal+` GROUP BY payment_type ORDER BY payment_type`, companyID, start, end)
	if err != nil {
		return r, err
	}
	if r.Payments, err = pgx.CollectRows(rows, pgx.RowToStructByPos[TISPayment]); err != nil {
		return r, err
	}
	err = q.QueryRow(ctx, `SELECT coalesce(sum(it.quantity),0) FROM kra_invoice_items it JOIN kra_invoices i ON i.id=it.invoice_id
		WHERE i.company_id=$1 AND ($2::timestamptz IS NULL OR i.created_at > $2) AND i.created_at <= $3 AND `+normal+` AND i.transaction_type='sale'`,
		companyID, start, end).Scan(&r.ItemsSold)
	return r, err
}

// lastZ is the end of the latest Z report and its number (nil, 0 if none).
func lastZ(ctx context.Context, q DB, companyID uuid.UUID) (*time.Time, int, error) {
	var end time.Time
	var no int
	err := q.QueryRow(ctx, `SELECT period_end, z_no FROM tis_z_reports WHERE company_id=$1 ORDER BY z_no DESC LIMIT 1`, companyID).Scan(&end, &no)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, 0, nil
	}
	if err != nil {
		return nil, 0, err
	}
	return &end, no, nil
}

// XReport is the day's sales since the last Z report, without closing it.
func (s *Store) XReport(ctx context.Context, companyID uuid.UUID) (TISReport, error) {
	start, _, err := lastZ(ctx, s.Pool, companyID)
	if err != nil {
		return TISReport{}, err
	}
	r, err := tisReport(ctx, s.Pool, companyID, start, time.Now())
	r.Kind = "X"
	return r, err
}

// IssueZReport closes the period since the last Z report and stores it.
func (s *Store) IssueZReport(ctx context.Context, companyID uuid.UUID) (TISReport, error) {
	var r TISReport
	err := s.InTx(ctx, func(tx pgx.Tx) error {
		// One Z report at a time per business.
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('tis_z_' || $1::text))`, companyID); err != nil {
			return err
		}
		start, no, err := lastZ(ctx, tx, companyID)
		if err != nil {
			return err
		}
		if r, err = tisReport(ctx, tx, companyID, start, time.Now()); err != nil {
			return err
		}
		id := uuid.New()
		r.ID, r.Kind, r.Number = &id, "Z", no+1
		data, err := json.Marshal(r)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO tis_z_reports (id, company_id, z_no, period_start, period_end, data) VALUES ($1,$2,$3,$4,$5,$6)`,
			id, companyID, r.Number, r.PeriodStart, r.PeriodEnd, data)
		return err
	})
	return r, err
}

// ZReports lists issued Z reports, newest first.
func (s *Store) ZReports(ctx context.Context, companyID uuid.UUID) ([]TISReport, error) {
	rows, err := s.Pool.Query(ctx, `SELECT data FROM tis_z_reports WHERE company_id=$1 ORDER BY z_no DESC LIMIT 400`, companyID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (TISReport, error) {
		var r TISReport
		var data []byte
		if err := row.Scan(&data); err != nil {
			return r, err
		}
		return r, json.Unmarshal(data, &r)
	})
}

// ZReport is one issued Z report.
func (s *Store) ZReport(ctx context.Context, companyID, id uuid.UUID) (TISReport, error) {
	var r TISReport
	var data []byte
	if err := s.Pool.QueryRow(ctx, `SELECT data FROM tis_z_reports WHERE company_id=$1 AND id=$2`, companyID, id).Scan(&data); err != nil {
		return r, err
	}
	return r, json.Unmarshal(data, &r)
}

// PLULine is one item in the PLU report (section 18).
type PLULine struct {
	ItemCode    string          `json:"item_code"`
	ItemName    string          `json:"item_name"`
	UnitPrice   decimal.Decimal `json:"unit_price"`
	TaxType     string          `json:"tax_type"`
	TaxRate     decimal.Decimal `json:"tax_rate"`
	QtySold     decimal.Decimal `json:"quantity_sold"`
	QtyReturned decimal.Decimal `json:"quantity_returned"`
	Amount      decimal.Decimal `json:"amount"` // collected, tax included, net of credit notes
	Stock       *string         `json:"remaining_stock"`
}

// PLU reports each item sold in [from, to): quantities and amounts.
// RevPay does not keep stock, so the remaining stock is null.
func (s *Store) PLU(ctx context.Context, companyID uuid.UUID, from, to time.Time) ([]PLULine, error) {
	rows, err := s.Pool.Query(ctx, `SELECT it.item_code, max(it.item_name), it.unit_price, it.tax_type, max(it.tax_rate),
			coalesce(sum(it.quantity) FILTER (WHERE i.transaction_type='sale'),0),
			coalesce(sum(it.quantity) FILTER (WHERE i.transaction_type='refund'),0),
			coalesce(sum(CASE WHEN i.transaction_type='refund' THEN -(it.total_price+it.tax_amount) ELSE it.total_price+it.tax_amount END),0),
			NULL::text
		FROM kra_invoice_items it JOIN kra_invoices i ON i.id=it.invoice_id
		WHERE i.company_id=$1 AND i.created_at >= $2 AND i.created_at < $3 AND i.status='confirmed'
			AND i.receipt_type='normal' AND NOT i.is_copy AND i.transaction_type IN ('sale','refund')
		GROUP BY it.item_code, it.unit_price, it.tax_type ORDER BY max(it.item_name), it.unit_price`, companyID, from, to)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[PLULine])
}
