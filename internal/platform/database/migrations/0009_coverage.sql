-- Aseguramiento del paciente: con qué pagador y en qué condición está afiliado
-- en cada fecha. De aquí sale el tipo de usuario del RIPS y la entidad
-- responsable de pago de la factura (fase 4).

-- Tipo de usuario: tabla RIPSTipoUsuarioVersion2 de SISPRO, campo U03 del
-- RIPS (Documento técnico 1 de la Res. 948 de 2026). Valores 01 a 12 según los
-- lineamientos del Ministerio para el RIPS como soporte de la FEV; el 13 se
-- agregó para el personal en servicio militar obligatorio.
CREATE TABLE reference.user_types (
    code     text PRIMARY KEY CHECK (code ~ '^[0-9]{2}$'),
    name     text NOT NULL,
    -- Sin pagador: el paciente paga (particular) o no tiene afiliación.
    needs_payer boolean NOT NULL,
    version  text NOT NULL,
    source   text NOT NULL
);

INSERT INTO reference.user_types (code, name, needs_payer, version, source) VALUES
    ('01', 'Contributivo cotizante', true, 'RIPSTipoUsuarioVersion2 2024-09-21', 'SISPRO; lineamientos FEV-RIPS de MinSalud'),
    ('02', 'Contributivo beneficiario', true, 'RIPSTipoUsuarioVersion2 2024-09-21', 'SISPRO; lineamientos FEV-RIPS de MinSalud'),
    ('03', 'Contributivo adicional', true, 'RIPSTipoUsuarioVersion2 2024-09-21', 'SISPRO; lineamientos FEV-RIPS de MinSalud'),
    ('04', 'Subsidiado', true, 'RIPSTipoUsuarioVersion2 2024-09-21', 'SISPRO; lineamientos FEV-RIPS de MinSalud'),
    ('05', 'No afiliado', false, 'RIPSTipoUsuarioVersion2 2024-09-21', 'SISPRO; lineamientos FEV-RIPS de MinSalud'),
    ('06', 'Especial o excepción cotizante', true, 'RIPSTipoUsuarioVersion2 2024-09-21', 'SISPRO; lineamientos FEV-RIPS de MinSalud'),
    ('07', 'Especial o excepción beneficiario', true, 'RIPSTipoUsuarioVersion2 2024-09-21', 'SISPRO; lineamientos FEV-RIPS de MinSalud'),
    ('08', 'Personas privadas de la libertad a cargo del Fondo Nacional de Salud', true, 'RIPSTipoUsuarioVersion2 2024-09-21', 'SISPRO; lineamientos FEV-RIPS de MinSalud'),
    ('09', 'Tomador / amparado ARL', true, 'RIPSTipoUsuarioVersion2 2024-09-21', 'SISPRO; lineamientos FEV-RIPS de MinSalud'),
    ('10', 'Tomador / amparado SOAT', true, 'RIPSTipoUsuarioVersion2 2024-09-21', 'SISPRO; lineamientos FEV-RIPS de MinSalud'),
    ('11', 'Tomador / amparado planes voluntarios de salud', true, 'RIPSTipoUsuarioVersion2 2024-09-21', 'SISPRO; lineamientos FEV-RIPS de MinSalud'),
    ('12', 'Particular', false, 'RIPSTipoUsuarioVersion2 2024-09-21', 'SISPRO; lineamientos FEV-RIPS de MinSalud'),
    ('13', 'Especial o excepción no cotizante Ley 352 de 1997', true, 'RIPSTipoUsuarioVersion2 2024-09-21', 'SISPRO; lineamientos FEV-RIPS de MinSalud');

CREATE SCHEMA IF NOT EXISTS coverage;

-- Entidades responsables de pago (Res. 948 de 2026, art. 2): EPS, entidades
-- adaptadas, ARL, aseguradoras SOAT, planes voluntarios y entidades
-- territoriales. Las registra facturación con el código que les asignó la
-- Superintendencia de Salud. No se borran: se desactivan.
CREATE TABLE coverage.payers (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    code       text NOT NULL UNIQUE CHECK (code ~ '^[A-Z0-9-]{3,12}$'),
    name       text NOT NULL CHECK (length(btrim(name)) BETWEEN 3 AND 120),
    kind       text NOT NULL CHECK (kind IN ('eps', 'adapted', 'arl', 'soat', 'voluntary', 'territorial', 'other')),
    active     boolean NOT NULL DEFAULT true,
    created_at timestamptz NOT NULL DEFAULT now(),
    created_by uuid REFERENCES identity.users (id)
);

CREATE EXTENSION IF NOT EXISTS btree_gist;

-- Afiliaciones con vigencia. Un paciente tiene a lo sumo una en cada fecha: un
-- traslado cierra la anterior el día antes de que empiece la nueva.
CREATE TABLE coverage.affiliations (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    patient_id  uuid NOT NULL REFERENCES patients.patients (id),
    payer_id    uuid REFERENCES coverage.payers (id),
    user_type   text NOT NULL REFERENCES reference.user_types (code),
    valid_from  date NOT NULL,
    valid_to    date,
    recorded_at timestamptz NOT NULL DEFAULT now(),
    recorded_by uuid REFERENCES identity.users (id),
    CONSTRAINT affiliations_dates CHECK (valid_to IS NULL OR valid_to >= valid_from),
    CONSTRAINT affiliations_no_overlap EXCLUDE USING gist
        (patient_id WITH =, daterange(valid_from, valid_to, '[]') WITH &&)
);
CREATE INDEX affiliations_patient ON coverage.affiliations (patient_id, valid_from DESC);
