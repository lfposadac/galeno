-- Bitácora de accesos y cambios: solo inserción y encadenada por hash.
-- Cada evento guarda el hash del anterior; alterar o borrar uno rompe la
-- cadena desde ese punto, y audit.verify() lo detecta.

CREATE SCHEMA IF NOT EXISTS audit;

CREATE TABLE audit.events (
    -- Posición en la cadena: se asigna bajo un lock, en el orden real de inserción.
    seq           bigint PRIMARY KEY,
    at            timestamptz NOT NULL,
    actor_id      uuid,                       -- NULL: acción del sistema
    action        text NOT NULL CHECK (action ~ '^[a-z_]+\.[a-z_]+$'),
    resource_type text NOT NULL CHECK (resource_type ~ '^[a-z_]+$'),
    resource_id   text CHECK (resource_id IS NULL OR length(resource_id) <= 100),
    patient_id    uuid,
    site_id       uuid,
    -- Justificación escrita por el usuario (acceso de emergencia). Nunca datos clínicos.
    reason        text CHECK (reason IS NULL OR length(reason) BETWEEN 10 AND 500),
    request_id    text CHECK (request_id IS NULL OR length(request_id) <= 64),
    prev_hash     bytea NOT NULL CHECK (length(prev_hash) = 32),
    hash          bytea NOT NULL CHECK (length(hash) = 32)
);

CREATE INDEX events_patient ON audit.events (patient_id, at) WHERE patient_id IS NOT NULL;
CREATE INDEX events_actor ON audit.events (actor_id, at) WHERE actor_id IS NOT NULL;

-- Representación canónica de un evento para el hash. La fecha va en
-- microsegundos desde 1970, así no depende de la zona horaria de la sesión.
CREATE FUNCTION audit.canonical(e audit.events) RETURNS bytea
LANGUAGE sql IMMUTABLE AS $$
    SELECT convert_to(concat_ws(E'\x1f',
        e.seq::text,
        (extract(epoch FROM e.at) * 1000000)::bigint::text,
        coalesce(e.actor_id::text, ''),
        e.action,
        e.resource_type,
        coalesce(e.resource_id, ''),
        coalesce(e.patient_id::text, ''),
        coalesce(e.site_id::text, ''),
        coalesce(e.reason, ''),
        coalesce(e.request_id, '')
    ), 'UTF8')
$$;

CREATE FUNCTION audit.chain() RETURNS trigger
LANGUAGE plpgsql AS $$
DECLARE
    last audit.events;
BEGIN
    -- Un evento a la vez hasta el commit: la cadena no se bifurca.
    PERFORM pg_advisory_xact_lock(hashtext('audit.events'));
    SELECT * INTO last FROM audit.events ORDER BY seq DESC LIMIT 1;
    NEW.seq := coalesce(last.seq, 0) + 1;
    NEW.prev_hash := coalesce(last.hash, decode(repeat('00', 32), 'hex'));
    NEW.at := clock_timestamp();
    NEW.hash := sha256(NEW.prev_hash || audit.canonical(NEW));
    RETURN NEW;
END
$$;

CREATE TRIGGER events_chain BEFORE INSERT ON audit.events
    FOR EACH ROW EXECUTE FUNCTION audit.chain();

CREATE FUNCTION audit.reject_change() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'la bitácora de auditoría es de solo inserción';
END
$$;

CREATE TRIGGER events_append_only BEFORE UPDATE OR DELETE ON audit.events
    FOR EACH ROW EXECUTE FUNCTION audit.reject_change();
CREATE TRIGGER events_no_truncate BEFORE TRUNCATE ON audit.events
    FOR EACH STATEMENT EXECUTE FUNCTION audit.reject_change();

-- Recorre la cadena y devuelve el primer seq roto (hash, enlace o hueco), o NULL si está íntegra.
CREATE FUNCTION audit.verify() RETURNS bigint
LANGUAGE plpgsql STABLE AS $$
DECLARE
    e audit.events;
    expected_prev bytea := decode(repeat('00', 32), 'hex');
    expected_seq bigint := 1;
BEGIN
    FOR e IN SELECT * FROM audit.events ORDER BY seq LOOP
        IF e.seq <> expected_seq
           OR e.prev_hash <> expected_prev
           OR e.hash <> sha256(e.prev_hash || audit.canonical(e)) THEN
            RETURN e.seq;
        END IF;
        expected_prev := e.hash;
        expected_seq := e.seq + 1;
    END LOOP;
    RETURN NULL;
END
$$;
