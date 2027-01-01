-- Epicrisis: resumen de la historia de quien estuvo en urgencias con
-- observación, en hospitalización o en cirugía (Res. 2284 de 2023, anexo
-- técnico 1 sustituido por la Res. 1885 de 2024, numeral 2.2). Es una nota
-- más de la historia: se firma, no cambia y se corrige con una versión nueva.
-- Sus diagnósticos son los de egreso; los de ingreso salen de la nota de
-- ingreso de la misma atención.

ALTER TABLE records.notes DROP CONSTRAINT notes_kind_check;
ALTER TABLE records.notes ADD CONSTRAINT notes_kind_check
    CHECK (kind IN ('consultation', 'evolution', 'nursing', 'epicrisis'));

-- Una epicrisis original por atención; las correcciones encadenan por supersedes.
CREATE UNIQUE INDEX notes_one_epicrisis ON records.notes (encounter_id)
    WHERE kind = 'epicrisis' AND supersedes IS NULL;

-- Condición al egreso (vivo o muerto) y días de incapacidad, si los hay.
CREATE TABLE records.discharges (
    note_id         uuid PRIMARY KEY REFERENCES records.notes (id),
    condition       text NOT NULL CHECK (condition IN ('alive', 'dead')),
    incapacity_days integer CHECK (incapacity_days IS NULL OR incapacity_days BETWEEN 1 AND 180),
    CONSTRAINT discharges_incapacity_alive CHECK (condition = 'alive' OR incapacity_days IS NULL)
);

CREATE OR REPLACE FUNCTION records.protect_signed() RETURNS trigger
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
            RAISE EXCEPTION 'los datos de una nota firmada no cambian';
        END IF;
    END IF;
    IF TG_OP = 'DELETE' THEN
        RETURN OLD;
    END IF;
    RETURN NEW;
END
$$;

CREATE TRIGGER discharges_protect_signed BEFORE INSERT OR UPDATE OR DELETE ON records.discharges
    FOR EACH ROW EXECUTE FUNCTION records.protect_signed();
