-- Compras: proveedores con NIT y dígito de verificación, órdenes de compra
-- que se aprueban y se reciben (total o parcialmente) en inventario con sus
-- lotes, y la legalización con la factura del proveedor, que crea la cuenta
-- por pagar; los pagos la van saldando. Los totales los calcula la base.
ALTER TABLE inventory.movements DROP CONSTRAINT movements_reference_type_check;
ALTER TABLE inventory.movements ADD CONSTRAINT movements_reference_type_check
    CHECK (reference_type IN ('receipt', 'transfer', 'adjustment', 'dispensation', 'surgery', 'purchase'));

CREATE SCHEMA purchasing;

CREATE TABLE purchasing.suppliers (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    nit        text NOT NULL UNIQUE CHECK (nit ~ '^[0-9]{5,15}$'),
    dv         smallint NOT NULL CHECK (dv BETWEEN 0 AND 9),
    name       text NOT NULL CHECK (length(btrim(name)) BETWEEN 3 AND 200),
    email      text CHECK (email IS NULL OR email ~ '^[^@\s]+@[^@\s]+\.[^@\s]+$'),
    -- Plazo de pago en días desde la factura.
    terms_days integer NOT NULL DEFAULT 30 CHECK (terms_days BETWEEN 0 AND 180),
    active     boolean NOT NULL DEFAULT true,
    created_at timestamptz NOT NULL
);

CREATE TABLE purchasing.orders (
    id             uuid PRIMARY KEY,
    site_id        uuid NOT NULL REFERENCES platform.sites (id),
    number         text NOT NULL UNIQUE CHECK (number ~ '^OC-[0-9]{4}-[0-9]{5,}$'),
    supplier_id    uuid NOT NULL REFERENCES purchasing.suppliers (id),
    status         text NOT NULL DEFAULT 'draft' CHECK (status IN ('draft', 'approved', 'partial', 'received', 'cancelled')),
    notes          text CHECK (notes IS NULL OR length(btrim(notes)) BETWEEN 1 AND 1000),
    created_by     uuid NOT NULL REFERENCES identity.users (id),
    created_at     timestamptz NOT NULL,
    approved_by    uuid REFERENCES identity.users (id),
    approved_at    timestamptz,
    cancel_reason  text CHECK (cancel_reason IS NULL OR length(btrim(cancel_reason)) BETWEEN 10 AND 500),
    CHECK ((status IN ('approved', 'partial', 'received')) <= (approved_at IS NOT NULL)),
    CHECK ((status = 'cancelled') = (cancel_reason IS NOT NULL))
);
CREATE INDEX orders_site ON purchasing.orders (site_id, created_at DESC);

CREATE TABLE purchasing.order_lines (
    order_id   uuid NOT NULL REFERENCES purchasing.orders (id),
    line       integer NOT NULL CHECK (line BETWEEN 1 AND 100),
    item_id    uuid NOT NULL REFERENCES inventory.items (id),
    quantity   numeric(14,3) NOT NULL CHECK (quantity > 0),
    unit_price numeric(16,4) NOT NULL CHECK (unit_price >= 0),
    -- IVA en porcentaje (0, 5 o 19).
    tax_rate   numeric(5,2) NOT NULL CHECK (tax_rate IN (0, 5, 19)),
    subtotal   numeric(18,2) GENERATED ALWAYS AS (round(quantity * unit_price, 2)) STORED,
    tax        numeric(18,2) GENERATED ALWAYS AS (round(quantity * unit_price * tax_rate / 100, 2)) STORED,
    PRIMARY KEY (order_id, line),
    UNIQUE (order_id, item_id)
);

CREATE TABLE purchasing.receipts (
    id           uuid PRIMARY KEY,
    order_id     uuid NOT NULL REFERENCES purchasing.orders (id),
    warehouse_id uuid NOT NULL REFERENCES inventory.warehouses (id),
    document     text NOT NULL CHECK (length(btrim(document)) BETWEEN 3 AND 60),
    received_by  uuid NOT NULL REFERENCES identity.users (id),
    received_at  timestamptz NOT NULL,
    -- La factura del proveedor que la legaliza.
    invoice_id   uuid
);
CREATE INDEX receipts_order ON purchasing.receipts (order_id);

CREATE TABLE purchasing.receipt_lines (
    receipt_id uuid NOT NULL REFERENCES purchasing.receipts (id),
    order_id   uuid NOT NULL,
    line       integer NOT NULL,
    lot_number text NOT NULL,
    expires_on date NOT NULL,
    quantity   numeric(14,3) NOT NULL CHECK (quantity > 0),
    FOREIGN KEY (order_id, line) REFERENCES purchasing.order_lines (order_id, line)
);
CREATE INDEX receipt_lines_order ON purchasing.receipt_lines (order_id, line);

-- Factura del proveedor: legaliza recepciones y crea la cuenta por pagar.
CREATE TABLE purchasing.invoices (
    id           uuid PRIMARY KEY,
    supplier_id  uuid NOT NULL REFERENCES purchasing.suppliers (id),
    site_id      uuid NOT NULL REFERENCES platform.sites (id),
    number       text NOT NULL CHECK (number ~ '^[A-Z0-9-]{1,30}$'),
    -- CUFE de la factura electrónica de venta del proveedor (SHA-384 en hexadecimal).
    cufe         text CHECK (cufe IS NULL OR cufe ~ '^[0-9a-f]{96}$'),
    issued_on    date NOT NULL,
    due_on       date NOT NULL CHECK (due_on >= issued_on),
    subtotal     numeric(18,2) NOT NULL CHECK (subtotal >= 0),
    tax          numeric(18,2) NOT NULL CHECK (tax >= 0),
    total        numeric(18,2) GENERATED ALWAYS AS (subtotal + tax) STORED,
    recorded_by  uuid NOT NULL REFERENCES identity.users (id),
    recorded_at  timestamptz NOT NULL,
    UNIQUE (supplier_id, number)
);
ALTER TABLE purchasing.receipts ADD FOREIGN KEY (invoice_id) REFERENCES purchasing.invoices (id);

CREATE TABLE purchasing.payments (
    id          uuid PRIMARY KEY,
    invoice_id  uuid NOT NULL REFERENCES purchasing.invoices (id),
    amount      numeric(18,2) NOT NULL CHECK (amount > 0),
    paid_on     date NOT NULL,
    reference   text NOT NULL CHECK (length(btrim(reference)) BETWEEN 3 AND 60),
    recorded_by uuid NOT NULL REFERENCES identity.users (id),
    recorded_at timestamptz NOT NULL
);
CREATE INDEX payments_invoice ON purchasing.payments (invoice_id);

CREATE TRIGGER receipt_lines_immutable BEFORE UPDATE OR DELETE ON purchasing.receipt_lines
    FOR EACH ROW EXECUTE FUNCTION records.reject_change();
CREATE TRIGGER invoices_immutable BEFORE UPDATE OR DELETE ON purchasing.invoices
    FOR EACH ROW EXECUTE FUNCTION records.reject_change();
CREATE TRIGGER payments_immutable BEFORE UPDATE OR DELETE ON purchasing.payments
    FOR EACH ROW EXECUTE FUNCTION records.reject_change();
