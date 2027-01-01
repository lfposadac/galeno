-- Imágenes diagnósticas: catálogo de estudios con su modalidad, realización
-- del estudio por el tecnólogo (con número de accesión y el StudyInstanceUID
-- del PACS), e informe firmado por el médico, que no cambia: se amplía o
-- corrige con una versión nueva que dice por qué.

-- Tecnólogo de imágenes: realiza estudios, no ve la historia clínica.
ALTER TABLE access.role_assignments DROP CONSTRAINT role_assignments_role_check;
ALTER TABLE access.role_assignments ADD CONSTRAINT role_assignments_role_check CHECK (role IN (
    'doctor', 'nurse', 'nursing_assistant', 'lab_scientist', 'pharmacist', 'pharmacy_technician', 'imaging_technologist',
    'admissions', 'billing', 'claims_auditor', 'receivables', 'accounting',
    'purchasing', 'human_resources', 'legal', 'management', 'internal_audit',
    'system_admin'));

INSERT INTO reference.cups (code, description, version) VALUES
    ('879111', 'Tomografía computada de cráneo simple', 'muestra'),
    ('881302', 'Ecografía de abdomen total', 'muestra');

CREATE TABLE reference.imaging_studies (
    cups_code text PRIMARY KEY REFERENCES reference.cups (code),
    modality  text NOT NULL CHECK (modality IN ('CR', 'CT', 'US', 'MR', 'MG', 'XA')),
    body_part text NOT NULL,
    -- Radiación ionizante: el estudio registra la dosis.
    ionizing  boolean NOT NULL,
    version   text NOT NULL
);
INSERT INTO reference.imaging_studies (cups_code, modality, body_part, ionizing, version) VALUES
    ('871121', 'CR', 'Tórax', true, 'muestra'),
    ('879111', 'CT', 'Cráneo', true, 'muestra'),
    ('881302', 'US', 'Abdomen', false, 'muestra');

CREATE SCHEMA imaging;

CREATE TABLE imaging.studies (
    id             uuid PRIMARY KEY,
    order_id       uuid NOT NULL REFERENCES records.orders (id),
    patient_id     uuid NOT NULL REFERENCES patients.patients (id),
    encounter_id   uuid NOT NULL REFERENCES encounters.encounters (id),
    site_id        uuid NOT NULL REFERENCES platform.sites (id),
    cups_code      text NOT NULL REFERENCES reference.imaging_studies (cups_code),
    accession      text NOT NULL UNIQUE CHECK (accession ~ '^I[0-9]{6}-[0-9]{4,}$'),
    modality       text NOT NULL,
    -- DICOM: StudyInstanceUID del estudio en el PACS (hasta 64 caracteres, dígitos y puntos).
    study_uid      text UNIQUE CHECK (study_uid IS NULL OR study_uid ~ '^[0-9]+(\.[0-9]+)*$' AND length(study_uid) <= 64),
    technique      text CHECK (technique IS NULL OR length(btrim(technique)) BETWEEN 3 AND 500),
    -- Dosis en mGy (producto dosis-área o CTDIvol, según la modalidad).
    dose_mgy       numeric(10,3) CHECK (dose_mgy IS NULL OR dose_mgy >= 0),
    performed_by   uuid NOT NULL REFERENCES identity.users (id),
    performed_at   timestamptz NOT NULL,
    UNIQUE (order_id)
);
CREATE INDEX studies_site ON imaging.studies (site_id, performed_at DESC);
CREATE INDEX studies_patient ON imaging.studies (patient_id, performed_at DESC);

CREATE TABLE imaging.reports (
    id          uuid PRIMARY KEY,
    study_id    uuid NOT NULL REFERENCES imaging.studies (id),
    version     integer NOT NULL CHECK (version >= 1),
    author_id   uuid NOT NULL REFERENCES identity.users (id),
    findings    text NOT NULL CHECK (length(btrim(findings)) BETWEEN 10 AND 8000),
    impression  text NOT NULL CHECK (length(btrim(impression)) BETWEEN 3 AND 2000),
    reason      text CHECK (reason IS NULL OR length(btrim(reason)) BETWEEN 10 AND 500),
    signed_at   timestamptz NOT NULL,
    UNIQUE (study_id, version),
    CHECK ((version = 1) = (reason IS NULL))
);

CREATE TRIGGER studies_immutable BEFORE UPDATE OR DELETE ON imaging.studies
    FOR EACH ROW EXECUTE FUNCTION records.reject_change();
CREATE TRIGGER reports_immutable BEFORE UPDATE OR DELETE ON imaging.reports
    FOR EACH ROW EXECUTE FUNCTION records.reject_change();
