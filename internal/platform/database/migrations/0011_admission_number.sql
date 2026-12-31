-- Número único de ingreso por sede y año: CODIGO-SEDE-AAAA-NNNNNN.
--
-- Es consecutivo y sin saltos: el contador avanza dentro de la misma
-- transacción que crea la atención, bajo el bloqueo de su fila, así que si la
-- atención no se crea el número tampoco se gasta. El año es el de Bogotá.

CREATE TABLE encounters.admission_counters (
    site_id uuid NOT NULL REFERENCES platform.sites (id),
    year    integer NOT NULL CHECK (year BETWEEN 2000 AND 2200),
    last    integer NOT NULL CHECK (last > 0),
    PRIMARY KEY (site_id, year)
);

ALTER TABLE encounters.encounters ADD COLUMN admission_number text;

-- Atenciones que ya existían: se numeran por orden de apertura.
WITH numbered AS (
    SELECT e.id, e.site_id,
           extract(year FROM e.opened_at AT TIME ZONE 'America/Bogota')::int AS year,
           row_number() OVER (PARTITION BY e.site_id, extract(year FROM e.opened_at AT TIME ZONE 'America/Bogota')
                              ORDER BY e.opened_at, e.id) AS n
    FROM encounters.encounters e
)
UPDATE encounters.encounters e
SET admission_number = s.code || '-' || n.year || '-' || lpad(n.n::text, greatest(6, length(n.n::text)), '0')
FROM numbered n JOIN platform.sites s ON s.id = n.site_id
WHERE e.id = n.id;

INSERT INTO encounters.admission_counters (site_id, year, last)
SELECT site_id, extract(year FROM opened_at AT TIME ZONE 'America/Bogota')::int, count(*)
FROM encounters.encounters
GROUP BY 1, 2;

ALTER TABLE encounters.encounters
    ALTER COLUMN admission_number SET NOT NULL,
    ADD CONSTRAINT encounters_admission_number_format CHECK (admission_number ~ '^[A-Z0-9-]{1,20}-[0-9]{4}-[0-9]{6,}$'),
    ADD CONSTRAINT encounters_admission_number_unique UNIQUE (admission_number);
