-- Accidentes de tránsito y eventos catastróficos: los datos del evento, el
-- vehículo, el propietario, el conductor, la atención, la remisión y el
-- transporte que pide el Formulario Único de Reclamación (FUR) de la ADRES
-- (Circular ADRES 3 de 2026, que unificó FURIPS 1 y FURTRAN). Una atención
-- tiene a lo sumo un evento; los cambios quedan en la historia.

CREATE SCHEMA IF NOT EXISTS accidents;

-- Listas de códigos del instructivo, versionadas.
CREATE TABLE reference.fur_codes (
    list    text NOT NULL CHECK (list IN ('event_nature', 'victim_condition', 'insurance_status', 'vehicle_type', 'care_type', 'ambulance_service')),
    code    text NOT NULL CHECK (code ~ '^[0-9]{1,2}$'),
    name    text NOT NULL,
    version text NOT NULL,
    PRIMARY KEY (list, code, version)
);

INSERT INTO reference.fur_codes (list, code, name, version)
SELECT l, c, n, 'circular-adres-3-2026' FROM (VALUES
    ('event_nature', '01', 'Accidente de tránsito'), ('event_nature', '02', 'Sismo'), ('event_nature', '03', 'Maremoto'),
    ('event_nature', '04', 'Erupción volcánica'), ('event_nature', '05', 'Deslizamiento de tierra'), ('event_nature', '06', 'Inundación'),
    ('event_nature', '07', 'Avalancha'), ('event_nature', '08', 'Incendio natural'), ('event_nature', '09', 'Explosión terrorista'),
    ('event_nature', '10', 'Incendio terrorista'), ('event_nature', '11', 'Combate'), ('event_nature', '12', 'Ataques a municipios'),
    ('event_nature', '13', 'Masacre'), ('event_nature', '14', 'Desplazados'), ('event_nature', '15', 'Mina antipersonal'),
    ('event_nature', '16', 'Huracán'), ('event_nature', '17', 'Otro'), ('event_nature', '25', 'Rayo'),
    ('event_nature', '26', 'Vendaval'), ('event_nature', '27', 'Tornado'),
    ('victim_condition', '01', 'Conductor'), ('victim_condition', '02', 'Peatón'), ('victim_condition', '03', 'Ocupante'),
    ('victim_condition', '04', 'Ciclista'),
    ('insurance_status', '2', 'No asegurado'), ('insurance_status', '3', 'Vehículo fantasma'), ('insurance_status', '4', 'Póliza falsa'),
    ('insurance_status', '6', 'Cobertura tarifa diferencial (Decreto 2497 de 2022)'),
    ('insurance_status', '7', 'No asegurado, propietario indeterminado o sin información'), ('insurance_status', '8', 'Vehículo sin placa'),
    ('vehicle_type', '01', 'Automóvil'), ('vehicle_type', '02', 'Bus'), ('vehicle_type', '03', 'Buseta'), ('vehicle_type', '04', 'Camión'),
    ('vehicle_type', '05', 'Camioneta'), ('vehicle_type', '06', 'Campero'), ('vehicle_type', '07', 'Microbús'),
    ('vehicle_type', '08', 'Tractocamión'), ('vehicle_type', '09', 'Transporte escolar'), ('vehicle_type', '10', 'Motocicleta'),
    ('vehicle_type', '14', 'Motocarro'), ('vehicle_type', '17', 'Mototriciclo'), ('vehicle_type', '19', 'Cuatrimoto'),
    ('vehicle_type', '20', 'Moto extranjera'), ('vehicle_type', '21', 'Vehículo extranjero'), ('vehicle_type', '22', 'Volqueta'),
    ('vehicle_type', '23', 'Transporte masivo'),
    ('care_type', '1', 'Atención inicial del evento'), ('care_type', '2', 'Transporte primario'), ('care_type', '3', 'Transporte secundario'),
    ('care_type', '4', 'Continuidad de atención hospitalaria'), ('care_type', '5', 'Atención ambulatoria'),
    ('care_type', '6', 'Atención inicial y transporte primario'), ('care_type', '7', 'Atención inicial y transporte secundario'),
    ('care_type', '8', 'Atención inicial, transporte primario y transporte secundario'),
    ('ambulance_service', '1', 'Básico'), ('ambulance_service', '2', 'Medicalizado')
) AS v (l, c, n);

CREATE TABLE accidents.events (
    encounter_id      uuid PRIMARY KEY REFERENCES encounters.encounters (id),
    patient_id        uuid NOT NULL REFERENCES patients.patients (id),
    code_version      text NOT NULL,
    nature            text NOT NULL,
    other_description text CHECK (other_description IS NULL OR length(other_description) BETWEEN 3 AND 40),
    victim_condition  text,
    occurred_on       date NOT NULL,
    zone              text NOT NULL CHECK (zone IN ('01', '02')),
    municipality_code text NOT NULL CHECK (municipality_code ~ '^[0-9]{5}$'),
    address           text NOT NULL CHECK (length(address) BETWEEN 3 AND 100),
    description       text NOT NULL CHECK (length(description) BETWEEN 100 AND 1000 AND position(',' IN description) = 0),
    -- Vehículo asegurado con SOAT vigente: se reclama a la aseguradora; si no, a la ADRES.
    insured           boolean NOT NULL DEFAULT false,
    insurance_status  text,
    plate             text CHECK (plate IS NULL OR plate ~ '^[A-Z0-9]{3,10}$'),
    vehicle_type      text,
    insurer_code      text CHECK (insurer_code IS NULL OR insurer_code ~ '^[A-Z0-9]{1,6}$'),
    policy_number     text CHECK (policy_number IS NULL OR policy_number ~ '^[A-Z0-9-]{1,20}$'),
    policy_from       date,
    policy_to         date,
    siras_number      text CHECK (siras_number IS NULL OR siras_number ~ '^[A-Z0-9-]{1,20}$'),
    tope_exhausted    boolean,
    owner             jsonb CHECK (owner IS NULL OR jsonb_typeof(owner) = 'object'),
    driver            jsonb CHECK (driver IS NULL OR jsonb_typeof(driver) = 'object'),
    osteosynthesis    boolean NOT NULL DEFAULT false,
    care_type         text NOT NULL,
    remission         jsonb CHECK (remission IS NULL OR jsonb_typeof(remission) = 'object'),
    transport         jsonb CHECK (transport IS NULL OR jsonb_typeof(transport) = 'object'),
    created_at        timestamptz NOT NULL,
    updated_at        timestamptz NOT NULL,
    updated_by        uuid NOT NULL REFERENCES identity.users (id),
    CHECK ((nature = '01') OR (victim_condition IS NULL AND insurance_status IS NULL AND NOT insured AND plate IS NULL)),
    CHECK ((nature = '17') = (other_description IS NOT NULL)),
    CHECK (NOT insured OR insurance_status IS NULL),
    CHECK (policy_from IS NULL OR policy_to IS NULL OR policy_from <= policy_to)
);
CREATE INDEX events_patient ON accidents.events (patient_id);

-- Lo que había antes de cada cambio, para saber quién cambió qué.
CREATE TABLE accidents.event_history (
    id           bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    encounter_id uuid NOT NULL REFERENCES accidents.events (encounter_id),
    previous     jsonb NOT NULL,
    changed_by   uuid NOT NULL REFERENCES identity.users (id),
    changed_at   timestamptz NOT NULL
);
