package store

import (
	"context"
	"encoding/json"
	"time"

	"github.com/X-culture24/avertis_revpay/backend/internal/model"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// ---- notifications ----

type Notification struct {
	ID        uuid.UUID `json:"id"`
	Title     string    `json:"title"`
	Message   string    `json:"message"`
	Type      string    `json:"type"`
	Timestamp time.Time `json:"timestamp"`
	Read      bool      `json:"read"`
	Priority  string    `json:"priority"`
}

func (s *Store) Notify(ctx context.Context, db DB, c model.Company, subject, message, priority string) error {
	ctxData, _ := json.Marshal(map[string]string{"priority": priority})
	_, err := db.Exec(ctx, `INSERT INTO notification_logs (id, company_id, notification_type, recipient, subject, message, status, context_data)
		VALUES ($1,$2,'system',$3,$4,$5,'sent',$6)`, uuid.New(), c.ID, c.ContactEmail, subject, message, ctxData)
	return err
}

// Notifications are the company's last 30 days, newest first (at most 50).
// "Read" is status delivered, as before.
func (s *Store) Notifications(ctx context.Context, companyID uuid.UUID) ([]Notification, error) {
	rows, err := s.Pool.Query(ctx, `SELECT id, subject, message, notification_type, created_at, status='delivered',
		coalesce(context_data->>'priority','medium') FROM notification_logs
		WHERE company_id=$1 AND created_at >= now() - interval '30 days' ORDER BY created_at DESC LIMIT 50`, companyID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Notification])
}

// NotifyCompany adds a notification for the company by ID.
func (s *Store) NotifyCompany(ctx context.Context, companyID uuid.UUID, subject, message, priority string) error {
	ctxData, _ := json.Marshal(map[string]string{"priority": priority})
	_, err := s.Pool.Exec(ctx, `INSERT INTO notification_logs (id, company_id, notification_type, recipient, subject, message, status, context_data)
		SELECT $1, id, 'system', contact_email, $3, $4, 'sent', $5 FROM revpay_companies WHERE id=$2`,
		uuid.New(), companyID, subject, message, ctxData)
	return err
}
