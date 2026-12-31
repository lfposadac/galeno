-- Órdenes de procedimientos (CUPS) y fórmula médica.
--
-- La CUPS vigente es la de la Resolución 2706 de 2025 (Anexo 2, lista
-- tabular). Como con la CIE-10, esta migración solo siembra una muestra
-- marcada 'muestra'; la tabla oficial se carga del anexo con su versión.
-- Lo mismo vale para el listado de medicamentos (CUM del INVIMA).
--
-- Una orden o una fórmula se firma al crearla y no cambia ni se borra: si
-- sobra, se anula con un registro aparte que dice por qué.

CREATE TABLE reference.cups (
    code        text PRIMARY KEY CHECK (code ~ '^[0-9A-Z]{6}$'),
    description text NOT NULL CHECK (length(btrim(description)) BETWEEN 3 AND 300),
    version     text NOT NULL
);
INSERT INTO reference.cups (code, description, version) VALUES
    ('890201', 'Consulta de primera vez por medicina general', 'muestra'),
    ('890301', 'Consulta de control o de seguimiento por medicina general', 'muestra'),
    ('902210', 'Hemograma IV automatizado', 'muestra'),
    ('903841', 'Glucosa en suero u otro fluido diferente a orina', 'muestra'),
    ('903895', 'Creatinina en suero u otros fluidos', 'muestra'),
    ('907106', 'Uroanálisis', 'muestra'),
    ('871121', 'Radiografía de tórax (PA o AP y lateral, decúbito lateral, oblicuas o lateral)', 'muestra'),
    ('895100', 'Electrocardiograma de ritmo o de superficie', 'muestra');

CREATE TABLE reference.medications (
    code          text PRIMARY KEY CHECK (code ~ '^[A-Z0-9-]{3,30}$'),
    -- Denominación Común Internacional: la fórmula se escribe con el nombre genérico.
    dci           text NOT NULL CHECK (length(btrim(dci)) BETWEEN 2 AND 200),
    concentration text NOT NULL CHECK (length(btrim(concentration)) BETWEEN 1 AND 100),
    form          text NOT NULL CHECK (length(btrim(form)) BETWEEN 2 AND 100),
    version       text NOT NULL
);
INSERT INTO reference.medications (code, dci, concentration, form, version) VALUES
    ('MUESTRA-001', 'Acetaminofén', '500 mg', 'Tableta', 'muestra'),
    ('MUESTRA-002', 'Ibuprofeno', '400 mg', 'Tableta', 'muestra'),
    ('MUESTRA-003', 'Losartán potásico', '50 mg', 'Tableta', 'muestra'),
    ('MUESTRA-004', 'Metformina clorhidrato', '850 mg', 'Tableta', 'muestra'),
    ('MUESTRA-005', 'Amoxicilina', '500 mg', 'Cápsula', 'muestra'),
    ('MUESTRA-006', 'Sales de rehidratación oral', '27,9 g', 'Polvo para solución oral', 'muestra');

CREATE TABLE records.orders (
    id             uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    encounter_id   uuid NOT NULL REFERENCES encounters.encounters (id),
    patient_id     uuid NOT NULL REFERENCES patients.patients (id),
    author_id      uuid NOT NULL REFERENCES identity.users (id),
    cups_code      text NOT NULL REFERENCES reference.cups (code),
    cups_version   text NOT NULL,
    quantity       integer NOT NULL CHECK (quantity BETWEEN 1 AND 99),
    priority       text NOT NULL CHECK (priority IN ('routine', 'urgent')),
    diagnosis_code text NOT NULL REFERENCES reference.icd10 (code),
    indication     text NOT NULL CHECK (length(btrim(indication)) BETWEEN 3 AND 1000),
    created_at     timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX orders_patient ON records.orders (patient_id, created_at DESC);

CREATE TABLE records.prescriptions (
    id               uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    encounter_id     uuid NOT NULL REFERENCES encounters.encounters (id),
    patient_id       uuid NOT NULL REFERENCES patients.patients (id),
    site_id          uuid NOT NULL REFERENCES platform.sites (id),
    author_id        uuid NOT NULL REFERENCES identity.users (id),
    -- Lo que la norma pide ver en la fórmula, tal como era al firmarla.
    prescriber_name  text NOT NULL,
    prescriber_rethus text NOT NULL,
    user_type        text REFERENCES reference.user_types (code),
    diagnosis_code   text NOT NULL REFERENCES reference.icd10 (code),
    valid_until      date NOT NULL,
    notes            text CHECK (notes IS NULL OR length(btrim(notes)) BETWEEN 1 AND 1000),
    created_at       timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX prescriptions_patient ON records.prescriptions (patient_id, created_at DESC);

CREATE TABLE records.prescription_items (
    prescription_id    uuid NOT NULL REFERENCES records.prescriptions (id),
    line               integer NOT NULL CHECK (line BETWEEN 1 AND 20),
    medication_code    text NOT NULL REFERENCES reference.medications (code),
    medication_version text NOT NULL,
    dci                text NOT NULL,
    concentration      text NOT NULL,
    form               text NOT NULL,
    route              text NOT NULL CHECK (route IN ('oral', 'sublingual', 'topical', 'inhaled', 'intravenous', 'intramuscular', 'subcutaneous', 'rectal', 'vaginal', 'ophthalmic', 'otic', 'nasal')),
    dose               text NOT NULL CHECK (length(btrim(dose)) BETWEEN 1 AND 60),
    frequency_hours    integer NOT NULL CHECK (frequency_hours BETWEEN 1 AND 168),
    duration_days      integer NOT NULL CHECK (duration_days BETWEEN 1 AND 365),
    total_units        integer NOT NULL CHECK (total_units BETWEEN 1 AND 9999),
    total_units_words  text NOT NULL,
    indications        text CHECK (indications IS NULL OR length(btrim(indications)) BETWEEN 1 AND 500),
    PRIMARY KEY (prescription_id, line)
);

-- Anular no borra: deja el motivo, quién y cuándo. Una sola anulación por registro.
CREATE TABLE records.cancellations (
    target_type  text NOT NULL CHECK (target_type IN ('order', 'prescription')),
    target_id    uuid NOT NULL,
    reason       text NOT NULL CHECK (length(btrim(reason)) BETWEEN 10 AND 500),
    cancelled_by uuid NOT NULL REFERENCES identity.users (id),
    cancelled_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (target_type, target_id)
);

CREATE FUNCTION records.reject_change() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'registro clínico firmado: no se modifica ni se borra (%)', TG_TABLE_NAME
        USING ERRCODE = 'restrict_violation';
END;
$$;
CREATE TRIGGER orders_immutable BEFORE UPDATE OR DELETE ON records.orders
    FOR EACH ROW EXECUTE FUNCTION records.reject_change();
CREATE TRIGGER prescriptions_immutable BEFORE UPDATE OR DELETE ON records.prescriptions
    FOR EACH ROW EXECUTE FUNCTION records.reject_change();
CREATE TRIGGER prescription_items_immutable BEFORE UPDATE OR DELETE ON records.prescription_items
    FOR EACH ROW EXECUTE FUNCTION records.reject_change();
CREATE TRIGGER cancellations_immutable BEFORE UPDATE OR DELETE ON records.cancellations
    FOR EACH ROW EXECUTE FUNCTION records.reject_change();
