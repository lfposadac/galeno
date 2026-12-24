-- Outbox transaccional: lo que sale del hospital (RDA al Ministerio, RIPS,
-- facturas, resultados) se encola en la misma transacción que lo origina y lo
-- envía un worker con reintentos. La atención nunca espera a un tercero.

CREATE TABLE platform.outbox (
    id              bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    topic           text NOT NULL CHECK (topic ~ '^[a-z_]+\.[a-z_]+$'),
    aggregate_id    uuid NOT NULL,
    created_at      timestamptz NOT NULL DEFAULT now(),
    attempts        integer NOT NULL DEFAULT 0 CHECK (attempts >= 0),
    next_attempt_at timestamptz NOT NULL DEFAULT now(),
    sent_at         timestamptz,
    dead_at         timestamptz,
    -- Solo el estado o el tipo de error, nunca datos clínicos.
    last_error      text CHECK (last_error IS NULL OR length(last_error) <= 200),
    CONSTRAINT outbox_one_end CHECK (sent_at IS NULL OR dead_at IS NULL),
    CONSTRAINT outbox_unique_event UNIQUE (topic, aggregate_id)
);
CREATE INDEX outbox_pending ON platform.outbox (next_attempt_at) WHERE sent_at IS NULL AND dead_at IS NULL;

-- Copia de cada documento clínico que sale del hospital: qué se envió, a dónde
-- y cuándo. Se arma una sola vez por atención, así los reintentos envían
-- exactamente el mismo documento.
CREATE SCHEMA interop;

CREATE TABLE interop.documents (
    id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    kind          text NOT NULL CHECK (kind IN ('rda')),
    encounter_id  uuid NOT NULL REFERENCES encounters.encounters (id),
    patient_id    uuid NOT NULL REFERENCES patients.patients (id),
    body          jsonb NOT NULL,
    created_at    timestamptz NOT NULL DEFAULT now(),
    destination   text CHECK (destination IS NULL OR length(destination) <= 300),
    delivered_at  timestamptz,
    CONSTRAINT documents_one_per_encounter UNIQUE (kind, encounter_id)
);

-- El cuerpo no cambia nunca; solo se marca la entrega.
CREATE FUNCTION interop.protect_documents() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'DELETE' THEN
        RAISE EXCEPTION 'los documentos enviados no se borran';
    END IF;
    IF NEW.body IS DISTINCT FROM OLD.body OR NEW.kind <> OLD.kind OR NEW.encounter_id <> OLD.encounter_id
       OR NEW.patient_id <> OLD.patient_id OR NEW.created_at <> OLD.created_at
       OR (OLD.delivered_at IS NOT NULL AND NEW.delivered_at IS DISTINCT FROM OLD.delivered_at) THEN
        RAISE EXCEPTION 'un documento solo cambia al marcar su entrega';
    END IF;
    RETURN NEW;
END $$;

CREATE TRIGGER documents_protect BEFORE UPDATE OR DELETE ON interop.documents
    FOR EACH ROW EXECUTE FUNCTION interop.protect_documents();
