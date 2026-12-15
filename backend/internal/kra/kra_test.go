package kra

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/X-culture24/avertis_revpay/backend/internal/model"
	"github.com/google/uuid"
	"github.com/shopspring/decimal"
)

func dec(s string) decimal.Decimal { return decimal.RequireFromString(s) }

func sampleInvoice() model.Invoice {
	return model.Invoice{
		InvoiceNo: "REV-1-20261215-000005", KRAInvcNo: 5, TIN: "P051234567X", CustomerName: "Chebet Cafe",
		PaymentType: "CARD", ReceiptType: "normal", TransactionType: "sale", Currency: "KES",
		TransactionDate: time.Date(2026, 12, 15, 9, 30, 0, 0, nairobi),
		TotalAmount:     dec("1183.20"), TaxAmount: dec("163.20"),
		Items: []model.InvoiceItem{
			{ItemCode: "MLK500", ItemName: "Milk 500ml", Quantity: dec("12"), UnitPrice: dec("55"), TotalPrice: dec("660"),
				TaxType: "B", TaxRate: dec("16"), TaxAmount: dec("105.60"), UnitOfMeasure: "PCS"},
			{ItemCode: "BRD400", ItemName: "Bread 400g", Quantity: dec("6"), UnitPrice: dec("60"), TotalPrice: dec("360"),
				TaxType: "B", TaxRate: dec("16"), TaxAmount: dec("57.60"), UnitOfMeasure: "PCS"},
		},
	}
}

var device = model.Device{ID: uuid.New(), TIN: "P051234567X", BhfID: "00", SerialNumber: "dvcv1130", CMCKey: "f0b9831bd2334874", SdcID: "KRACU0100000001"}

func TestSalesPayloadFollowsSpec(t *testing.T) {
	p := SalesPayload(sampleInvoice(), device)
	want := map[string]any{"tin": "P051234567X", "bhfId": "00", "trdInvcNo": "REV-1-20261215-000005", "invcNo": int64(5),
		"orgInvcNo": 0, "salesTyCd": "N", "rcptTyCd": "S", "pmtTyCd": "05", "salesSttsCd": "02",
		"cfmDt": "20261215093000", "salesDt": "20261215", "totItemCnt": 2, "taxblAmtB": 1020.0, "taxRtB": 16.0,
		"taxAmtB": 163.2, "taxRtE": 8.0, "taxRtA": 0.0, "totTaxblAmt": 1020.0, "totTaxAmt": 163.2, "totAmt": 1183.2, "prchrAcptcYn": "N"}
	for k, v := range want {
		if p[k] != v {
			t.Errorf("%s = %#v, want %#v", k, p[k], v)
		}
	}
	if _, wrapped := p["trnsSalesSaveWrReq"]; wrapped {
		t.Error("the body must be flat, as in the specification")
	}
	items := p["itemList"].([]map[string]any)
	it := items[0]
	if it["itemSeq"] != 1 || it["qtyUnitCd"] != "U" || it["pkgUnitCd"] != "NT" || it["taxTyCd"] != "B" ||
		it["taxblAmt"] != 660.0 || it["taxAmt"] != 105.6 || it["totAmt"] != 765.6 || it["splyAmt"] != 660.0 {
		t.Errorf("item %v", it)
	}
	if code := it["itemCd"].(string); !kraItemCode.MatchString(code) || !strings.HasPrefix(code, "KE2NTU") {
		t.Errorf("item code %q is not in KRA's format", code)
	}
	r := p["receipt"].(map[string]any)
	if r["rcptPbctDt"] != "20261215093000" || r["prchrAcptcYn"] != "N" {
		t.Errorf("receipt %v", r)
	}

	cn := sampleInvoice()
	cn.TransactionType, cn.KRAInvcNo, cn.OriginalKRAInvcNo, cn.RefundReason = "refund", 6, 5, "06"
	p = SalesPayload(cn, device)
	if p["rcptTyCd"] != "R" || p["orgInvcNo"] != int64(5) || p["rfdRsnCd"] != "06" || p["rfdDt"] != "20261215093000" {
		t.Errorf("credit note %v %v %v %v", p["rcptTyCd"], p["orgInvcNo"], p["rfdRsnCd"], p["rfdDt"])
	}
}

func TestPaymentCodes(t *testing.T) {
	for pay, code := range map[string]string{"CASH": "01", "CREDIT": "02", "CASH_CREDIT": "03", "BANK": "04", "CARD": "05", "MOBILE": "06", "OTHER": "07"} {
		if got := payCode(pay); got != code {
			t.Errorf("%s: %s, want %s", pay, got, code)
		}
	}
}

// fakeKRA answers like KRA's server and records what it received.
type fakeKRA struct {
	t        *testing.T
	gateway  bool
	tokens   atomic.Int32
	headers  http.Header
	body     map[string]any
	path     string
	result   string
	saleData string
}

func (f *fakeKRA) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/v1/token/generate" {
		u, p, ok := r.BasicAuth()
		if !ok || u != "key" || p != "secret" || r.URL.Query().Get("grant_type") != "client_credentials" {
			w.WriteHeader(401)
			return
		}
		f.tokens.Add(1)
		io.WriteString(w, `{"access_token":"tok-1","expires_in":"3599"}`)
		return
	}
	if f.gateway && r.Header.Get("Authorization") != "Bearer tok-1" {
		w.WriteHeader(401)
		io.WriteString(w, `{"resultCd":"900","resultMsg":"unauthorised"}`)
		return
	}
	f.headers, f.path = r.Header.Clone(), r.URL.Path
	f.body = nil
	_ = json.NewDecoder(r.Body).Decode(&f.body)
	code := f.result
	if code == "" {
		code = "000"
	}
	switch {
	case strings.HasSuffix(r.URL.Path, "selectInitOsdcInfo"), strings.HasSuffix(r.URL.Path, "initialize"):
		io.WriteString(w, `{"resultCd":"`+code+`","resultMsg":"It is succeeded","resultDt":"20200226143124","data":{"info":{"tin":"P051234567X","taxprNm":"Taxpayer1130","bhfId":"00","dvcId":"9999911300000001","sdcId":"KRACU013000001","mrcNo":"WIS01000150","cmcKey":"f0b9831bd2334874b7ec815e40347bc4"}}}`)
	case strings.HasSuffix(r.URL.Path, "selectCodeList"):
		io.WriteString(w, `{"resultCd":"001","resultMsg":"There is no search result","resultDt":"20200226143124","data":null}`)
	case strings.HasSuffix(r.URL.Path, "saveTrnsSalesOsdc"), strings.HasSuffix(r.URL.Path, "sendSalesTransaction"):
		io.WriteString(w, `{"resultCd":"`+code+`","resultMsg":"It is succeeded","resultDt":"20200226194328","data":{"curRcptNo":"152","totRcptNo":"1012","intrlData":"EAHSAV6ECUUXSY6PCCJYAUP6MI","rcptSign":"QUII27MATATSHFRB","sdcDateTime":"20210502115145"}}`)
	default:
		io.WriteString(w, `{"resultCd":"`+code+`","resultMsg":"It is succeeded","resultDt":"20200226194650","data":null}`)
	}
}

func TestClassicClient(t *testing.T) {
	f := &fakeKRA{t: t}
	srv := httptest.NewServer(f)
	defer srv.Close()
	c := NewHTTP(nil, Options{API: "classic", BaseURL: srv.URL + "/etims-api", Timeout: 5 * time.Second})
	ctx := context.Background()

	res, err := c.InitDevice(ctx, uuid.Nil, "P051234567X", "00", "dvcv1130")
	if err != nil {
		t.Fatal(err)
	}
	if res.CMCKey != "f0b9831bd2334874b7ec815e40347bc4" || res.SdcID != "KRACU013000001" || res.MrcNo != "WIS01000150" || res.DeviceID != "9999911300000001" {
		t.Fatalf("init %+v (the key is in data.info)", res)
	}
	if f.path != "/etims-api/selectInitOsdcInfo" || f.body["dvcSrlNo"] != "dvcv1130" || f.headers.Get("tin") != "P051234567X" || f.headers.Get("bhfId") != "00" {
		t.Fatalf("init request %s %v %v", f.path, f.body, f.headers)
	}

	if !c.VerifyDevice(ctx, device) || f.path != "/etims-api/selectCodeList" {
		t.Fatal("verify: 'no search result' from the code list means the link works")
	}

	sale := c.Send(ctx, sampleInvoice(), device, false)
	if !sale.OK || sale.CurRcptNo != 152 || sale.TotRcptNo != 1012 || sale.InternalData != "EAHSAV6ECUUXSY6PCCJYAUP6MI" ||
		sale.Signature != "QUII27MATATSHFRB" || sale.SDCDateTime == nil || sale.SDCDateTime.Year() != 2021 {
		t.Fatalf("sale %+v", sale)
	}
	if f.path != "/etims-api/saveTrnsSalesOsdc" || f.headers.Get("cmcKey") != device.CMCKey || f.body["tin"] != "P051234567X" || f.body["invcNo"] != 5.0 {
		t.Fatalf("sale request %s cmcKey %q body tin %v invcNo %v", f.path, f.headers.Get("cmcKey"), f.body["tin"], f.body["invcNo"])
	}

	rev := sampleInvoice()
	rev.TransactionType, rev.CustomerName = "purchase", "Wanjiku Farm"
	if res := c.Send(ctx, rev, device, false); !res.OK || f.path != "/etims-api/insertTrnsPurchase" || f.body["rcptTyCd"] != "P" {
		t.Fatalf("purchase %+v to %s, %v", res, f.path, f.body["rcptTyCd"])
	}

	f.result = "901"
	bad := c.Send(ctx, sampleInvoice(), device, false)
	if bad.OK || bad.Retryable || bad.ErrorCode != "901" || !strings.Contains(bad.ErrorMessage, "not a valid device") {
		t.Fatalf("901: %+v", bad)
	}
	f.result = "999"
	if r := c.Send(ctx, sampleInvoice(), device, false); r.OK || !r.Retryable {
		t.Fatalf("999 should be retried: %+v", r)
	}
	f.result = "902"
	if _, err := c.InitDevice(ctx, uuid.Nil, "P051234567X", "00", "dvcv1130"); err == nil || !strings.Contains(err.Error(), "already installed") {
		t.Fatalf("902: %v", err)
	}
}

func TestGatewayClient(t *testing.T) {
	f := &fakeKRA{t: t, gateway: true}
	srv := httptest.NewServer(f)
	defer srv.Close()
	c := NewHTTP(nil, Options{API: "gateway", BaseURL: srv.URL + "/etims-oscu/api/v1", TokenURL: srv.URL + "/v1/token/generate",
		ConsumerKey: "key", ConsumerSecret: "secret", AppID: "app-1", Timeout: 5 * time.Second})
	ctx := context.Background()
	if _, err := c.InitDevice(ctx, uuid.Nil, "P051234567X", "00", "dvcv1130"); err != nil {
		t.Fatal(err)
	}
	if f.path != "/etims-oscu/api/v1/initialize" || f.headers.Get("apigee_app_id") != "app-1" {
		t.Fatalf("init went to %s, app id %q", f.path, f.headers.Get("apigee_app_id"))
	}
	sale := c.Send(ctx, sampleInvoice(), device, false)
	if !sale.OK || f.path != "/etims-oscu/api/v1/sendSalesTransaction" || f.headers.Get("tin") != "P051234567X" || f.headers.Get("cmcKey") != device.CMCKey {
		t.Fatalf("sale %+v to %s", sale, f.path)
	}
	if _, has := f.body["tin"]; has {
		t.Error("the gateway takes tin from the headers, as in KRA's sandbox collection")
	}
	rev := sampleInvoice()
	rev.TransactionType = "purchase"
	if r := c.Send(ctx, rev, device, false); !r.OK || f.path != "/etims-oscu/api/v1/sendPurchaseTransactionInfo" {
		t.Fatalf("purchase %+v to %s", r, f.path)
	}
	if n := f.tokens.Load(); n != 1 {
		t.Fatalf("token fetched %d times, want once (cached)", n)
	}
}

func TestMaskCMC(t *testing.T) {
	out := maskCMC(`{"resultCd":"000","data":{"info":{"cmcKey":"secret-key","sdcId":"X"}}}`)
	if strings.Contains(out, "secret-key") || !strings.Contains(out, `"sdcId":"X"`) {
		t.Fatalf("masked %s", out)
	}
}
