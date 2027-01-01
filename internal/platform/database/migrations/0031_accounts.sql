-- Cuenta del paciente: cargos por atención, facturas parciales y final con
-- la cuota moderadora o el copago, y la tabla de montos por año.

-- Montos de la Circular Externa 48 de 2025 del Ministerio de Salud (vigencia
-- 2026, UVB de $12.110 según la Resolución 3488 de 2025 del Ministerio de
-- Hacienda). Banda de ingreso del cotizante: 1 menor a 2 SMLMV, 2 entre 2 y 5,
-- 3 mayor a 5. En el subsidiado no hay cuota moderadora.
CREATE TABLE reference.cost_sharing (
    year           integer NOT NULL CHECK (year BETWEEN 2020 AND 2100),
    regime         text NOT NULL CHECK (regime IN ('contributory', 'subsidized')),
    income_band    integer NOT NULL CHECK (income_band BETWEEN 0 AND 3),
    moderating_fee numeric(12,2) NOT NULL CHECK (moderating_fee >= 0),
    copay_pct      numeric(5,2) NOT NULL CHECK (copay_pct BETWEEN 0 AND 100),
    cap_event      numeric(14,2) NOT NULL CHECK (cap_event >= 0),
    cap_year       numeric(14,2) NOT NULL CHECK (cap_year >= 0),
    source         text NOT NULL,
    PRIMARY KEY (year, regime, income_band),
    CHECK ((regime = 'subsidized') = (income_band = 0))
);
INSERT INTO reference.cost_sharing VALUES
    (2026, 'contributory', 1, 5000, 11.5, 373715, 748882, 'Circular Externa 48 de 2025'),
    (2026, 'contributory', 2, 20100, 17.3, 1497644, 2995409, 'Circular Externa 48 de 2025'),
    (2026, 'contributory', 3, 52800, 23.0, 2995409, 5990696, 'Circular Externa 48 de 2025'),
    (2026, 'subsidized', 0, 0, 10.0, 651155, 1302309, 'Circular Externa 48 de 2025');

CREATE TABLE billing.accounts (
    id           uuid PRIMARY KEY,
    encounter_id uuid NOT NULL UNIQUE REFERENCES encounters.encounters (id),
    admission_number text NOT NULL,
    patient_id   uuid NOT NULL REFERENCES patients.patients (id),
    site_id      uuid NOT NULL REFERENCES platform.sites (id),
    -- Sin pagador: particular.
    payer_id     uuid REFERENCES coverage.payers (id),
    contract_id  uuid REFERENCES billing.contracts (id),
    user_type    text,
    regime       text CHECK (regime IN ('contributory', 'subsidized')),
    income_band  integer CHECK (income_band BETWEEN 1 AND 3),
    status       text NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'closed')),
    opened_by    uuid NOT NULL REFERENCES identity.users (id),
    opened_at    timestamptz NOT NULL,
    closed_at    timestamptz,
    CHECK ((regime = 'contributory') = (income_band IS NOT NULL)),
    CHECK ((status = 'closed') = (closed_at IS NOT NULL))
);
CREATE INDEX accounts_site ON billing.accounts (site_id, status, opened_at DESC);

CREATE TABLE billing.invoices (
    id            uuid PRIMARY KEY,
    account_id    uuid NOT NULL REFERENCES billing.accounts (id),
    number        text NOT NULL UNIQUE CHECK (number ~ '^PF-[0-9]{4}-[0-9]{5,}$'),
    kind          text NOT NULL CHECK (kind IN ('partial', 'final')),
    cost_sharing  text NOT NULL CHECK (cost_sharing IN ('moderating_fee', 'copay', 'none', 'private')),
    exemption     text CHECK (exemption IS NULL OR length(btrim(exemption)) BETWEEN 10 AND 500),
    subtotal      numeric(16,2) NOT NULL CHECK (subtotal >= 0),
    patient_share numeric(16,2) NOT NULL CHECK (patient_share >= 0 AND patient_share <= subtotal),
    payer_total   numeric(16,2) GENERATED ALWAYS AS (subtotal - patient_share) STORED,
    issued_by     uuid NOT NULL REFERENCES identity.users (id),
    issued_at     timestamptz NOT NULL,
    CHECK ((cost_sharing = 'none') = (exemption IS NOT NULL))
);
CREATE UNIQUE INDEX invoices_one_final ON billing.invoices (account_id) WHERE kind = 'final';

CREATE TABLE billing.charges (
    id           uuid PRIMARY KEY,
    seq          bigint GENERATED ALWAYS AS IDENTITY,
    account_id   uuid NOT NULL REFERENCES billing.accounts (id),
    source       text NOT NULL CHECK (source IN ('service', 'supply')),
    cups_code    text REFERENCES reference.cups (code),
    item_id      uuid REFERENCES inventory.items (id),
    description  text NOT NULL,
    quantity     numeric(12,3) NOT NULL CHECK (quantity > 0),
    unit_price   numeric(14,2) NOT NULL CHECK (unit_price >= 0),
    total        numeric(16,2) GENERATED ALWAYS AS (round(quantity * unit_price, 2)) STORED,
    price_source text NOT NULL CHECK (price_source IN ('own', 'manual', 'included', 'private', 'cost')),
    created_by   uuid NOT NULL REFERENCES identity.users (id),
    created_at   timestamptz NOT NULL,
    invoice_id   uuid REFERENCES billing.invoices (id),
    void_reason  text CHECK (void_reason IS NULL OR length(btrim(void_reason)) BETWEEN 10 AND 500),
    voided_by    uuid REFERENCES identity.users (id),
    voided_at    timestamptz,
    CHECK ((source = 'service') = (cups_code IS NOT NULL)),
    CHECK ((source = 'supply') = (item_id IS NOT NULL)),
    CHECK ((voided_at IS NULL) = (void_reason IS NULL)),
    CHECK (invoice_id IS NULL OR voided_at IS NULL)
);
CREATE INDEX charges_account ON billing.charges (account_id, seq);

-- Un cargo solo cambia para anularse o facturarse, una vez.
CREATE FUNCTION billing.protect_charge() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'DELETE' OR OLD.invoice_id IS NOT NULL OR OLD.voided_at IS NOT NULL
        OR (NEW.id, NEW.seq, NEW.account_id, NEW.source, NEW.cups_code, NEW.item_id, NEW.description, NEW.quantity, NEW.unit_price,
            NEW.price_source, NEW.created_by, NEW.created_at)
        IS DISTINCT FROM (OLD.id, OLD.seq, OLD.account_id, OLD.source, OLD.cups_code, OLD.item_id, OLD.description, OLD.quantity, OLD.unit_price,
            OLD.price_source, OLD.created_by, OLD.created_at) THEN
        RAISE EXCEPTION 'un cargo solo se anula o se factura una vez' USING ERRCODE = 'restrict_violation';
    END IF;
    RETURN NEW;
END;
$$;
CREATE TRIGGER charges_protected BEFORE UPDATE OR DELETE ON billing.charges
    FOR EACH ROW EXECUTE FUNCTION billing.protect_charge();
CREATE TRIGGER invoices_immutable BEFORE UPDATE OR DELETE ON billing.invoices
    FOR EACH ROW EXECUTE FUNCTION records.reject_change();
