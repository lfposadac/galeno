-- Dispensación de fórmulas médicas: qué se entregó de cada línea, de qué
-- lote y a qué costo, qué quedó pendiente y desde cuándo (Resolución 1604 de
-- 2013: lo pendiente se entrega en 48 horas), y las devoluciones. Todo es de
-- solo inserción.
CREATE SCHEMA pharmacy;

-- Un medicamento de control especial de muestra.
INSERT INTO reference.medications (code, dci, concentration, form, version) VALUES
    ('MUESTRA-007', 'Clonazepam', '2 mg', 'Tableta', 'muestra');

-- Auxiliar de farmacia: dispensa, pero no medicamentos de control especial.
ALTER TABLE access.role_assignments DROP CONSTRAINT role_assignments_role_check;
ALTER TABLE access.role_assignments ADD CONSTRAINT role_assignments_role_check CHECK (role IN (
    'doctor', 'nurse', 'nursing_assistant', 'lab_scientist', 'pharmacist', 'pharmacy_technician',
    'admissions', 'billing', 'claims_auditor', 'receivables', 'accounting',
    'purchasing', 'human_resources', 'legal', 'management', 'internal_audit',
    'system_admin'));

CREATE TABLE pharmacy.dispensations (
    id               uuid PRIMARY KEY,
    prescription_id  uuid NOT NULL REFERENCES records.prescriptions (id),
    patient_id       uuid NOT NULL REFERENCES patients.patients (id),
    site_id          uuid NOT NULL REFERENCES platform.sites (id),
    warehouse_id     uuid NOT NULL REFERENCES inventory.warehouses (id),
    -- Quién recibe: el paciente o quien reclama por él.
    received_by      text NOT NULL CHECK (length(btrim(received_by)) BETWEEN 3 AND 120),
    -- Número del recetario oficial o de la fórmula de control especial.
    control_document text CHECK (control_document IS NULL OR control_document ~ '^[A-Z0-9/.-]{3,30}$'),
    dispensed_by     uuid NOT NULL REFERENCES identity.users (id),
    dispensed_at     timestamptz NOT NULL
);
CREATE INDEX dispensations_prescription ON pharmacy.dispensations (prescription_id, dispensed_at);
CREATE INDEX dispensations_site ON pharmacy.dispensations (site_id, dispensed_at DESC);

-- Una fila por línea de la fórmula y lote. Cantidad cero: el paciente
-- reclamó y no había; desde ahí corre el plazo del pendiente.
CREATE TABLE pharmacy.dispensation_lines (
    id               uuid PRIMARY KEY,
    dispensation_id  uuid NOT NULL REFERENCES pharmacy.dispensations (id),
    prescription_id  uuid NOT NULL,
    line             integer NOT NULL,
    item_id          uuid REFERENCES inventory.items (id),
    lot_id           uuid REFERENCES inventory.lots (id),
    quantity         numeric(12,3) NOT NULL CHECK (quantity >= 0 AND quantity = trunc(quantity)),
    unit_cost        numeric(16,4) NOT NULL CHECK (unit_cost >= 0),
    total_cost       numeric(18,2) GENERATED ALWAYS AS (round(quantity * unit_cost, 2)) STORED,
    pending_after    numeric(12,3) NOT NULL CHECK (pending_after >= 0),
    FOREIGN KEY (prescription_id, line) REFERENCES records.prescription_items (prescription_id, line),
    CHECK ((quantity = 0) = (lot_id IS NULL)),
    CHECK ((lot_id IS NULL) = (item_id IS NULL))
);
CREATE INDEX dispensation_lines_prescription ON pharmacy.dispensation_lines (prescription_id, line);
CREATE INDEX dispensation_lines_dispensation ON pharmacy.dispensation_lines (dispensation_id);

-- Lo que el paciente devuelve sin usar vuelve al mismo lote al costo con que salió.
CREATE TABLE pharmacy.returns (
    id          uuid PRIMARY KEY,
    line_id     uuid NOT NULL REFERENCES pharmacy.dispensation_lines (id),
    quantity    numeric(12,3) NOT NULL CHECK (quantity > 0 AND quantity = trunc(quantity)),
    reason      text NOT NULL CHECK (length(btrim(reason)) BETWEEN 10 AND 500),
    returned_by uuid NOT NULL REFERENCES identity.users (id),
    returned_at timestamptz NOT NULL
);
CREATE INDEX returns_line ON pharmacy.returns (line_id);

CREATE FUNCTION pharmacy.reject_change() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'la dispensación es de solo inserción' USING ERRCODE = 'restrict_violation';
END;
$$;
CREATE TRIGGER dispensations_immutable BEFORE UPDATE OR DELETE ON pharmacy.dispensations
    FOR EACH ROW EXECUTE FUNCTION pharmacy.reject_change();
CREATE TRIGGER dispensation_lines_immutable BEFORE UPDATE OR DELETE ON pharmacy.dispensation_lines
    FOR EACH ROW EXECUTE FUNCTION pharmacy.reject_change();
CREATE TRIGGER returns_immutable BEFORE UPDATE OR DELETE ON pharmacy.returns
    FOR EACH ROW EXECUTE FUNCTION pharmacy.reject_change();
