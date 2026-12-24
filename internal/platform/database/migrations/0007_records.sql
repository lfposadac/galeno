-- Historia clínica: notas por atención, firmadas e inmutables, con
-- diagnósticos CIE-10. Una corrección es una nota nueva que reemplaza a la
-- anterior y dice por qué (Ley 2015 de 2020); la anterior sigue ahí.

-- CIE-10 en el formato de 4 caracteres sin punto de las tablas de SISPRO.
-- Esta migración solo siembra una muestra; la tabla completa se carga de la
-- fuente oficial con su versión.
CREATE TABLE reference.icd10 (
    code        text PRIMARY KEY CHECK (code ~ '^[A-Z][0-9]{2}[0-9X]$'),
    description text NOT NULL,
    version     text NOT NULL
);

INSERT INTO reference.icd10 (code, description, version) VALUES
    ('A09X', 'Diarrea y gastroenteritis de presunto origen infeccioso', 'muestra'),
    ('E119', 'Diabetes mellitus no insulinodependiente, sin mención de complicación', 'muestra'),
    ('I10X', 'Hipertensión esencial (primaria)', 'muestra'),
    ('J069', 'Infección aguda de las vías respiratorias superiores, no especificada', 'muestra'),
    ('K297', 'Gastritis, no especificada', 'muestra'),
    ('R51X', 'Cefalea', 'muestra');

CREATE SCHEMA IF NOT EXISTS records;

CREATE TABLE records.notes (
    id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    encounter_id uuid NOT NULL REFERENCES encounters.encounters (id),
    patient_id   uuid NOT NULL REFERENCES patients.patients (id),
    author_id    uuid NOT NULL REFERENCES identity.users (id),
    kind         text NOT NULL CHECK (kind IN ('consultation', 'evolution', 'nursing')),
    -- Secciones de la nota (motivo, enfermedad actual, examen, análisis, plan…).
    content      jsonb NOT NULL CHECK (jsonb_typeof(content) = 'object'),
    status       text NOT NULL DEFAULT 'draft' CHECK (status IN ('draft', 'signed')),
    created_at   timestamptz NOT NULL DEFAULT now(),
    signed_at    timestamptz,
    -- Corrección: esta nota reemplaza a otra firmada.
    supersedes   uuid UNIQUE REFERENCES records.notes (id),
    amend_reason text CHECK (amend_reason IS NULL OR length(btrim(amend_reason)) BETWEEN 10 AND 500),
    CONSTRAINT notes_signed_fields CHECK ((status = 'signed') = (signed_at IS NOT NULL)),
    CONSTRAINT notes_amendment CHECK ((supersedes IS NULL) = (amend_reason IS NULL))
);
CREATE INDEX notes_patient ON records.notes (patient_id, created_at DESC);
CREATE INDEX notes_encounter ON records.notes (encounter_id);

CREATE TABLE records.diagnoses (
    id      uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    note_id uuid NOT NULL REFERENCES records.notes (id),
    code    text NOT NULL REFERENCES reference.icd10 (code),
    -- Principal o relacionado; impresión diagnóstica o confirmado (nuevo o repetido).
    role    text NOT NULL CHECK (role IN ('principal', 'related')),
    type    text NOT NULL CHECK (type IN ('presumptive', 'confirmed_new', 'confirmed_repeat')),
    CONSTRAINT diagnoses_unique UNIQUE (note_id, code)
);
CREATE UNIQUE INDEX diagnoses_one_principal ON records.diagnoses (note_id) WHERE role = 'principal';

-- Una nota firmada no cambia ni se borra, y sus diagnósticos tampoco.
CREATE FUNCTION records.protect_signed() RETURNS trigger
LANGUAGE plpgsql AS $$
DECLARE
    note_status text;
BEGIN
    IF TG_TABLE_NAME = 'notes' THEN
        IF OLD.status = 'signed' THEN
            RAISE EXCEPTION 'una nota firmada no se modifica ni se borra: se corrige con una nota nueva';
        END IF;
    ELSE
        SELECT status INTO note_status FROM records.notes WHERE id = coalesce(OLD.note_id, NEW.note_id);
        IF note_status = 'signed' THEN
            RAISE EXCEPTION 'los diagnósticos de una nota firmada no cambian';
        END IF;
    END IF;
    IF TG_OP = 'DELETE' THEN
        RETURN OLD;
    END IF;
    RETURN NEW;
END
$$;

CREATE TRIGGER notes_protect_signed BEFORE UPDATE OR DELETE ON records.notes
    FOR EACH ROW EXECUTE FUNCTION records.protect_signed();
CREATE TRIGGER diagnoses_protect_signed BEFORE INSERT OR UPDATE OR DELETE ON records.diagnoses
    FOR EACH ROW EXECUTE FUNCTION records.protect_signed();
