// Package store reads and writes the database records.
package store

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/X-culture24/avertis_revpay/backend/internal/model"
	"github.com/X-culture24/avertis_revpay/backend/internal/secret"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

var ErrNotFound = errors.New("not found")

// DB is pgxpool or a transaction.
type DB interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

type Store struct {
	Pool *pgxpool.Pool
	Box  *secret.Box
}

func notFound(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	return err
}

// InTx runs fn in a transaction.
func (s *Store) InTx(ctx context.Context, fn func(tx pgx.Tx) error) error {
	return pgx.BeginFunc(ctx, s.Pool, fn)
}

// ---- users ----

type User struct {
	ID         int
	Email      string
	Password   string
	FirstName  string
	LastName   string
	IsActive   bool
	IsStaff    bool
	DateJoined time.Time
}

func (u User) FullName() string { return strings.TrimSpace(u.FirstName + " " + u.LastName) }

const userCols = `id, email, password, first_name, last_name, is_active, is_staff, date_joined`

func scanUser(r pgx.Row) (User, error) {
	var u User
	err := r.Scan(&u.ID, &u.Email, &u.Password, &u.FirstName, &u.LastName, &u.IsActive, &u.IsStaff, &u.DateJoined)
	return u, notFound(err)
}

// UserByLogin finds a user by email or username, case-insensitively.
func (s *Store) UserByLogin(ctx context.Context, login string) (User, error) {
	return scanUser(s.Pool.QueryRow(ctx, `SELECT `+userCols+` FROM auth_user
		WHERE lower(email) = lower($1) OR lower(username) = lower($1) ORDER BY id LIMIT 1`, login))
}

func (s *Store) UserByID(ctx context.Context, id int) (User, error) {
	return scanUser(s.Pool.QueryRow(ctx, `SELECT `+userCols+` FROM auth_user WHERE id = $1`, id))
}

func (s *Store) EmailTaken(ctx context.Context, db DB, email string) (bool, error) {
	var taken bool
	err := db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM auth_user WHERE lower(email)=lower($1) OR lower(username)=lower($1))`, email).Scan(&taken)
	return taken, err
}

func (s *Store) CreateUser(ctx context.Context, db DB, email, hash, first, last string) (User, error) {
	return scanUser(db.QueryRow(ctx, `INSERT INTO auth_user (username, email, password, first_name, last_name)
		VALUES ($1,$1,$2,$3,$4) RETURNING `+userCols, strings.ToLower(email), hash, first, last))
}

func (s *Store) SetPassword(ctx context.Context, userID int, hash string) error {
	_, err := s.Pool.Exec(ctx, `UPDATE auth_user SET password=$2 WHERE id=$1`, userID, hash)
	return err
}

func (s *Store) TouchLogin(ctx context.Context, userID int) {
	_, _ = s.Pool.Exec(ctx, `UPDATE auth_user SET last_login=now() WHERE id=$1`, userID)
}

func (s *Store) UpdateUserName(ctx context.Context, db DB, userID int, first, last string) error {
	_, err := db.Exec(ctx, `UPDATE auth_user SET first_name=$2, last_name=$3 WHERE id=$1`, userID, first, last)
	return err
}

// ---- companies ----

const companyCols = `id, company_name, tin, contact_person, contact_email, contact_phone, business_address,
	business_type, status, is_sandbox, onboarding_date, created_at, updated_at`

func scanCompany(r pgx.Row) (model.Company, error) {
	var c model.Company
	err := r.Scan(&c.ID, &c.CompanyName, &c.TIN, &c.ContactPerson, &c.ContactEmail, &c.ContactPhone, &c.BusinessAddress,
		&c.BusinessType, &c.Status, &c.IsSandbox, &c.OnboardingDate, &c.CreatedAt, &c.UpdatedAt)
	return c, notFound(err)
}

// CompanyForUser is the company whose contact email is the user's, which is
// how the Django app tied accounts to companies.
func (s *Store) CompanyForUser(ctx context.Context, email string) (model.Company, error) {
	return scanCompany(s.Pool.QueryRow(ctx, `SELECT `+companyCols+` FROM revpay_companies
		WHERE lower(contact_email) = lower($1) ORDER BY created_at LIMIT 1`, email))
}

func (s *Store) CompanyByID(ctx context.Context, id uuid.UUID) (model.Company, error) {
	return scanCompany(s.Pool.QueryRow(ctx, `SELECT `+companyCols+` FROM revpay_companies WHERE id=$1`, id))
}

func (s *Store) TINTaken(ctx context.Context, db DB, tin string) (bool, error) {
	var taken bool
	err := db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM revpay_companies WHERE tin=$1)`, tin).Scan(&taken)
	return taken, err
}

func (s *Store) CreateCompany(ctx context.Context, db DB, c model.Company) (model.Company, error) {
	return scanCompany(db.QueryRow(ctx, `INSERT INTO revpay_companies (id, company_name, tin, contact_person, contact_email,
		contact_phone, business_address, business_type, status, is_sandbox)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10) RETURNING `+companyCols,
		uuid.New(), c.CompanyName, c.TIN, c.ContactPerson, strings.ToLower(c.ContactEmail), c.ContactPhone,
		c.BusinessAddress, c.BusinessType, c.Status, c.IsSandbox))
}

// CompanyPatch holds the profile fields a user may change; nil leaves a
// field as it is.
type CompanyPatch struct {
	Name, Phone, Address, TIN *string
}

func (s *Store) UpdateCompany(ctx context.Context, db DB, id uuid.UUID, p CompanyPatch) (model.Company, error) {
	return scanCompany(db.QueryRow(ctx, `UPDATE revpay_companies SET
		company_name = COALESCE($2, company_name), contact_phone = COALESCE($3, contact_phone),
		business_address = COALESCE($4, business_address), tin = COALESCE($5, tin), updated_at = now()
		WHERE id = $1 RETURNING `+companyCols, id, p.Name, p.Phone, p.Address, p.TIN))
}

func (s *Store) SetCompanyStatus(ctx context.Context, db DB, id uuid.UUID, status string) error {
	_, err := db.Exec(ctx, `UPDATE revpay_companies SET status=$2, updated_at=now() WHERE id=$1`, id, status)
	return err
}

// ---- devices ----

const deviceCols = `id, company_id, device_type, integration_type, tin, bhf_id, serial_number, device_name, pos_version,
	status, is_certified, last_sync, certification_date, created_at, coalesce(cmc_key_encrypted,''), sdc_id, mrc_no`

func (s *Store) scanDevice(r pgx.Row) (model.Device, error) {
	var d model.Device
	var enc string
	err := r.Scan(&d.ID, &d.CompanyID, &d.DeviceType, &d.IntegrationType, &d.TIN, &d.BhfID, &d.SerialNumber, &d.DeviceName,
		&d.POSVersion, &d.Status, &d.IsCertified, &d.LastSync, &d.CertificationDate, &d.CreatedAt, &enc, &d.SdcID, &d.MrcNo)
	if err != nil {
		return d, notFound(err)
	}
	if enc != "" {
		key, err := s.Box.Decrypt(enc)
		if err != nil {
			return d, fmt.Errorf("device %s: %w", d.SerialNumber, err)
		}
		d.CMCKey = key
	}
	return d, nil
}

func (s *Store) Devices(ctx context.Context, companyID uuid.UUID) ([]model.Device, error) {
	rows, err := s.Pool.Query(ctx, `SELECT `+deviceCols+` FROM kra_devices WHERE company_id=$1 ORDER BY created_at`, companyID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []model.Device{}
	for rows.Next() {
		d, err := s.scanDevice(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

func (s *Store) Device(ctx context.Context, db DB, companyID, id uuid.UUID) (model.Device, error) {
	return s.scanDevice(db.QueryRow(ctx, `SELECT `+deviceCols+` FROM kra_devices WHERE company_id=$1 AND id=$2`, companyID, id))
}

func (s *Store) DeviceBySerial(ctx context.Context, companyID uuid.UUID, serial string) (model.Device, error) {
	return s.scanDevice(s.Pool.QueryRow(ctx, `SELECT `+deviceCols+` FROM kra_devices WHERE company_id=$1 AND serial_number=$2`, companyID, serial))
}

// ActiveDevice is the company's first active device, locked when db is a
// transaction so invoice numbers are handed out one at a time.
func (s *Store) ActiveDevice(ctx context.Context, db DB, companyID uuid.UUID, lock bool) (model.Device, error) {
	q := `SELECT ` + deviceCols + ` FROM kra_devices WHERE company_id=$1 AND status='active' ORDER BY created_at LIMIT 1`
	if lock {
		q += ` FOR UPDATE`
	}
	return s.scanDevice(db.QueryRow(ctx, q, companyID))
}

func (s *Store) SerialTaken(ctx context.Context, db DB, serial string) (bool, error) {
	var taken bool
	err := db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM kra_devices WHERE serial_number=$1)`, serial).Scan(&taken)
	return taken, err
}

func (s *Store) CreateDevice(ctx context.Context, db DB, d model.Device) (model.Device, error) {
	return s.scanDevice(db.QueryRow(ctx, `INSERT INTO kra_devices (id, company_id, device_type, integration_type, tin, bhf_id,
		serial_number, device_name, pos_version, status) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,'pending') RETURNING `+deviceCols,
		uuid.New(), d.CompanyID, d.DeviceType, d.IntegrationType, d.TIN, d.BhfID, d.SerialNumber, d.DeviceName, d.POSVersion))
}

// DeviceInfo is what KRA returns when a device is initialised.
type DeviceInfo struct {
	CMCKey, SdcID, MrcNo, DeviceID string
}

// ActivateDevice stores the CMC key (encrypted) and KRA's device details,
// and marks the device active and certified.
func (s *Store) ActivateDevice(ctx context.Context, db DB, id uuid.UUID, info DeviceInfo) error {
	enc, err := s.Box.Encrypt(info.CMCKey)
	if err != nil {
		return err
	}
	_, err = db.Exec(ctx, `UPDATE kra_devices SET cmc_key_encrypted=$2, status='active', is_certified=TRUE,
		certification_date=COALESCE(certification_date, now()), last_sync=now(), updated_at=now(),
		sdc_id=CASE WHEN $3<>'' THEN $3 ELSE sdc_id END, mrc_no=CASE WHEN $4<>'' THEN $4 ELSE mrc_no END,
		kra_device_id=CASE WHEN $5<>'' THEN $5 ELSE kra_device_id END WHERE id=$1`,
		id, enc, info.SdcID, info.MrcNo, info.DeviceID)
	return err
}

func (s *Store) SetDeviceStatus(ctx context.Context, db DB, id uuid.UUID, status string, touchSync bool) error {
	_, err := db.Exec(ctx, `UPDATE kra_devices SET status=$2, last_sync=CASE WHEN $3 THEN now() ELSE last_sync END,
		updated_at=now() WHERE id=$1`, id, status, touchSync)
	return err
}

// DeviceUpdate holds the fields a user may change on a device.
type DeviceUpdate struct {
	Name, POSVersion *string
}

func (s *Store) UpdateDevice(ctx context.Context, companyID, id uuid.UUID, u DeviceUpdate) (model.Device, error) {
	return s.scanDevice(s.Pool.QueryRow(ctx, `UPDATE kra_devices SET device_name=COALESCE($3, device_name),
		pos_version=COALESCE($4, pos_version), updated_at=now() WHERE company_id=$1 AND id=$2 RETURNING `+deviceCols,
		companyID, id, u.Name, u.POSVersion))
}

func (s *Store) DeleteDevice(ctx context.Context, companyID, id uuid.UUID) error {
	tag, err := s.Pool.Exec(ctx, `DELETE FROM kra_devices WHERE company_id=$1 AND id=$2`, companyID, id)
	if err == nil && tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return err
}

// NextInvoiceNo is SERIAL-YYYYMMDD-NNNNNN, the next number of the day for the
// device. The caller must hold the device row lock (ActiveDevice lock=true).
func (s *Store) NextInvoiceNo(ctx context.Context, db DB, d model.Device, now time.Time) (string, error) {
	prefix := fmt.Sprintf("%s-%s-", d.SerialNumber, now.Format("20060102"))
	var last string
	err := db.QueryRow(ctx, `SELECT invoice_no FROM kra_invoices WHERE device_id=$1 AND starts_with(invoice_no, $2)
		ORDER BY invoice_no DESC LIMIT 1`, d.ID, prefix).Scan(&last)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return "", err
	}
	next := 1
	if last != "" {
		n, err := strconv.Atoi(last[len(prefix):])
		if err != nil {
			return "", fmt.Errorf("unexpected invoice number %q", last)
		}
		next = n + 1
	}
	return fmt.Sprintf("%s%06d", prefix, next), nil
}

// NextKRAInvcNo is the next invcNo in the device's series: one series for
// sales and credit notes, another for purchases (reverse invoices). The
// caller holds the device lock (ActiveDevice with lock).
func (s *Store) NextKRAInvcNo(ctx context.Context, db DB, deviceID uuid.UUID, purchase bool) (int64, error) {
	var n int64
	err := db.QueryRow(ctx, `SELECT coalesce(max(kra_invc_no),0)+1 FROM kra_invoices
		WHERE device_id=$1 AND (transaction_type='purchase')=$2`, deviceID, purchase).Scan(&n)
	return n, err
}
