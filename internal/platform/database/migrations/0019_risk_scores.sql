-- Escalas de riesgo (SOFA y APACHE II) calculadas por el servidor desde los
-- valores que registra el médico. Cada registro guarda la versión de la tabla
-- que usó, los valores, el puntaje de cada componente y el total. No cambia:
-- una corrección es una fila nueva que apunta a la anterior, con su motivo.
CREATE TABLE records.assessments (
    id                uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    encounter_id      uuid NOT NULL REFERENCES encounters.encounters (id),
    patient_id        uuid NOT NULL REFERENCES patients.patients (id),
    scale             text NOT NULL CHECK (scale IN ('sofa', 'apache2')),
    version           text NOT NULL CHECK (length(version) BETWEEN 3 AND 40),
    measured_at       timestamptz NOT NULL,
    inputs            jsonb NOT NULL CHECK (jsonb_typeof(inputs) = 'object'),
    components        jsonb NOT NULL CHECK (jsonb_typeof(components) = 'object'),
    total             integer NOT NULL CHECK (total BETWEEN 0 AND 80),
    recorded_by       uuid NOT NULL REFERENCES identity.users (id),
    recorded_at       timestamptz NOT NULL,
    supersedes        uuid UNIQUE REFERENCES records.assessments (id),
    correction_reason text CHECK (correction_reason IS NULL OR length(btrim(correction_reason)) BETWEEN 10 AND 500),
    CHECK ((supersedes IS NULL) = (correction_reason IS NULL))
);
CREATE INDEX assessments_encounter ON records.assessments (encounter_id, measured_at DESC);

CREATE TRIGGER assessments_immutable BEFORE UPDATE OR DELETE ON records.assessments
    FOR EACH ROW EXECUTE FUNCTION records.reject_change();
