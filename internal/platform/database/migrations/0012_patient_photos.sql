-- Foto del paciente para identificarlo en la banda y en la ficha.
--
-- Se guarda solo la versión que produce el servidor: JPEG re-codificado de
-- máximo 480 px por lado, sin metadatos (la cámara deja en EXIF la ubicación
-- y el equipo). Una foto nueva reemplaza la anterior; la bitácora guarda quién
-- la cambió y quién la miró.

CREATE TABLE patients.photos (
    patient_id   uuid PRIMARY KEY REFERENCES patients.patients (id),
    content      bytea NOT NULL CHECK (octet_length(content) BETWEEN 100 AND 262144),
    content_type text NOT NULL CHECK (content_type = 'image/jpeg'),
    width        integer NOT NULL CHECK (width BETWEEN 16 AND 480),
    height       integer NOT NULL CHECK (height BETWEEN 16 AND 480),
    sha256       text NOT NULL CHECK (sha256 ~ '^[0-9a-f]{64}$'),
    uploaded_at  timestamptz NOT NULL DEFAULT now(),
    uploaded_by  uuid NOT NULL REFERENCES identity.users (id)
);

-- La foto identifica a la persona por su rostro: se trata como dato sensible
-- (Ley 1581 de 2012, art. 5 y 6). Es opcional, necesita autorización propia
-- del paciente y revocar esa autorización la borra.
ALTER TABLE patients.data_consents DROP CONSTRAINT data_consents_purpose_check;
ALTER TABLE patients.data_consents ADD CONSTRAINT data_consents_purpose_check
    CHECK (purpose IN ('care', 'interoperability', 'contact', 'research', 'photo'));
