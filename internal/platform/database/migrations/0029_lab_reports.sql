-- Plantillas de informe de laboratorio: cultivo con aislamientos y
-- antibiograma (microbiología) y descripción macroscópica, microscópica y
-- diagnóstico (patología). Los exámenes y antibióticos son datos de muestra.

INSERT INTO reference.cups (code, description, version) VALUES
    ('901235', 'Urocultivo con recuento de colonias y antibiograma', 'muestra'),
    ('898101', 'Estudio de patología quirúrgica en biopsia', 'muestra');

ALTER TABLE reference.lab_tests DROP CONSTRAINT lab_tests_area_check;
ALTER TABLE reference.lab_tests ADD CONSTRAINT lab_tests_area_check
    CHECK (area IN ('hematology', 'chemistry', 'urinalysis', 'immunology', 'microbiology', 'pathology'));
-- values: parámetros con rangos; culture: crecimiento, aislamientos y
-- antibiograma; pathology: descripción por secciones.
ALTER TABLE reference.lab_tests ADD COLUMN report_kind text NOT NULL DEFAULT 'values'
    CHECK (report_kind IN ('values', 'culture', 'pathology'));

INSERT INTO reference.lab_tests (cups_code, area, specimen, container, conditions, notifiable, consent_required, version, report_kind) VALUES
    ('901235', 'microbiology', 'Orina', 'Frasco estéril', 'Chorro medio, antes de iniciar el antibiótico', false, false, 'muestra', 'culture'),
    ('898101', 'pathology', 'Tejido', 'Frasco con formol al 10 %', 'Rotulado con el sitio anatómico', false, false, 'muestra', 'pathology');
INSERT INTO reference.lab_parameters (cups_code, code, name, unit, kind, decimals, options, position) VALUES
    ('901235', 'GROWTH', 'Crecimiento', NULL, 'text', 0, 'Sin crecimiento|Crecimiento', 1);

CREATE TABLE reference.antibiotics (
    code    text PRIMARY KEY CHECK (code ~ '^[A-Z]{2,5}$'),
    name    text NOT NULL,
    version text NOT NULL
);
INSERT INTO reference.antibiotics (code, name, version) VALUES
    ('AMP', 'Ampicilina', 'muestra'), ('AMC', 'Amoxicilina/ácido clavulánico', 'muestra'), ('CXM', 'Cefuroxima', 'muestra'),
    ('CRO', 'Ceftriaxona', 'muestra'), ('CIP', 'Ciprofloxacina', 'muestra'), ('GEN', 'Gentamicina', 'muestra'),
    ('NIT', 'Nitrofurantoína', 'muestra'), ('SXT', 'Trimetoprim/sulfametoxazol', 'muestra'), ('MEM', 'Meropenem', 'muestra');

-- Microorganismos aislados en un cultivo.
CREATE TABLE lab.isolates (
    result_id uuid NOT NULL REFERENCES lab.results (id),
    position  integer NOT NULL CHECK (position BETWEEN 1 AND 5),
    organism  text NOT NULL CHECK (length(btrim(organism)) BETWEEN 3 AND 120),
    count     text NOT NULL CHECK (length(btrim(count)) BETWEEN 1 AND 40),
    PRIMARY KEY (result_id, position)
);

-- Antibiograma: interpretación (sensible, intermedio, resistente) y CIM.
CREATE TABLE lab.susceptibilities (
    result_id      uuid NOT NULL,
    position       integer NOT NULL,
    antibiotic     text NOT NULL REFERENCES reference.antibiotics (code),
    mic            numeric(10,3) CHECK (mic IS NULL OR mic > 0),
    interpretation text NOT NULL CHECK (interpretation IN ('S', 'I', 'R')),
    PRIMARY KEY (result_id, position, antibiotic),
    FOREIGN KEY (result_id, position) REFERENCES lab.isolates (result_id, position)
);

-- Descripción de patología por secciones.
CREATE TABLE lab.narratives (
    result_id uuid NOT NULL REFERENCES lab.results (id),
    section   text NOT NULL CHECK (section IN ('macroscopic', 'microscopic', 'diagnosis')),
    body      text NOT NULL CHECK (length(btrim(body)) BETWEEN 3 AND 4000),
    PRIMARY KEY (result_id, section)
);

CREATE TRIGGER isolates_immutable BEFORE UPDATE OR DELETE ON lab.isolates
    FOR EACH ROW EXECUTE FUNCTION records.reject_change();
CREATE TRIGGER susceptibilities_immutable BEFORE UPDATE OR DELETE ON lab.susceptibilities
    FOR EACH ROW EXECUTE FUNCTION records.reject_change();
CREATE TRIGGER narratives_immutable BEFORE UPDATE OR DELETE ON lab.narratives
    FOR EACH ROW EXECUTE FUNCTION records.reject_change();
