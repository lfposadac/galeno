-- Modelos de historia por especialidad: campos con tipo, obligatoriedad,
-- listas y fórmulas. Son datos versionados: una versión publicada no cambia;
-- un ajuste es una versión nueva. Cada nota guarda el modelo y la versión con
-- que se escribió, así una nota vieja se sigue leyendo con sus campos.
--
-- Campo (fields, arreglo JSON): {"key", "label", "type": text|number|select|date|computed,
--   "required", "unit", "min", "max", "options": [...], "formula": bmi|map, "inputs": [...]}.
-- Las fórmulas las calcula el servidor; el cliente solo las muestra.

CREATE TABLE records.templates (
    code      text NOT NULL CHECK (code ~ '^[a-z0-9-]{3,40}$'),
    version   integer NOT NULL CHECK (version >= 1),
    name      text NOT NULL CHECK (length(btrim(name)) BETWEEN 3 AND 120),
    specialty text NOT NULL CHECK (length(btrim(specialty)) BETWEEN 3 AND 120),
    kind      text NOT NULL CHECK (kind IN ('consultation', 'evolution', 'nursing')),
    fields    jsonb NOT NULL CHECK (jsonb_typeof(fields) = 'array' AND jsonb_array_length(fields) BETWEEN 1 AND 60),
    active    boolean NOT NULL DEFAULT true,
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (code, version)
);

-- Una versión publicada no cambia; solo se puede retirar (active = false).
CREATE FUNCTION records.protect_template() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'DELETE' OR NEW.code <> OLD.code OR NEW.version <> OLD.version OR NEW.name <> OLD.name
        OR NEW.specialty <> OLD.specialty OR NEW.kind <> OLD.kind OR NEW.fields <> OLD.fields THEN
        RAISE EXCEPTION 'versión de modelo publicada: no se modifica; crea una versión nueva'
            USING ERRCODE = 'restrict_violation';
    END IF;
    RETURN NEW;
END;
$$;
CREATE TRIGGER templates_immutable BEFORE UPDATE OR DELETE ON records.templates
    FOR EACH ROW EXECUTE FUNCTION records.protect_template();

ALTER TABLE records.notes
    ADD COLUMN template_code    text,
    ADD COLUMN template_version integer,
    ADD COLUMN fields           jsonb CHECK (fields IS NULL OR jsonb_typeof(fields) = 'object'),
    ADD CONSTRAINT notes_template FOREIGN KEY (template_code, template_version) REFERENCES records.templates (code, version),
    ADD CONSTRAINT notes_template_fields CHECK ((template_code IS NULL) = (fields IS NULL));

INSERT INTO records.templates (code, version, name, specialty, kind, fields) VALUES
('medicina-general', 1, 'Consulta de medicina general', 'Medicina general', 'consultation', '[
  {"key": "weight_kg", "label": "Peso", "type": "number", "unit": "kg", "required": true, "min": 0.5, "max": 400},
  {"key": "height_cm", "label": "Talla", "type": "number", "unit": "cm", "required": true, "min": 30, "max": 250},
  {"key": "bmi", "label": "Índice de masa corporal", "type": "computed", "unit": "kg/m²", "formula": "bmi", "inputs": ["weight_kg", "height_cm"]},
  {"key": "systolic_mmhg", "label": "Presión sistólica", "type": "number", "unit": "mmHg", "required": true, "min": 40, "max": 300},
  {"key": "diastolic_mmhg", "label": "Presión diastólica", "type": "number", "unit": "mmHg", "required": true, "min": 20, "max": 200},
  {"key": "map_mmhg", "label": "Presión arterial media", "type": "computed", "unit": "mmHg", "formula": "map", "inputs": ["systolic_mmhg", "diastolic_mmhg"]},
  {"key": "heart_rate", "label": "Frecuencia cardiaca", "type": "number", "unit": "lpm", "required": true, "min": 20, "max": 250},
  {"key": "resp_rate", "label": "Frecuencia respiratoria", "type": "number", "unit": "rpm", "min": 4, "max": 80},
  {"key": "temperature_c", "label": "Temperatura", "type": "number", "unit": "°C", "min": 30, "max": 45},
  {"key": "spo2", "label": "Saturación de oxígeno", "type": "number", "unit": "%", "min": 50, "max": 100},
  {"key": "tobacco", "label": "Consumo de tabaco", "type": "select", "required": true, "options": ["No fuma", "Fuma", "Exfumador"]}
]'),
('pediatria', 1, 'Consulta de pediatría', 'Pediatría', 'consultation', '[
  {"key": "weight_kg", "label": "Peso", "type": "number", "unit": "kg", "required": true, "min": 0.3, "max": 150},
  {"key": "height_cm", "label": "Talla", "type": "number", "unit": "cm", "required": true, "min": 20, "max": 200},
  {"key": "bmi", "label": "Índice de masa corporal", "type": "computed", "unit": "kg/m²", "formula": "bmi", "inputs": ["weight_kg", "height_cm"]},
  {"key": "head_circumference_cm", "label": "Perímetro cefálico", "type": "number", "unit": "cm", "min": 20, "max": 70},
  {"key": "temperature_c", "label": "Temperatura", "type": "number", "unit": "°C", "required": true, "min": 30, "max": 45},
  {"key": "heart_rate", "label": "Frecuencia cardiaca", "type": "number", "unit": "lpm", "required": true, "min": 40, "max": 250},
  {"key": "vaccination", "label": "Esquema de vacunación", "type": "select", "required": true, "options": ["Completo para la edad", "Incompleto", "Sin carné"]},
  {"key": "feeding", "label": "Alimentación", "type": "select", "options": ["Lactancia materna exclusiva", "Lactancia mixta", "Fórmula", "Complementaria", "Familiar"]}
]'),
('ginecologia', 1, 'Consulta de ginecología', 'Ginecología', 'consultation', '[
  {"key": "last_period", "label": "Fecha de la última menstruación", "type": "date"},
  {"key": "pregnancies", "label": "Gestaciones", "type": "number", "required": true, "min": 0, "max": 30},
  {"key": "births", "label": "Partos", "type": "number", "required": true, "min": 0, "max": 30},
  {"key": "cesareans", "label": "Cesáreas", "type": "number", "required": true, "min": 0, "max": 30},
  {"key": "abortions", "label": "Abortos", "type": "number", "required": true, "min": 0, "max": 30},
  {"key": "contraception", "label": "Método de planificación", "type": "select", "options": ["Ninguno", "Hormonal oral", "Hormonal inyectable", "Implante subdérmico", "Dispositivo intrauterino", "Preservativo", "Definitivo"]},
  {"key": "last_cytology", "label": "Última citología", "type": "date"}
]');
