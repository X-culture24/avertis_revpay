-- Credit notes (KRA receipt type R): a refund invoice points at the approved
-- sale it reverses and carries KRA's refund reason code.
ALTER TABLE kra_invoices
    ADD COLUMN original_invoice_id UUID REFERENCES kra_invoices(id),
    ADD COLUMN refund_reason VARCHAR(2) NOT NULL DEFAULT '';
CREATE INDEX kra_invoices_original_idx ON kra_invoices (original_invoice_id) WHERE original_invoice_id IS NOT NULL;
