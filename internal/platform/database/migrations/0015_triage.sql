-- Triage de urgencias (Resolución 5596 de 2015): cinco categorías, de mayor a
-- menor riesgo. La categoría I es atención inmediata y la II no debe pasar de
-- 30 minutos; para la III, IV y V cada institución fija sus tiempos promedio
-- (art. 6.4). Los momentos que se registran (ingreso, triage, consulta médica)
-- son los de la Resolución 373 de 2026.

-- Quien clasifica entra al equipo de la atención con este rol.
ALTER TABLE encounters.care_team DROP CONSTRAINT care_team_role_check;
ALTER TABLE encounters.care_team ADD CONSTRAINT care_team_role_check
    CHECK (role IN ('attending', 'consultant', 'nursing', 'support', 'triage'));

-- Cada clasificación es un registro inmutable; una reclasificación (art. 6.5)
-- es otro registro que apunta al anterior.
CREATE TABLE encounters.triage (
    id             uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    encounter_id   uuid NOT NULL REFERENCES encounters.encounters (id),
    level          smallint NOT NULL CHECK (level BETWEEN 1 AND 5),
    reason         text NOT NULL CHECK (length(btrim(reason)) BETWEEN 3 AND 500),
    heart_rate     smallint CHECK (heart_rate BETWEEN 20 AND 250),
    resp_rate      smallint CHECK (resp_rate BETWEEN 4 AND 80),
    systolic_mmhg  smallint CHECK (systolic_mmhg BETWEEN 40 AND 300),
    diastolic_mmhg smallint CHECK (diastolic_mmhg BETWEEN 20 AND 200),
    temperature_c  numeric(3, 1) CHECK (temperature_c BETWEEN 30 AND 45),
    spo2           smallint CHECK (spo2 BETWEEN 50 AND 100),
    pain           smallint CHECK (pain BETWEEN 0 AND 10),
    glasgow        smallint CHECK (glasgow BETWEEN 3 AND 15),
    classified_by  uuid NOT NULL REFERENCES identity.users (id),
    classified_at  timestamptz NOT NULL,
    supersedes     uuid UNIQUE REFERENCES encounters.triage (id)
);
CREATE INDEX triage_encounter ON encounters.triage (encounter_id, classified_at DESC);

CREATE FUNCTION encounters.reject_triage_change() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'una clasificación de triage no se cambia: se reclasifica';
END
$$;
CREATE TRIGGER triage_immutable BEFORE UPDATE OR DELETE ON encounters.triage
    FOR EACH ROW EXECUTE FUNCTION encounters.reject_triage_change();

-- Inicio de la consulta médica tras el triage (Res. 373 de 2026, registro tipo 3).
ALTER TABLE encounters.encounters
    ADD COLUMN attended_at timestamptz,
    ADD COLUMN attended_by uuid REFERENCES identity.users (id),
    ADD CONSTRAINT encounters_attended_fields CHECK ((attended_at IS NULL) = (attended_by IS NULL));

-- Tiempos promedio de atención que fija la institución para las categorías
-- III, IV y V, por sede (Res. 5596, art. 6.4). Se informan a pacientes y acompañantes.
CREATE TABLE encounters.triage_targets (
    site_id        uuid PRIMARY KEY REFERENCES platform.sites (id),
    level3_minutes smallint NOT NULL CHECK (level3_minutes BETWEEN 1 AND 1440),
    level4_minutes smallint NOT NULL CHECK (level4_minutes BETWEEN 1 AND 1440),
    level5_minutes smallint NOT NULL CHECK (level5_minutes BETWEEN 1 AND 1440),
    updated_by     uuid NOT NULL REFERENCES identity.users (id),
    updated_at     timestamptz NOT NULL,
    CHECK (level3_minutes <= level4_minutes AND level4_minutes <= level5_minutes)
);
