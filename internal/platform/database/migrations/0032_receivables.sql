-- Cartera: radicación de la factura ante el pagador y recaudos, con edades
-- por pagador desde la radicación.

CREATE TABLE billing.filings (
    invoice_id     uuid PRIMARY KEY REFERENCES billing.invoices (id),
    filing_number  text NOT NULL CHECK (length(btrim(filing_number)) BETWEEN 3 AND 40),
    filed_on       date NOT NULL,
    filed_by       uuid NOT NULL REFERENCES identity.users (id),
    filed_at       timestamptz NOT NULL
);

CREATE TABLE billing.collections (
    id          uuid PRIMARY KEY,
    invoice_id  uuid NOT NULL REFERENCES billing.filings (invoice_id),
    amount      numeric(16,2) NOT NULL CHECK (amount > 0),
    paid_on     date NOT NULL,
    reference   text NOT NULL CHECK (length(btrim(reference)) BETWEEN 3 AND 60),
    recorded_by uuid NOT NULL REFERENCES identity.users (id),
    recorded_at timestamptz NOT NULL
);
CREATE INDEX collections_invoice ON billing.collections (invoice_id);

CREATE TRIGGER filings_immutable BEFORE UPDATE OR DELETE ON billing.filings
    FOR EACH ROW EXECUTE FUNCTION records.reject_change();
CREATE TRIGGER collections_immutable BEFORE UPDATE OR DELETE ON billing.collections
    FOR EACH ROW EXECUTE FUNCTION records.reject_change();
