-- Plataforma: la institución que opera esta instalación y sus sedes.
-- Ver docs/adr/0002-una-institucion-por-instalacion.md y 0004-contabilidad-configurable.md.

CREATE SCHEMA IF NOT EXISTS platform;

-- Una sola fila: una instalación atiende a una institución (IPS o ESE).
CREATE TABLE platform.institution (
    singleton         boolean PRIMARY KEY DEFAULT true CHECK (singleton),
    name              text NOT NULL CHECK (length(btrim(name)) BETWEEN 2 AND 200),
    nit               text NOT NULL CHECK (nit ~ '^[0-9]{6,15}$'),
    nit_dv            smallint NOT NULL CHECK (nit_dv BETWEEN 0 AND 9),
    kind              text NOT NULL CHECK (kind IN ('private', 'ese')),
    -- Una ESE lleva el régimen de la CGN; una institución privada, NIIF.
    accounting_regime text NOT NULL CHECK (accounting_regime IN ('niif', 'cgn')),
    created_at        timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT institution_regime_matches_kind CHECK ((kind = 'ese') = (accounting_regime = 'cgn'))
);

-- Sedes de la institución. El acceso del personal se limita por sede.
CREATE TABLE platform.sites (
    id                uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    code              text NOT NULL UNIQUE CHECK (code ~ '^[A-Z0-9-]{1,20}$'),
    name              text NOT NULL CHECK (length(btrim(name)) BETWEEN 2 AND 200),
    -- Código DIVIPOLA del municipio (DANE): 2 dígitos de departamento y 3 de municipio.
    municipality_code text NOT NULL CHECK (municipality_code ~ '^[0-9]{5}$'),
    active            boolean NOT NULL DEFAULT true,
    created_at        timestamptz NOT NULL DEFAULT now()
);
