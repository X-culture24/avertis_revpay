// Package worker runs background jobs in the server process (Celery's work
// in the Django app): sending queued invoices to KRA with backoff.
package worker

import (
	"context"
	"log/slog"
	"time"

	"github.com/X-culture24/avertis_revpay/backend/internal/service"
)

type Worker struct {
	Service  *service.Service
	Log      *slog.Logger
	Interval time.Duration // how often to look for due retries
	Batch    int
}

// Run processes the retry queue until ctx ends.
func (w *Worker) Run(ctx context.Context) {
	if w.Interval <= 0 {
		w.Interval = 15 * time.Second
	}
	if w.Batch <= 0 {
		w.Batch = 20
	}
	tick := time.NewTicker(w.Interval)
	defer tick.Stop()
	recoverTick := time.NewTicker(5 * time.Minute)
	defer recoverTick.Stop()
	w.recover(ctx)
	for {
		w.drain(ctx)
		select {
		case <-ctx.Done():
			return
		case <-recoverTick.C:
			w.recover(ctx)
		case <-tick.C:
		}
	}
}

func (w *Worker) recover(ctx context.Context) {
	if err := w.Service.Store.RecoverStaleRetries(ctx, 10*time.Minute); err != nil && ctx.Err() == nil {
		w.Log.Error("retry queue: recover", "err", err)
	}
}

// drain sends due invoices until none are left.
func (w *Worker) drain(ctx context.Context) {
	for ctx.Err() == nil {
		jobs, err := w.Service.Store.ClaimRetries(ctx, w.Batch)
		if err != nil {
			if ctx.Err() == nil {
				w.Log.Error("retry queue: claim", "err", err)
			}
			return
		}
		if len(jobs) == 0 {
			return
		}
		for _, job := range jobs {
			jctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
			if err := w.Service.ProcessRetry(jctx, job); err != nil {
				w.Log.Error("retry queue: send", "invoice", job.InvoiceID, "attempt", job.Attempts, "err", err)
			}
			cancel()
		}
	}
}
