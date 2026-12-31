// Modelos de historia de la demo: los mismos de la migración 0014, con la
// validación y las fórmulas del servidor (internal/modules/records/templates.go).
// Este archivo se genera desde la migración; no se edita a mano.

export interface TemplateField {
  key: string
  label: string
  type: 'text' | 'number' | 'select' | 'date' | 'computed'
  required?: boolean
  unit?: string
  min?: number
  max?: number
  options?: string[]
  formula?: 'bmi' | 'map'
  inputs?: string[]
}
export interface Template {
  code: string
  version: number
  name: string
  specialty: string
  kind: 'consultation' | 'evolution' | 'nursing'
  active: boolean
  fields: TemplateField[]
}

export const TEMPLATES: Template[] = [
  {
    "code": "medicina-general",
    "version": 1,
    "name": "Consulta de medicina general",
    "specialty": "Medicina general",
    "kind": "consultation",
    "active": true,
    "fields": [
      {
        "key": "weight_kg",
        "label": "Peso",
        "type": "number",
        "unit": "kg",
        "required": true,
        "min": 0.5,
        "max": 400
      },
      {
        "key": "height_cm",
        "label": "Talla",
        "type": "number",
        "unit": "cm",
        "required": true,
        "min": 30,
        "max": 250
      },
      {
        "key": "bmi",
        "label": "Índice de masa corporal",
        "type": "computed",
        "unit": "kg/m²",
        "formula": "bmi",
        "inputs": [
          "weight_kg",
          "height_cm"
        ]
      },
      {
        "key": "systolic_mmhg",
        "label": "Presión sistólica",
        "type": "number",
        "unit": "mmHg",
        "required": true,
        "min": 40,
        "max": 300
      },
      {
        "key": "diastolic_mmhg",
        "label": "Presión diastólica",
        "type": "number",
        "unit": "mmHg",
        "required": true,
        "min": 20,
        "max": 200
      },
      {
        "key": "map_mmhg",
        "label": "Presión arterial media",
        "type": "computed",
        "unit": "mmHg",
        "formula": "map",
        "inputs": [
          "systolic_mmhg",
          "diastolic_mmhg"
        ]
      },
      {
        "key": "heart_rate",
        "label": "Frecuencia cardiaca",
        "type": "number",
        "unit": "lpm",
        "required": true,
        "min": 20,
        "max": 250
      },
      {
        "key": "resp_rate",
        "label": "Frecuencia respiratoria",
        "type": "number",
        "unit": "rpm",
        "min": 4,
        "max": 80
      },
      {
        "key": "temperature_c",
        "label": "Temperatura",
        "type": "number",
        "unit": "°C",
        "min": 30,
        "max": 45
      },
      {
        "key": "spo2",
        "label": "Saturación de oxígeno",
        "type": "number",
        "unit": "%",
        "min": 50,
        "max": 100
      },
      {
        "key": "tobacco",
        "label": "Consumo de tabaco",
        "type": "select",
        "required": true,
        "options": [
          "No fuma",
          "Fuma",
          "Exfumador"
        ]
      }
    ]
  },
  {
    "code": "pediatria",
    "version": 1,
    "name": "Consulta de pediatría",
    "specialty": "Pediatría",
    "kind": "consultation",
    "active": true,
    "fields": [
      {
        "key": "weight_kg",
        "label": "Peso",
        "type": "number",
        "unit": "kg",
        "required": true,
        "min": 0.3,
        "max": 150
      },
      {
        "key": "height_cm",
        "label": "Talla",
        "type": "number",
        "unit": "cm",
        "required": true,
        "min": 20,
        "max": 200
      },
      {
        "key": "bmi",
        "label": "Índice de masa corporal",
        "type": "computed",
        "unit": "kg/m²",
        "formula": "bmi",
        "inputs": [
          "weight_kg",
          "height_cm"
        ]
      },
      {
        "key": "head_circumference_cm",
        "label": "Perímetro cefálico",
        "type": "number",
        "unit": "cm",
        "min": 20,
        "max": 70
      },
      {
        "key": "temperature_c",
        "label": "Temperatura",
        "type": "number",
        "unit": "°C",
        "required": true,
        "min": 30,
        "max": 45
      },
      {
        "key": "heart_rate",
        "label": "Frecuencia cardiaca",
        "type": "number",
        "unit": "lpm",
        "required": true,
        "min": 40,
        "max": 250
      },
      {
        "key": "vaccination",
        "label": "Esquema de vacunación",
        "type": "select",
        "required": true,
        "options": [
          "Completo para la edad",
          "Incompleto",
          "Sin carné"
        ]
      },
      {
        "key": "feeding",
        "label": "Alimentación",
        "type": "select",
        "options": [
          "Lactancia materna exclusiva",
          "Lactancia mixta",
          "Fórmula",
          "Complementaria",
          "Familiar"
        ]
      }
    ]
  },
  {
    "code": "ginecologia",
    "version": 1,
    "name": "Consulta de ginecología",
    "specialty": "Ginecología",
    "kind": "consultation",
    "active": true,
    "fields": [
      {
        "key": "last_period",
        "label": "Fecha de la última menstruación",
        "type": "date"
      },
      {
        "key": "pregnancies",
        "label": "Gestaciones",
        "type": "number",
        "required": true,
        "min": 0,
        "max": 30
      },
      {
        "key": "births",
        "label": "Partos",
        "type": "number",
        "required": true,
        "min": 0,
        "max": 30
      },
      {
        "key": "cesareans",
        "label": "Cesáreas",
        "type": "number",
        "required": true,
        "min": 0,
        "max": 30
      },
      {
        "key": "abortions",
        "label": "Abortos",
        "type": "number",
        "required": true,
        "min": 0,
        "max": 30
      },
      {
        "key": "contraception",
        "label": "Método de planificación",
        "type": "select",
        "options": [
          "Ninguno",
          "Hormonal oral",
          "Hormonal inyectable",
          "Implante subdérmico",
          "Dispositivo intrauterino",
          "Preservativo",
          "Definitivo"
        ]
      },
      {
        "key": "last_cytology",
        "label": "Última citología",
        "type": "date"
      }
    ]
  }
]

/** Valida los valores contra el modelo y calcula las fórmulas (como fillTemplate en Go). */
export function fillTemplate(t: Template, input: Record<string, unknown>, error: (title: string, detail?: string) => Error): Record<string, string> {
  for (const k of Object.keys(input)) if (!t.fields.some((f) => f.key === k)) throw error(`Campo desconocido: ${k}`, `No está en el modelo ${t.name}`)
  const out: Record<string, string> = {}
  const nums: Record<string, number> = {}
  for (const f of t.fields) {
    if (f.type === 'computed') continue
    let v = typeof input[f.key] === 'string' ? (input[f.key] as string).trim() : ''
    if (!v) {
      if (f.required) throw error(`Falta: ${f.label}`, `Es obligatorio en ${t.name}`)
      continue
    }
    if (f.type === 'number') {
      const n = Number(v.replace(',', '.'))
      if (!Number.isFinite(n)) throw error(`${f.label}: escribe un número`)
      if ((f.min !== undefined && n < f.min) || (f.max !== undefined && n > f.max)) throw error(`${f.label} fuera de rango`, `Entre ${f.min} y ${f.max} ${f.unit ?? ''}`.trim())
      nums[f.key] = n
      v = String(n)
    } else if (f.type === 'select') {
      if (!f.options?.includes(v)) throw error(`${f.label}: opción inválida`, f.options?.join(', '))
    } else if (f.type === 'date') {
      if (!/^\d{4}-\d{2}-\d{2}$/.test(v) || Number.isNaN(Date.parse(v))) throw error(`${f.label}: fecha inválida`, 'AAAA-MM-DD')
      if (Date.parse(v) > Date.now()) throw error(`${f.label}: la fecha no puede ser futura`)
    } else if (v.length > 2000) throw error(`${f.label}: demasiado largo`)
    out[f.key] = v
  }
  for (const f of t.fields) {
    if (f.type !== 'computed' || f.inputs?.length !== 2) continue
    const [a, b] = f.inputs.map((k) => nums[k])
    if (a === undefined || b === undefined) continue
    if (f.formula === 'bmi' && b > 0) out[f.key] = (Math.round((a / (b / 100) ** 2) * 10) / 10).toFixed(1)
    if (f.formula === 'map') out[f.key] = String(Math.round((a + 2 * b) / 3))
  }
  return out
}
