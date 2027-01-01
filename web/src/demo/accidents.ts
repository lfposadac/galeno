// Accidentes de tránsito y eventos catastróficos en la demo, con las reglas del
// servidor (internal/modules/accidents): listas de la Circular ADRES 3 de 2026.

export const FUR_VERSION = 'circular-adres-3-2026'
export const FUR_CODES: [string, string, string][] = [
  ...([['01', 'Accidente de tránsito'], ['02', 'Sismo'], ['03', 'Maremoto'], ['04', 'Erupción volcánica'], ['05', 'Deslizamiento de tierra'],
    ['06', 'Inundación'], ['07', 'Avalancha'], ['08', 'Incendio natural'], ['09', 'Explosión terrorista'], ['10', 'Incendio terrorista'],
    ['11', 'Combate'], ['12', 'Ataques a municipios'], ['13', 'Masacre'], ['14', 'Desplazados'], ['15', 'Mina antipersonal'], ['16', 'Huracán'],
    ['17', 'Otro'], ['25', 'Rayo'], ['26', 'Vendaval'], ['27', 'Tornado']] as const).map(([c, n]) => ['event_nature', c, n] as [string, string, string]),
  ...([['01', 'Conductor'], ['02', 'Peatón'], ['03', 'Ocupante'], ['04', 'Ciclista']] as const).map(([c, n]) => ['victim_condition', c, n] as [string, string, string]),
  ...([['2', 'No asegurado'], ['3', 'Vehículo fantasma'], ['4', 'Póliza falsa'], ['6', 'Cobertura tarifa diferencial (Decreto 2497 de 2022)'],
    ['7', 'No asegurado, propietario indeterminado o sin información'], ['8', 'Vehículo sin placa']] as const)
    .map(([c, n]) => ['insurance_status', c, n] as [string, string, string]),
  ...([['01', 'Automóvil'], ['02', 'Bus'], ['03', 'Buseta'], ['04', 'Camión'], ['05', 'Camioneta'], ['06', 'Campero'], ['07', 'Microbús'],
    ['08', 'Tractocamión'], ['09', 'Transporte escolar'], ['10', 'Motocicleta'], ['14', 'Motocarro'], ['17', 'Mototriciclo'], ['19', 'Cuatrimoto'],
    ['20', 'Moto extranjera'], ['21', 'Vehículo extranjero'], ['22', 'Volqueta'], ['23', 'Transporte masivo']] as const)
    .map(([c, n]) => ['vehicle_type', c, n] as [string, string, string]),
  ...([['1', 'Atención inicial del evento'], ['2', 'Transporte primario'], ['3', 'Transporte secundario'], ['4', 'Continuidad de atención hospitalaria'],
    ['5', 'Atención ambulatoria'], ['6', 'Atención inicial y transporte primario'], ['7', 'Atención inicial y transporte secundario'],
    ['8', 'Atención inicial, transporte primario y transporte secundario']] as const).map(([c, n]) => ['care_type', c, n] as [string, string, string]),
  ['ambulance_service', '1', 'Básico'], ['ambulance_service', '2', 'Medicalizado'],
]
const has = (list: string, code: unknown) => typeof code === 'string' && FUR_CODES.some(([l, c]) => l === list && c === code)

export type Person = {
  document_type: string; document_number: string; first_name: string; middle_name?: string | null; first_surname?: string | null
  second_surname?: string | null; address?: string | null; phone?: string | null; municipality_code?: string | null
}
export type AccidentInput = {
  nature: string; other_description?: string | null; victim_condition?: string | null; occurred_on: string; zone: string
  municipality_code: string; address: string; description: string; insured?: boolean; insurance_status?: string | null; plate?: string | null
  vehicle_type?: string | null; insurer_code?: string | null; policy_number?: string | null; policy_from?: string | null; policy_to?: string | null
  siras_number?: string | null; tope_exhausted?: boolean | null; owner?: Person | null; driver?: Person | null; osteosynthesis?: boolean
  care_type: string; remission?: Record<string, string> | null; transport?: Record<string, string> | null
}

const plate = /^[A-Z0-9]{3,10}$/
const phone = /^(3[0-9]{9}|60[0-9]{8})$/
const divipola = /^[0-9]{5}$/
const hab = /^[0-9]{10,12}$/
const doc = /^[A-Z0-9-]{3,20}$/
const clean = (v: unknown, upper = false) => {
  if (typeof v !== 'string') return null
  const x = upper ? v.trim().toUpperCase() : v.trim()
  return x === '' ? null : x
}

function person(p: Person, who: string, docs: string[]): string | null {
  p.document_type = (p.document_type ?? '').trim().toUpperCase()
  p.document_number = (p.document_number ?? '').trim().toUpperCase()
  p.first_name = (p.first_name ?? '').trim()
  for (const k of ['middle_name', 'first_surname', 'second_surname', 'address', 'phone', 'municipality_code'] as const) p[k] = clean(p[k])
  if (!docs.includes(p.document_type)) return `Tipo de documento inválido: ${who}`
  if (!doc.test(p.document_number)) return `Número de documento inválido: ${who}`
  if (!p.first_name || p.first_name.length > 30) return `Escribe el primer nombre o la razón social: ${who}`
  if (p.document_type !== 'NI' && !p.first_surname) return `Escribe el primer apellido: ${who}`
  if (p.phone && !phone.test(p.phone)) return `Teléfono inválido: ${who}`
  if (p.municipality_code && !divipola.test(p.municipality_code)) return `Municipio inválido: ${who}`
  return null
}

/** Revisa formatos y combinaciones; devuelve el error o null. Normaliza la entrada. */
export function validateAccident(i: AccidentInput, today: string): string | null {
  i.other_description = clean(i.other_description)
  i.victim_condition = clean(i.victim_condition)
  i.insurance_status = clean(i.insurance_status)
  i.plate = clean(i.plate, true)?.replace(/[-\s]/g, '') ?? null
  i.vehicle_type = clean(i.vehicle_type)
  i.insurer_code = clean(i.insurer_code, true)
  i.policy_number = clean(i.policy_number, true)
  i.policy_from = clean(i.policy_from)
  i.policy_to = clean(i.policy_to)
  i.siras_number = clean(i.siras_number, true)
  i.address = (i.address ?? '').trim()
  i.description = (i.description ?? '').trim()
  i.insured = !!i.insured
  i.osteosynthesis = !!i.osteosynthesis
  const accident = i.nature === '01'
  if (!has('event_nature', i.nature)) return 'Naturaleza del evento inválida'
  if ((i.nature === '17') !== !!i.other_description) return 'Describe el otro evento solo si la naturaleza es «Otro»'
  if (!/^\d{4}-\d{2}-\d{2}$/.test(i.occurred_on ?? '')) return 'Fecha del evento inválida'
  if (i.occurred_on > today) return 'La fecha del evento no puede ser futura'
  if (i.zone !== '01' && i.zone !== '02') return 'Zona inválida'
  if (!divipola.test(i.municipality_code ?? '')) return 'Municipio del evento inválido'
  if (i.address.length < 3 || i.address.length > 100) return 'Dirección del evento inválida'
  if (i.description.length < 100 || i.description.length > 1000 || i.description.includes(',')) return 'Descripción del evento inválida'
  if (!accident && (i.victim_condition || i.insurance_status || i.insured || i.plate || i.vehicle_type || i.insurer_code || i.policy_number ||
    i.owner || i.driver || i.tope_exhausted != null || i.siras_number)) return 'Los datos del vehículo, el propietario y el conductor son solo de accidentes de tránsito'
  if (accident) {
    if (!has('victim_condition', i.victim_condition)) return 'Condición de la víctima inválida'
    if (i.insured === !!i.insurance_status) return 'Indica si el vehículo tiene SOAT vigente o, si no, su estado de aseguramiento'
    if (i.insurance_status && !has('insurance_status', i.insurance_status)) return 'Estado de aseguramiento inválido'
    if (i.plate && !plate.test(i.plate)) return 'Placa inválida'
    if (i.vehicle_type && !has('vehicle_type', i.vehicle_type)) return 'Tipo de vehículo inválido'
    if (i.policy_from && i.policy_to && i.policy_from > i.policy_to) return 'La vigencia de la póliza termina antes de empezar'
    if (i.owner) { const e = person(i.owner, 'propietario', ['CC', 'CE', 'CD', 'PA', 'PE', 'DE', 'PT', 'NI']); if (e) return e }
    if (i.driver) { const e = person(i.driver, 'conductor', ['TI', 'CC', 'CE', 'CD', 'PA', 'PE', 'DE', 'PT', 'SC', 'AS', 'MS']); if (e) return e }
  }
  if (!has('care_type', i.care_type)) return 'Tipo de atención inválido'
  if (!!i.remission !== ['3', '7', '8'].includes(i.care_type)) return 'La remisión va solo con transporte secundario'
  if (!!i.transport !== ['2', '6', '8'].includes(i.care_type)) return 'El transporte va solo con transporte primario'
  if (i.remission) {
    const r = i.remission
    r.ambulance_plate = (r.ambulance_plate ?? '').trim().toUpperCase().replace(/-/g, '')
    if (!plate.test(r.ambulance_plate)) return 'Placa de la ambulancia inválida'
    if (!has('ambulance_service', r.service_type)) return 'Tipo de servicio de la ambulancia inválido'
    if (!hab.test(r.referring_provider ?? '') || !hab.test(r.receiving_provider ?? '')) return 'Código de habilitación inválido'
    if (!r.accepted_at) return 'Falta la fecha y hora de aceptación de la remisión'
  }
  if (i.transport) {
    const t = i.transport
    t.ambulance_plate = (t.ambulance_plate ?? '').trim().toUpperCase().replace(/-/g, '')
    if (!has('ambulance_service', t.service_type)) return 'Tipo de servicio de la ambulancia inválido'
    if (!plate.test(t.ambulance_plate)) return 'Placa de la ambulancia inválida'
    if (!hab.test(t.receiving_provider ?? '')) return 'Código de habilitación inválido'
    if (!t.pickup_address?.trim() || !t.destination_address?.trim()) return 'Escribe las direcciones de recogida y de destino'
  }
  return null
}

export const payerOf = (i: AccidentInput) => (i.nature === '01' && i.insured ? 'soat' : 'adres')

export function missingOf(i: AccidentInput, victim: { address?: string | null; municipality_code?: string | null; phone?: string | null }): string[] {
  const out: string[] = []
  const add = (c: boolean, s: string) => c && out.push(s)
  add(!victim.address, 'la dirección de residencia de la víctima')
  add(!victim.municipality_code, 'el municipio de residencia de la víctima')
  add(!victim.phone || !phone.test(victim.phone.replace(/\s/g, '')), 'el teléfono de la víctima con 10 dígitos')
  if (i.nature === '01') {
    const st = i.insurance_status ?? ''
    const inn = (...l: string[]) => l.includes(st)
    add((!!i.insured || inn('2', '4', '6', '7')) && !i.plate, 'la placa del vehículo')
    add(st !== '3' && !i.vehicle_type, 'el tipo de vehículo')
    const policy = !!i.insured || inn('4', '6')
    add(policy && !i.insurer_code, 'el código de la aseguradora')
    add(policy && !i.policy_number, 'el número de la póliza SOAT')
    add(policy && (!i.policy_from || !i.policy_to), 'la vigencia de la póliza')
    add(i.occurred_on >= '2023-06-01' && !i.siras_number, 'el número de radicado SIRAS')
    add(st === '6' && i.tope_exhausted == null, 'si se cobra por agotamiento del tope de la aseguradora')
    add(inn('2', '4', '6', '8') && !i.owner, 'los datos del propietario')
    if (i.owner && i.owner.document_type !== 'NI' && inn('2', '4', '6', '8'))
      add(!i.owner.address || !i.owner.phone || !i.owner.municipality_code, 'la dirección, el teléfono y el municipio del propietario')
    add(inn('2', '4', '6', '7', '8') && !i.driver, 'los datos del conductor')
    if (i.driver && inn('2', '4', '6', '7', '8'))
      add(!i.driver.address || !i.driver.phone || !i.driver.municipality_code, 'la dirección, el teléfono y el municipio del conductor')
  }
  out.push('el número de la factura, que llega con el módulo de facturación')
  return out
}
