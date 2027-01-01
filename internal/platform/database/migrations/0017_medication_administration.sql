-- Administración de medicamentos (el kárdex de enfermería). Cada dosis de un
-- ítem de la fórmula tiene un número: la dosis k se programa a la hora de la
-- fórmula más k veces la frecuencia. Enfermería registra si la dio (cuándo y
-- cuánto) o por qué no. El registro no cambia: una corrección es una fila
-- nueva que apunta a la anterior, con su motivo.
CREATE TABLE records.administrations (
    id                uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    prescription_id   uuid NOT NULL,
    line              integer NOT NULL,
    dose_number       integer NOT NULL CHECK (dose_number >= 0),
    encounter_id      uuid NOT NULL REFERENCES encounters.encounters (id),
    patient_id        uuid NOT NULL REFERENCES patients.patients (id),
    scheduled_at      timestamptz NOT NULL,
    status            text NOT NULL CHECK (status IN ('given', 'not_given')),
    given_at          timestamptz,
    dose_given        text CHECK (dose_given IS NULL OR length(btrim(dose_given)) BETWEEN 1 AND 60),
    reason            text CHECK (reason IN ('refused', 'npo', 'unavailable', 'held', 'absent', 'other')),
    notes             text CHECK (notes IS NULL OR length(btrim(notes)) BETWEEN 1 AND 500),
    recorded_by       uuid NOT NULL REFERENCES identity.users (id),
    recorded_at       timestamptz NOT NULL,
    supersedes        uuid UNIQUE REFERENCES records.administrations (id),
    correction_reason text CHECK (correction_reason IS NULL OR length(btrim(correction_reason)) BETWEEN 10 AND 500),
    FOREIGN KEY (prescription_id, line) REFERENCES records.prescription_items (prescription_id, line),
    -- Dada: con hora y dosis. No dada: con motivo (y una nota si es "otro").
    CHECK ((status = 'given' AND given_at IS NOT NULL AND dose_given IS NOT NULL AND reason IS NULL)
        OR (status = 'not_given' AND given_at IS NULL AND reason IS NOT NULL AND (reason <> 'other' OR notes IS NOT NULL))),
    CHECK ((supersedes IS NULL) = (correction_reason IS NULL))
);
-- Una dosis tiene un solo primer registro; lo demás son correcciones.
CREATE UNIQUE INDEX administrations_first ON records.administrations (prescription_id, line, dose_number) WHERE supersedes IS NULL;
CREATE INDEX administrations_encounter ON records.administrations (encounter_id, scheduled_at);

CREATE TRIGGER administrations_immutable BEFORE UPDATE OR DELETE ON records.administrations
    FOR EACH ROW EXECUTE FUNCTION records.reject_change();
