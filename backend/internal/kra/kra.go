// Package kra talks to KRA eTIMS as an Online Sales Control Unit (OSCU),
// following KRA's "OSCU Requirements & Communication Protocols" v2.0:
// device initialisation, the code list (as a connection check), sales and
// credit notes (TrnsSalesSaveWrReq) and purchases (TrnsPurchaseSaveReq,
// used for reverse invoices).
//
// Two KRA interfaces are supported, with the same request bodies:
//   - classic: https://etims-api[-sbx].kra.go.ke/etims-api/<function>, with
//     the tin, bhfId and cmcKey headers (OSCU spec 1.2).
//   - gateway: https://sbx.kra.go.ke/etims-oscu/api/v1/<function>, which
//     also needs an OAuth access token (client credentials) and, when KRA
//     issued one, the apigee_app_id header (KRA's integrator sandbox).
//
// Mock mode answers locally in the same shape.
package kra

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base32"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/X-culture24/avertis_revpay/backend/internal/model"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

// InitResult is KRA's answer to device initialisation (DeviceVerificationRes).
type InitResult struct {
	CMCKey   string
	SdcID    string // SCU ID, printed on every receipt
	MrcNo    string
	DeviceID string
	Data     map[string]any
}

// SaleResult is KRA's answer to a sale, credit note or purchase.
type SaleResult struct {
	OK bool
	// Sales and credit notes (TrnsSalesSaveWrResData).
	CurRcptNo    int64 // receipt counter per receipt type
	TotRcptNo    int64 // counter of all receipts
	InternalData string
	Signature    string
	SDCDateTime  *time.Time
	ErrorCode    string
	ErrorMessage string
	Retryable    bool
}

type Client interface {
	InitDevice(ctx context.Context, companyID uuid.UUID, tin, bhfID, serial string) (InitResult, error)
	VerifyDevice(ctx context.Context, d model.Device) bool
	// Send reports a sale, credit note (refund) or reverse invoice (purchase).
	Send(ctx context.Context, inv model.Invoice, d model.Device, retry bool) SaleResult
	Mock() bool
}

// The functions, by interface.
const (
	fnInit     = "init"
	fnCodes    = "codes"
	fnSales    = "sales"
	fnPurchase = "purchase"
)

var paths = map[string]map[string]string{
	"classic": {fnInit: "/etims-api/selectInitOsdcInfo", fnCodes: "/etims-api/selectCodeList",
		fnSales: "/etims-api/saveTrnsSalesOsdc", fnPurchase: "/etims-api/insertTrnsPurchase"},
	"gateway": {fnInit: "/initialize", fnCodes: "/selectCodeList",
		fnSales: "/sendSalesTransaction", fnPurchase: "/sendPurchaseTransactionInfo"},
}

// Stamp is KRA's date-time format, yyyyMMddHHmmss, in Nairobi time.
func Stamp(t time.Time) string { return t.In(nairobi).Format("20060102150405") }

var nairobi = func() *time.Location {
	if l, err := time.LoadLocation("Africa/Nairobi"); err == nil {
		return l
	}
	return time.FixedZone("EAT", 3*3600)
}()

func parseStamp(s string) *time.Time {
	t, err := time.ParseInLocation("20060102150405", s, nairobi)
	if err != nil {
		return nil
	}
	return &t
}

// ---- result codes (OSCU spec 4.18) ----

var resultText = map[string]string{
	"001": "There is no search result.",
	"891": "The request URL could not be created.",
	"892": "The request headers could not be created.",
	"893": "The request body could not be created.",
	"894": "Could not communicate with KRA's server.",
	"895": "The request method is not allowed.",
	"896": "The request status is wrong.",
	"899": "A client error occurred.",
	"900": "There is no header information.",
	"901": "This is not a valid device: KRA does not know this PIN, branch and serial number.",
	"902": "This device is already installed: KRA initialises a device only once.",
	"903": "Only OSCU devices can be verified.",
	"910": "A request parameter is wrong.",
	"911": "The request has no body.",
	"912": "The request method is wrong.",
	"921": "Sales or sales invoice data that was already declared cannot be received.",
	"922": "Sales invoice data can only be received after the sales data.",
	"990": "The maximum number of views was exceeded.",
	"991": "There was an error during registration.",
	"992": "There was an error during modification.",
	"993": "There was an error during deletion.",
	"994": "This data was already sent (overlapped data).",
	"995": "There is no downloaded file.",
	"999": "There is an unknown error at KRA.",
}

// Retryable codes: communication problems and KRA's unknown error.
var retryableCodes = map[string]bool{"894": true, "896": true, "899": true, "999": true}

// Explain is KRA's message for a result code, with the code.
func Explain(code, msg string) string {
	text := resultText[code]
	switch {
	case text == "" && msg == "":
		return "KRA returned result code " + code
	case text == "":
		return fmt.Sprintf("%s (KRA code %s)", msg, code)
	case msg == "" || strings.EqualFold(strings.TrimRight(msg, "."), strings.TrimRight(text, ".")):
		return fmt.Sprintf("%s (KRA code %s)", text, code)
	}
	return fmt.Sprintf("%s KRA said: %s (code %s)", text, msg, code)
}

// ---- mock ----

type mock struct{ log *logger }

func NewMock(db *pgxpool.Pool) Client { return &mock{log: &logger{db: db, env: "mock"}} }

func (m *mock) Mock() bool { return true }

func hashUpper(n int, parts ...string) string {
	h := sha256.Sum256([]byte(strings.Join(parts, "|")))
	return base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(h[:])[:n]
}

func (m *mock) InitDevice(ctx context.Context, companyID uuid.UUID, tin, bhfID, serial string) (InitResult, error) {
	h := sha256.Sum256([]byte(tin + bhfID + serial))
	n := uint64(h[0])<<24 | uint64(h[1])<<16 | uint64(h[2])<<8 | uint64(h[3])
	res := InitResult{
		CMCKey: hex.EncodeToString(h[4:20]), SdcID: fmt.Sprintf("KRACU01%08d", n%100000000),
		MrcNo: fmt.Sprintf("WIS01%06d", n%1000000), DeviceID: fmt.Sprintf("99999%011d", n%100000000000),
	}
	info := map[string]any{"tin": tin, "bhfId": bhfID, "dvcId": res.DeviceID, "sdcId": res.SdcID, "mrcNo": res.MrcNo, "cmcKey": res.CMCKey}
	res.Data = info
	m.log.write(ctx, companyID, nil, paths["classic"][fnInit], "init", map[string]any{"tin": tin, "bhfId": bhfID, "dvcSrlNo": serial},
		map[string]any{"resultCd": "000", "resultMsg": "It is succeeded", "resultDt": Stamp(time.Now()), "data": map[string]any{"info": info}},
		200, 0, "", false)
	return res, nil
}

func (m *mock) VerifyDevice(ctx context.Context, d model.Device) bool { return d.HasCMCKey() }

func (m *mock) Send(ctx context.Context, inv model.Invoice, d model.Device, retry bool) SaleResult {
	now := time.Now()
	fn, body := fnSales, any(SalesPayload(inv, d))
	if inv.TransactionType == "purchase" {
		fn, body = fnPurchase, PurchasePayload(inv, d)
	}
	res := SaleResult{OK: true}
	var data any
	if fn == fnSales {
		res.CurRcptNo, res.TotRcptNo = inv.KRAInvcNo, inv.KRAInvcNo
		res.InternalData = hashUpper(26, "intrl", inv.TIN, inv.InvoiceNo)
		res.Signature = hashUpper(16, "sign", inv.TIN, inv.InvoiceNo)
		res.SDCDateTime = parseStamp(Stamp(now))
		data = map[string]any{"curRcptNo": res.CurRcptNo, "totRcptNo": res.TotRcptNo, "intrlData": res.InternalData,
			"rcptSign": res.Signature, "sdcDateTime": Stamp(now)}
	}
	m.log.write(ctx, inv.CompanyID, &d.ID, paths["classic"][fn], fn, body,
		map[string]any{"resultCd": "000", "resultMsg": "It is succeeded", "resultDt": Stamp(now), "data": data}, 200, 0, "", retry)
	return res
}

// ---- real eTIMS ----

// Options configure the HTTP client.
type Options struct {
	API            string // classic | gateway
	BaseURL        string
	TokenURL       string // gateway only
	ConsumerKey    string
	ConsumerSecret string
	AppID          string
	Env            string
	Timeout        time.Duration
}

type httpClient struct {
	opt  Options
	http *http.Client
	log  *logger

	mu      sync.Mutex
	token   string
	expires time.Time
}

func NewHTTP(db *pgxpool.Pool, opt Options) Client {
	if opt.API == "" {
		opt.API = "classic"
	}
	opt.BaseURL = strings.TrimRight(opt.BaseURL, "/")
	if opt.API == "classic" {
		opt.BaseURL = strings.TrimSuffix(opt.BaseURL, "/etims-api")
	}
	return &httpClient{opt: opt, http: &http.Client{Timeout: opt.Timeout}, log: &logger{db: db, env: opt.Env}}
}

func (c *httpClient) Mock() bool { return false }

type envelope struct {
	ResultCd  string          `json:"resultCd"`
	ResultMsg string          `json:"resultMsg"`
	ResultDt  string          `json:"resultDt"`
	Data      json.RawMessage `json:"data"`
}

// accessToken returns a cached OAuth token (gateway), fetching a new one
// when it is about to expire.
func (c *httpClient) accessToken(ctx context.Context, fresh bool) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !fresh && c.token != "" && time.Now().Before(c.expires) {
		return c.token, nil
	}
	u := c.opt.TokenURL
	if !strings.Contains(u, "grant_type=") {
		u += map[bool]string{true: "&", false: "?"}[strings.Contains(u, "?")] + "grant_type=client_credentials"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return "", err
	}
	req.SetBasicAuth(c.opt.ConsumerKey, c.opt.ConsumerSecret)
	resp, err := c.http.Do(req)
	if err != nil {
		return "", fmt.Errorf("KRA token request failed: %w", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("KRA token request failed: %d %s", resp.StatusCode, truncate(string(raw), 200))
	}
	var t struct {
		AccessToken string          `json:"access_token"`
		ExpiresIn   json.RawMessage `json:"expires_in"`
	}
	if err := json.Unmarshal(raw, &t); err != nil || t.AccessToken == "" {
		return "", errors.New("KRA token response has no access_token")
	}
	secs, _ := strconv.Atoi(strings.Trim(string(t.ExpiresIn), `"`))
	if secs <= 0 {
		secs = 3600
	}
	c.token, c.expires = t.AccessToken, time.Now().Add(time.Duration(secs)*time.Second-time.Minute)
	return c.token, nil
}

// post sends a request body to KRA function fn, logs the call and decodes
// the reply. d is nil before the device has a CMC key.
func (c *httpClient) post(ctx context.Context, companyID uuid.UUID, tin, bhfID string, d *model.Device, fn string, payload any, retry bool) (envelope, int, error) {
	body, _ := json.Marshal(payload)
	path := paths[c.opt.API][fn]
	var devID *uuid.UUID
	if d != nil {
		devID = &d.ID
	}
	do := func(fresh bool) (*http.Response, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.opt.BaseURL+path, bytes.NewReader(body))
		if err != nil {
			return nil, err
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json")
		req.Header.Set("tin", tin)
		req.Header.Set("bhfId", bhfID)
		if d != nil && d.HasCMCKey() {
			req.Header.Set("cmcKey", d.CMCKey)
		}
		if c.opt.API == "gateway" {
			tok, err := c.accessToken(ctx, fresh)
			if err != nil {
				return nil, err
			}
			req.Header.Set("Authorization", "Bearer "+tok)
			if c.opt.AppID != "" {
				req.Header.Set("apigee_app_id", c.opt.AppID)
			}
		}
		return c.http.Do(req)
	}
	start := time.Now()
	resp, err := do(false)
	if err == nil && resp.StatusCode == http.StatusUnauthorized && c.opt.API == "gateway" {
		resp.Body.Close()
		resp, err = do(true) // the token may have been revoked early
	}
	elapsed := time.Since(start)
	if err != nil {
		msg := "Could not reach KRA: " + err.Error()
		code := 0
		if errors.Is(err, context.DeadlineExceeded) || strings.Contains(err.Error(), "Client.Timeout") {
			msg, code = fmt.Sprintf("KRA did not answer within %s", c.http.Timeout), 408
		}
		c.log.write(ctx, companyID, devID, path, fn, json.RawMessage(body), nil, code, elapsed, msg, retry)
		return envelope{}, code, errors.New(msg)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	c.log.write(ctx, companyID, devID, path, fn, json.RawMessage(body), string(raw), resp.StatusCode, elapsed, "", retry)
	var env envelope
	jsonErr := json.Unmarshal(raw, &env)
	if resp.StatusCode != http.StatusOK {
		if jsonErr == nil && env.ResultCd != "" {
			return env, resp.StatusCode, nil // KRA's own error, with a result code
		}
		return envelope{}, resp.StatusCode, fmt.Errorf("KRA answered %d: %s", resp.StatusCode, truncate(string(raw), 300))
	}
	if jsonErr != nil {
		return envelope{}, resp.StatusCode, fmt.Errorf("KRA returned invalid JSON: %w", jsonErr)
	}
	return env, resp.StatusCode, nil
}

func str(m map[string]any, k string) string {
	if v, ok := m[k]; ok && v != nil {
		if f, ok := v.(float64); ok {
			return strconv.FormatFloat(f, 'f', -1, 64)
		}
		return fmt.Sprint(v)
	}
	return ""
}

func num(m map[string]any, k string) int64 {
	n, _ := strconv.ParseInt(str(m, k), 10, 64)
	return n
}

func (c *httpClient) InitDevice(ctx context.Context, companyID uuid.UUID, tin, bhfID, serial string) (InitResult, error) {
	env, _, err := c.post(ctx, companyID, tin, bhfID, nil, fnInit, map[string]any{"tin": tin, "bhfId": bhfID, "dvcSrlNo": serial}, false)
	if err != nil {
		return InitResult{}, err
	}
	if env.ResultCd != "000" {
		return InitResult{}, errors.New(Explain(env.ResultCd, env.ResultMsg))
	}
	// DeviceVerificationRes: data.info holds the taxpayer, branch and device.
	var data struct {
		Info map[string]any `json:"info"`
	}
	_ = json.Unmarshal(env.Data, &data)
	info := data.Info
	if info == nil {
		_ = json.Unmarshal(env.Data, &info) // tolerate a flat data object
	}
	res := InitResult{CMCKey: str(info, "cmcKey"), SdcID: str(info, "sdcId"), MrcNo: str(info, "mrcNo"), DeviceID: str(info, "dvcId"), Data: info}
	if res.CMCKey == "" {
		return res, errors.New("KRA's answer has no communication key (cmcKey)")
	}
	return res, nil
}

// VerifyDevice checks the device's link with KRA by asking for the code
// list changed in the last day: "no search result" counts as a good link.
func (c *httpClient) VerifyDevice(ctx context.Context, d model.Device) bool {
	if !d.HasCMCKey() {
		return false
	}
	env, _, err := c.post(ctx, d.CompanyID, d.TIN, d.BhfID, &d, fnCodes,
		map[string]any{"tin": d.TIN, "bhfId": d.BhfID, "lastReqDt": Stamp(time.Now().Add(-24 * time.Hour))}, false)
	return err == nil && (env.ResultCd == "000" || env.ResultCd == "001")
}

func (c *httpClient) Send(ctx context.Context, inv model.Invoice, d model.Device, retry bool) SaleResult {
	fn, payload := fnSales, SalesPayload(inv, d)
	if inv.TransactionType == "purchase" {
		fn, payload = fnPurchase, PurchasePayload(inv, d)
	}
	if c.opt.API == "gateway" {
		// The gateway takes the PIN and branch from the headers only.
		delete(payload, "tin")
		delete(payload, "bhfId")
	}
	env, status, err := c.post(ctx, inv.CompanyID, d.TIN, d.BhfID, &d, fn, payload, retry)
	if err != nil {
		return SaleResult{ErrorMessage: err.Error(), Retryable: status == 0 || status == 408 || status == 429 || status >= 500}
	}
	if env.ResultCd != "000" {
		return SaleResult{ErrorCode: env.ResultCd, ErrorMessage: Explain(env.ResultCd, env.ResultMsg),
			Retryable: retryableCodes[env.ResultCd] || status >= 500}
	}
	res := SaleResult{OK: true}
	if fn == fnSales {
		var data map[string]any
		_ = json.Unmarshal(env.Data, &data)
		res.CurRcptNo, res.TotRcptNo = num(data, "curRcptNo"), num(data, "totRcptNo")
		res.InternalData, res.Signature = str(data, "intrlData"), str(data, "rcptSign")
		res.SDCDateTime = parseStamp(str(data, "sdcDateTime"))
	}
	return res
}

// ---- call log (kra_api_logs) ----

type logger struct {
	db  *pgxpool.Pool
	env string
}

func (l *logger) write(ctx context.Context, companyID uuid.UUID, deviceID *uuid.UUID, endpoint, kind string, req, resp any,
	status int, elapsed time.Duration, errMsg string, retry bool) {
	if l == nil || l.db == nil {
		return
	}
	enc := func(v any) string {
		switch t := v.(type) {
		case nil:
			return ""
		case string:
			return t
		}
		b, _ := json.Marshal(v)
		return string(b)
	}
	severity := "info"
	if errMsg != "" || status >= 400 || status == 0 {
		severity = "error"
	}
	var company *uuid.UUID
	if companyID != uuid.Nil {
		company = &companyID
	}
	// Logging never fails the KRA call; use a fresh context so a cancelled
	// request still records what happened.
	lctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	_, _ = l.db.Exec(lctx, `INSERT INTO kra_api_logs (id, company_id, device_id, endpoint, request_type, request_payload,
		response_payload, status_code, response_time, error_message, is_retry, severity, environment)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13)`,
		uuid.New(), company, deviceID, endpoint, kind, maskCMC(enc(req)), maskCMC(enc(resp)), status, elapsed.Seconds(), errMsg, retry, severity, l.env)
}

// maskCMC keeps CMC keys out of the call log, including the one in an
// initialisation answer (data.info.cmcKey).
func maskCMC(s string) string {
	if !strings.Contains(s, "cmcKey") {
		return s
	}
	var m any
	if json.Unmarshal([]byte(s), &m) != nil {
		return s
	}
	var walk func(v any)
	walk = func(v any) {
		switch t := v.(type) {
		case map[string]any:
			for k, x := range t {
				if k == "cmcKey" {
					t[k] = "***"
				} else {
					walk(x)
				}
			}
		case []any:
			for _, x := range t {
				walk(x)
			}
		}
	}
	walk(m)
	b, _ := json.Marshal(m)
	return string(b)
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}
