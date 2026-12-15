-- Integrations: API keys for other systems, idempotent invoices, webhooks,
-- and a per-business item catalogue.

-- Each business keeps its own items; rows without a company are the shared
-- starter catalogue.
ALTER TABLE kra_item_master ADD COLUMN company_id UUID REFERENCES revpay_companies(id) ON DELETE CASCADE;
ALTER TABLE kra_item_master DROP CONSTRAINT IF EXISTS kra_item_master_item_code_key;
CREATE UNIQUE INDEX kra_item_master_company_code ON kra_item_master (company_id, item_code) WHERE company_id IS NOT NULL;
CREATE UNIQUE INDEX kra_item_master_shared_code ON kra_item_master (item_code) WHERE company_id IS NULL;

-- The caller's own reference for an invoice (POS receipt, ERP document or
-- import row group). Sending the same reference twice returns the first
-- invoice instead of reporting the sale to KRA again.
ALTER TABLE kra_invoices
    ADD COLUMN external_ref VARCHAR(100) NOT NULL DEFAULT '',
    ADD COLUMN source VARCHAR(10) NOT NULL DEFAULT 'app'; -- app | api | import
CREATE UNIQUE INDEX kra_invoices_external_ref ON kra_invoices (company_id, external_ref) WHERE external_ref <> '';

-- API keys: only a SHA-256 hash is stored; the key is shown once.
CREATE TABLE api_keys (
    id           UUID PRIMARY KEY,
    company_id   UUID NOT NULL REFERENCES revpay_companies(id) ON DELETE CASCADE,
    name         VARCHAR(100) NOT NULL,
    prefix       VARCHAR(20) NOT NULL,
    key_hash     CHAR(64) NOT NULL UNIQUE,
    created_by   INTEGER REFERENCES auth_user(id) ON DELETE SET NULL,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    last_used_at TIMESTAMPTZ,
    revoked_at   TIMESTAMPTZ
);
CREATE INDEX api_keys_company ON api_keys (company_id);

-- One webhook per business; the signing secret is encrypted.
CREATE TABLE webhooks (
    company_id UUID PRIMARY KEY REFERENCES revpay_companies(id) ON DELETE CASCADE,
    url        VARCHAR(500) NOT NULL,
    secret     TEXT NOT NULL,
    enabled    BOOLEAN NOT NULL DEFAULT TRUE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Webhook deliveries, retried with backoff.
CREATE TABLE webhook_deliveries (
    id              UUID PRIMARY KEY,
    company_id      UUID NOT NULL REFERENCES revpay_companies(id) ON DELETE CASCADE,
    event           VARCHAR(40) NOT NULL,
    invoice_id      UUID REFERENCES kra_invoices(id) ON DELETE CASCADE,
    payload         JSONB NOT NULL,
    status          VARCHAR(12) NOT NULL DEFAULT 'pending', -- pending | sending | delivered | failed
    attempts        INTEGER NOT NULL DEFAULT 0,
    next_attempt_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    last_error      TEXT NOT NULL DEFAULT '',
    response_status INTEGER,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    delivered_at    TIMESTAMPTZ
);
CREATE INDEX webhook_deliveries_due ON webhook_deliveries (next_attempt_at) WHERE status = 'pending';
CREATE INDEX webhook_deliveries_company ON webhook_deliveries (company_id, created_at DESC);
