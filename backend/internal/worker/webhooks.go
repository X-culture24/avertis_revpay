package worker

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"strconv"
	"syscall"
	"time"

	"github.com/X-culture24/avertis_revpay/backend/internal/service"
	"github.com/X-culture24/avertis_revpay/backend/internal/store"
)

// WebhookAttempts is how many times a delivery is tried before giving up.
const WebhookAttempts = 8

// Sign is the Revpay-Signature header: t=<unix seconds>,v1=<hex HMAC-SHA256
// of "<t>.<body>" keyed with the webhook secret>.
func Sign(secret string, t time.Time, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	fmt.Fprintf(mac, "%d.", t.Unix())
	mac.Write(body)
	return fmt.Sprintf("t=%d,v1=%s", t.Unix(), hex.EncodeToString(mac.Sum(nil)))
}

// Webhooks delivers queued webhook events.
type Webhooks struct {
	Store        *store.Store
	Log          *slog.Logger
	Client       *http.Client
	Interval     time.Duration
	AllowPrivate bool // tests: deliver to localhost
}

// publicOnly refuses connections to private addresses, checked after DNS
// resolution so a public name pointing inside cannot be used.
func publicOnly(_, address string, _ syscall.RawConn) error {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return err
	}
	if ip := net.ParseIP(host); ip == nil || !service.PublicIP(ip) {
		return errors.New("webhook address is not public")
	}
	return nil
}

func (w *Webhooks) client() *http.Client {
	if w.Client != nil {
		return w.Client
	}
	d := &net.Dialer{Timeout: 5 * time.Second}
	if !w.AllowPrivate {
		d.Control = publicOnly
	}
	w.Client = &http.Client{
		Timeout:       10 * time.Second,
		Transport:     &http.Transport{DialContext: d.DialContext, TLSHandshakeTimeout: 5 * time.Second, Proxy: nil},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	return w.Client
}

// Run delivers until ctx ends.
func (w *Webhooks) Run(ctx context.Context) {
	if w.Interval <= 0 {
		w.Interval = 5 * time.Second
	}
	tick := time.NewTicker(w.Interval)
	defer tick.Stop()
	n := 0
	for {
		if n%60 == 0 {
			if err := w.Store.RecoverDeliveries(ctx, 2*time.Minute); err != nil && ctx.Err() == nil {
				w.Log.Error("webhooks: recover", "err", err)
			}
		}
		n++
		w.Drain(ctx)
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// Drain sends every due delivery.
func (w *Webhooks) Drain(ctx context.Context) {
	for ctx.Err() == nil {
		list, err := w.Store.ClaimDeliveries(ctx, 20)
		if err != nil {
			if ctx.Err() == nil {
				w.Log.Error("webhooks: claim", "err", err)
			}
			return
		}
		if len(list) == 0 {
			return
		}
		for _, d := range list {
			w.deliver(ctx, d)
		}
	}
}

func (w *Webhooks) deliver(ctx context.Context, d store.Delivery) {
	status, err := w.post(ctx, d)
	if err == nil {
		if ferr := w.Store.FinishDelivery(ctx, d.ID, true, &status, "", nil); ferr != nil {
			w.Log.Error("webhooks: save", "err", ferr)
		}
		return
	}
	var next *time.Time
	if d.Attempts < WebhookAttempts {
		t := time.Now().Add(service.Backoff(d.Attempts))
		next = &t
	}
	var sp *int
	if status > 0 {
		sp = &status
	}
	if ferr := w.Store.FinishDelivery(ctx, d.ID, false, sp, err.Error(), next); ferr != nil {
		w.Log.Error("webhooks: save", "err", ferr)
	}
}

func (w *Webhooks) post(ctx context.Context, d store.Delivery) (int, error) {
	if err := service.CheckWebhookURL(d.URL); err != nil && !w.AllowPrivate {
		return 0, err
	}
	now := time.Now()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, d.URL, bytes.NewReader(d.Payload))
	if err != nil {
		return 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "Revpay-Webhooks/1")
	req.Header.Set("Revpay-Event", d.Event)
	req.Header.Set("Revpay-Delivery", d.ID.String())
	req.Header.Set("Revpay-Attempt", strconv.Itoa(d.Attempts))
	req.Header.Set("Revpay-Signature", Sign(d.Secret, now, d.Payload))
	res, err := w.client().Do(req)
	if err != nil {
		return 0, err
	}
	defer res.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, 64<<10))
	if res.StatusCode < 200 || res.StatusCode > 299 {
		return res.StatusCode, fmt.Errorf("HTTP %d", res.StatusCode)
	}
	return res.StatusCode, nil
}
