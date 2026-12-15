package kra

import (
	"fmt"
	"hash/crc32"
	"regexp"
	"strconv"
	"strings"

	"github.com/X-culture24/avertis_revpay/backend/internal/model"
	"github.com/shopspring/decimal"
)

// Quantity unit codes (code class 10, OSCU spec 4.7) for the app's units.
var qtyUnits = map[string]string{"PCS": "U", "KG": "KG", "LTR": "L", "MTR": "M", "BOX": "BX", "PACK": "PA"}

func qtyUnit(u string) string {
	u = strings.ToUpper(strings.TrimSpace(u))
	if c, ok := qtyUnits[u]; ok {
		return c
	}
	if u != "" && len(u) <= 3 {
		return u // already a KRA code (e.g. GRM, DZ)
	}
	return "U"
}

// pkgUnit is the packaging unit (code class 17): NT, "net", for loose goods.
const pkgUnit = "NT"

// DefaultItemClass is the item classification sent when an item has none.
// It is the class used in KRA's specification samples; items registered
// with KRA should carry their own class from selectItemClass.
const DefaultItemClass = "5059690800"

// KRA item codes (spec 4.19): country of origin, product type (1 raw
// material, 2 finished product, 3 service), packaging unit, quantity unit
// and a 7-digit number, e.g. KE2NTU0000012.
var kraItemCode = regexp.MustCompile(`^[A-Z]{2}[123][A-Z]{2}[A-Z0-9]{1,3}\d{7}$`)

// ItemCode is the item's KRA code: its own code when it is already in KRA's
// format, otherwise one built from it (KE, finished product, net, its unit,
// and a number derived from the code so the same item keeps the same code).
func ItemCode(it model.InvoiceItem) string {
	code := strings.ToUpper(strings.TrimSpace(it.ItemCode))
	if kraItemCode.MatchString(code) {
		return code
	}
	return fmt.Sprintf("KE2%s%s%07d", pkgUnit, qtyUnit(it.UnitOfMeasure), crc32.ChecksumIEEE([]byte(code+"|"+it.ItemName))%10000000)
}

func f(d decimal.Decimal) float64 { v, _ := d.Float64(); return v }

// Tax rates per tax type as KRA expects them in every request (spec 4.1).
var taxLetters = []string{"A", "B", "C", "D", "E"}

// totals fills the per-tax-type fields shared by sales and purchases.
func totals(p map[string]any, inv model.Invoice) {
	taxable := map[string]decimal.Decimal{}
	tax := map[string]decimal.Decimal{}
	var totTaxable, totTax decimal.Decimal
	for _, it := range inv.Items {
		taxable[it.TaxType] = taxable[it.TaxType].Add(it.TotalPrice)
		tax[it.TaxType] = tax[it.TaxType].Add(it.TaxAmount)
		totTaxable = totTaxable.Add(it.TotalPrice)
		totTax = totTax.Add(it.TaxAmount)
	}
	for _, l := range taxLetters {
		p["taxblAmt"+l] = f(taxable[l])
		p["taxRt"+l] = f(model.TaxRates[l])
		p["taxAmt"+l] = f(tax[l])
	}
	p["totItemCnt"] = len(inv.Items)
	p["totTaxblAmt"] = f(totTaxable)
	p["totTaxAmt"] = f(totTax)
	p["totAmt"] = f(inv.TotalAmount)
}

// line is one item's amounts: unit price and supply amount before tax,
// taxable amount, tax and total, as in KRA's samples.
func line(p map[string]any, i int, it model.InvoiceItem) {
	p["itemSeq"] = i + 1
	p["itemCd"] = ItemCode(it)
	p["itemClsCd"] = DefaultItemClass
	p["itemNm"] = it.ItemName
	p["bcd"] = nil
	p["pkgUnitCd"] = pkgUnit
	p["pkg"] = f(it.Quantity)
	p["qtyUnitCd"] = qtyUnit(it.UnitOfMeasure)
	p["qty"] = f(it.Quantity)
	p["prc"] = f(it.UnitPrice)
	p["splyAmt"] = f(it.TotalPrice)
	p["dcRt"] = 0
	p["dcAmt"] = 0
	p["taxTyCd"] = it.TaxType
	p["taxblAmt"] = f(it.TotalPrice)
	p["taxAmt"] = f(it.TaxAmount)
	p["totAmt"] = f(it.TotalPrice.Add(it.TaxAmount))
}

func payCode(t string) string {
	if c, ok := model.PaymentCodes[t]; ok {
		return c
	}
	return "01"
}

// salesType is the transaction type (code class 14): normal, copy,
// proforma or training.
func salesType(receiptType string) string {
	switch receiptType {
	case "copy":
		return "C"
	case "proforma":
		return "P"
	case "training":
		return "T"
	}
	return "N"
}

// Registered by: the system, as KRA allows 20 characters.
const regrID, regrNm = "revpay", "Revpay Connect"

func nilIfEmpty(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// SalesPayload is TrnsSalesSaveWrReq (OSCU spec 3.3.6.1) for a sale or a
// credit note (receipt type R, pointing at the sale's invcNo).
func SalesPayload(inv model.Invoice, d model.Device) map[string]any {
	when := Stamp(inv.TransactionDate)
	p := map[string]any{
		"tin": d.TIN, "bhfId": d.BhfID,
		"trdInvcNo": inv.InvoiceNo, "invcNo": inv.KRAInvcNo, "orgInvcNo": 0,
		"custTin": nilIfEmpty(inv.CustomerTIN), "custNm": nilIfEmpty(inv.CustomerName),
		"salesTyCd": salesType(inv.ReceiptType), "rcptTyCd": "S", "pmtTyCd": payCode(inv.PaymentType), "salesSttsCd": "02",
		"cfmDt": when, "salesDt": when[:8], "stockRlsDt": when,
		"cnclReqDt": nil, "cnclDt": nil, "rfdDt": nil, "rfdRsnCd": nil,
		"prchrAcptcYn": "N", "remark": nil,
		"regrId": regrID, "regrNm": regrNm, "modrId": regrID, "modrNm": regrNm,
		"receipt": map[string]any{"custTin": nilIfEmpty(inv.CustomerTIN), "custMblNo": nil, "rcptPbctDt": when,
			"trdeNm": nil, "adrs": nil, "topMsg": nil, "btmMsg": nil, "prchrAcptcYn": "N"},
	}
	if inv.TransactionType == "refund" {
		p["rcptTyCd"] = "R"
		p["orgInvcNo"] = inv.OriginalKRAInvcNo
		p["rfdDt"] = when
		p["rfdRsnCd"] = inv.RefundReason
	}
	totals(p, inv)
	items := make([]map[string]any, 0, len(inv.Items))
	for i, it := range inv.Items {
		m := map[string]any{"isrccCd": nil, "isrccNm": nil, "isrcRt": nil, "isrcAmt": nil}
		line(m, i, it)
		items = append(items, m)
	}
	p["itemList"] = items
	return p
}

// PurchasePayload is TrnsPurchaseSaveReq (OSCU spec 3.3.7.2) for a reverse
// invoice: the business records, under its own PIN, a purchase from a
// seller who cannot issue an eTIMS invoice (registration type manual).
func PurchasePayload(inv model.Invoice, d model.Device) map[string]any {
	when := Stamp(inv.TransactionDate)
	var spplrInvcNo any
	if n, err := strconv.ParseInt(inv.SupplierInvoiceNo, 10, 64); err == nil && n > 0 {
		spplrInvcNo = n
	}
	p := map[string]any{
		"tin": d.TIN, "bhfId": d.BhfID,
		"invcNo": inv.KRAInvcNo, "orgInvcNo": 0,
		"spplrTin": nilIfEmpty(inv.CustomerTIN), "spplrBhfId": nil, "spplrNm": nilIfEmpty(inv.CustomerName),
		"spplrInvcNo": spplrInvcNo,
		"regTyCd":     "M", "pchsTyCd": "N", "rcptTyCd": "P", "pmtTyCd": payCode(inv.PaymentType), "pchsSttsCd": "02",
		"cfmDt": when, "pchsDt": when[:8], "wrhsDt": nil, "cnclReqDt": nil, "cnclDt": nil, "rfdDt": nil,
		"remark": "Reverse invoice " + inv.InvoiceNo,
		"regrId": regrID, "regrNm": regrNm, "modrId": regrID, "modrNm": regrNm,
	}
	totals(p, inv)
	items := make([]map[string]any, 0, len(inv.Items))
	for i, it := range inv.Items {
		m := map[string]any{"spplrItemClsCd": nil, "spplrItemCd": nil, "spplrItemNm": nil, "itemExprDt": nil}
		line(m, i, it)
		items = append(items, m)
	}
	p["itemList"] = items
	return p
}
