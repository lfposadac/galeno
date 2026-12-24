-- Profesionales, atenciones, equipo tratante y acceso de emergencia.
-- La relación de cuidado (estar en el equipo de una atención del paciente, o
-- tener un acceso de emergencia vigente) es lo que permite leer su historia.

CREATE SCHEMA IF NOT EXISTS encounters;

-- Datos profesionales del personal asistencial (ReTHUS).
CREATE TABLE encounters.practitioners (
    user_id      uuid PRIMARY KEY REFERENCES identity.users (id),
    profession   text NOT NULL CHECK (profession IN ('medicine', 'nursing', 'nursing_assistant', 'bacteriology',
                                                     'pharmaceutical_chemistry', 'pharmacy_regent', 'other')),
    rethus       text CHECK (rethus IS NULL OR rethus ~ '^[A-Z0-9-]{4,30}$'),
    specialty    text CHECK (specialty IS NULL OR length(btrim(specialty)) BETWEEN 2 AND 120),
    updated_at   timestamptz NOT NULL DEFAULT now(),
    updated_by   uuid REFERENCES identity.users (id)
);

CREATE TABLE encounters.encounters (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    patient_id  uuid NOT NULL REFERENCES patients.patients (id),
    site_id     uuid NOT NULL REFERENCES platform.sites (id),
    -- Ámbito de la atención, como en el RDA: consulta externa, urgencias u hospitalización.
    scope       text NOT NULL CHECK (scope IN ('outpatient', 'emergency', 'inpatient')),
    service     text NOT NULL CHECK (length(btrim(service)) BETWEEN 2 AND 120),
    status      text NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'closed', 'cancelled')),
    opened_at   timestamptz NOT NULL DEFAULT now(),
    opened_by   uuid NOT NULL REFERENCES identity.users (id),
    closed_at   timestamptz,
    closed_by   uuid REFERENCES identity.users (id),
    CONSTRAINT encounters_closed_fields CHECK ((status = 'open') = (closed_at IS NULL))
);
CREATE INDEX encounters_patient ON encounters.encounters (patient_id, opened_at DESC);
CREATE INDEX encounters_open ON encounters.encounters (site_id, scope) WHERE status = 'open';

CREATE TABLE encounters.care_team (
    id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    encounter_id uuid NOT NULL REFERENCES encounters.encounters (id),
    user_id      uuid NOT NULL REFERENCES identity.users (id),
    role         text NOT NULL CHECK (role IN ('attending', 'consultant', 'nursing', 'support')),
    added_at     timestamptz NOT NULL DEFAULT now(),
    added_by     uuid REFERENCES identity.users (id),
    removed_at   timestamptz,
    removed_by   uuid REFERENCES identity.users (id)
);
CREATE UNIQUE INDEX care_team_member ON encounters.care_team (encounter_id, user_id) WHERE removed_at IS NULL;
CREATE INDEX care_team_user ON encounters.care_team (user_id) WHERE removed_at IS NULL;

-- Acceso de emergencia ("romper el vidrio"): justificado, con vencimiento y
-- revisado después por auditoría interna, nunca por quien lo usó.
CREATE TABLE encounters.emergency_access (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id     uuid NOT NULL REFERENCES identity.users (id),
    patient_id  uuid NOT NULL REFERENCES patients.patients (id),
    site_id     uuid NOT NULL REFERENCES platform.sites (id),
    reason      text NOT NULL CHECK (length(btrim(reason)) BETWEEN 20 AND 500),
    granted_at  timestamptz NOT NULL DEFAULT now(),
    expires_at  timestamptz NOT NULL,
    reviewed_at timestamptz,
    reviewed_by uuid REFERENCES identity.users (id),
    review_note text CHECK (review_note IS NULL OR length(btrim(review_note)) BETWEEN 5 AND 500),
    justified   boolean,
    CONSTRAINT emergency_access_period CHECK (expires_at > granted_at),
    CONSTRAINT emergency_access_not_self_review CHECK (reviewed_by IS NULL OR reviewed_by <> user_id),
    CONSTRAINT emergency_access_review_complete CHECK ((reviewed_at IS NULL) = (reviewed_by IS NULL) AND (reviewed_at IS NULL) = (justified IS NULL))
);
CREATE INDEX emergency_access_active ON encounters.emergency_access (user_id, patient_id, expires_at);
CREATE INDEX emergency_access_pending ON encounters.emergency_access (granted_at) WHERE reviewed_at IS NULL;
