-- Cirugía: salas, programación con su equipo, estados (programada, en sala,
-- cumplida, cancelada con motivo), descripción quirúrgica y registro de
-- anestesia con los datos del anexo técnico 1 de la Resolución 2284 de 2023
-- (sustituido por la Resolución 1885 de 2024, numerales 4 y 5).

CREATE SCHEMA IF NOT EXISTS surgery;

-- Documento de identidad del profesional: lo piden la descripción quirúrgica,
-- el registro de anestesia y la epicrisis.
ALTER TABLE encounters.practitioners
    ADD COLUMN document_type   text CHECK (document_type IN ('CC', 'CE', 'PA', 'PE', 'PT', 'DE', 'CD')),
    ADD COLUMN document_number text CHECK (document_number ~ '^[A-Z0-9-]{3,20}$'),
    ADD CONSTRAINT practitioners_document CHECK ((document_type IS NULL) = (document_number IS NULL));

-- Diagnósticos y procedimientos quirúrgicos de muestra (no vienen de las tablas oficiales).
INSERT INTO reference.icd10 (code, description, version) VALUES
    ('K358', 'Apendicitis aguda, otra y la no especificada', 'muestra'),
    ('K802', 'Cálculo de la vesícula biliar sin colecistitis', 'muestra'),
    ('K409', 'Hernia inguinal unilateral o no especificada, sin obstrucción ni gangrena', 'muestra'),
    ('S720', 'Fractura del cuello del fémur', 'muestra')
ON CONFLICT (code) DO NOTHING;

INSERT INTO reference.cups (code, description, version) VALUES
    ('470101', 'Apendicectomía por laparotomía', 'muestra'),
    ('472101', 'Apendicectomía por laparoscopia', 'muestra'),
    ('512301', 'Colecistectomía por laparoscopia', 'muestra'),
    ('530101', 'Herniorrafia inguinal unilateral', 'muestra'),
    ('740101', 'Cesárea segmentaria transperitoneal', 'muestra'),
    ('793501', 'Reducción abierta de fractura de fémur con fijación interna', 'muestra')
ON CONFLICT (code) DO NOTHING;

CREATE TABLE surgery.rooms (
    id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    site_id       uuid NOT NULL REFERENCES platform.sites (id),
    code          text NOT NULL CHECK (code ~ '^[A-Z0-9-]{1,20}$'),
    name          text NOT NULL CHECK (length(btrim(name)) BETWEEN 2 AND 120),
    -- Horas de funcionamiento por día: la base del porcentaje de ocupación.
    hours_per_day integer NOT NULL DEFAULT 12 CHECK (hours_per_day BETWEEN 1 AND 24),
    active        boolean NOT NULL DEFAULT true,
    created_at    timestamptz NOT NULL,
    UNIQUE (site_id, code)
);

CREATE TABLE surgery.surgeries (
    id              uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    encounter_id    uuid NOT NULL REFERENCES encounters.encounters (id),
    patient_id      uuid NOT NULL REFERENCES patients.patients (id),
    site_id         uuid NOT NULL REFERENCES platform.sites (id),
    room_id         uuid NOT NULL REFERENCES surgery.rooms (id),
    priority        text NOT NULL CHECK (priority IN ('elective', 'urgent', 'emergency')),
    scheduled_start timestamptz NOT NULL,
    scheduled_end   timestamptz NOT NULL,
    pre_diagnosis   text NOT NULL REFERENCES reference.icd10 (code),
    status          text NOT NULL DEFAULT 'scheduled' CHECK (status IN ('scheduled', 'in_progress', 'completed', 'cancelled')),
    started_at      timestamptz,
    ended_at        timestamptz,
    cancelled_at    timestamptz,
    cancelled_by    uuid REFERENCES identity.users (id),
    cancel_reason   text CHECK (cancel_reason IS NULL OR length(btrim(cancel_reason)) BETWEEN 10 AND 500),
    created_by      uuid NOT NULL REFERENCES identity.users (id),
    created_at      timestamptz NOT NULL,
    CHECK (scheduled_end > scheduled_start AND scheduled_end <= scheduled_start + interval '24 hours'),
    CHECK ((status = 'cancelled') = (cancelled_at IS NOT NULL AND cancel_reason IS NOT NULL)),
    CHECK ((status IN ('in_progress', 'completed')) = (started_at IS NOT NULL)),
    CHECK ((status = 'completed') = (ended_at IS NOT NULL)),
    CHECK (ended_at IS NULL OR ended_at > started_at),
    -- Una sala no tiene dos cirugías a la vez.
    EXCLUDE USING gist (room_id WITH =, tstzrange(scheduled_start, scheduled_end) WITH &&) WHERE (status <> 'cancelled')
);
CREATE INDEX surgeries_site_day ON surgery.surgeries (site_id, scheduled_start);
CREATE INDEX surgeries_encounter ON surgery.surgeries (encounter_id);

CREATE TABLE surgery.procedures (
    surgery_id   uuid NOT NULL REFERENCES surgery.surgeries (id),
    line         integer NOT NULL CHECK (line BETWEEN 1 AND 10),
    cups_code    text NOT NULL REFERENCES reference.cups (code),
    cups_version text NOT NULL,
    PRIMARY KEY (surgery_id, line),
    UNIQUE (surgery_id, cups_code)
);

CREATE TABLE surgery.team (
    surgery_id uuid NOT NULL REFERENCES surgery.surgeries (id),
    user_id    uuid NOT NULL REFERENCES identity.users (id),
    role       text NOT NULL CHECK (role IN ('surgeon', 'assistant', 'anesthesiologist', 'instrument', 'circulating')),
    PRIMARY KEY (surgery_id, user_id)
);
CREATE UNIQUE INDEX team_one_surgeon ON surgery.team (surgery_id) WHERE role = 'surgeon';

-- Descripción quirúrgica (numeral 4): la escribe el cirujano al terminar.
CREATE TABLE surgery.descriptions (
    id                uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    surgery_id        uuid NOT NULL REFERENCES surgery.surgeries (id),
    started_at        timestamptz NOT NULL,
    ended_at          timestamptz NOT NULL CHECK (ended_at > started_at),
    description       text NOT NULL CHECK (length(btrim(description)) BETWEEN 20 AND 10000),
    findings          text NOT NULL CHECK (length(btrim(findings)) BETWEEN 3 AND 5000),
    complications     text CHECK (complications IS NULL OR length(btrim(complications)) BETWEEN 3 AND 5000),
    devices           text CHECK (devices IS NULL OR length(btrim(devices)) BETWEEN 3 AND 2000),
    medications       text CHECK (medications IS NULL OR length(btrim(medications)) BETWEEN 3 AND 2000),
    specimens         integer NOT NULL DEFAULT 0 CHECK (specimens BETWEEN 0 AND 50),
    specimens_note    text CHECK (specimens_note IS NULL OR length(btrim(specimens_note)) BETWEEN 3 AND 1000),
    post_diagnosis    text NOT NULL REFERENCES reference.icd10 (code),
    note              text CHECK (note IS NULL OR length(btrim(note)) BETWEEN 3 AND 2000),
    condition         text NOT NULL CHECK (condition IN ('alive', 'dead')),
    recorded_by       uuid NOT NULL REFERENCES identity.users (id),
    recorded_at       timestamptz NOT NULL,
    supersedes        uuid UNIQUE REFERENCES surgery.descriptions (id),
    correction_reason text CHECK (correction_reason IS NULL OR length(btrim(correction_reason)) BETWEEN 10 AND 500),
    CHECK ((supersedes IS NULL) = (correction_reason IS NULL)),
    CHECK ((specimens = 0) = (specimens_note IS NULL))
);
CREATE UNIQUE INDEX descriptions_first ON surgery.descriptions (surgery_id) WHERE supersedes IS NULL;

-- Registro de anestesia (numeral 5): lo escribe el anestesiólogo.
CREATE TABLE surgery.anesthesia (
    id                uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    surgery_id        uuid NOT NULL REFERENCES surgery.surgeries (id),
    technique         text NOT NULL CHECK (technique IN ('local', 'regional', 'general')),
    asa_class         integer CHECK (asa_class BETWEEN 1 AND 6),
    started_at        timestamptz NOT NULL,
    ended_at          timestamptz NOT NULL CHECK (ended_at > started_at),
    medications       text NOT NULL CHECK (length(btrim(medications)) BETWEEN 3 AND 5000),
    complications     text CHECK (complications IS NULL OR length(btrim(complications)) BETWEEN 3 AND 5000),
    condition         text NOT NULL CHECK (condition IN ('alive', 'dead')),
    recorded_by       uuid NOT NULL REFERENCES identity.users (id),
    recorded_at       timestamptz NOT NULL,
    supersedes        uuid UNIQUE REFERENCES surgery.anesthesia (id),
    correction_reason text CHECK (correction_reason IS NULL OR length(btrim(correction_reason)) BETWEEN 10 AND 500),
    CHECK ((supersedes IS NULL) = (correction_reason IS NULL))
);
CREATE UNIQUE INDEX anesthesia_first ON surgery.anesthesia (surgery_id) WHERE supersedes IS NULL;

CREATE TRIGGER descriptions_immutable BEFORE UPDATE OR DELETE ON surgery.descriptions
    FOR EACH ROW EXECUTE FUNCTION records.reject_change();
CREATE TRIGGER anesthesia_immutable BEFORE UPDATE OR DELETE ON surgery.anesthesia
    FOR EACH ROW EXECUTE FUNCTION records.reject_change();
