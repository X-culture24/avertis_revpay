// Package api is the HTTP API the mobile app uses, under /api/mobile/.
// Every response is JSON: {"success": true, "data": …} or
// {"success": false, "error": "…", "code": "…", "fields": {…}}.
package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/X-culture24/avertis_revpay/backend/internal/auth"
	"github.com/X-culture24/avertis_revpay/backend/internal/model"
	"github.com/X-culture24/avertis_revpay/backend/internal/service"
	"github.com/X-culture24/avertis_revpay/backend/internal/store"
	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/go-chi/cors"
	"github.com/google/uuid"
)

type API struct {
	Store       *store.Store
	Service     *service.Service
	Tokens      *auth.Issuer
	Log         *slog.Logger
	CORSOrigins []string
	Version     string
	MockKRA     bool
	KRAEnv      string // "sandbox" or "production" (ignored when MockKRA)
}

// kraMode is what clients are told: mock, sandbox or production.
func (a *API) kraMode() string {
	switch {
	case a.MockKRA:
		return "mock"
	case a.KRAEnv == "production":
		return "production"
	}
	return "sandbox"
}

func (a *API) Router() http.Handler {
	productionKRA = a.kraMode() == "production"
	r := chi.NewRouter()
	r.Use(middleware.RealIP, middleware.RequestID, middleware.Recoverer, a.logRequests)
	r.Use(middleware.Timeout(60 * time.Second))
	r.Use(cors.Handler(cors.Options{
		AllowedOrigins: a.CORSOrigins,
		AllowedMethods: []string{"GET", "POST", "PUT", "PATCH", "DELETE", "OPTIONS"},
		AllowedHeaders: []string{"Authorization", "Content-Type", "Accept"},
		ExposedHeaders: []string{"Content-Disposition"},
		MaxAge:         600,
	}))
	r.Get("/health", a.health)
	r.Get("/health/", a.health)
	r.Get("/", func(w http.ResponseWriter, _ *http.Request) {
		ok(w, map[string]any{"message": "Revpay Connect Mobile API", "version": a.Version})
	})

	r.Route("/api/mobile", func(r chi.Router) {
		r.Get("/", a.apiRoot)
		r.Get("/health/", a.health)
		r.Post("/auth/login/", a.login)
		r.Post("/auth/refresh/", a.refresh)
		r.Post("/auth/register/", a.registerUser)
		r.Post("/auth/register-business/", a.registerBusiness)

		r.Group(func(r chi.Router) {
			r.Use(a.requireUser)
			r.Post("/auth/logout/", a.logout)
			r.Get("/auth/me/", a.me)

			r.Group(func(r chi.Router) {
				r.Use(a.requireCompany)
				r.Get("/dashboard/stats/", a.dashboard)
				r.Get("/company/profile/", a.profile)
				r.Patch("/company/profile/", a.updateProfile)
				r.Put("/company/profile/", a.updateProfile)

				r.Get("/devices/", a.devices)
				r.Post("/devices/", a.createDevice)
				r.Post("/devices/activate/", a.activateDevice)
				r.Get("/devices/{id}/", a.device)
				r.Patch("/devices/{id}/", a.updateDevice)
				r.Delete("/devices/{id}/", a.deleteDevice)
				r.Post("/devices/{id}/sync/", a.syncDevice)

				r.Get("/invoices/", a.invoices)
				r.Post("/invoices/", a.createInvoice)
				r.Post("/invoices/retry-all/", a.retryAll)
				r.Post("/invoices/export-excel/", a.exportExcel)
				r.Get("/invoices/{id}/", a.invoice)
				r.Post("/invoices/{id}/resync/", a.resync)
				r.Get("/invoices/{id}/receipt/", a.receipt)
				r.Get("/invoices/{id}/receipt/print/", a.receiptPrint)
				r.Get("/invoices/{id}/pdf/", a.invoicePDF)

				r.Get("/items/", a.items)
				r.Post("/items/", a.createItem)
				r.Post("/items/import/", a.importItems)
				r.Post("/invoices/import/", a.importInvoices)
				r.Get("/templates/{name}", a.template)

				r.Get("/api-keys/", a.listAPIKeys)
				r.Post("/api-keys/", a.createAPIKey)
				r.Delete("/api-keys/{id}/", a.revokeAPIKey)
				r.Get("/webhook/", a.getWebhook)
				r.Put("/webhook/", a.putWebhook)
				r.Delete("/webhook/", a.deleteWebhook)
				r.Post("/webhook/test/", a.testWebhook)

				r.Get("/reports/", a.reports)
				r.Post("/reports/generate/", a.generateReport)
				r.Get("/reports/summary/", a.reportSummary)
				r.Get("/reports/x/", a.xReport)
				r.Get("/reports/z/", a.zReports)
				r.Post("/reports/z/", a.issueZReport)
				r.Get("/reports/z/{id}/", a.zReport)
				r.Get("/reports/plu/", a.pluReport)

				r.Post("/vscu/sync/", a.vscuSync)
				r.Get("/vscu/status/", a.vscuStatus)

				r.Get("/notifications/list/", a.notifications)
				r.Post("/notifications/mark-all-read/", a.markAllRead)
				r.Delete("/notifications/clear-all/", a.clearNotifications)
				r.Get("/notifications/settings/", a.notificationSettings)
				r.Post("/notifications/settings/", a.saveNotificationSettings)
				r.Post("/notifications/{id}/read/", a.markRead)
				r.Delete("/notifications/{id}/delete/", a.deleteNotification)
			})
		})
	})
	a.v1(r)
	r.NotFound(func(w http.ResponseWriter, _ *http.Request) { fail(w, 404, "Not found", "not_found") })
	r.MethodNotAllowed(func(w http.ResponseWriter, _ *http.Request) { fail(w, 405, "Method not allowed", "method_not_allowed") })
	return r
}

func (a *API) health(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	if err := a.Store.Pool.Ping(ctx); err != nil {
		writeJSON(w, 503, map[string]any{"status": "unhealthy", "database": "unreachable"})
		return
	}
	writeJSON(w, 200, map[string]any{"status": "healthy", "version": a.Version, "kra_mode": a.kraMode(),
		"timestamp": time.Now().UTC()})
}

func (a *API) apiRoot(w http.ResponseWriter, _ *http.Request) {
	ok(w, map[string]any{"message": "Revpay Connect Mobile API", "version": a.Version, "timestamp": time.Now().UTC()})
}

// ---- request context ----

type ctxKey int

const (
	userKey ctxKey = iota
	companyKey
)

func userFrom(r *http.Request) store.User       { return r.Context().Value(userKey).(store.User) }
func companyFrom(r *http.Request) model.Company { return r.Context().Value(companyKey).(model.Company) }

func (a *API) requireUser(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := r.Header.Get("Authorization")
		token, found := strings.CutPrefix(h, "Bearer ")
		if !found || token == "" {
			fail(w, 401, "Authentication credentials were not provided.", "not_authenticated")
			return
		}
		id, err := a.Tokens.AccessUser(token)
		if err != nil {
			fail(w, 401, "Your session has expired. Please sign in again.", "token_not_valid")
			return
		}
		u, err := a.Store.UserByID(r.Context(), id)
		if err != nil || !u.IsActive {
			fail(w, 401, "This account is not active.", "token_not_valid")
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), userKey, u)))
	})
}

func (a *API) requireCompany(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := a.Store.CompanyForUser(r.Context(), userFrom(r).Email)
		if errors.Is(err, store.ErrNotFound) {
			fail(w, 404, "No business is registered for this account.", "company_not_found")
			return
		}
		if err != nil {
			a.serverError(w, r, err)
			return
		}
		if c.Status == "suspended" || c.Status == "inactive" {
			fail(w, 403, "This business account is "+c.Status+". Contact support.", "company_"+c.Status)
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), companyKey, c)))
	})
}

func (a *API) requireStaff(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !userFrom(r).IsStaff {
			fail(w, 403, "Only Revpay staff can do this.", "forbidden")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (a *API) logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ww := middleware.NewWrapResponseWriter(w, r.ProtoMajor)
		start := time.Now()
		next.ServeHTTP(ww, r)
		a.Log.Info("request", "method", r.Method, "path", r.URL.Path, "status", ww.Status(),
			"ms", time.Since(start).Milliseconds(), "id", middleware.GetReqID(r.Context()))
	})
}

// ---- responses ----

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func ok(w http.ResponseWriter, data any) {
	writeJSON(w, 200, map[string]any{"success": true, "data": data})
}

func created(w http.ResponseWriter, data any, message string) {
	writeJSON(w, 201, map[string]any{"success": true, "data": data, "message": message})
}

func okMsg(w http.ResponseWriter, data any, message string) {
	writeJSON(w, 200, map[string]any{"success": true, "data": data, "message": message})
}

func fail(w http.ResponseWriter, status int, msg, code string) {
	writeJSON(w, status, map[string]any{"success": false, "error": msg, "code": code})
}

// problem writes a service.Problem, a not-found, or a 500.
func (a *API) problem(w http.ResponseWriter, r *http.Request, err error) {
	var p *service.Problem
	switch {
	case errors.As(err, &p):
		body := map[string]any{"success": false, "error": p.Message, "code": p.Code}
		if p.Code == "" {
			body["code"] = "invalid"
		}
		if len(p.Fields) > 0 {
			body["fields"] = p.Fields
		}
		writeJSON(w, p.Status, body)
	case errors.Is(err, store.ErrNotFound):
		fail(w, 404, "Not found", "not_found")
	default:
		a.serverError(w, r, err)
	}
}

func (a *API) serverError(w http.ResponseWriter, r *http.Request, err error) {
	a.Log.Error("request failed", "path", r.URL.Path, "err", err, "id", middleware.GetReqID(r.Context()))
	fail(w, 500, "Something went wrong on our side. Please try again.", "server_error")
}

// decode reads a JSON body (at most 1 MiB) into v.
func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	dec := jsonDecoder(r.Body)
	if err := dec.Decode(v); err != nil {
		fail(w, 400, "The request body is not valid JSON.", "invalid_json")
		return false
	}
	return true
}

func pathID(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		fail(w, 404, "Not found", "not_found")
		return id, false
	}
	return id, true
}

func jsonDecoder(r io.Reader) *json.Decoder { return json.NewDecoder(r) }
