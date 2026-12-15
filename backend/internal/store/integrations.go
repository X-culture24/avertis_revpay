package store

import (
	"context"
	"encoding/json"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// ---- API keys ----

type APIKey struct {
	ID         uuid.UUID  `json:"id"`
	CompanyID  uuid.UUID  `json:"-"`
	Name       string     `json:"name"`
	Prefix     string     `json:"prefix"`
	CreatedAt  time.Time  `json:"created_at"`
	LastUsedAt *time.Time `json:"last_used_at"`
	RevokedAt  *time.Time `json:"revoked_at"`
}

const apiKeyCols = `id, company_id, name, prefix, created_at, last_used_at, revoked_at`

func scanAPIKey(r pgx.Row) (APIKey, error) {
	var k APIKey
	err := r.Scan(&k.ID, &k.CompanyID, &k.Name, &k.Prefix, &k.CreatedAt, &k.LastUsedAt, &k.RevokedAt)
	return k, notFound(err)
}

func (s *Store) CreateAPIKey(ctx context.Context, companyID uuid.UUID, userID int, name, prefix, hash string) (APIKey, error) {
	return scanAPIKey(s.Pool.QueryRow(ctx, `INSERT INTO api_keys (id, company_id, name, prefix, key_hash, created_by)
		VALUES ($1,$2,$3,$4,$5,$6) RETURNING `+apiKeyCols, uuid.New(), companyID, name, prefix, hash, userID))
}

// APIKeys lists the company's keys, active first.
func (s *Store) APIKeys(ctx context.Context, companyID uuid.UUID) ([]APIKey, error) {
	rows, err := s.Pool.Query(ctx, `SELECT `+apiKeyCols+` FROM api_keys WHERE company_id=$1
		ORDER BY revoked_at IS NOT NULL, created_at DESC`, companyID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (APIKey, error) { return scanAPIKey(r) })
}

func (s *Store) RevokeAPIKey(ctx context.Context, companyID, id uuid.UUID) error {
	tag, err := s.Pool.Exec(ctx, `UPDATE api_keys SET revoked_at=now() WHERE company_id=$1 AND id=$2 AND revoked_at IS NULL`, companyID, id)
	if err == nil && tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return err
}

// APIKeyByHash finds an active key and notes its use (at most once a minute).
func (s *Store) APIKeyByHash(ctx context.Context, hash string) (APIKey, error) {
	k, err := scanAPIKey(s.Pool.QueryRow(ctx, `SELECT `+apiKeyCols+` FROM api_keys WHERE key_hash=$1 AND revoked_at IS NULL`, hash))
	if err != nil {
		return k, err
	}
	if k.LastUsedAt == nil || time.Since(*k.LastUsedAt) > time.Minute {
		_, _ = s.Pool.Exec(ctx, `UPDATE api_keys SET last_used_at=now() WHERE id=$1`, k.ID)
	}
	return k, nil
}

// ---- webhooks ----

type Webhook struct {
	URL       string    `json:"url"`
	Secret    string    `json:"-"` // decrypted
	Enabled   bool      `json:"enabled"`
	UpdatedAt time.Time `json:"updated_at"`
}

func (s *Store) Webhook(ctx context.Context, companyID uuid.UUID) (Webhook, error) {
	var w Webhook
	var enc string
	err := s.Pool.QueryRow(ctx, `SELECT url, secret, enabled, updated_at FROM webhooks WHERE company_id=$1`, companyID).
		Scan(&w.URL, &enc, &w.Enabled, &w.UpdatedAt)
	if err != nil {
		return w, notFound(err)
	}
	w.Secret, err = s.Box.Decrypt(enc)
	return w, err
}

// SetWebhook saves the URL; a new secret is stored only when secret is set.
func (s *Store) SetWebhook(ctx context.Context, companyID uuid.UUID, url, secret string, enabled bool) error {
	enc, err := s.Box.Encrypt(secret)
	if err != nil {
		return err
	}
	_, err = s.Pool.Exec(ctx, `INSERT INTO webhooks (company_id, url, secret, enabled) VALUES ($1,$2,$3,$4)
		ON CONFLICT (company_id) DO UPDATE SET url=EXCLUDED.url, enabled=EXCLUDED.enabled,
			secret=CASE WHEN $3='' THEN webhooks.secret ELSE EXCLUDED.secret END, updated_at=now()`, companyID, url, enc, enabled)
	return err
}

func (s *Store) DeleteWebhook(ctx context.Context, companyID uuid.UUID) error {
	_, err := s.Pool.Exec(ctx, `DELETE FROM webhooks WHERE company_id=$1`, companyID)
	return err
}

// EnqueueWebhook queues an event for the company's webhook, if it has an
// enabled one. force queues it even when disabled (test events).
func (s *Store) EnqueueWebhook(ctx context.Context, db DB, companyID uuid.UUID, event string, invoiceID *uuid.UUID, payload any, force bool) (bool, error) {
	body, err := json.Marshal(payload)
	if err != nil {
		return false, err
	}
	tag, err := db.Exec(ctx, `INSERT INTO webhook_deliveries (id, company_id, event, invoice_id, payload)
		SELECT $1,$2,$3,$4,$5 FROM webhooks WHERE company_id=$2 AND (enabled OR $6)`,
		uuid.New(), companyID, event, invoiceID, body, force)
	return err == nil && tag.RowsAffected() > 0, err
}

type Delivery struct {
	ID             uuid.UUID       `json:"id"`
	CompanyID      uuid.UUID       `json:"-"`
	Event          string          `json:"event"`
	InvoiceID      *uuid.UUID      `json:"invoice_id"`
	Payload        json.RawMessage `json:"-"`
	Status         string          `json:"status"`
	Attempts       int             `json:"attempts"`
	NextAttemptAt  time.Time       `json:"next_attempt_at"`
	LastError      string          `json:"last_error"`
	ResponseStatus *int            `json:"response_status"`
	CreatedAt      time.Time       `json:"created_at"`
	DeliveredAt    *time.Time      `json:"delivered_at"`
	URL            string          `json:"-"`
	Secret         string          `json:"-"`
}

const deliveryCols = `d.id, d.company_id, d.event, d.invoice_id, d.payload, d.status, d.attempts, d.next_attempt_at,
	d.last_error, d.response_status, d.created_at, d.delivered_at`

func scanDelivery(r pgx.Row, extra ...any) (Delivery, error) {
	var d Delivery
	dest := append([]any{&d.ID, &d.CompanyID, &d.Event, &d.InvoiceID, &d.Payload, &d.Status, &d.Attempts, &d.NextAttemptAt,
		&d.LastError, &d.ResponseStatus, &d.CreatedAt, &d.DeliveredAt}, extra...)
	err := r.Scan(dest...)
	return d, notFound(err)
}

// ClaimDeliveries marks up to n due deliveries as sending and returns them
// with their webhook URL and decrypted secret. Deliveries whose webhook was
// removed are dropped.
func (s *Store) ClaimDeliveries(ctx context.Context, n int) ([]Delivery, error) {
	if _, err := s.Pool.Exec(ctx, `UPDATE webhook_deliveries d SET status='failed', last_error='Webhook removed'
		WHERE status='pending' AND NOT EXISTS (SELECT 1 FROM webhooks w WHERE w.company_id=d.company_id)`); err != nil {
		return nil, err
	}
	rows, err := s.Pool.Query(ctx, `UPDATE webhook_deliveries d SET status='sending', attempts=attempts+1, next_attempt_at=now()
		FROM webhooks w WHERE w.company_id=d.company_id AND d.id IN (
			SELECT id FROM webhook_deliveries WHERE status='pending' AND next_attempt_at<=now()
			ORDER BY next_attempt_at LIMIT $1 FOR UPDATE SKIP LOCKED)
		RETURNING `+deliveryCols+`, w.url, w.secret`, n)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Delivery, error) {
		var url, enc string
		d, err := scanDelivery(r, &url, &enc)
		d.URL = url
		if err == nil {
			d.Secret, err = s.Box.Decrypt(enc)
		}
		return d, err
	})
	return list, err
}

// FinishDelivery records an attempt: delivered, or back to pending at next,
// or failed when next is nil.
func (s *Store) FinishDelivery(ctx context.Context, id uuid.UUID, delivered bool, status *int, errMsg string, next *time.Time) error {
	state := "failed"
	switch {
	case delivered:
		state = "delivered"
	case next != nil:
		state = "pending"
	}
	_, err := s.Pool.Exec(ctx, `UPDATE webhook_deliveries SET status=$2, response_status=$3, last_error=$4,
		next_attempt_at=coalesce($5, next_attempt_at), delivered_at=CASE WHEN $2='delivered' THEN now() END WHERE id=$1`,
		id, state, status, errMsg, next)
	return err
}

// RecoverDeliveries puts deliveries stuck in sending (a crash) back in the queue.
func (s *Store) RecoverDeliveries(ctx context.Context, olderThan time.Duration) error {
	_, err := s.Pool.Exec(ctx, `UPDATE webhook_deliveries SET status='pending'
		WHERE status='sending' AND next_attempt_at < now() - make_interval(secs => $1)`, olderThan.Seconds())
	return err
}

// Deliveries are the company's most recent webhook deliveries.
func (s *Store) Deliveries(ctx context.Context, companyID uuid.UUID, limit int) ([]Delivery, error) {
	rows, err := s.Pool.Query(ctx, `SELECT `+deliveryCols+` FROM webhook_deliveries d WHERE company_id=$1
		ORDER BY created_at DESC LIMIT $2`, companyID, limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (Delivery, error) { return scanDelivery(r) })
}
