-- Laboratorio clínico: catálogo de exámenes con su muestra, parámetros y
-- valores de referencia por sexo y edad (tablas versionadas; esta migración
-- siembra una muestra marcada 'muestra', que no es referencia clínica), toma y
-- rechazo de muestras con número de accesión, y resultados por versión que
-- valida bacteriología. Un resultado validado no cambia: se corrige con una
-- versión nueva que explica por qué.

-- Las órdenes guardan su sede, para que laboratorio vea solo las suyas.
ALTER TABLE records.orders ADD COLUMN site_id uuid REFERENCES platform.sites (id);
ALTER TABLE records.orders DISABLE TRIGGER orders_immutable;
UPDATE records.orders o SET site_id = e.site_id FROM encounters.encounters e WHERE e.id = o.encounter_id;
ALTER TABLE records.orders ENABLE TRIGGER orders_immutable;
ALTER TABLE records.orders ALTER COLUMN site_id SET NOT NULL;
CREATE INDEX orders_site ON records.orders (site_id, created_at DESC);

INSERT INTO reference.cups (code, description, version) VALUES
    ('906249', 'Virus de inmunodeficiencia humana 1 y 2, anticuerpos', 'muestra');

CREATE TABLE reference.lab_tests (
    cups_code        text PRIMARY KEY REFERENCES reference.cups (code),
    area             text NOT NULL CHECK (area IN ('hematology', 'chemistry', 'urinalysis', 'immunology', 'microbiology')),
    specimen         text NOT NULL,
    container        text NOT NULL,
    conditions       text,
    -- Evento de notificación obligatoria (SIVIGILA) y consentimiento informado.
    notifiable       boolean NOT NULL DEFAULT false,
    consent_required boolean NOT NULL DEFAULT false,
    version          text NOT NULL
);

CREATE TABLE reference.lab_parameters (
    cups_code text NOT NULL REFERENCES reference.lab_tests (cups_code),
    code      text NOT NULL CHECK (code ~ '^[A-Z0-9_]{1,20}$'),
    name      text NOT NULL,
    unit      text,
    kind      text NOT NULL CHECK (kind IN ('numeric', 'text')),
    decimals  integer NOT NULL DEFAULT 0 CHECK (decimals BETWEEN 0 AND 4),
    -- Para los de texto: valores permitidos, separados por «|».
    options   text,
    position  integer NOT NULL,
    PRIMARY KEY (cups_code, code)
);

-- Valores de referencia y críticos por sexo (NULL: ambos) y edad en días.
CREATE TABLE reference.lab_ranges (
    id            bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    cups_code     text NOT NULL,
    parameter     text NOT NULL,
    sex           text CHECK (sex IN ('M', 'F')),
    age_min_days  integer NOT NULL DEFAULT 0,
    age_max_days  integer NOT NULL DEFAULT 54750,
    low           numeric(12,4),
    high          numeric(12,4),
    critical_low  numeric(12,4),
    critical_high numeric(12,4),
    version       text NOT NULL,
    FOREIGN KEY (cups_code, parameter) REFERENCES reference.lab_parameters (cups_code, code),
    CHECK (age_max_days >= age_min_days)
);

INSERT INTO reference.lab_tests (cups_code, area, specimen, container, conditions, notifiable, consent_required, version) VALUES
    ('902210', 'hematology', 'Sangre total', 'Tubo tapa lila (EDTA)', NULL, false, false, 'muestra'),
    ('903841', 'chemistry', 'Suero', 'Tubo tapa roja o amarilla', 'Ayuno de 8 horas', false, false, 'muestra'),
    ('903895', 'chemistry', 'Suero', 'Tubo tapa roja o amarilla', NULL, false, false, 'muestra'),
    ('907106', 'urinalysis', 'Orina', 'Frasco estéril', 'Primera orina de la mañana, chorro medio', false, false, 'muestra'),
    ('906249', 'immunology', 'Suero', 'Tubo tapa roja o amarilla', 'Asesoría antes y después de la prueba', true, true, 'muestra');

INSERT INTO reference.lab_parameters (cups_code, code, name, unit, kind, decimals, options, position) VALUES
    ('902210', 'HGB', 'Hemoglobina', 'g/dL', 'numeric', 1, NULL, 1),
    ('902210', 'HCT', 'Hematocrito', '%', 'numeric', 1, NULL, 2),
    ('902210', 'WBC', 'Leucocitos', '10³/µL', 'numeric', 1, NULL, 3),
    ('902210', 'PLT', 'Plaquetas', '10³/µL', 'numeric', 0, NULL, 4),
    ('903841', 'GLU', 'Glucosa', 'mg/dL', 'numeric', 0, NULL, 1),
    ('903895', 'CREA', 'Creatinina', 'mg/dL', 'numeric', 2, NULL, 1),
    ('907106', 'COLOR', 'Color', NULL, 'text', 0, 'Amarillo|Ámbar|Rojizo|Otro', 1),
    ('907106', 'PH', 'pH', NULL, 'numeric', 1, NULL, 2),
    ('907106', 'SG', 'Densidad', NULL, 'numeric', 3, NULL, 3),
    ('907106', 'PRO', 'Proteínas', NULL, 'text', 0, 'Negativo|Trazas|+|++|+++', 4),
    ('907106', 'NIT', 'Nitritos', NULL, 'text', 0, 'Negativo|Positivo', 5),
    ('906249', 'HIV', 'Anticuerpos VIH 1 y 2', NULL, 'text', 0, 'No reactivo|Reactivo|Indeterminado', 1);

INSERT INTO reference.lab_ranges (cups_code, parameter, sex, age_min_days, age_max_days, low, high, critical_low, critical_high, version) VALUES
    ('902210', 'HGB', 'M', 6570, 54750, 13.5, 17.5, 7, 20, 'muestra'),
    ('902210', 'HGB', 'F', 6570, 54750, 12.0, 15.5, 7, 20, 'muestra'),
    ('902210', 'HGB', NULL, 365, 6569, 11.5, 15.5, 7, 20, 'muestra'),
    ('902210', 'HCT', 'M', 6570, 54750, 41, 53, NULL, NULL, 'muestra'),
    ('902210', 'HCT', 'F', 6570, 54750, 36, 46, NULL, NULL, 'muestra'),
    ('902210', 'WBC', NULL, 6570, 54750, 4.5, 11.0, 2, 30, 'muestra'),
    ('902210', 'PLT', NULL, 0, 54750, 150, 450, 50, 1000, 'muestra'),
    ('903841', 'GLU', NULL, 6570, 54750, 70, 99, 50, 400, 'muestra'),
    ('903895', 'CREA', 'M', 6570, 54750, 0.70, 1.30, NULL, 10, 'muestra'),
    ('903895', 'CREA', 'F', 6570, 54750, 0.60, 1.10, NULL, 10, 'muestra'),
    ('907106', 'PH', NULL, 0, 54750, 5.0, 8.0, NULL, NULL, 'muestra'),
    ('907106', 'SG', NULL, 0, 54750, 1.005, 1.030, NULL, NULL, 'muestra');

CREATE SCHEMA lab;

CREATE TABLE lab.samples (
    id               uuid PRIMARY KEY,
    order_id         uuid NOT NULL REFERENCES records.orders (id),
    patient_id       uuid NOT NULL REFERENCES patients.patients (id),
    encounter_id     uuid NOT NULL REFERENCES encounters.encounters (id),
    site_id          uuid NOT NULL REFERENCES platform.sites (id),
    cups_code        text NOT NULL REFERENCES reference.lab_tests (cups_code),
    accession        text NOT NULL UNIQUE CHECK (accession ~ '^L[0-9]{6}-[0-9]{4,}$'),
    specimen         text NOT NULL,
    container        text NOT NULL,
    consent_by       text CHECK (consent_by IS NULL OR length(btrim(consent_by)) BETWEEN 3 AND 120),
    collected_by     uuid NOT NULL REFERENCES identity.users (id),
    collected_at     timestamptz NOT NULL,
    status           text NOT NULL DEFAULT 'received' CHECK (status IN ('received', 'rejected', 'preliminary', 'validated')),
    rejected_reason  text CHECK (rejected_reason IS NULL OR length(btrim(rejected_reason)) BETWEEN 10 AND 500),
    rejected_by      uuid REFERENCES identity.users (id),
    rejected_at      timestamptz,
    CHECK ((status = 'rejected') = (rejected_reason IS NOT NULL AND rejected_at IS NOT NULL))
);
-- Una orden tiene a lo sumo una muestra vigente; tras un rechazo se toma otra.
CREATE UNIQUE INDEX samples_one_live ON lab.samples (order_id) WHERE status <> 'rejected';
CREATE INDEX samples_site ON lab.samples (site_id, collected_at DESC);
CREATE INDEX samples_patient ON lab.samples (patient_id, collected_at DESC);

CREATE TABLE lab.results (
    id                 uuid PRIMARY KEY,
    sample_id          uuid NOT NULL REFERENCES lab.samples (id),
    version            integer NOT NULL CHECK (version >= 1),
    entered_by         uuid NOT NULL REFERENCES identity.users (id),
    entered_at         timestamptz NOT NULL,
    comment            text CHECK (comment IS NULL OR length(btrim(comment)) BETWEEN 1 AND 1000),
    correction_reason  text CHECK (correction_reason IS NULL OR length(btrim(correction_reason)) BETWEEN 10 AND 500),
    validated_by       uuid REFERENCES identity.users (id),
    validated_at       timestamptz,
    critical_notified_to text CHECK (critical_notified_to IS NULL OR length(btrim(critical_notified_to)) BETWEEN 3 AND 120),
    UNIQUE (sample_id, version),
    CHECK ((version = 1) = (correction_reason IS NULL)),
    CHECK ((validated_by IS NULL) = (validated_at IS NULL))
);

CREATE TABLE lab.result_values (
    result_id     uuid NOT NULL REFERENCES lab.results (id),
    parameter     text NOT NULL,
    numeric_value numeric(14,4),
    text_value    text CHECK (text_value IS NULL OR length(btrim(text_value)) BETWEEN 1 AND 200),
    unit          text,
    low           numeric(12,4),
    high          numeric(12,4),
    flag          text CHECK (flag IN ('LL', 'L', 'N', 'H', 'HH')),
    range_version text,
    PRIMARY KEY (result_id, parameter),
    CHECK ((numeric_value IS NULL) <> (text_value IS NULL))
);

-- Un resultado solo cambia para validarlo, una vez; sus valores no cambian.
CREATE FUNCTION lab.protect_result() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'DELETE' OR OLD.validated_at IS NOT NULL
        OR NEW.id <> OLD.id OR NEW.sample_id <> OLD.sample_id OR NEW.version <> OLD.version
        OR NEW.entered_by <> OLD.entered_by OR NEW.entered_at <> OLD.entered_at
        OR NEW.comment IS DISTINCT FROM OLD.comment OR NEW.correction_reason IS DISTINCT FROM OLD.correction_reason THEN
        RAISE EXCEPTION 'un resultado de laboratorio solo se valida una vez y no cambia' USING ERRCODE = 'restrict_violation';
    END IF;
    RETURN NEW;
END;
$$;
CREATE TRIGGER results_protected BEFORE UPDATE OR DELETE ON lab.results
    FOR EACH ROW EXECUTE FUNCTION lab.protect_result();
CREATE TRIGGER result_values_immutable BEFORE UPDATE OR DELETE ON lab.result_values
    FOR EACH ROW EXECUTE FUNCTION records.reject_change();
