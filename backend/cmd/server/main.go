// Command server runs the Revpay Connect API and its background worker.
package main

import (
	"context"
	"errors"
	"flag"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/X-culture24/avertis_revpay/backend/internal/api"
	"github.com/X-culture24/avertis_revpay/backend/internal/auth"
	"github.com/X-culture24/avertis_revpay/backend/internal/config"
	"github.com/X-culture24/avertis_revpay/backend/internal/db"
	"github.com/X-culture24/avertis_revpay/backend/internal/kra"
	"github.com/X-culture24/avertis_revpay/backend/internal/receipt"
	"github.com/X-culture24/avertis_revpay/backend/internal/secret"
	"github.com/X-culture24/avertis_revpay/backend/internal/service"
	"github.com/X-culture24/avertis_revpay/backend/internal/store"
	"github.com/X-culture24/avertis_revpay/backend/internal/worker"
)

var version = "2.0.0" // set at build time with -X main.version

func main() {
	migrateOnly := flag.Bool("migrate", false, "apply database migrations and exit")
	noWorker := flag.Bool("no-worker", false, "do not run the KRA retry worker in this process")
	flag.Parse()

	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	if err := run(log, *migrateOnly, !*noWorker); err != nil {
		log.Error("fatal", "err", err)
		os.Exit(1)
	}
}

func run(log *slog.Logger, migrateOnly, runWorker bool) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	pool, err := db.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()
	if err := db.Migrate(ctx, pool); err != nil {
		return err
	}
	if migrateOnly {
		log.Info("migrations applied")
		return nil
	}
	box, err := secret.New(cfg.EncryptionKey)
	if err != nil {
		return err
	}
	st := &store.Store{Pool: pool, Box: box}

	if cfg.KRAEnvironment != "production" {
		receipt.QRBase = receipt.SandboxQRBase
	}
	var client kra.Client
	if cfg.KRAUseMock {
		client = kra.NewMock(pool)
		log.Warn("KRA mock mode: invoices are not sent to KRA (set KRA_USE_MOCK=false to go live)")
	} else {
		client = kra.NewHTTP(pool, kra.Options{API: cfg.KRAAPI, BaseURL: cfg.KRABaseURL(), TokenURL: cfg.KRATokenURL,
			ConsumerKey: cfg.KRAConsumerKey, ConsumerSecret: cfg.KRAConsumerSecret, AppID: cfg.KRAAppID,
			Env: cfg.KRAEnvironment, Timeout: cfg.KRATimeout})
		log.Info("KRA eTIMS", "api", cfg.KRAAPI, "url", cfg.KRABaseURL())
	}
	svc := &service.Service{Store: st, KRA: client, Log: log, MaxOfflineHours: 24}
	if cfg.Debug {
		svc.MaxOfflineHours = 0 // as the Django app skipped the 24-hour rule in DEBUG
	}
	a := &api.API{Store: st, Service: svc, Log: log, Version: version, MockKRA: cfg.KRAUseMock, KRAEnv: cfg.KRAEnvironment, CORSOrigins: cfg.CORSOrigins,
		Tokens: &auth.Issuer{DB: pool, Key: []byte(cfg.SecretKey), AccessTTL: cfg.AccessTTL, RefreshTTL: cfg.RefreshTTL}}

	if runWorker {
		go (&worker.Worker{Service: svc, Log: log}).Run(ctx)
		go (&worker.Webhooks{Store: st, Log: log}).Run(ctx)
	}

	srv := &http.Server{Addr: cfg.Addr, Handler: a.Router(), ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout: 30 * time.Second, WriteTimeout: 90 * time.Second, IdleTimeout: 120 * time.Second}
	errc := make(chan error, 1)
	go func() {
		log.Info("listening", "addr", cfg.Addr, "version", version)
		errc <- srv.ListenAndServe()
	}()
	select {
	case err := <-errc:
		if !errors.Is(err, http.ErrServerClosed) {
			return err
		}
	case <-ctx.Done():
	}
	shutdown, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	return srv.Shutdown(shutdown)
}
