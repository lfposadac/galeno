-- Identidad: personal con contraseña y doble factor obligatorio, desafíos de
-- inicio de sesión y sesiones con refresh token rotativo.

CREATE SCHEMA IF NOT EXISTS identity;

CREATE TABLE identity.users (
    id             uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    email          text NOT NULL UNIQUE
                   CHECK (email = lower(email) AND length(email) <= 254 AND email ~ '^[^@\s]+@[^@\s]+\.[^@\s]+$'),
    full_name      text NOT NULL CHECK (length(btrim(full_name)) BETWEEN 2 AND 200),
    password_hash  text NOT NULL,
    -- Secreto TOTP cifrado con MFA_KEY (AES-256-GCM, atado al id del usuario).
    totp_secret    bytea,
    mfa_enabled    boolean NOT NULL DEFAULT false,
    -- Último paso TOTP aceptado: el mismo código no sirve dos veces.
    totp_last_step bigint NOT NULL DEFAULT 0,
    active         boolean NOT NULL DEFAULT true,
    failed_logins  integer NOT NULL DEFAULT 0 CHECK (failed_logins >= 0),
    locked_until   timestamptz,
    created_at     timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT users_mfa_needs_secret CHECK (NOT mfa_enabled OR totp_secret IS NOT NULL)
);

-- Paso intermedio entre la contraseña y el código: vive 5 minutos y se usa una vez.
CREATE TABLE identity.challenges (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id    uuid NOT NULL REFERENCES identity.users (id) ON DELETE CASCADE,
    token_hash bytea NOT NULL UNIQUE CHECK (length(token_hash) = 32),
    expires_at timestamptz NOT NULL,
    used_at    timestamptz,
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX challenges_user ON identity.challenges (user_id);

-- Refresh tokens: se guarda solo su hash. Cada renovación crea uno nuevo en la
-- misma familia; reutilizar uno ya renovado revoca la familia completa.
CREATE TABLE identity.sessions (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id     uuid NOT NULL REFERENCES identity.users (id) ON DELETE CASCADE,
    family      uuid NOT NULL,
    token_hash  bytea NOT NULL UNIQUE CHECK (length(token_hash) = 32),
    expires_at  timestamptz NOT NULL,
    revoked_at  timestamptz,
    replaced_at timestamptz,
    created_at  timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX sessions_user ON identity.sessions (user_id);
CREATE INDEX sessions_family ON identity.sessions (family);
