// Package kra talks to KRA eTIMS (OSCU/VSCU): device initialisation, the
// connection check and sales submission, as kra_oscu/services/kra_client.py
// did. Mock mode (the default) answers locally, as KRAMockService did.
package kra

import (
	"bytes"
	"context"
	"crypto/md5"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"strings"
	"time"

	"github.com/X-culture24/avertis_revpay/backend/internal/model"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

// InitResult is a device initialisation answer.
type InitResult struct {
	CMCKey string
	Data   map[string]any
}

// SaleResult is KRA's answer to a sales submission.
type SaleResult struct {
	OK           bool
	ReceiptNo    string
	InternalData string
	Signature    string
	QRCode       string
	ErrorCode    string
	ErrorMessage string
	Retryable    bool
}

type Client interface {
	InitDevice(ctx context.Context, companyID uuid.UUID, tin, bhfID, serial, name string) (InitResult, error)
	VerifyDevice(ctx context.Context, d model.Device) bool
	SendSale(ctx context.Context, inv model.Invoice, d model.Device, retry bool) SaleResult
	Mock() bool
}

const (
	pathInit  = "/etims-api/selectInitOsdcInfo"
	pathSales = "/etims-api/saveTrnsSalesOsdc"
)

func stamp(t time.Time) string { return t.Format("20060102150405") }

// ---- mock ----

type mock struct{ log *logger }

func NewMock(db *pgxpool.Pool) Client { return &mock{log: &logger{db: db, env: "mock"}} }

func (m *mock) Mock() bool { return true }

func (m *mock) InitDevice(ctx context.Context, companyID uuid.UUID, tin, bhfID, serial, name string) (InitResult, error) {
	now := time.Now()
	tail := serial
	if len(tail) > 6 {
		tail = tail[len(tail)-6:]
	}
	tin6 := tin
	if len(tin6) > 6 {
		tin6 = tin6[len(tin6)-6:]
	}
	sum := md5.Sum([]byte(tin + serial))
	data := map[string]any{
		"tin": tin, "bhfId": bhfID, "dvcSrlNo": serial,
		"sdcId": "SDC" + tin6 + bhfID, "mrcNo": "MRC" + now.Format("20060102"),
		"dvcId":    "DVC" + tin6 + now.Format("150405"),
		"intrlKey": "INTRL" + strings.ToUpper(hex.EncodeToString(sum[:])[:16]),
		"rcptSign": "v0.1", "resultDt": stamp(now),
		"cmcKey": "CMC" + tin + tail + stamp(now),
	}
	m.log.write(ctx, companyID, nil, pathInit, "init", map[string]any{"tin": tin, "bhfId": bhfID, "dvcSrlNo": serial, "dvcNm": name},
		map[string]any{"resultCd": "000", "data": data}, 200, 0, "", false)
	return InitResult{CMCKey: data["cmcKey"].(string), Data: data}, nil
}

func (m *mock) VerifyDevice(ctx context.Context, d model.Device) bool { return d.HasCMCKey() }

func (m *mock) SendSale(ctx context.Context, inv model.Invoice, d model.Device, retry bool) SaleResult {
	now := time.Now()
	digits := strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, inv.TIN)
	last4 := "0000"
	if len(digits) >= 4 {
		last4 = digits[len(digits)-4:]
	} else if digits != "" {
		last4 = fmt.Sprintf("%04s", digits)
	}
	receipt := fmt.Sprintf("%s%s%d", now.Format("20060102"), last4, 1000+rand.IntN(9000))
	h := sha256.Sum256([]byte(inv.TIN + inv.InvoiceNo + now.Format(time.RFC3339Nano)))
	internal := hex.EncodeToString(h[:])
	s := sha512.Sum512([]byte(receipt + internal))
	res := SaleResult{OK: true, ReceiptNo: receipt, InternalData: internal, Signature: hex.EncodeToString(s[:]),
		QRCode: fmt.Sprintf("KRA|%s|%s|%s|%s", inv.TIN, receipt, inv.TotalAmount.StringFixed(2), stamp(now))}
	m.log.write(ctx, inv.CompanyID, &d.ID, pathSales, "sales", map[string]any{"tin": inv.TIN, "invcNo": inv.InvoiceNo, "totAmt": inv.TotalAmount},
		map[string]any{"resultCd": "000", "data": map[string]any{"rcptNo": receipt}}, 200, 0, "", retry)
	return res
}

// ---- real eTIMS ----

type httpClient struct {
	base   string
	apiKey string
	http   *http.Client
	log    *logger
}

func NewHTTP(db *pgxpool.Pool, baseURL, apiKey, env string, timeout time.Duration) Client {
	return &httpClient{base: strings.TrimRight(baseURL, "/"), apiKey: apiKey,
		http: &http.Client{Timeout: timeout}, log: &logger{db: db, env: env}}
}

func (c *httpClient) Mock() bool { return false }

type envelope struct {
	ResultCd  string         `json:"resultCd"`
	ResultMsg string         `json:"resultMsg"`
	Data      map[string]any `json:"data"`
}

// post sends payload, logs the call and decodes the reply.
func (c *httpClient) post(ctx context.Context, companyID uuid.UUID, d *model.Device, path, kind string, payload any, retry bool) (envelope, error) {
	body, _ := json.Marshal(payload)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base+path, bytes.NewReader(body))
	if err != nil {
		return envelope{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Date", time.Now().Format("2006-01-02T15:04:05"))
	if c.apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+c.apiKey)
	}
	var devID *uuid.UUID
	if d != nil {
		devID = &d.ID
		req.Header.Set("Device-Serial-Number", d.SerialNumber)
		if d.HasCMCKey() {
			req.Header.Set("CMC-Key", d.CMCKey)
			req.Header.Set("Signature", Sign(body, d.CMCKey))
		}
	}
	start := time.Now()
	resp, err := c.http.Do(req)
	elapsed := time.Since(start)
	if err != nil {
		msg := "KRA API connection error: " + err.Error()
		code := 0
		if errors.Is(err, context.DeadlineExceeded) || strings.Contains(err.Error(), "Client.Timeout") {
			msg, code = fmt.Sprintf("KRA API timeout after %s", c.http.Timeout), 408
		}
		c.log.write(ctx, companyID, devID, path, kind, json.RawMessage(body), nil, code, elapsed, msg, retry)
		return envelope{}, errors.New(msg)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	c.log.write(ctx, companyID, devID, path, kind, json.RawMessage(body), string(raw), resp.StatusCode, elapsed, "", retry)
	if resp.StatusCode != http.StatusOK {
		return envelope{}, fmt.Errorf("KRA API error: %d - %s", resp.StatusCode, truncate(string(raw), 300))
	}
	var env envelope
	if err := json.Unmarshal(raw, &env); err != nil {
		return envelope{}, fmt.Errorf("KRA API returned invalid JSON: %w", err)
	}
	return env, nil
}

// Sign is the request signature: SHA-256 of the JSON body followed by the
// device's CMC key, hex encoded.
func Sign(body []byte, cmcKey string) string {
	h := sha256.Sum256(append(append([]byte{}, body...), cmcKey...))
	return hex.EncodeToString(h[:])
}

func (c *httpClient) InitDevice(ctx context.Context, companyID uuid.UUID, tin, bhfID, serial, name string) (InitResult, error) {
	env, err := c.post(ctx, companyID, nil, pathInit, "init", map[string]any{
		"tin": tin, "bhfId": bhfID, "dvcSrlNo": serial, "dvcNm": name,
		"osdc": map[string]string{"osdc": "OSDC001", "osdcNm": "Revpay Connect"},
	}, false)
	if err != nil {
		return InitResult{}, err
	}
	if env.ResultCd != "000" {
		return InitResult{}, fmt.Errorf("KRA initialization failed: %s", env.ResultMsg)
	}
	key, _ := env.Data["cmcKey"].(string)
	if key == "" {
		return InitResult{}, errors.New("CMC key not found in KRA response")
	}
	return InitResult{CMCKey: key, Data: env.Data}, nil
}

func (c *httpClient) VerifyDevice(ctx context.Context, d model.Device) bool {
	if !d.HasCMCKey() {
		return false
	}
	env, err := c.post(ctx, d.CompanyID, &d, pathInit, "status_check", map[string]any{
		"tin": d.TIN, "bhfId": d.BhfID, "dvcSrlNo": d.SerialNumber, "dvcNm": d.DeviceName, "cmcKey": d.CMCKey,
	}, false)
	return err == nil && env.ResultCd == "000"
}

// Retryable KRA result codes: network, timeout, server errors.
var retryableCodes = map[string]bool{"001": true, "002": true, "003": true}

func (c *httpClient) SendSale(ctx context.Context, inv model.Invoice, d model.Device, retry bool) SaleResult {
	env, err := c.post(ctx, inv.CompanyID, &d, pathSales, "sales", SalesPayload(inv, d), retry)
	if err != nil {
		return SaleResult{ErrorMessage: err.Error(), Retryable: true}
	}
	if env.ResultCd != "000" {
		return SaleResult{ErrorCode: env.ResultCd, ErrorMessage: env.ResultMsg, Retryable: retryableCodes[env.ResultCd]}
	}
	str := func(k string) string {
		if v, ok := env.Data[k]; ok && v != nil {
			return fmt.Sprint(v)
		}
		return ""
	}
	return SaleResult{OK: true, ReceiptNo: str("rcptNo"), InternalData: str("intrlData"), Signature: str("rcptSign"), QRCode: str("qrCode")}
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
		uuid.New(), company, deviceID, endpoint, kind, maskCMC(enc(req)), enc(resp), status, elapsed.Seconds(), errMsg, retry, severity, l.env)
}

// maskCMC keeps CMC keys out of the call log.
func maskCMC(s string) string {
	var m map[string]any
	if json.Unmarshal([]byte(s), &m) != nil {
		return s
	}
	if _, ok := m["cmcKey"]; ok {
		m["cmcKey"] = "***"
		b, _ := json.Marshal(m)
		return string(b)
	}
	return s
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}
