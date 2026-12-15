package api

import (
	"time"

	"github.com/X-culture24/avertis_revpay/backend/internal/model"
	"github.com/X-culture24/avertis_revpay/backend/internal/receipt"
	"github.com/X-culture24/avertis_revpay/backend/internal/store"
)

// JSON shapes sent to the app. Money is sent as a number (2 dp).

func userView(u store.User, c *model.Company) map[string]any {
	name := u.FullName()
	if name == "" && c != nil {
		name = c.ContactPerson
	}
	v := map[string]any{"id": u.ID, "email": u.Email, "full_name": name, "first_name": u.FirstName,
		"last_name": u.LastName, "is_staff": u.IsStaff, "date_joined": u.DateJoined}
	if c != nil {
		v["company"] = companyView(*c)
	}
	return v
}

// productionKRA is set by Router: until the server talks to KRA production,
// every business is shown as sandbox, whatever was stored when it registered.
var productionKRA bool

func companyView(c model.Company) map[string]any {
	return map[string]any{"id": c.ID, "company_name": c.CompanyName, "tin": c.TIN, "contact_person": c.ContactPerson,
		"contact_email": c.ContactEmail, "contact_phone": c.ContactPhone, "business_address": c.BusinessAddress,
		"business_type": c.BusinessType, "status": c.Status, "is_sandbox": c.IsSandbox || !productionKRA, "onboarding_date": c.OnboardingDate}
}

func deviceView(d model.Device) map[string]any {
	return map[string]any{"id": d.ID, "serial_number": d.SerialNumber, "device_name": d.DeviceName,
		"device_type": d.DeviceType, "integration_type": d.IntegrationType, "status": d.Status, "is_certified": d.IsCertified,
		"last_sync": d.LastSync, "created_at": d.CreatedAt, "tin": d.TIN, "bhf_id": d.BhfID, "pos_version": d.POSVersion,
		"has_cmc_key": d.HasCMCKey(), "sdc_id": d.SdcID, "mrc_no": d.MrcNo,
		"real_time_ready": d.DeviceType == "oscu" && d.Status == "active" && d.HasCMCKey(),
		"batch_ready":     d.DeviceType == "vscu" && d.Status == "active"}
}

func itemView(it model.InvoiceItem) map[string]any {
	q, _ := it.Quantity.Float64()
	return map[string]any{"id": it.ID, "item_code": it.ItemCode, "item_name": it.ItemName, "quantity": q,
		"unit_price": money(it.UnitPrice), "total_price": money(it.TotalPrice), "tax_type": it.TaxType,
		"tax_rate": money(it.TaxRate), "tax_amount": money(it.TaxAmount), "line_total": money(it.TotalPrice.Add(it.TaxAmount)),
		"unit_of_measure": it.UnitOfMeasure}
}

func invoiceView(v model.Invoice) map[string]any {
	items := make([]map[string]any, 0, len(v.Items))
	for _, it := range v.Items {
		items = append(items, itemView(it))
	}
	out := map[string]any{"id": v.ID, "invoice_no": v.InvoiceNo, "receipt_no": v.ReceiptNo, "tin": v.TIN,
		"customer_name": v.CustomerName, "customer_tin": v.CustomerTIN, "total_amount": money(v.TotalAmount),
		"tax_amount": money(v.TaxAmount), "currency": v.Currency, "payment_type": v.PaymentType, "receipt_type": v.ReceiptType,
		"transaction_type": v.TransactionType, "is_copy": v.IsCopy, "original_receipt_no": v.OriginalReceiptNo,
		"is_credit_note": v.TransactionType == "refund", "original_invoice_id": v.OriginalInvoiceID, "refund_reason": v.RefundReason,
		"status": v.Status, "error_message": v.ErrorMessage, "retry_count": v.RetryCount, "qr_code_data": v.QRCodeData,
		"internal_data": v.InternalData, "receipt_signature": v.ReceiptSignature, "transaction_date": v.TransactionDate,
		"synced_at": v.SyncedAt, "created_at": v.CreatedAt, "updated_at": v.UpdatedAt, "items": items,
		"integration_mode": "OSCU", "external_ref": v.ExternalRef, "source": v.Source,
		"is_reverse_invoice": v.TransactionType == "purchase", "supplier_invoice_no": v.SupplierInvoiceNo,
		"kra_invc_no": v.KRAInvcNo, "cu_invoice_no": receipt.CUInvoiceNo(v), "scu_id": v.SCUID,
		"scu_receipt_no": v.SCUReceiptNo, "scu_total_receipt_no": v.SCUTotalReceiptNo, "scu_datetime": v.SCUDateTime,
		"receipt_label": receipt.Label(v)}
	if v.TransactionType == "purchase" {
		out["supplier_name"], out["supplier_tin"] = v.CustomerName, v.CustomerTIN
	}
	if v.Device != nil {
		out["device"] = map[string]any{"id": v.Device.ID, "serial_number": v.Device.SerialNumber,
			"device_type": v.Device.DeviceType, "status": v.Device.Status}
		if v.Device.DeviceType == "vscu" {
			out["integration_mode"] = "VSCU"
		}
	}
	return out
}

// statusMessage is the line shown after creating an invoice.
func statusMessage(v model.Invoice) string {
	switch v.Status {
	case "confirmed":
		if v.TransactionType == "purchase" {
			return "Reverse invoice recorded with KRA."
		}
		return "Invoice approved by KRA. CU invoice number: " + v.ReceiptNo
	case "failed":
		return "Invoice rejected by KRA: " + v.ErrorMessage
	case "retry":
		return "KRA could not be reached. The invoice is queued and will be retried."
	case "pending":
		return "Invoice saved. It will be sent to KRA shortly."
	}
	return "Invoice status: " + v.Status
}

func isoOrNil(t *time.Time) any {
	if t == nil {
		return nil
	}
	return t.UTC()
}
