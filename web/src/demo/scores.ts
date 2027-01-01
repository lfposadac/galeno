// Escalas de riesgo en la demo, con las mismas tablas del servidor
// (internal/modules/records/scores.go): SOFA de Vincent et al. (1996) y
// APACHE II de Knaus et al. (1985).

export type SofaIn = {
  pao2_mmhg: number; fio2: number; respiratory_support: boolean; platelets_k_ul: number; bilirubin_mg_dl: number; map_mmhg: number
  dopamine_ug_kg_min?: number; dobutamine_ug_kg_min?: number; epinephrine_ug_kg_min?: number; norepinephrine_ug_kg_min?: number
  gcs: number; creatinine_mg_dl: number; urine_output_ml_day?: number | null
}
export type ApacheIn = {
  temperature_c: number; map_mmhg: number; heart_rate: number; respiratory_rate: number; fio2: number
  pao2_mmhg?: number | null; aado2_mmhg?: number | null; arterial_ph?: number | null; hco3_mmol_l?: number | null
  sodium_mmol_l: number; potassium_mmol_l: number; creatinine_mg_dl: number; acute_renal_failure: boolean
  hematocrit_pct: number; wbc_k_ul: number; gcs: number; chronic_health: 'none' | 'nonoperative' | 'elective'
}

const num = (v: unknown) => typeof v === 'number' && Number.isFinite(v)
const within = (v: unknown, lo: number, hi: number) => num(v) && (v as number) >= lo && (v as number) <= hi

export function validateSofa(i: SofaIn): string | null {
  if (!within(i.pao2_mmhg, 20, 700)) return 'PaO2 fuera de rango'
  if (!within(i.fio2, 0.21, 1)) return 'FiO2 fuera de rango'
  if (!within(i.platelets_k_ul, 0, 2000)) return 'Plaquetas fuera de rango'
  if (!within(i.bilirubin_mg_dl, 0, 80)) return 'Bilirrubina fuera de rango'
  if (!within(i.map_mmhg, 10, 250)) return 'Presión arterial media fuera de rango'
  for (const [k, hi] of [['dopamine_ug_kg_min', 50], ['dobutamine_ug_kg_min', 50], ['epinephrine_ug_kg_min', 5], ['norepinephrine_ug_kg_min', 5]] as const)
    if (i[k] != null && !within(i[k], 0, hi)) return 'Dosis de vasopresor fuera de rango'
  if (!Number.isInteger(i.gcs) || !within(i.gcs, 3, 15)) return 'Glasgow fuera de rango'
  if (!within(i.creatinine_mg_dl, 0, 30)) return 'Creatinina fuera de rango'
  if (i.urine_output_ml_day != null && !within(i.urine_output_ml_day, 0, 20000)) return 'Diuresis fuera de rango'
  return null
}

export function sofa(i: SofaIn): [Record<string, number>, number] {
  const dop = i.dopamine_ug_kg_min ?? 0, dob = i.dobutamine_ug_kg_min ?? 0, epi = i.epinephrine_ug_kg_min ?? 0, nor = i.norepinephrine_ug_kg_min ?? 0
  const ratio = i.pao2_mmhg / i.fio2
  const c: Record<string, number> = {
    respiration: ratio < 100 && i.respiratory_support ? 4 : ratio < 200 && i.respiratory_support ? 3 : ratio < 300 ? 2 : ratio < 400 ? 1 : 0,
    coagulation: i.platelets_k_ul < 20 ? 4 : i.platelets_k_ul < 50 ? 3 : i.platelets_k_ul < 100 ? 2 : i.platelets_k_ul < 150 ? 1 : 0,
    liver: i.bilirubin_mg_dl >= 12 ? 4 : i.bilirubin_mg_dl >= 6 ? 3 : i.bilirubin_mg_dl >= 2 ? 2 : i.bilirubin_mg_dl >= 1.2 ? 1 : 0,
    cardiovascular: dop > 15 || epi > 0.1 || nor > 0.1 ? 4 : dop > 5 || epi > 0 || nor > 0 ? 3 : dop > 0 || dob > 0 ? 2 : i.map_mmhg < 70 ? 1 : 0,
    cns: i.gcs < 6 ? 4 : i.gcs <= 9 ? 3 : i.gcs <= 12 ? 2 : i.gcs <= 14 ? 1 : 0,
  }
  let renal = i.creatinine_mg_dl >= 5 ? 4 : i.creatinine_mg_dl >= 3.5 ? 3 : i.creatinine_mg_dl >= 2 ? 2 : i.creatinine_mg_dl >= 1.2 ? 1 : 0
  if (i.urine_output_ml_day != null) renal = i.urine_output_ml_day < 200 ? 4 : i.urine_output_ml_day < 500 ? Math.max(renal, 3) : renal
  c.renal = renal
  return [c, Object.values(c).reduce((a, b) => a + b, 0)]
}

export function validateApache(i: ApacheIn): string | null {
  if (!within(i.temperature_c, 20, 45)) return 'Temperatura fuera de rango'
  if (!within(i.map_mmhg, 10, 250)) return 'Presión arterial media fuera de rango'
  if (!within(i.heart_rate, 0, 300)) return 'Frecuencia cardiaca fuera de rango'
  if (!within(i.respiratory_rate, 0, 80)) return 'Frecuencia respiratoria fuera de rango'
  if (!within(i.fio2, 0.21, 1)) return 'FiO2 fuera de rango'
  if (i.fio2 >= 0.5 && !within(i.aado2_mmhg, 0, 800)) return 'Con FiO2 de 0,5 o más se usa el gradiente A-aDO2'
  if (i.fio2 < 0.5 && !within(i.pao2_mmhg, 20, 700)) return 'Con FiO2 menor de 0,5 se usa la PaO2'
  if ((i.arterial_ph == null) === (i.hco3_mmol_l == null)) return 'Envía el pH arterial o, si no hay gases, el bicarbonato'
  if (i.arterial_ph != null && !within(i.arterial_ph, 6.5, 8)) return 'pH fuera de rango'
  if (i.hco3_mmol_l != null && !within(i.hco3_mmol_l, 1, 80)) return 'Bicarbonato fuera de rango'
  if (!within(i.sodium_mmol_l, 90, 200)) return 'Sodio fuera de rango'
  if (!within(i.potassium_mmol_l, 1, 10)) return 'Potasio fuera de rango'
  if (!within(i.creatinine_mg_dl, 0, 30)) return 'Creatinina fuera de rango'
  if (!within(i.hematocrit_pct, 5, 80)) return 'Hematocrito fuera de rango'
  if (!within(i.wbc_k_ul, 0, 500)) return 'Leucocitos fuera de rango'
  if (!Number.isInteger(i.gcs) || !within(i.gcs, 3, 15)) return 'Glasgow fuera de rango'
  if (!['none', 'nonoperative', 'elective'].includes(i.chronic_health)) return 'Estado de salud crónico inválido'
  return null
}

/** Puntos por tramos: el primer umbral que el valor alcanza; si ninguno, `below`. */
const bands = (v: number, list: [number, number][], below: number) => list.find(([min]) => v >= min)?.[1] ?? below

export function apache(i: ApacheIn, age: number): [Record<string, number>, number] {
  const c: Record<string, number> = {
    temperature: bands(i.temperature_c, [[41, 4], [39, 3], [38.5, 1], [36, 0], [34, 1], [32, 2], [30, 3]], 4),
    map: bands(i.map_mmhg, [[160, 4], [130, 3], [110, 2], [70, 0], [50, 2]], 4),
    heart_rate: bands(i.heart_rate, [[180, 4], [140, 3], [110, 2], [70, 0], [55, 2], [40, 3]], 4),
    respiratory_rate: bands(i.respiratory_rate, [[50, 4], [35, 3], [25, 1], [12, 0], [10, 1], [6, 2]], 4),
    sodium: bands(i.sodium_mmol_l, [[180, 4], [160, 3], [155, 2], [150, 1], [130, 0], [120, 2], [111, 3]], 4),
    potassium: bands(i.potassium_mmol_l, [[7, 4], [6, 3], [5.5, 1], [3.5, 0], [3, 1], [2.5, 2]], 4),
    hematocrit: bands(i.hematocrit_pct, [[60, 4], [50, 2], [46, 1], [30, 0], [20, 2]], 4),
    wbc: bands(i.wbc_k_ul, [[40, 4], [20, 2], [15, 1], [3, 0], [1, 2]], 4),
    gcs: 15 - i.gcs,
  }
  if (i.fio2 >= 0.5) c.oxygenation = bands(i.aado2_mmhg!, [[500, 4], [350, 3], [200, 2]], 0)
  else {
    const p = i.pao2_mmhg!
    c.oxygenation = p > 70 ? 0 : p >= 61 ? 1 : p >= 55 ? 3 : 4
  }
  c.acid_base = i.arterial_ph != null
    ? bands(i.arterial_ph, [[7.7, 4], [7.6, 3], [7.5, 1], [7.33, 0], [7.25, 2], [7.15, 3]], 4)
    : bands(i.hco3_mmol_l!, [[52, 4], [41, 3], [32, 1], [22, 0], [18, 2], [15, 3]], 4)
  const creat = bands(i.creatinine_mg_dl, [[3.5, 4], [2, 3], [1.5, 2], [0.6, 0]], 2)
  c.creatinine = i.acute_renal_failure ? creat * 2 : creat
  c.age = bands(age, [[75, 6], [65, 5], [55, 3], [45, 2]], 0)
  c.chronic_health = { none: 0, nonoperative: 5, elective: 2 }[i.chronic_health]
  return [c, Object.values(c).reduce((a, b) => a + b, 0)]
}
