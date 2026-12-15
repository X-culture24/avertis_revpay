package kra

import (
	"strings"

	"github.com/X-culture24/avertis_revpay/backend/internal/model"
	"github.com/shopspring/decimal"
)

var paymentCodes = map[string]string{"CASH": "01", "CARD": "02", "MOBILE": "03", "BANK": "04", "CREDIT": "05"}

var unitCodes = map[string]string{"PCS": "CT", "KG": "KG", "LTR": "LT", "MTR": "MT", "BOX": "BX", "PACK": "PK"}

func unitCode(u string) string {
	if c, ok := unitCodes[strings.ToUpper(u)]; ok {
		return c
	}
	return "CT"
}

func f(d decimal.Decimal) float64 { v, _ := d.Float64(); return v }

// SalesPayload is the TrnsSalesSaveWrReq body (TIS v2.0), as
// PayloadBuilder.build_sales_payload produced it.
func SalesPayload(inv model.Invoice, d model.Device) map[string]any {
	items := make([]map[string]any, 0, len(inv.Items))
	taxable := map[string]decimal.Decimal{}
	tax := map[string]decimal.Decimal{}
	var totTaxable, totTax decimal.Decimal
	for i, it := range inv.Items {
		items = append(items, map[string]any{
			"itemSeq": i + 1, "itemCd": it.ItemCode, "itemClsCd": "50101501", "itemNm": it.ItemName, "bcd": "",
			"pkgUnitCd": unitCode(it.UnitOfMeasure), "pkg": 1, "qtyUnitCd": unitCode(it.UnitOfMeasure),
			"qty": f(it.Quantity), "prc": f(it.UnitPrice), "splyAmt": f(it.TotalPrice), "dcRt": 0, "dcAmt": 0,
			"taxblAmt": f(it.TotalPrice), "taxTyCd": it.TaxType, "taxAmt": f(it.TaxAmount),
			"totAmt": f(it.TotalPrice.Add(it.TaxAmount)),
		})
		taxable[it.TaxType] = taxable[it.TaxType].Add(it.TotalPrice)
		tax[it.TaxType] = tax[it.TaxType].Add(it.TaxAmount)
		totTaxable = totTaxable.Add(it.TotalPrice)
		totTax = totTax.Add(it.TaxAmount)
	}
	// Credit notes are receipt type R and point at the sale they reverse.
	rcptTy, orgInvcNo, rfdDt, rfdRsn := "S", any(0), any(nil), any(nil)
	if inv.TransactionType == "refund" {
		rcptTy, orgInvcNo = "R", inv.OriginalReceiptNo
		rfdDt, rfdRsn = inv.TransactionDate.Format("20060102150405"), inv.RefundReason
	}
	pay := paymentCodes[inv.PaymentType]
	if pay == "" {
		pay = "01"
	}
	return map[string]any{"trnsSalesSaveWrReq": map[string]any{
		"tin": d.TIN, "bhfId": d.BhfID, "invcNo": inv.InvoiceNo, "orgInvcNo": orgInvcNo,
		"custTin": inv.CustomerTIN, "custNm": inv.CustomerName,
		"salesTyCd": "N", "rcptTyCd": rcptTy, "pmtTyCd": pay, "salesSttsCd": "02",
		"cfmDt": inv.TransactionDate.Format("20060102150405"), "salesDt": inv.TransactionDate.Format("20060102"),
		"stockRlsDt": nil, "cnclReqDt": nil, "cnclDt": nil, "rfdDt": rfdDt, "rfdRsnCd": rfdRsn,
		"totItemCnt": len(inv.Items),
		"taxblAmtA":  f(taxable["A"]), "taxblAmtB": f(taxable["B"]), "taxblAmtC": f(taxable["C"]), "taxblAmtD": f(taxable["D"]),
		"taxRtA": 16.0, "taxRtB": 8.0, "taxRtC": 0.0, "taxRtD": 0.0,
		"taxAmtA": f(tax["A"]), "taxAmtB": f(tax["B"]), "taxAmtC": f(tax["C"]), "taxAmtD": f(tax["D"]),
		"totTaxblAmt": f(totTaxable), "totTaxAmt": f(totTax), "totAmt": f(inv.TotalAmount),
		"prchrAcptcYn": "N", "remark": "",
		"regrId": d.SerialNumber, "regrNm": d.DeviceName, "modrId": d.SerialNumber, "modrNm": d.DeviceName,
		"saleCtyCd": "1", "lpoNumber": nil, "currencyTyCd": "KES", "exchangeRt": "1",
		"destnCountryCd": "", "dbtRsnCd": "", "invcAdjustReason": "",
		"itemList": items,
	}}
}
