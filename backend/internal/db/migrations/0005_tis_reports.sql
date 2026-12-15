-- Z daily reports (KRA TIS specification v2.0, section 16). A Z report closes
-- a period: the next X or Z report covers everything since the last Z
-- (section 17). Stored as issued, because it is a business record.
CREATE TABLE IF NOT EXISTS tis_z_reports (
    id           UUID PRIMARY KEY,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    company_id   UUID NOT NULL REFERENCES revpay_companies(id) ON DELETE CASCADE,
    z_no         INTEGER NOT NULL CHECK (z_no > 0),
    period_start TIMESTAMPTZ,
    period_end   TIMESTAMPTZ NOT NULL,
    data         JSONB NOT NULL,
    UNIQUE (company_id, z_no)
);
CREATE INDEX IF NOT EXISTS kra_invoices_company_created_idx ON kra_invoices (company_id, created_at);
