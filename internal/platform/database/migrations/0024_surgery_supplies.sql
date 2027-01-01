-- Carro quirúrgico y hoja de gastos. Una plantilla dice qué insumos lleva un
-- procedimiento CUPS en la sede; la hoja de gastos registra lo que se usó en
-- cada cirugía, de qué bodega y lote y a qué costo, y lo que volvió sin usar.
-- Cada consumo sale del kárdex en la misma transacción y queda como cargo de
-- la atención para la cuenta del paciente.
CREATE TABLE surgery.kits (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    site_id    uuid NOT NULL REFERENCES platform.sites (id),
    cups_code  text NOT NULL REFERENCES reference.cups (code),
    name       text NOT NULL CHECK (length(btrim(name)) BETWEEN 3 AND 120),
    updated_by uuid NOT NULL REFERENCES identity.users (id),
    updated_at timestamptz NOT NULL,
    UNIQUE (site_id, cups_code)
);

CREATE TABLE surgery.kit_items (
    kit_id   uuid NOT NULL REFERENCES surgery.kits (id) ON DELETE CASCADE,
    item_id  uuid NOT NULL REFERENCES inventory.items (id),
    quantity numeric(12,3) NOT NULL CHECK (quantity > 0),
    PRIMARY KEY (kit_id, item_id)
);

-- Hoja de gastos: cantidad positiva para lo usado y negativa para lo que
-- vuelve a la bodega, que apunta a la línea de la que sale.
CREATE TABLE surgery.supplies (
    id           uuid PRIMARY KEY,
    surgery_id   uuid NOT NULL REFERENCES surgery.surgeries (id),
    encounter_id uuid NOT NULL REFERENCES encounters.encounters (id),
    patient_id   uuid NOT NULL REFERENCES patients.patients (id),
    warehouse_id uuid NOT NULL REFERENCES inventory.warehouses (id),
    item_id      uuid NOT NULL REFERENCES inventory.items (id),
    lot_id       uuid NOT NULL REFERENCES inventory.lots (id),
    quantity     numeric(12,3) NOT NULL CHECK (quantity <> 0),
    unit_cost    numeric(16,4) NOT NULL CHECK (unit_cost >= 0),
    total_cost   numeric(18,2) GENERATED ALWAYS AS (round(quantity * unit_cost, 2)) STORED,
    returns_of   uuid REFERENCES surgery.supplies (id),
    reason       text CHECK (reason IS NULL OR length(btrim(reason)) BETWEEN 10 AND 500),
    recorded_by  uuid NOT NULL REFERENCES identity.users (id),
    recorded_at  timestamptz NOT NULL,
    CHECK ((quantity < 0) = (returns_of IS NOT NULL)),
    CHECK ((quantity < 0) = (reason IS NOT NULL))
);
CREATE INDEX supplies_surgery ON surgery.supplies (surgery_id, recorded_at);
CREATE INDEX supplies_encounter ON surgery.supplies (encounter_id);

CREATE TRIGGER supplies_immutable BEFORE UPDATE OR DELETE ON surgery.supplies
    FOR EACH ROW EXECUTE FUNCTION records.reject_change();
