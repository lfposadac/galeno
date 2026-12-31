-- Camas y censo. Cada sede agrupa sus camas en unidades (un piso de
-- hospitalización, una UCI, la observación de urgencias) con su tipo de cuidado
-- y su complejidad. Una cama está disponible, en desinfección o en
-- mantenimiento; "ocupada" no se guarda: es tener una estancia abierta.
CREATE SCHEMA inpatient;

CREATE TABLE inpatient.wards (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    site_id    uuid NOT NULL REFERENCES platform.sites (id),
    code       text NOT NULL CHECK (code ~ '^[A-Z0-9-]{1,20}$'),
    name       text NOT NULL CHECK (length(btrim(name)) BETWEEN 2 AND 120),
    care_type  text NOT NULL CHECK (care_type IN ('adult', 'pediatric', 'obstetric', 'neonatal_basic',
        'intermediate_adult', 'intensive_adult', 'intermediate_pediatric', 'intensive_pediatric',
        'intermediate_neonatal', 'intensive_neonatal', 'mental_health', 'emergency_observation')),
    complexity text NOT NULL CHECK (complexity IN ('low', 'medium', 'high')),
    active     boolean NOT NULL DEFAULT true,
    created_at timestamptz NOT NULL,
    UNIQUE (site_id, code),
    UNIQUE (id, site_id)
);

CREATE TABLE inpatient.beds (
    id               uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    site_id          uuid NOT NULL,
    ward_id          uuid NOT NULL,
    code             text NOT NULL CHECK (code ~ '^[A-Z0-9-]{1,20}$'),
    room             text CHECK (room IS NULL OR length(btrim(room)) BETWEEN 1 AND 40),
    state            text NOT NULL DEFAULT 'available' CHECK (state IN ('available', 'cleaning', 'maintenance')),
    state_changed_at timestamptz NOT NULL,
    active           boolean NOT NULL DEFAULT true,
    UNIQUE (site_id, code),
    UNIQUE (id, site_id),
    -- La cama es de la misma sede que su unidad.
    FOREIGN KEY (ward_id, site_id) REFERENCES inpatient.wards (id, site_id)
);
CREATE INDEX beds_ward ON inpatient.beds (ward_id, code);

-- Historia de estados de cada cama, para el giro de cama y para saber quién
-- la marcó lista.
CREATE TABLE inpatient.bed_states (
    id         bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    bed_id     uuid NOT NULL REFERENCES inpatient.beds (id),
    state      text NOT NULL CHECK (state IN ('available', 'cleaning', 'maintenance')),
    note       text CHECK (note IS NULL OR length(note) <= 300),
    changed_by uuid REFERENCES identity.users (id),
    changed_at timestamptz NOT NULL
);
CREATE INDEX bed_states_bed ON inpatient.bed_states (bed_id, changed_at DESC);

-- Estancias: qué paciente ocupó qué cama y cuándo. Un traslado cierra una
-- estancia y abre otra; nada se borra.
CREATE TABLE inpatient.stays (
    id              uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    encounter_id    uuid NOT NULL REFERENCES encounters.encounters (id),
    patient_id      uuid NOT NULL REFERENCES patients.patients (id),
    site_id         uuid NOT NULL,
    bed_id          uuid NOT NULL,
    started_at      timestamptz NOT NULL,
    started_by      uuid NOT NULL REFERENCES identity.users (id),
    transfer_reason text CHECK (transfer_reason IS NULL OR length(btrim(transfer_reason)) BETWEEN 3 AND 300),
    ended_at        timestamptz,
    ended_by        uuid REFERENCES identity.users (id),
    end_reason      text CHECK (end_reason IN ('transfer', 'discharge')),
    FOREIGN KEY (bed_id, site_id) REFERENCES inpatient.beds (id, site_id),
    CHECK ((ended_at IS NULL) = (end_reason IS NULL)),
    CHECK (ended_at IS NULL OR ended_at >= started_at)
);
-- Una cama, un paciente; un paciente, una cama.
CREATE UNIQUE INDEX stays_open_bed ON inpatient.stays (bed_id) WHERE ended_at IS NULL;
CREATE UNIQUE INDEX stays_open_encounter ON inpatient.stays (encounter_id) WHERE ended_at IS NULL;
CREATE INDEX stays_site_time ON inpatient.stays (site_id, started_at);
CREATE INDEX stays_encounter ON inpatient.stays (encounter_id, started_at);

-- Una estancia cerrada no cambia y ninguna se borra.
CREATE FUNCTION inpatient.guard_stay() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'DELETE' THEN
        RAISE EXCEPTION 'una estancia no se borra';
    END IF;
    IF OLD.ended_at IS NOT NULL
       OR NEW.encounter_id <> OLD.encounter_id OR NEW.patient_id <> OLD.patient_id OR NEW.bed_id <> OLD.bed_id
       OR NEW.started_at <> OLD.started_at OR NEW.started_by <> OLD.started_by
       OR NEW.transfer_reason IS DISTINCT FROM OLD.transfer_reason THEN
        RAISE EXCEPTION 'una estancia solo se cierra';
    END IF;
    RETURN NEW;
END
$$;
CREATE TRIGGER stays_guard BEFORE UPDATE OR DELETE ON inpatient.stays
    FOR EACH ROW EXECUTE FUNCTION inpatient.guard_stay();

-- Al cerrar la atención (egreso) se cierra su estancia y la cama queda en
-- desinfección, en la misma transacción.
CREATE FUNCTION inpatient.discharge_on_close() RETURNS trigger
LANGUAGE plpgsql AS $$
DECLARE
    freed uuid;
BEGIN
    UPDATE inpatient.stays SET ended_at = NEW.closed_at, ended_by = NEW.closed_by, end_reason = 'discharge'
        WHERE encounter_id = NEW.id AND ended_at IS NULL
        RETURNING bed_id INTO freed;
    IF freed IS NOT NULL THEN
        UPDATE inpatient.beds SET state = 'cleaning', state_changed_at = NEW.closed_at WHERE id = freed;
        INSERT INTO inpatient.bed_states (bed_id, state, note, changed_by, changed_at)
            VALUES (freed, 'cleaning', 'Egreso', NEW.closed_by, NEW.closed_at);
    END IF;
    RETURN NEW;
END
$$;
CREATE TRIGGER encounters_discharge AFTER UPDATE OF status ON encounters.encounters
    FOR EACH ROW WHEN (OLD.status = 'open' AND NEW.status <> 'open')
    EXECUTE FUNCTION inpatient.discharge_on_close();
