-- Align with KRA's OSCU specification v2.0 and the TIS specification v2.0.

-- Tax types (code class 04): A Exempt, B 16%, C 0%, D Non-VAT, E 8%.
-- Until now A meant 16%, B 8%, C zero rated, D exempt and E special.
UPDATE kra_item_master SET tax_type = CASE tax_type
    WHEN 'A' THEN 'B' WHEN 'B' THEN 'E' WHEN 'D' THEN 'A' WHEN 'E' THEN 'D' ELSE tax_type END;
UPDATE kra_invoice_items SET tax_type = CASE tax_type
    WHEN 'A' THEN 'B' WHEN 'B' THEN 'E' WHEN 'D' THEN 'A' WHEN 'E' THEN 'D' ELSE tax_type END;

-- Branch IDs are two characters ("00" is the head office).
UPDATE kra_devices SET bhf_id = right(bhf_id, 2) WHERE length(bhf_id) > 2;
ALTER TABLE kra_devices ALTER COLUMN bhf_id TYPE VARCHAR(2);

-- What KRA returns when the device is initialised.
ALTER TABLE kra_devices
    ADD COLUMN IF NOT EXISTS sdc_id VARCHAR(30) NOT NULL DEFAULT '',  -- SCU ID, e.g. KRACU0100000001
    ADD COLUMN IF NOT EXISTS mrc_no VARCHAR(30) NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS kra_device_id VARCHAR(30) NOT NULL DEFAULT '';

-- invcNo is a number in one unbroken series per device: one series for sales
-- and credit notes, one for purchases (reverse invoices). invoice_no stays the
-- trader invoice number (trdInvcNo).
ALTER TABLE kra_invoices
    ADD COLUMN IF NOT EXISTS kra_invc_no BIGINT,
    ADD COLUMN IF NOT EXISTS original_kra_invc_no BIGINT,  -- credit notes: orgInvcNo
    ADD COLUMN IF NOT EXISTS scu_receipt_no BIGINT,     -- curRcptNo: counter per receipt type
    ADD COLUMN IF NOT EXISTS scu_total_receipt_no BIGINT, -- totRcptNo: counter of all receipts
    ADD COLUMN IF NOT EXISTS scu_datetime TIMESTAMPTZ,   -- sdcDateTime
    ADD COLUMN IF NOT EXISTS scu_id VARCHAR(30) NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS supplier_invoice_no VARCHAR(50) NOT NULL DEFAULT '';

WITH numbered AS (
    SELECT id, row_number() OVER (PARTITION BY device_id, transaction_type = 'purchase' ORDER BY created_at, id) n
    FROM kra_invoices)
UPDATE kra_invoices i SET kra_invc_no = numbered.n FROM numbered WHERE numbered.id = i.id AND i.kra_invc_no IS NULL;

CREATE UNIQUE INDEX IF NOT EXISTS kra_invoices_sales_no_idx ON kra_invoices (device_id, kra_invc_no) WHERE transaction_type <> 'purchase';
CREATE UNIQUE INDEX IF NOT EXISTS kra_invoices_purchase_no_idx ON kra_invoices (device_id, kra_invc_no) WHERE transaction_type = 'purchase';

UPDATE kra_invoices c SET original_kra_invc_no = s.kra_invc_no
FROM kra_invoices s WHERE c.original_invoice_id = s.id AND c.original_kra_invc_no IS NULL;
