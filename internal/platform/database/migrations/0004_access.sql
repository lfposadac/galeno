-- Roles del personal, asignados por sede y con vigencia. Un rol no se borra:
-- se revoca, para que quede la historia de quién tuvo qué permiso y cuándo.

CREATE SCHEMA IF NOT EXISTS access;

CREATE TABLE access.role_assignments (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id    uuid NOT NULL REFERENCES identity.users (id),
    site_id    uuid NOT NULL REFERENCES platform.sites (id),
    role       text NOT NULL CHECK (role IN (
                   'doctor', 'nurse', 'nursing_assistant', 'lab_scientist', 'pharmacist',
                   'admissions', 'billing', 'claims_auditor', 'receivables', 'accounting',
                   'purchasing', 'human_resources', 'legal', 'management', 'internal_audit',
                   'system_admin')),
    starts_at  timestamptz NOT NULL DEFAULT now(),
    ends_at    timestamptz,
    granted_by uuid REFERENCES identity.users (id),
    revoked_at timestamptz,
    revoked_by uuid REFERENCES identity.users (id),
    created_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT role_assignments_period CHECK (ends_at IS NULL OR ends_at > starts_at),
    -- Nadie se asigna roles a sí mismo.
    CONSTRAINT role_assignments_not_self CHECK (granted_by IS NULL OR granted_by <> user_id)
);

-- Un mismo rol vigente no se repite para la misma persona y sede.
CREATE UNIQUE INDEX role_assignments_active ON access.role_assignments (user_id, site_id, role) WHERE revoked_at IS NULL;
CREATE INDEX role_assignments_user ON access.role_assignments (user_id);
