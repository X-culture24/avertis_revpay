package api

import (
	"errors"
	"net/http"
	"time"

	"github.com/X-culture24/avertis_revpay/backend/internal/model"
	"github.com/X-culture24/avertis_revpay/backend/internal/store"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// TIS daily reports (KRA TIS specification v2.0, sections 15 to 18).

// tisView adds the header every report carries: trade name, PIN, the kind of
// report and the TIS designation.
func (a *API) tisView(c model.Company, r store.TISReport) map[string]any {
	title := map[string]string{"X": "X DAILY REPORT", "Z": "Z DAILY REPORT"}[r.Kind]
	return map[string]any{"title": title, "trade_name": c.CompanyName, "tin": c.TIN,
		"tis_designation": "Revpay Connect " + a.Version, "report": r}
}

// GET /reports/x/: sales since the last Z report; closes nothing.
func (a *API) xReport(w http.ResponseWriter, r *http.Request) {
	c := companyFrom(r)
	x, err := a.Store.XReport(r.Context(), c.ID)
	if err != nil {
		a.serverError(w, r, err)
		return
	}
	ok(w, a.tisView(c, x))
}

// POST /reports/z/: closes the period since the last Z report.
func (a *API) issueZReport(w http.ResponseWriter, r *http.Request) {
	c := companyFrom(r)
	z, err := a.Store.IssueZReport(r.Context(), c.ID)
	if err != nil {
		a.serverError(w, r, err)
		return
	}
	created(w, a.tisView(c, z), "Z report issued")
}

// GET /reports/z/: issued Z reports, newest first.
func (a *API) zReports(w http.ResponseWriter, r *http.Request) {
	c := companyFrom(r)
	list, err := a.Store.ZReports(r.Context(), c.ID)
	if err != nil {
		a.serverError(w, r, err)
		return
	}
	out := make([]map[string]any, 0, len(list))
	for _, z := range list {
		out = append(out, a.tisView(c, z))
	}
	ok(w, out)
}

// GET /reports/z/{id}/
func (a *API) zReport(w http.ResponseWriter, r *http.Request) {
	c := companyFrom(r)
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		fail(w, 404, "Report not found", "not_found")
		return
	}
	z, err := a.Store.ZReport(r.Context(), c.ID, id)
	if errors.Is(err, pgx.ErrNoRows) {
		fail(w, 404, "Report not found", "not_found")
		return
	}
	if err != nil {
		a.serverError(w, r, err)
		return
	}
	ok(w, a.tisView(c, z))
}

// GET /reports/plu/?from=YYYY-MM-DD&to=YYYY-MM-DD (default: today)
func (a *API) pluReport(w http.ResponseWriter, r *http.Request) {
	c := companyFrom(r)
	q := r.URL.Query()
	from, err1 := parseDay(q.Get("from"), false)
	to, err2 := parseDay(q.Get("to"), true)
	if err1 != nil || err2 != nil {
		fail(w, 400, "from and to are dates: YYYY-MM-DD.", "invalid")
		return
	}
	if from == nil {
		t := dayStart(time.Now())
		from = &t
	}
	if to == nil {
		t := dayStart(time.Now()).AddDate(0, 0, 1)
		to = &t
	}
	if !to.After(*from) || to.Sub(*from) > 366*24*time.Hour {
		fail(w, 400, "Choose a period of up to a year, with from before to.", "invalid")
		return
	}
	lines, err := a.Store.PLU(r.Context(), c.ID, *from, *to)
	if err != nil {
		a.serverError(w, r, err)
		return
	}
	ok(w, map[string]any{"title": "PLU REPORT", "trade_name": c.CompanyName, "tin": c.TIN,
		"tis_designation": "Revpay Connect " + a.Version, "from": *from, "to": to.Add(-time.Second), "items": lines})
}
