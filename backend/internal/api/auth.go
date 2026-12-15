package api

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/X-culture24/avertis_revpay/backend/internal/auth"
	"github.com/X-culture24/avertis_revpay/backend/internal/model"
	"github.com/X-culture24/avertis_revpay/backend/internal/service"
	"github.com/X-culture24/avertis_revpay/backend/internal/store"
	"github.com/jackc/pgx/v5"
)

var dummyHash = sync.OnceValue(func() string { h, _ := auth.HashPassword("not-a-real-password"); return h })

// POST /auth/login/ {email, password} (username accepted in place of email).
func (a *API) login(w http.ResponseWriter, r *http.Request) {
	var in struct{ Email, Username, Password string }
	if !decode(w, r, &in) {
		return
	}
	login := strings.TrimSpace(in.Email)
	if login == "" {
		login = strings.TrimSpace(in.Username)
	}
	if login == "" || in.Password == "" {
		fail(w, 400, "Enter your email and password.", "invalid")
		return
	}
	u, err := a.Store.UserByLogin(r.Context(), login)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		a.serverError(w, r, err)
		return
	}
	valid, upgrade := false, false
	if err == nil {
		valid, upgrade = auth.CheckPassword(u.Password, in.Password)
	} else {
		auth.CheckPassword(dummyHash(), in.Password) // same work as a real check, so timing does not reveal accounts
	}
	if !valid || !u.IsActive {
		fail(w, 401, "Incorrect email or password.", "invalid_credentials")
		return
	}
	if upgrade {
		if h, err := auth.HashPassword(in.Password); err == nil {
			_ = a.Store.SetPassword(r.Context(), u.ID, h)
		}
	}
	a.Store.TouchLogin(r.Context(), u.ID)
	a.session(w, r, u, 200, "Signed in")
}

// session answers with tokens and the user (and their company).
func (a *API) session(w http.ResponseWriter, r *http.Request, u store.User, status int, message string) {
	tokens, err := a.Tokens.Issue(r.Context(), u.ID)
	if err != nil {
		a.serverError(w, r, err)
		return
	}
	var cp *model.Company
	if c, err := a.Store.CompanyForUser(r.Context(), u.Email); err == nil {
		cp = &c
	}
	writeJSON(w, status, map[string]any{"success": true, "message": message,
		"data": map[string]any{"tokens": tokens, "user": userView(u, cp)}})
}

// POST /auth/refresh/ {refresh}
func (a *API) refresh(w http.ResponseWriter, r *http.Request) {
	var in struct{ Refresh string }
	if !decode(w, r, &in) {
		return
	}
	tokens, err := a.Tokens.Rotate(r.Context(), in.Refresh)
	if errors.Is(err, auth.ErrInvalidToken) {
		fail(w, 401, "Your session has expired. Please sign in again.", "token_not_valid")
		return
	}
	if err != nil {
		a.serverError(w, r, err)
		return
	}
	ok(w, map[string]any{"tokens": tokens})
}

// POST /auth/logout/ {refresh}
func (a *API) logout(w http.ResponseWriter, r *http.Request) {
	var in struct{ Refresh string }
	if !decode(w, r, &in) {
		return
	}
	if err := a.Tokens.Revoke(r.Context(), userFrom(r).ID, in.Refresh); err != nil && !errors.Is(err, auth.ErrInvalidToken) {
		a.serverError(w, r, err)
		return
	}
	okMsg(w, nil, "Signed out")
}

// GET /auth/me/
func (a *API) me(w http.ResponseWriter, r *http.Request) {
	u := userFrom(r)
	var cp *model.Company
	if c, err := a.Store.CompanyForUser(r.Context(), u.Email); err == nil {
		cp = &c
	}
	ok(w, map[string]any{"user": userView(u, cp)})
}

// registration is the common sign-up: an account, its business and a first
// device, which is then registered with KRA.
type registration struct {
	FullName        string `json:"full_name"`
	Email           string `json:"email"`
	Password        string `json:"password"`
	CompanyName     string `json:"company_name"`
	TIN             string `json:"tin"`
	ContactPhone    string `json:"contact_phone"`
	BusinessAddress string `json:"business_address"`
	BusinessType    string `json:"business_type"`
	DeviceSerial    string `json:"device_serial_number"`
	DeviceType      string `json:"device_type"`
}

func (in *registration) validate() map[string]string {
	in.FullName = strings.Join(strings.Fields(in.FullName), " ")
	in.Email = strings.ToLower(strings.TrimSpace(in.Email))
	in.CompanyName = strings.TrimSpace(in.CompanyName)
	in.TIN = service.NormalizeTIN(in.TIN)
	in.ContactPhone = strings.TrimSpace(in.ContactPhone)
	in.BusinessAddress = strings.TrimSpace(in.BusinessAddress)
	in.BusinessType = strings.TrimSpace(in.BusinessType)
	in.DeviceSerial = strings.TrimSpace(in.DeviceSerial)
	f := map[string]string{}
	req := func(key, val string, max int) {
		if val == "" {
			f[key] = "Required"
		} else if utf8.RuneCountInString(val) > max {
			f[key] = "Too long"
		}
	}
	req("full_name", in.FullName, 100)
	req("email", in.Email, 254)
	req("company_name", in.CompanyName, 200)
	req("tin", in.TIN, 11)
	req("contact_phone", in.ContactPhone, 20)
	req("business_address", in.BusinessAddress, 500)
	if _, bad := f["email"]; !bad && !service.ValidEmail(in.Email) {
		f["email"] = "Enter a valid email address"
	}
	if _, bad := f["tin"]; !bad && !service.ValidTIN(in.TIN) {
		f["tin"] = "KRA PIN must be 11 letters or digits, e.g. P051234567X"
	}
	if len(in.Password) < 8 {
		f["password"] = "Use at least 8 characters"
	} else if len(in.Password) > 128 {
		f["password"] = "At most 128 characters"
	}
	if in.DeviceSerial != "" && !service.ValidSerial(in.DeviceSerial) {
		f["device_serial_number"] = "Letters, digits, '.', '_' and '-' only (3–50 characters)"
	}
	if t := strings.ToLower(in.DeviceType); t != "" && t != "oscu" && t != "vscu" {
		f["device_type"] = "Must be oscu or vscu"
	}
	if len(in.BusinessType) > 100 {
		f["business_type"] = "Too long"
	}
	return f
}

// POST /auth/register-business/
func (a *API) registerBusiness(w http.ResponseWriter, r *http.Request) {
	var in registration
	if !decode(w, r, &in) {
		return
	}
	a.register(w, r, in)
}

// POST /auth/register/ — the older field names (contact_person,
// contact_email) are accepted too.
func (a *API) registerUser(w http.ResponseWriter, r *http.Request) {
	var in struct {
		registration
		ContactPerson string `json:"contact_person"`
		ContactEmail  string `json:"contact_email"`
	}
	if !decode(w, r, &in) {
		return
	}
	if in.FullName == "" {
		in.FullName = in.ContactPerson
	}
	if in.Email == "" {
		in.Email = in.ContactEmail
	}
	a.register(w, r, in.registration)
}

func (a *API) register(w http.ResponseWriter, r *http.Request, in registration) {
	if f := in.validate(); len(f) > 0 {
		a.problem(w, r, &service.Problem{Status: 400, Message: "Please correct the highlighted fields.", Fields: f})
		return
	}
	hash, err := auth.HashPassword(in.Password)
	if err != nil {
		a.serverError(w, r, err)
		return
	}
	first, last, _ := strings.Cut(in.FullName, " ")
	var u store.User
	var c model.Company
	ctx := r.Context()
	err = a.Store.InTx(ctx, func(tx pgx.Tx) error {
		if taken, err := a.Store.EmailTaken(ctx, tx, in.Email); err != nil {
			return err
		} else if taken {
			return &service.Problem{Status: 400, Message: "An account with this email already exists.", Fields: map[string]string{"email": "Already registered"}}
		}
		if taken, err := a.Store.TINTaken(ctx, tx, in.TIN); err != nil {
			return err
		} else if taken {
			return &service.Problem{Status: 400, Message: "A business with this KRA PIN is already registered.", Fields: map[string]string{"tin": "Already registered"}}
		}
		var err error
		if u, err = a.Store.CreateUser(ctx, tx, in.Email, hash, first, last); err != nil {
			return err
		}
		c, err = a.Store.CreateCompany(ctx, tx, model.Company{CompanyName: in.CompanyName, TIN: in.TIN,
			ContactPerson: in.FullName, ContactEmail: in.Email, ContactPhone: in.ContactPhone,
			BusinessAddress: in.BusinessAddress, BusinessType: in.BusinessType, Status: "pending", IsSandbox: a.kraMode() != "production"})
		return err
	})
	if err != nil {
		a.problem(w, r, err)
		return
	}
	// The account exists now; a device that KRA rejects can be activated
	// later from the app, so a KRA failure does not fail the sign-up.
	d, derr := a.Service.RegisterDevice(context.WithoutCancel(ctx), c, service.NewDevice{
		SerialNumber: in.DeviceSerial, DeviceType: in.DeviceType, DeviceName: c.CompanyName + " - POS"})
	var p *service.Problem
	if derr != nil && !errors.As(derr, &p) {
		a.Log.Error("registration: device", "company", c.ID, "err", derr)
	}
	if c2, err := a.Store.CompanyForUser(ctx, u.Email); err == nil {
		c = c2
	}
	tokens, err := a.Tokens.Issue(ctx, u.ID)
	if err != nil {
		a.serverError(w, r, err)
		return
	}
	data := map[string]any{"tokens": tokens, "user": userView(u, &c)}
	msg := "Registration complete. Your business is ready to issue KRA invoices."
	if derr == nil {
		data["device"] = deviceView(d)
	} else {
		if d.SerialNumber != "" {
			data["device"] = deviceView(d)
		}
		data["device_error"] = derr.Error()
		msg = "Your account is ready, but the device could not be registered with KRA yet. Activate it from Settings › Devices."
	}
	writeJSON(w, 201, map[string]any{"success": true, "message": msg, "data": data})
}
