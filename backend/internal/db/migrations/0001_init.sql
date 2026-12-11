-- Revpay Connect schema. Table and column names follow the original Django
-- models (kra_oscu.models) so existing data can be carried over.

CREATE TABLE IF NOT EXISTS auth_user (
    id            SERIAL PRIMARY KEY,
    password      VARCHAR(128) NOT NULL,
    last_login    TIMESTAMPTZ,
    is_superuser  BOOLEAN NOT NULL DEFAULT FALSE,
    username      VARCHAR(150) NOT NULL UNIQUE,
    first_name    VARCHAR(150) NOT NULL DEFAULT '',
    last_name     VARCHAR(150) NOT NULL DEFAULT '',
    email         VARCHAR(254) NOT NULL DEFAULT '',
    is_staff      BOOLEAN NOT NULL DEFAULT FALSE,
    is_active     BOOLEAN NOT NULL DEFAULT TRUE,
    date_joined   TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS auth_user_email_idx ON auth_user (lower(email));

-- Refresh tokens: one row per issued token, revoked on rotation or logout.
CREATE TABLE IF NOT EXISTS auth_refresh_tokens (
    jti        UUID PRIMARY KEY,
    user_id    INTEGER NOT NULL REFERENCES auth_user(id) ON DELETE CASCADE,
    expires_at TIMESTAMPTZ NOT NULL,
    revoked_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS auth_refresh_tokens_user_idx ON auth_refresh_tokens (user_id);

CREATE TABLE IF NOT EXISTS revpay_companies (
    id                      UUID PRIMARY KEY,
    created_at              TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at              TIMESTAMPTZ NOT NULL DEFAULT now(),
    company_name            VARCHAR(200) NOT NULL,
    tin                     VARCHAR(11) NOT NULL UNIQUE,
    contact_person          VARCHAR(100) NOT NULL,
    contact_email           VARCHAR(254) NOT NULL,
    contact_phone           VARCHAR(20) NOT NULL,
    business_address        TEXT NOT NULL,
    business_type           VARCHAR(100) NOT NULL DEFAULT '',
    status                  VARCHAR(20) NOT NULL DEFAULT 'pending_approval',
    is_sandbox              BOOLEAN NOT NULL DEFAULT TRUE,
    onboarding_date         TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS revpay_companies_email_idx ON revpay_companies (lower(contact_email));
CREATE INDEX IF NOT EXISTS revpay_companies_status_idx ON revpay_companies (status);

CREATE TABLE IF NOT EXISTS kra_devices (
    id                   UUID PRIMARY KEY,
    created_at           TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at           TIMESTAMPTZ NOT NULL DEFAULT now(),
    company_id           UUID NOT NULL REFERENCES revpay_companies(id) ON DELETE CASCADE,
    device_type          VARCHAR(10) NOT NULL DEFAULT 'oscu',
    integration_type     VARCHAR(20) NOT NULL DEFAULT 'pos',
    tin                  VARCHAR(11) NOT NULL,
    bhf_id               VARCHAR(3) NOT NULL,
    serial_number        VARCHAR(50) NOT NULL UNIQUE,
    virtual_device_id    VARCHAR(50),
    api_endpoint         VARCHAR(200),
    webhook_url          VARCHAR(200),
    cmc_key_encrypted    TEXT,
    device_name          VARCHAR(100) NOT NULL,
    pos_version          VARCHAR(20) NOT NULL DEFAULT '',
    status               VARCHAR(20) NOT NULL DEFAULT 'pending',
    is_certified         BOOLEAN NOT NULL DEFAULT FALSE,
    last_sync            TIMESTAMPTZ,
    integrator_reference VARCHAR(100) NOT NULL DEFAULT '',
    client_system_info   JSONB NOT NULL DEFAULT '{}',
    certification_date   TIMESTAMPTZ,
    certification_expiry TIMESTAMPTZ,
    UNIQUE (company_id, tin, bhf_id, serial_number)
);
CREATE INDEX IF NOT EXISTS kra_devices_company_idx ON kra_devices (company_id, status);

CREATE TABLE IF NOT EXISTS kra_item_master (
    id              UUID PRIMARY KEY,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    item_code       VARCHAR(50) NOT NULL UNIQUE,
    item_name       VARCHAR(200) NOT NULL,
    item_type       VARCHAR(50) NOT NULL DEFAULT '',
    tax_type        VARCHAR(1) NOT NULL,
    default_price   NUMERIC(12,2),
    unit_of_measure VARCHAR(20) NOT NULL DEFAULT '',
    description     TEXT NOT NULL DEFAULT '',
    category        VARCHAR(100) NOT NULL DEFAULT '',
    is_active       BOOLEAN NOT NULL DEFAULT TRUE
);

CREATE TABLE IF NOT EXISTS kra_invoices (
    id                  UUID PRIMARY KEY,
    created_at          TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at          TIMESTAMPTZ NOT NULL DEFAULT now(),
    invoice_no          VARCHAR(50) NOT NULL,
    receipt_no          VARCHAR(50),
    device_id           UUID NOT NULL REFERENCES kra_devices(id) ON DELETE CASCADE,
    company_id          UUID NOT NULL REFERENCES revpay_companies(id) ON DELETE CASCADE,
    tin                 VARCHAR(11) NOT NULL,
    total_amount        NUMERIC(12,2) NOT NULL,
    tax_amount          NUMERIC(12,2) NOT NULL,
    currency            VARCHAR(3) NOT NULL DEFAULT 'KES',
    customer_tin        VARCHAR(11) NOT NULL DEFAULT '',
    customer_name       VARCHAR(200) NOT NULL DEFAULT '',
    payment_type        VARCHAR(10) NOT NULL DEFAULT 'CASH',
    receipt_type        VARCHAR(20) NOT NULL DEFAULT 'normal',
    transaction_type    VARCHAR(20) NOT NULL DEFAULT 'sale',
    qr_code_data        TEXT,
    is_copy             BOOLEAN NOT NULL DEFAULT FALSE,
    original_receipt_no VARCHAR(50),
    internal_data       TEXT,
    receipt_signature   TEXT,
    digitax_id          VARCHAR(100),
    etims_url           VARCHAR(200),
    synced_at           TIMESTAMPTZ,
    error_message       TEXT,
    status              VARCHAR(20) NOT NULL DEFAULT 'pending',
    transaction_date    TIMESTAMPTZ NOT NULL DEFAULT now(),
    retry_count         INTEGER NOT NULL DEFAULT 0 CHECK (retry_count >= 0),
    UNIQUE (device_id, invoice_no)
);
CREATE INDEX IF NOT EXISTS kra_invoices_company_idx ON kra_invoices (company_id, created_at DESC);
CREATE INDEX IF NOT EXISTS kra_invoices_status_idx ON kra_invoices (status);

CREATE TABLE IF NOT EXISTS kra_invoice_items (
    id              UUID PRIMARY KEY,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    invoice_id      UUID NOT NULL REFERENCES kra_invoices(id) ON DELETE CASCADE,
    item_code       VARCHAR(50) NOT NULL,
    item_name       VARCHAR(200) NOT NULL,
    quantity        NUMERIC(10,3) NOT NULL,
    unit_price      NUMERIC(12,2) NOT NULL,
    total_price     NUMERIC(12,2) NOT NULL,
    tax_type        VARCHAR(1) NOT NULL,
    tax_rate        NUMERIC(5,2) NOT NULL,
    tax_amount      NUMERIC(12,2) NOT NULL,
    unit_of_measure VARCHAR(20) NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS kra_invoice_items_invoice_idx ON kra_invoice_items (invoice_id);

CREATE TABLE IF NOT EXISTS kra_api_logs (
    id               UUID PRIMARY KEY,
    created_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
    company_id       UUID REFERENCES revpay_companies(id) ON DELETE CASCADE,
    device_id        UUID REFERENCES kra_devices(id) ON DELETE CASCADE,
    endpoint         VARCHAR(200) NOT NULL,
    request_type     VARCHAR(20) NOT NULL,
    request_payload  TEXT NOT NULL DEFAULT '',
    response_payload TEXT NOT NULL DEFAULT '',
    status_code      INTEGER NOT NULL,
    response_time    NUMERIC(8,3) NOT NULL,
    error_message    TEXT NOT NULL DEFAULT '',
    is_retry         BOOLEAN NOT NULL DEFAULT FALSE,
    severity         VARCHAR(10) NOT NULL DEFAULT 'info',
    user_agent       VARCHAR(200) NOT NULL DEFAULT '',
    ip_address       INET,
    environment      VARCHAR(20) NOT NULL DEFAULT 'sandbox'
);
CREATE INDEX IF NOT EXISTS kra_api_logs_company_idx ON kra_api_logs (company_id, created_at);

CREATE TABLE IF NOT EXISTS kra_system_codes (
    id           UUID PRIMARY KEY,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    code_type    VARCHAR(20) NOT NULL,
    code_value   VARCHAR(50) NOT NULL,
    description  VARCHAR(200) NOT NULL,
    is_active    BOOLEAN NOT NULL DEFAULT TRUE,
    last_updated TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (code_type, code_value)
);

CREATE TABLE IF NOT EXISTS kra_retry_queue (
    id            UUID PRIMARY KEY,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    invoice_id    UUID NOT NULL REFERENCES kra_invoices(id) ON DELETE CASCADE,
    task_type     VARCHAR(20) NOT NULL,
    attempt_count INTEGER NOT NULL DEFAULT 0,
    next_retry    TIMESTAMPTZ NOT NULL,
    error_details TEXT NOT NULL DEFAULT '',
    status        VARCHAR(20) NOT NULL DEFAULT 'pending'
);
CREATE INDEX IF NOT EXISTS kra_retry_queue_due_idx ON kra_retry_queue (status, next_retry);
CREATE INDEX IF NOT EXISTS kra_retry_queue_invoice_idx ON kra_retry_queue (invoice_id);

CREATE TABLE IF NOT EXISTS revpay_compliance_reports (
    id                  UUID PRIMARY KEY,
    created_at          TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at          TIMESTAMPTZ NOT NULL DEFAULT now(),
    company_id          UUID NOT NULL REFERENCES revpay_companies(id) ON DELETE CASCADE,
    report_type         VARCHAR(20) NOT NULL,
    period_start        TIMESTAMPTZ NOT NULL,
    period_end          TIMESTAMPTZ NOT NULL,
    total_invoices      INTEGER NOT NULL DEFAULT 0,
    successful_invoices INTEGER NOT NULL DEFAULT 0,
    failed_invoices     INTEGER NOT NULL DEFAULT 0,
    total_value         NUMERIC(15,2) NOT NULL DEFAULT 0,
    total_tax           NUMERIC(15,2) NOT NULL DEFAULT 0,
    kra_acknowledgments INTEGER NOT NULL DEFAULT 0,
    detailed_data       JSONB NOT NULL DEFAULT '{}',
    UNIQUE (company_id, report_type, period_start)
);

CREATE TABLE IF NOT EXISTS notification_logs (
    id                UUID PRIMARY KEY,
    created_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
    company_id        UUID REFERENCES revpay_companies(id) ON DELETE CASCADE,
    notification_type VARCHAR(20) NOT NULL,
    recipient         VARCHAR(255) NOT NULL DEFAULT '',
    subject           VARCHAR(255) NOT NULL DEFAULT '',
    message           TEXT NOT NULL,
    status            VARCHAR(20) NOT NULL DEFAULT 'pending',
    template_used     VARCHAR(100) NOT NULL DEFAULT '',
    delivery_attempts INTEGER NOT NULL DEFAULT 0,
    last_attempt_at   TIMESTAMPTZ,
    delivered_at      TIMESTAMPTZ,
    error_message     TEXT NOT NULL DEFAULT '',
    context_data      JSONB NOT NULL DEFAULT '{}'
);
CREATE INDEX IF NOT EXISTS notification_logs_company_idx ON notification_logs (company_id, created_at DESC);

-- Notification preferences per company (the old API returned fixed values).
ALTER TABLE revpay_companies ADD COLUMN IF NOT EXISTS notification_settings JSONB NOT NULL DEFAULT '{}';
