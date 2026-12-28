-- Agendas y citas de consulta externa.
-- Un bloque de agenda es la franja de un profesional en un consultorio para un
-- servicio, partida en cupos de igual duración. La base impide que un
-- profesional o un consultorio tengan dos franjas a la vez, que un cupo se
-- asigne dos veces y que un paciente tenga dos citas cruzadas.
-- Cada cita guarda lo que pide el art. 2 de la Res. 1552 de 2013: fecha en que
-- se pidió, fecha que el paciente quería y fecha asignada.

CREATE SCHEMA IF NOT EXISTS scheduling;

-- Servicios que la sede ofrece en consulta externa. El código es el del
-- servicio habilitado en el REPS, cuando la sede lo registra.
CREATE TABLE scheduling.services (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    site_id    uuid NOT NULL REFERENCES platform.sites (id),
    name       text NOT NULL CHECK (length(btrim(name)) BETWEEN 2 AND 120),
    reps_code  text CHECK (reps_code IS NULL OR reps_code ~ '^[0-9]{3,4}$'),
    active     boolean NOT NULL DEFAULT true,
    created_at timestamptz NOT NULL DEFAULT now(),
    created_by uuid REFERENCES identity.users (id),
    UNIQUE (site_id, name)
);

CREATE TABLE scheduling.rooms (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    site_id    uuid NOT NULL REFERENCES platform.sites (id),
    code       text NOT NULL CHECK (code ~ '^[A-Z0-9-]{1,12}$'),
    name       text NOT NULL CHECK (length(btrim(name)) BETWEEN 2 AND 80),
    active     boolean NOT NULL DEFAULT true,
    created_at timestamptz NOT NULL DEFAULT now(),
    created_by uuid REFERENCES identity.users (id),
    UNIQUE (site_id, code)
);

CREATE TABLE scheduling.blocks (
    id              uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    site_id         uuid NOT NULL REFERENCES platform.sites (id),
    service_id      uuid NOT NULL REFERENCES scheduling.services (id),
    room_id         uuid NOT NULL REFERENCES scheduling.rooms (id),
    practitioner_id uuid NOT NULL REFERENCES identity.users (id),
    starts_at       timestamptz NOT NULL,
    ends_at         timestamptz NOT NULL,
    slot_minutes    integer NOT NULL CHECK (slot_minutes BETWEEN 5 AND 240),
    created_at      timestamptz NOT NULL DEFAULT now(),
    created_by      uuid REFERENCES identity.users (id),
    cancelled_at    timestamptz,
    cancelled_by    uuid REFERENCES identity.users (id),
    CONSTRAINT blocks_span CHECK (ends_at > starts_at AND ends_at - starts_at <= interval '14 hours'),
    CONSTRAINT blocks_whole_slots CHECK (extract(epoch FROM ends_at - starts_at)::integer % (slot_minutes * 60) = 0),
    CONSTRAINT blocks_practitioner_free EXCLUDE USING gist
        (practitioner_id WITH =, tstzrange(starts_at, ends_at) WITH &&) WHERE (cancelled_at IS NULL),
    CONSTRAINT blocks_room_free EXCLUDE USING gist
        (room_id WITH =, tstzrange(starts_at, ends_at) WITH &&) WHERE (cancelled_at IS NULL)
);
CREATE INDEX blocks_site_time ON scheduling.blocks (site_id, starts_at);

CREATE TABLE scheduling.appointments (
    id               uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    block_id         uuid NOT NULL REFERENCES scheduling.blocks (id),
    patient_id       uuid NOT NULL REFERENCES patients.patients (id),
    starts_at        timestamptz NOT NULL,
    ends_at          timestamptz NOT NULL,
    channel          text NOT NULL CHECK (channel IN ('in_person', 'phone', 'web')),
    -- Res. 1552 de 2013, art. 2: fecha de la solicitud y fecha que el usuario pidió.
    requested_at     timestamptz NOT NULL,
    desired_date     date NOT NULL,
    status           text NOT NULL DEFAULT 'booked' CHECK (status IN ('booked', 'attended', 'no_show', 'cancelled')),
    cancel_reason    text CHECK (cancel_reason IS NULL OR length(btrim(cancel_reason)) BETWEEN 3 AND 300),
    cancelled_by     text CHECK (cancelled_by IN ('patient', 'institution')),
    rescheduled_from uuid REFERENCES scheduling.appointments (id),
    booked_at        timestamptz NOT NULL DEFAULT now(),
    booked_by        uuid REFERENCES identity.users (id),
    updated_at       timestamptz NOT NULL DEFAULT now(),
    updated_by       uuid REFERENCES identity.users (id),
    CONSTRAINT appointments_span CHECK (ends_at > starts_at),
    CONSTRAINT appointments_cancel_fields CHECK ((status = 'cancelled') = (cancelled_by IS NOT NULL AND cancel_reason IS NOT NULL)),
    CONSTRAINT appointments_slot_free EXCLUDE USING gist
        (block_id WITH =, tstzrange(starts_at, ends_at) WITH &&) WHERE (status <> 'cancelled'),
    CONSTRAINT appointments_patient_free EXCLUDE USING gist
        (patient_id WITH =, tstzrange(starts_at, ends_at) WITH &&) WHERE (status <> 'cancelled')
);
CREATE INDEX appointments_patient ON scheduling.appointments (patient_id, starts_at DESC);
CREATE INDEX appointments_block ON scheduling.appointments (block_id);
CREATE INDEX appointments_requested ON scheduling.appointments (requested_at);

-- Demanda insatisfecha: pedidos que no se pudieron agendar por falta de cupo.
CREATE TABLE scheduling.unmet_demand (
    id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    site_id      uuid NOT NULL REFERENCES platform.sites (id),
    service_id   uuid NOT NULL REFERENCES scheduling.services (id),
    patient_id   uuid NOT NULL REFERENCES patients.patients (id),
    channel      text NOT NULL CHECK (channel IN ('in_person', 'phone', 'web')),
    desired_date date NOT NULL,
    recorded_at  timestamptz NOT NULL DEFAULT now(),
    recorded_by  uuid REFERENCES identity.users (id)
);
CREATE INDEX unmet_demand_site ON scheduling.unmet_demand (site_id, recorded_at);
