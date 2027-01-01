-- Inventario: bodegas por sede, productos (medicamentos con su código y
-- demás insumos), lotes con vencimiento, existencias que solo cambian por
-- movimientos, y kárdex con costo promedio ponderado por bodega.

CREATE SCHEMA IF NOT EXISTS inventory;

CREATE TABLE inventory.warehouses (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    site_id    uuid NOT NULL REFERENCES platform.sites (id),
    code       text NOT NULL CHECK (code ~ '^[A-Z0-9-]{1,20}$'),
    name       text NOT NULL CHECK (length(btrim(name)) BETWEEN 2 AND 120),
    kind       text NOT NULL CHECK (kind IN ('central', 'pharmacy', 'surgery', 'ward')),
    active     boolean NOT NULL DEFAULT true,
    created_at timestamptz NOT NULL,
    UNIQUE (site_id, code)
);

-- Productos. Un medicamento apunta a la tabla de medicamentos (DCI,
-- concentración y forma); el CUM y el registro INVIMA se guardan como datos.
CREATE TABLE inventory.items (
    id              uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    code            text NOT NULL UNIQUE CHECK (code ~ '^[A-Z0-9-]{2,30}$'),
    name            text NOT NULL CHECK (length(btrim(name)) BETWEEN 2 AND 200),
    kind            text NOT NULL CHECK (kind IN ('medication', 'supply', 'device')),
    unit            text NOT NULL CHECK (length(btrim(unit)) BETWEEN 1 AND 30),
    medication_code text REFERENCES reference.medications (code),
    cum             text CHECK (cum IS NULL OR cum ~ '^[0-9]{1,12}-[0-9]{1,3}$'),
    invima          text CHECK (invima IS NULL OR length(btrim(invima)) BETWEEN 4 AND 40),
    controlled      boolean NOT NULL DEFAULT false,
    active          boolean NOT NULL DEFAULT true,
    created_at      timestamptz NOT NULL,
    CHECK ((kind = 'medication') = (medication_code IS NOT NULL)),
    CHECK (NOT controlled OR kind = 'medication')
);

CREATE TABLE inventory.lots (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    item_id    uuid NOT NULL REFERENCES inventory.items (id),
    lot_number text NOT NULL CHECK (lot_number ~ '^[A-Z0-9/.-]{1,30}$'),
    expires_on date NOT NULL,
    UNIQUE (item_id, lot_number)
);

-- Mínimos y máximos por bodega.
CREATE TABLE inventory.levels (
    warehouse_id uuid NOT NULL REFERENCES inventory.warehouses (id),
    item_id      uuid NOT NULL REFERENCES inventory.items (id),
    min_qty      numeric(14,3) NOT NULL CHECK (min_qty >= 0),
    max_qty      numeric(14,3) NOT NULL CHECK (max_qty >= min_qty),
    PRIMARY KEY (warehouse_id, item_id)
);

-- Existencia por bodega y lote. Solo la cambian los movimientos.
CREATE TABLE inventory.balances (
    warehouse_id uuid NOT NULL REFERENCES inventory.warehouses (id),
    lot_id       uuid NOT NULL REFERENCES inventory.lots (id),
    quantity     numeric(14,3) NOT NULL CHECK (quantity >= 0),
    PRIMARY KEY (warehouse_id, lot_id)
);

-- Costo promedio ponderado por bodega y producto.
CREATE TABLE inventory.costs (
    warehouse_id uuid NOT NULL REFERENCES inventory.warehouses (id),
    item_id      uuid NOT NULL REFERENCES inventory.items (id),
    quantity     numeric(14,3) NOT NULL CHECK (quantity >= 0),
    average_cost numeric(16,4) NOT NULL CHECK (average_cost >= 0),
    PRIMARY KEY (warehouse_id, item_id)
);

-- Kárdex: cada entrada y salida, con su costo. No se modifica ni se borra.
CREATE TABLE inventory.movements (
    id             bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    warehouse_id   uuid NOT NULL REFERENCES inventory.warehouses (id),
    item_id        uuid NOT NULL REFERENCES inventory.items (id),
    lot_id         uuid NOT NULL REFERENCES inventory.lots (id),
    kind           text NOT NULL CHECK (kind IN ('receipt', 'transfer_in', 'transfer_out', 'adjustment_in', 'adjustment_out', 'issue', 'return')),
    -- Positiva para entradas, negativa para salidas.
    quantity       numeric(14,3) NOT NULL CHECK (quantity <> 0),
    unit_cost      numeric(16,4) NOT NULL CHECK (unit_cost >= 0),
    total_cost     numeric(18,2) GENERATED ALWAYS AS (round(quantity * unit_cost, 2)) STORED,
    balance_after  numeric(14,3) NOT NULL CHECK (balance_after >= 0),
    average_after  numeric(16,4) NOT NULL CHECK (average_after >= 0),
    reference_type text CHECK (reference_type IN ('receipt', 'transfer', 'adjustment', 'dispensation', 'surgery')),
    reference_id   text,
    reason         text CHECK (reason IS NULL OR length(btrim(reason)) BETWEEN 3 AND 500),
    created_by     uuid NOT NULL REFERENCES identity.users (id),
    created_at     timestamptz NOT NULL,
    CHECK ((kind IN ('receipt', 'transfer_in', 'adjustment_in', 'return')) = (quantity > 0)),
    CHECK (kind NOT LIKE 'adjustment%' OR reason IS NOT NULL)
);
CREATE INDEX movements_item ON inventory.movements (warehouse_id, item_id, id);

CREATE FUNCTION inventory.reject_change() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'el kárdex es de solo inserción' USING ERRCODE = 'restrict_violation';
END;
$$;
CREATE TRIGGER movements_immutable BEFORE UPDATE OR DELETE ON inventory.movements
    FOR EACH ROW EXECUTE FUNCTION inventory.reject_change();
