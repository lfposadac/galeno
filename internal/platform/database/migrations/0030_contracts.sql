-- Contratos con pagadores (acuerdos de voluntades, Decreto 780 de 2016,
-- capítulo sustituido por el Decreto 441 de 2022) y manuales tarifarios.
-- Los manuales y sus valores son datos de muestra: los reales se cargan
-- desde la fuente oficial con su versión.

CREATE SCHEMA billing;

CREATE TABLE reference.tariff_manuals (
    code    text PRIMARY KEY CHECK (code ~ '^[A-Z0-9-]{2,20}$'),
    name    text NOT NULL,
    version text NOT NULL
);
INSERT INTO reference.tariff_manuals (code, name, version) VALUES
    ('SOAT-MUESTRA', 'Manual tarifario SOAT (valores de muestra)', 'muestra'),
    ('ISS-MUESTRA', 'Manual tarifario ISS 2001 (valores de muestra)', 'muestra');

CREATE TABLE reference.tariffs (
    manual     text NOT NULL REFERENCES reference.tariff_manuals (code),
    cups_code  text NOT NULL REFERENCES reference.cups (code),
    value      numeric(14,2) NOT NULL CHECK (value >= 0),
    valid_from date NOT NULL,
    valid_to   date,
    PRIMARY KEY (manual, cups_code, valid_from),
    CHECK (valid_to IS NULL OR valid_to >= valid_from)
);
INSERT INTO reference.tariffs (manual, cups_code, value, valid_from)
SELECT m.code, c.code, round((v.base * CASE m.code WHEN 'SOAT-MUESTRA' THEN 1 ELSE 0.78 END)::numeric, -2), DATE '2026-01-01'
FROM reference.tariff_manuals m
CROSS JOIN (VALUES ('890201', 48000), ('890301', 62000), ('902210', 21000), ('903841', 9500), ('903895', 10500), ('907106', 12800),
    ('906249', 38000), ('901235', 46000), ('898101', 135000), ('871121', 52000), ('879111', 310000), ('881302', 128000),
    ('895100', 41000)) AS v (cups, base)
JOIN reference.cups c ON c.code = v.cups;

-- Modalidades del artículo 2.5.3.4.2.3 del Decreto 780 de 2016: pago por
-- evento, capitación, pago global prospectivo y paquetes o canastas.
CREATE TABLE billing.contracts (
    id               uuid PRIMARY KEY,
    payer_id         uuid NOT NULL REFERENCES coverage.payers (id),
    number           text NOT NULL CHECK (number ~ '^[A-Z0-9/.-]{3,30}$'),
    modality         text NOT NULL CHECK (modality IN ('event', 'capitation', 'global_prospective', 'package')),
    manual           text REFERENCES reference.tariff_manuals (code),
    -- Ajuste sobre el manual: +10 es el manual más 10 %, -20 es menos 20 %.
    adjustment_pct   numeric(6,2) NOT NULL DEFAULT 0 CHECK (adjustment_pct BETWEEN -90 AND 200),
    valid_from       date NOT NULL,
    valid_to         date NOT NULL,
    -- Tope del contrato y porcentaje de ejecución que dispara la alerta.
    cap_amount       numeric(16,2) CHECK (cap_amount IS NULL OR cap_amount > 0),
    alert_pct        numeric(5,2) NOT NULL DEFAULT 80 CHECK (alert_pct BETWEEN 1 AND 100),
    -- Capitación y pago global: población y valor por persona al mes, o valor del periodo.
    members          integer CHECK (members IS NULL OR members > 0),
    monthly_rate     numeric(14,2) CHECK (monthly_rate IS NULL OR monthly_rate > 0),
    global_amount    numeric(16,2) CHECK (global_amount IS NULL OR global_amount > 0),
    status           text NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'terminated')),
    terminated_reason text CHECK (terminated_reason IS NULL OR length(btrim(terminated_reason)) BETWEEN 10 AND 500),
    terminated_by    uuid REFERENCES identity.users (id),
    terminated_at    timestamptz,
    created_by       uuid NOT NULL REFERENCES identity.users (id),
    created_at       timestamptz NOT NULL,
    UNIQUE (payer_id, number),
    CHECK (valid_to >= valid_from),
    CHECK (modality <> 'capitation' OR (members IS NOT NULL AND monthly_rate IS NOT NULL)),
    CHECK (modality <> 'global_prospective' OR global_amount IS NOT NULL),
    CHECK (modality NOT IN ('event', 'package') OR manual IS NOT NULL OR adjustment_pct = 0),
    CHECK ((status = 'terminated') = (terminated_at IS NOT NULL))
);
CREATE INDEX contracts_payer ON billing.contracts (payer_id, valid_from);

-- Servicios del contrato: qué cubre y, si se pactó, su precio propio (en
-- capitación y pago global el precio no aplica: solo lo incluido).
CREATE TABLE billing.contract_services (
    contract_id uuid NOT NULL REFERENCES billing.contracts (id),
    cups_code   text NOT NULL REFERENCES reference.cups (code),
    price       numeric(14,2) CHECK (price IS NULL OR price >= 0),
    PRIMARY KEY (contract_id, cups_code)
);
