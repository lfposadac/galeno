-- Índice maestro de pacientes (MPI). Datos personales sensibles (Ley 1581 de
-- 2012): cada lectura queda en la bitácora y los cambios guardan historia.

-- Catálogos normativos como datos versionados (AGENTS.md, regla 7).
CREATE SCHEMA IF NOT EXISTS reference;

-- Tipos de documento: tabla TipoIdPISIS de SISPRO, usada por RIPS
-- (Documento técnico 1, Res. 948 de 2026) y la Circular Externa 24 de 2019.
CREATE TABLE reference.document_types (
    code    text PRIMARY KEY CHECK (code ~ '^[A-Z]{2}$'),
    name    text NOT NULL,
    numeric boolean NOT NULL,      -- solo dígitos
    source  text NOT NULL
);

INSERT INTO reference.document_types (code, name, numeric, source) VALUES
    ('CC', 'Cédula de ciudadanía', true, 'TipoIdPISIS; Circular 24 de 2019'),
    ('TI', 'Tarjeta de identidad', true, 'TipoIdPISIS; Circular 24 de 2019'),
    ('RC', 'Registro civil', false, 'TipoIdPISIS; Circular 24 de 2019'),
    ('CN', 'Certificado de nacido vivo', true, 'TipoIdPISIS; Circular 24 de 2019'),
    ('CE', 'Cédula de extranjería', false, 'TipoIdPISIS; Circular 24 de 2019'),
    ('PA', 'Pasaporte', false, 'TipoIdPISIS; Circular 24 de 2019'),
    ('CD', 'Carné diplomático', false, 'TipoIdPISIS; Circular 24 de 2019'),
    ('SC', 'Salvoconducto de permanencia', false, 'TipoIdPISIS; Circular 24 de 2019'),
    ('PE', 'Permiso especial de permanencia', false, 'TipoIdPISIS; Circular 24 de 2019'),
    ('PT', 'Permiso por protección temporal', false, 'TipoIdPISIS; guía IHCE'),
    ('DE', 'Documento extranjero', false, 'TipoIdPISIS; Circular 24 de 2019'),
    ('AS', 'Adulto sin identificar', false, 'TipoIdPISIS; estructura según Res. 769 de 2024'),
    ('MS', 'Menor sin identificar', false, 'TipoIdPISIS; estructura según Res. 769 de 2024'),
    ('SI', 'Sin identificación', false, 'TipoIdPISIS; Circular 24 de 2019');

CREATE SCHEMA IF NOT EXISTS patients;

CREATE TABLE patients.patients (
    id                uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    document_type     text NOT NULL REFERENCES reference.document_types (code),
    document_number   text NOT NULL CHECK (document_number ~ '^[A-Z0-9-]{4,20}$'),
    first_name        text NOT NULL CHECK (length(btrim(first_name)) BETWEEN 1 AND 60),
    middle_name       text CHECK (middle_name IS NULL OR length(btrim(middle_name)) BETWEEN 1 AND 60),
    first_surname     text NOT NULL CHECK (length(btrim(first_surname)) BETWEEN 1 AND 60),
    second_surname    text CHECK (second_surname IS NULL OR length(btrim(second_surname)) BETWEEN 1 AND 60),
    birth_date        date NOT NULL CHECK (birth_date >= '1900-01-01'),
    -- Sexo según la tabla Sexo de RIPS: M, F o I (indeterminado).
    sex               text NOT NULL CHECK (sex IN ('M', 'F', 'I')),
    -- País de residencia ISO 3166-1 numérico; 170 es Colombia.
    country_code      text NOT NULL DEFAULT '170' CHECK (country_code ~ '^[0-9]{3}$'),
    -- Municipio DANE (DIVIPOLA), obligatorio si reside en Colombia.
    municipality_code text CHECK (municipality_code IS NULL OR municipality_code ~ '^[0-9]{5}$'),
    address           text CHECK (address IS NULL OR length(address) <= 200),
    phone             text CHECK (phone IS NULL OR phone ~ '^[0-9+ ()-]{7,20}$'),
    email             text CHECK (email IS NULL OR (email = lower(email) AND email ~ '^[^@\s]+@[^@\s]+\.[^@\s]+$')),
    created_at        timestamptz NOT NULL DEFAULT now(),
    created_by        uuid REFERENCES identity.users (id),
    updated_at        timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT patients_document_unique UNIQUE (document_type, document_number),
    CONSTRAINT patients_municipality_in_colombia CHECK (country_code <> '170' OR municipality_code IS NOT NULL)
);

-- Búsqueda por nombre sin distinguir tildes ni mayúsculas.
CREATE EXTENSION IF NOT EXISTS unaccent;
CREATE FUNCTION patients.search_name(first text, middle text, surname text, second text) RETURNS text
LANGUAGE sql IMMUTABLE PARALLEL SAFE AS $$
    SELECT lower(public.unaccent('public.unaccent', concat_ws(' ', first, middle, surname, second)))
$$;
CREATE INDEX patients_name ON patients.patients
    (patients.search_name(first_name, middle_name, first_surname, second_surname) text_pattern_ops);

-- Versiones anteriores de los datos demográficos: quién cambió qué y cuándo.
CREATE TABLE patients.history (
    id         bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    patient_id uuid NOT NULL REFERENCES patients.patients (id),
    previous   jsonb NOT NULL,
    changed_by uuid REFERENCES identity.users (id),
    changed_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX history_patient ON patients.history (patient_id, changed_at);

-- Autorizaciones del paciente para el tratamiento de sus datos (Ley 1581 de
-- 2012, art. 6). No se borran: una revocación es una fila nueva.
CREATE TABLE patients.data_consents (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    patient_id  uuid NOT NULL REFERENCES patients.patients (id),
    purpose     text NOT NULL CHECK (purpose IN ('care', 'interoperability', 'contact', 'research')),
    granted     boolean NOT NULL,
    recorded_at timestamptz NOT NULL DEFAULT now(),
    recorded_by uuid REFERENCES identity.users (id)
);
CREATE INDEX data_consents_patient ON patients.data_consents (patient_id, purpose, recorded_at DESC);
