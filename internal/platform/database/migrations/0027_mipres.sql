-- Tecnologías no financiadas con la UPC: se prescriben en MIPRES (Resolución
-- 1816 de 2026) y la fórmula guarda el número de prescripción MIPRES (20
-- dígitos en los anexos técnicos del Ministerio) y la justificación.
ALTER TABLE reference.medications ADD COLUMN upc_funded boolean NOT NULL DEFAULT true;
INSERT INTO reference.medications (code, dci, concentration, form, version, upc_funded) VALUES
    ('MUESTRA-008', 'Medicamento de muestra no financiado con la UPC', '100 mg', 'Tableta', 'muestra', false);

ALTER TABLE records.prescription_items
    ADD COLUMN mipres_number text CHECK (mipres_number IS NULL OR mipres_number ~ '^[0-9]{20}$'),
    ADD COLUMN mipres_justification text CHECK (mipres_justification IS NULL OR length(btrim(mipres_justification)) BETWEEN 10 AND 1000),
    ADD CHECK ((mipres_number IS NULL) = (mipres_justification IS NULL));
