// Personal y pacientes ficticios de la demo (AGENTS.md, regla 1: ningún dato
// real, ni anonimizado). Documentos inventados en rangos que no se asignan.
import { apache, sofa, type ApacheIn, type SofaIn } from './scores'
import { ageAt } from './epicrisis'
import { FUR_VERSION } from './accidents'
import { lotFor, move } from './inventory'
import { verificationDigit } from './purchasing'
import { addDays, bogota, bogotaDay, type Appointment, type Block, type ClinicService, type Room } from './scheduling'
import { unitsInWords } from './orders'
import type { Assignment, DemoApi, Encounter, Note, Patient, Payer, Role, Store, User } from './server'

const hour = 3600_000
const ago = (h: number) => new Date(Date.now() - h * hour).toISOString()

export const PERSONAS = [
  { email: 'medica@clinica.example', name: 'Ana María Restrepo', role: 'doctor' },
  { email: 'enfermero@clinica.example', name: 'Carlos Mejía', role: 'nurse' },
  { email: 'admisiones@clinica.example', name: 'Laura Gómez', role: 'admissions' },
  { email: 'auditoria@clinica.example', name: 'Jorge Ruiz', role: 'internal_audit' },
  { email: 'facturacion@clinica.example', name: 'Sofía Vargas', role: 'billing' },
  { email: 'gerencia@clinica.example', name: 'Patricia Uribe', role: 'management' },
  { email: 'admin@clinica.example', name: 'Administración del sistema', role: 'system_admin' },
  { email: 'farmacia@clinica.example', name: 'Diana Ospina', role: 'pharmacist' },
  { email: 'laboratorio@clinica.example', name: 'Natalia Cárdenas', role: 'lab_scientist' },
  { email: 'imagenes@clinica.example', name: 'Andrés Mora', role: 'imaging_technologist' },
  { email: 'compras@clinica.example', name: 'Mónica Rojas', role: 'purchasing' },
  { email: 'cartera@clinica.example', name: 'Lucía Herrera', role: 'receivables' },
] as const

export function seed(db: Store, api: DemoApi) {
  const centro = { id: db.id(), code: 'CENTRO', name: 'Sede Centro', municipality_code: '05001', active: true }
  const envigado = { id: db.id(), code: 'ENVIGADO', name: 'Sede Envigado', municipality_code: '05266', active: true }
  db.sites.push(centro, envigado)

  const user = (email: string, full_name: string): User => {
    const u = { id: db.id(), email, full_name, active: true }
    db.users.push(u)
    return u
  }
  const grant = (u: User, role: Role, site: string) => {
    const a: Assignment = { id: db.id(), user_id: u.id, site_id: site, role, starts_at: ago(24 * 200), ends_at: null }
    db.assignments.push(a)
  }
  const [ana, carlos, laura, jorge, sofia, patricia, admin, diana, natalia, andres, monica, lucia] = PERSONAS.map((p) => user(p.email, p.name)) as [User, User, User, User, User, User, User, User, User, User, User, User]
  // Otra persona de compras: elabora órdenes que Mónica aprueba.
  const oscar = user('compras2@clinica.example', 'Óscar Pérez')
  const pablo = user('medico.envigado@clinica.example', 'Pablo Henao')
  grant(ana, 'doctor', centro.id)
  grant(carlos, 'nurse', centro.id)
  grant(laura, 'admissions', centro.id)
  grant(laura, 'admissions', envigado.id)
  grant(jorge, 'internal_audit', centro.id)
  grant(sofia, 'billing', centro.id)
  grant(patricia, 'management', centro.id)
  grant(admin, 'system_admin', centro.id)
  grant(diana, 'pharmacist', centro.id)
  grant(natalia, 'lab_scientist', centro.id)
  grant(andres, 'imaging_technologist', centro.id)
  grant(monica, 'purchasing', centro.id)
  grant(oscar, 'purchasing', centro.id)
  grant(lucia, 'receivables', centro.id)
  grant(pablo, 'doctor', envigado.id)

  const patient = (doc: string, first: string, surname: string, second: string | null, birth: string, sex: Patient['sex']): Patient => {
    const p: Patient = {
      id: db.id(), document_type: 'CC', document_number: doc, first_name: first, middle_name: null, first_surname: surname,
      second_surname: second, birth_date: birth, sex, country_code: '170', municipality_code: '05001', address: null, phone: null,
      email: null, updated_at: ago(24 * 30),
    }
    db.patients.push(p)
    return p
  }
  const rosa = patient('90000101', 'Rosa', 'Cárdenas', 'Ospina', '1958-03-14', 'F')
  const julian = patient('90000102', 'Julián', 'Arango', 'Vélez', '1991-11-02', 'M')
  const marta = patient('90000103', 'Marta', 'Londoño', null, '1975-07-21', 'F')
  const esteban = patient('90000104', 'Esteban', 'Quintero', 'Ríos', '1966-01-30', 'M')
  const valentina = patient('90000105', 'Valentina', 'Zapata', 'Mora', '2001-05-09', 'F')
  const luisa = patient('90000106', 'Luisa Fernanda', 'Ortiz', 'Bedoya', '1984-09-17', 'F')
  const tomas = patient('90000107', 'Tomás', 'Henao', null, '1949-12-03', 'M')
  const gloria = patient('90000108', 'Gloria', 'Patiño', 'Uribe', '1962-04-27', 'F')
  for (const p of [rosa, julian, marta, esteban]) {
    db.consents.push({ id: db.id(), patient_id: p.id, purpose: 'care', granted: true, recorded_at: ago(24 * 30) })
  }

  // Pagadores inventados: el código tiene la forma del de Supersalud, pero no es de ninguna entidad.
  const payer = (code: string, name: string, kind: Payer['kind']): Payer => {
    const x: Payer = { id: db.id(), code, name, kind, active: true }
    db.payers.push(x)
    return x
  }
  const andina = payer('EPSX01', 'EPS Andina (ficticia)', 'eps')
  const caribe = payer('EPSX02', 'EPS Caribe (ficticia)', 'eps')
  // Contratos: por evento con Andina (SOAT de muestra menos 8 %, vence en 25
  // días) y capitación con Caribe.
  const dayOff = (d: number) => new Date(Date.now() + d * 86400_000).toLocaleDateString('en-CA', { timeZone: 'America/Bogota' })
  db.contracts.push({ id: db.id(), payer_id: andina.id, number: 'AND-2026-114', modality: 'event', manual: 'SOAT-MUESTRA', adjustment_pct: -8,
    valid_from: dayOff(-340), valid_to: dayOff(25), cap_amount: 480000000, alert_pct: 85, members: null, monthly_rate: null, global_amount: null,
    status: 'active', terminated_reason: null, terminated_at: null, created_by: sofia.id, created_at: ago(24 * 340),
    services: [{ cups_code: '890201', price: 45000 }, { cups_code: '902210', price: null }, { cups_code: '903841', price: null }, { cups_code: '903895', price: null },
      { cups_code: '879111', price: 285000 }, { cups_code: '881302', price: null }] })
  db.contracts.push({ id: db.id(), payer_id: caribe.id, number: 'CAR-CAP-07', modality: 'capitation', manual: null, adjustment_pct: 0,
    valid_from: dayOff(-120), valid_to: dayOff(245), cap_amount: null, alert_pct: 80, members: 8400, monthly_rate: 16200, global_amount: null,
    status: 'active', terminated_reason: null, terminated_at: null, created_by: sofia.id, created_at: ago(24 * 120),
    services: [{ cups_code: '890201', price: null }, { cups_code: '890301', price: null }, { cups_code: '903841', price: null }] })
  payer('ARLX01', 'ARL Montaña (ficticia)', 'arl')
  const affiliate = (pt: Patient, payerId: string | null, user_type: string, from: string, to: string | null = null) =>
    db.affiliations.push({ id: db.id(), patient_id: pt.id, payer_id: payerId, user_type, valid_from: from, valid_to: to })
  affiliate(rosa, andina.id, '01', '2015-02-01')
  affiliate(julian, andina.id, '02', '2019-06-01', '2024-08-31')
  affiliate(julian, caribe.id, '04', '2024-09-01')
  affiliate(marta, null, '12', '2023-01-15')
  affiliate(esteban, andina.id, '02', '2020-03-01')

  // Consulta externa: la médica atiende medicina general en las mañanas de
  // lunes a viernes y pediatría los martes y jueves en la tarde, desde dos
  // semanas atrás hasta tres semanas adelante.
  const today = bogotaDay(new Date())
  const general: ClinicService = { id: db.id(), site_id: centro.id, name: 'Medicina general', reps_code: null, active: true }
  const pedia: ClinicService = { id: db.id(), site_id: centro.id, name: 'Pediatría', reps_code: null, active: true }
  const c101: Room = { id: db.id(), site_id: centro.id, code: 'C-101', name: 'Consultorio 101', active: true }
  const c102: Room = { id: db.id(), site_id: centro.id, code: 'C-102', name: 'Consultorio 102', active: true }
  db.services.push(general, pedia)
  db.rooms.push(c101, c102)
  const blockOn = new Map<string, Block>()
  for (let d = addDays(today, -14); d <= addDays(today, 21); d = addDays(d, 1)) {
    const wd = new Date(`${d}T12:00:00Z`).getUTCDay()
    if (wd === 0 || wd === 6) continue
    const morning: Block = { id: db.id(), site_id: centro.id, service_id: general.id, room_id: c101.id, practitioner_id: ana.id,
      starts_at: bogota(d, '08:00').toISOString(), ends_at: bogota(d, '12:00').toISOString(), slot_minutes: 20, cancelled: false }
    db.blocks.push(morning)
    blockOn.set(d, morning)
    if (wd === 2 || wd === 4)
      db.blocks.push({ id: db.id(), site_id: centro.id, service_id: pedia.id, room_id: c102.id, practitioner_id: ana.id,
        starts_at: bogota(d, '14:00').toISOString(), ends_at: bogota(d, '17:00').toISOString(), slot_minutes: 30, cancelled: false })
  }
  const weekday = (from: string, step: number) => {
    let d = from
    while (!blockOn.has(d)) d = addDays(d, step)
    return d
  }
  const appt = (pt: Patient, day: string, time: string, status: Appointment['status'], requestedDaysBefore: number, extra: Partial<Appointment> = {}) => {
    const start = bogota(day, time)
    const requested = bogota(addDays(day, -requestedDaysBefore), '09:15').toISOString()
    db.appointments.push({ id: db.id(), block_id: blockOn.get(day)!.id, patient_id: pt.id, starts_at: start.toISOString(),
      ends_at: new Date(start.getTime() + 20 * 60000).toISOString(), channel: 'phone', requested_at: requested,
      desired_date: addDays(day, -1), status, cancel_reason: null, cancelled_by: null, rescheduled_from: null, booked_at: requested, ...extra })
  }
  const lastWeek = weekday(addDays(today, -7), 1)
  appt(rosa, lastWeek, '08:00', 'attended', 2)
  appt(julian, lastWeek, '08:20', 'no_show', 3)
  appt(esteban, lastWeek, '09:00', 'cancelled', 1, { cancel_reason: 'Viaje', cancelled_by: 'patient' })
  const next = weekday(addDays(today, 1), 1)
  appt(marta, next, '08:40', 'booked', 1, { channel: 'web' })
  appt(rosa, weekday(addDays(today, 7), 1), '10:00', 'booked', 7, { channel: 'in_person' })
  db.unmet.push({ id: db.id(), site_id: centro.id, service_id: pedia.id, patient_id: julian.id, channel: 'phone', desired_date: today, recorded_at: new Date().toISOString() })

  const encounter = (p: Patient, site: string, scope: Encounter['scope'], service: string, openedH: number, team: Encounter['team'], closedH?: number) => {
    const opened = ago(openedH)
    const e: Encounter = {
      id: db.id(), admission_number: '', patient_id: p.id, site_id: site, scope, service, status: closedH ? 'closed' : 'open', opened_at: opened,
      closed_at: closedH ? ago(closedH) : null, attended_at: null, team,
    }
    db.encounters.push(e)
    return e
  }
  const consulta = encounter(rosa, centro.id, 'outpatient', 'Medicina general', 2, [
    { user_id: ana.id, role: 'attending' },
    { user_id: carlos.id, role: 'nursing' },
  ])
  const urgencias = encounter(julian, centro.id, 'emergency', 'Urgencias', 5, [{ user_id: ana.id, role: 'attending' }])
  urgencias.attended_at = ago(4.4)
  // Sala de espera de urgencias: uno sin clasificar, un triage II que ya pasó
  // de 30 minutos y un IV dentro del tiempo de la sede.
  const espera = [
    encounter(valentina, centro.id, 'emergency', 'Urgencias', 0.1, [{ user_id: ana.id, role: 'attending' }]),
    encounter(tomas, centro.id, 'emergency', 'Urgencias', 0.75, [{ user_id: ana.id, role: 'attending' }, { user_id: carlos.id, role: 'triage' }]),
    encounter(luisa, centro.id, 'emergency', 'Urgencias', 1, [{ user_id: ana.id, role: 'attending' }, { user_id: carlos.id, role: 'triage' }]),
  ]
  const hospMarta = encounter(marta, envigado.id, 'inpatient', 'Medicina interna', 30, [{ user_id: pablo.id, role: 'attending' }])
  const hospEsteban = encounter(esteban, centro.id, 'inpatient', 'Medicina interna', 50, [{ user_id: ana.id, role: 'attending' }, { user_id: carlos.id, role: 'nursing' }])
  const hospGloria = encounter(gloria, centro.id, 'inpatient', 'Medicina interna', 6, [{ user_id: ana.id, role: 'attending' }])
  const vieja = encounter(esteban, centro.id, 'outpatient', 'Medicina general', 24 * 6, [{ user_id: ana.id, role: 'attending' }], 24 * 6 - 1)

  const note = (e: Encounter, author: User, kind: Note['kind'], content: Record<string, string>, createdH: number, extra: Partial<Note> = {}): Note => {
    const n: Note = {
      id: db.id(), encounter_id: e.id, patient_id: e.patient_id, author_id: author.id, kind, content, diagnoses: [], status: 'signed',
      created_at: ago(createdH), signed_at: ago(createdH - 0.2), supersedes: null, amend_reason: null, ...extra,
    }
    db.notes.push(n)
    return n
  }
  note(consulta, carlos, 'nursing', { vital_signs: 'PA 152/94 mmHg, FC 82 lpm, FR 16 rpm, T 36,6 °C, SatO2 97 %', nursing_note: 'Paciente alerta, orientada. Refiere cefalea occipital desde ayer.' }, 1.8)
  note(
    consulta,
    ana,
    'consultation',
    {
      reason: 'Control de presión arterial',
      current_illness: 'Hipertensa desde hace 8 años, en manejo con losartán. Cefalea occipital leve desde ayer, sin otros síntomas.',
      physical_exam: 'Buen estado general. Ruidos cardiacos rítmicos, sin soplos. Sin déficit neurológico.',
      analysis: 'Hipertensión no controlada; cefalea sin signos de alarma.',
      plan: 'Ajustar dosis de losartán. Control en 4 semanas con registro de presión en casa.',
    },
    1.5,
    { diagnoses: [{ code: 'I10X', role: 'principal', type: 'confirmed_repeat' }, { code: 'R51X', role: 'related', type: 'presumptive' }] },
  )
  note(consulta, ana, 'evolution', { analysis: 'Pendiente revisar resultados de laboratorio.' }, 0.5, { status: 'draft', signed_at: null })

  const original = note(
    urgencias,
    ana,
    'consultation',
    { reason: 'Dolor abdominal y deposiciones líquidas', current_illness: 'Cuadro de 2 días.', plan: 'Hidratación oral, signos de alarma.' },
    4,
    { diagnoses: [{ code: 'K297', role: 'principal', type: 'presumptive' }] },
  )
  note(
    urgencias,
    ana,
    'consultation',
    { reason: 'Dolor abdominal y deposiciones líquidas', current_illness: 'Cuadro de 2 días, con fiebre la primera noche.', plan: 'Hidratación oral, signos de alarma, control en 48 horas.' },
    3,
    { diagnoses: [{ code: 'A09X', role: 'principal', type: 'confirmed_new' }], supersedes: original.id, amend_reason: 'El cuadro corresponde a gastroenteritis, no a gastritis' },
  )
  note(vieja, ana, 'consultation', { reason: 'Control anual', plan: 'Exámenes de rutina.' }, 24 * 6 - 0.5, { diagnoses: [{ code: 'E119', role: 'principal', type: 'confirmed_repeat' }] })
  db.outbox.sent = 3
  db.outbox.pending = 1

  // Acceso de emergencia de ayer, pendiente de revisión por auditoría.
  db.emergencies.push({
    id: db.id(), user_id: carlos.id, patient_id: marta.id, site_id: centro.id,
    reason: 'Paciente trasladada desde Envigado llega descompensada; necesito ver medicación y alergias antes de la valoración.',
    granted_at: ago(20), expires_at: ago(18), reviewed_at: null, justified: null, review_note: null,
  })

  // Triage (Res. 5596 de 2015) y tiempos de la sede para III, IV y V.
  db.triageTargets.set(centro.id, { level3_minutes: 60, level4_minutes: 120, level5_minutes: 240, updated_at: ago(24 * 40) })
  const triage = (e: Encounter, level: number, reason: string, h: number, vitals: Record<string, number> = {}, by: User = carlos) =>
    db.triage.push({ id: db.id(), encounter_id: e.id, level, reason, vitals: { heart_rate: null, resp_rate: null, systolic_mmhg: null,
      diastolic_mmhg: null, temperature_c: null, spo2: null, pain: null, glasgow: null, ...vitals }, classified_by: by.id,
      classified_at: ago(h), supersedes: null })
  triage(urgencias, 3, 'Dolor abdominal y deposiciones líquidas de 2 días', 4.8, { heart_rate: 96, temperature_c: 37.9, pain: 6 }, ana)
  triage(espera[1]!, 2, 'Dificultad respiratoria de inicio súbito', 0.6, { heart_rate: 118, resp_rate: 28, spo2: 88, systolic_mmhg: 160, diastolic_mmhg: 90 })
  triage(espera[2]!, 4, 'Esguince de tobillo derecho al bajar escaleras', 0.8, { heart_rate: 84, pain: 5 })

  // Camas: un piso de hospitalización, la UCI y la observación de urgencias
  // en Centro, y un piso en Envigado.
  const ward = (site: string, code: string, name: string, care_type: string, complexity: 'low' | 'medium' | 'high') => {
    const w = { id: db.id(), site_id: site, code, name, care_type, complexity, active: true }
    db.wards.push(w)
    return w
  }
  const beds = new Map<string, string>()
  const bed = (w: { id: string; site_id: string }, code: string, room: string | null, state: 'available' | 'cleaning' | 'maintenance' = 'available', h = 24 * 30) => {
    const b = { id: db.id(), site_id: w.site_id, ward_id: w.id, code, room, state, state_changed_at: ago(h), active: true }
    db.beds.push(b)
    beds.set(code, b.id)
  }
  const piso3 = ward(centro.id, 'HOSP-3', 'Hospitalización adultos, piso 3', 'adult', 'medium')
  for (const r of ['301', '302', '303']) for (const x of ['A', 'B']) bed(piso3, `${r}-${x}`, r, r === '301' && x === 'B' ? 'cleaning' : r === '303' && x === 'B' ? 'maintenance' : 'available', r === '301' ? 1.5 : 24 * 3)
  const uci = ward(centro.id, 'UCI-A', 'Cuidado intensivo adultos', 'intensive_adult', 'high')
  for (const n of [1, 2, 3, 4]) bed(uci, `UCI-${n}`, null)
  const obs = ward(centro.id, 'OBS-URG', 'Observación de urgencias', 'emergency_observation', 'medium')
  for (const n of [1, 2, 3]) bed(obs, `OBS-${n}`, null)
  const envPiso = ward(envigado.id, 'HOSP-1', 'Hospitalización piso 1', 'adult', 'low')
  for (const n of ['101', '102', '103']) bed(envPiso, n, n)
  const stay = (e: Encounter, code: string, startH: number, by: User, reason: string | null = null, endH: number | null = null,
    end: 'transfer' | 'discharge' = 'transfer') =>
    db.stays.push({ id: db.id(), encounter_id: e.id, patient_id: e.patient_id, site_id: e.site_id, bed_id: beds.get(code)!, started_at: ago(startH),
      started_by: by.id, transfer_reason: reason, ended_at: endH === null ? null : ago(endH), ended_by: endH === null ? null : laura.id,
      end_reason: endH === null ? null : end })
  // Egresos de los últimos días, para que los indicadores de camas tengan historia.
  const past: [Patient, string, number, number][] = [[rosa, '303-A', 24 * 9, 24 * 5], [valentina, '302-B', 24 * 7, 24 * 4.5],
    [luisa, 'UCI-1', 24 * 6, 24 * 2], [tomas, '301-B', 24 * 4, 24 * 1.5]]
  // Cada egreso con su nota de ingreso y su epicrisis firmada.
  const stories: Record<string, { dx: string; reason: string; illness: string; conduct: string; course: string; plan: string; days: number | null }> = {
    [rosa.id]: { dx: 'I10X', reason: 'Dolor de cabeza y presión alta', illness: 'Cefalea occipital de un día con cifras de presión de 190/110 en casa.',
      conduct: 'Hospitalización, antihipertensivo endovenoso y vigilancia neurológica.', course: 'Cifras controladas al segundo día, sin déficit.',
      plan: 'Losartán 50 mg cada 12 horas, toma de presión en casa y control en una semana.', days: 5 },
    [valentina.id]: { dx: 'A09X', reason: 'Diarrea y vómito', illness: 'Tres días de deposiciones líquidas con deshidratación moderada.',
      conduct: 'Líquidos endovenosos, antiemético y vigilancia de gasto.', course: 'Tolera la vía oral desde el segundo día.',
      plan: 'Sales de rehidratación oral y signos de alarma.', days: 3 },
    [luisa.id]: { dx: 'J069', reason: 'Dificultad para respirar', illness: 'Cuadro gripal de cinco días con desaturación.',
      conduct: 'Oxígeno por cánula, nebulizaciones y vigilancia en cuidado intensivo.', course: 'Destete de oxígeno al cuarto día.',
      plan: 'Control por medicina general en cinco días.', days: 7 },
    [tomas.id]: { dx: 'K297', reason: 'Dolor en la boca del estómago', illness: 'Epigastralgia de dos días que no cede con antiácidos.',
      conduct: 'Protector gástrico endovenoso, dieta y observación.', course: 'Sin dolor a las 48 horas.',
      plan: 'Omeprazol 20 mg diario por un mes y control ambulatorio.', days: null },
  }
  for (const [pt, code, fromH, toH] of past) {
    const e = encounter(pt, centro.id, 'inpatient', 'Medicina interna', fromH + 1, [{ user_id: ana.id, role: 'attending' }], toH)
    stay(e, code, fromH, laura, null, toH, 'discharge')
    const st = stories[pt.id]!
    const admission = {
      reason: st.reason, current_illness: st.illness, history: 'Sin antecedentes de importancia para este ingreso.',
      review_of_systems: 'Sin otros síntomas.', vital_signs: 'PA 138/86 mmHg, FC 92 lpm, FR 18 rpm, T 37,1 °C, SatO2 95 %',
      physical_exam: 'Alerta, hidratada, sin signos de alarma neurológicos ni abdominales.',
    }
    note(e, ana, 'consultation', { ...admission, plan: st.conduct }, fromH + 0.8, { diagnoses: [{ code: st.dx, role: 'principal', type: 'presumptive' }] })
    note(e, ana, 'epicrisis', { ...admission, conduct: st.conduct, course: st.course, discharge_plan: st.plan }, toH + 1,
      { diagnoses: [{ code: st.dx, role: 'principal', type: 'confirmed_new' }], discharge: { condition: 'alive', incapacity_days: st.days } })
  }
  // Cirugía: dos salas, una cirugía cumplida ayer con su descripción y su
  // anestesia, una cancelada, una en sala (la médica como anestesióloga) y una
  // programada para hoy (la médica como cirujana).
  const salazar = user('anestesia@clinica.example', 'Jorge Salazar')
  const torres = user('ortopedia@clinica.example', 'Camila Torres')
  grant(salazar, 'doctor', centro.id)
  grant(torres, 'doctor', centro.id)
  db.rethus.set(salazar.id, 'RM-24680')
  db.rethus.set(torres.id, 'RM-13579')
  const camilo = patient('90000111', 'Camilo', 'Restrepo', 'Gil', '1996-07-21', 'M')
  const hernando = patient('90000112', 'Hernando', 'Giraldo', null, '1952-02-11', 'M')
  const qx1 = { id: db.id(), site_id: centro.id, code: 'QX-1', name: 'Quirófano 1', hours_per_day: 12, active: true }
  const qx2 = { id: db.id(), site_id: centro.id, code: 'QX-2', name: 'Quirófano 2', hours_per_day: 12, active: true }
  db.orRooms.push(qx1, qx2)
  const hospCamilo = encounter(camilo, centro.id, 'inpatient', 'Cirugía general', 30, [{ user_id: ana.id, role: 'attending' },
    { user_id: salazar.id, role: 'consultant' }, { user_id: carlos.id, role: 'support' }])
  const urgHernando = encounter(hernando, centro.id, 'emergency', 'Urgencias', 5, [{ user_id: torres.id, role: 'attending' },
    { user_id: ana.id, role: 'consultant' }])
  urgHernando.attended_at = ago(4.6)
  const slot = (h: number) => {
    const d = new Date(Date.now() - h * hour)
    d.setUTCMinutes(0, 0, 0)
    return d.toISOString()
  }
  const plus = (iso: string, min: number) => new Date(Date.parse(iso) + min * 60_000).toISOString()
  const a0 = slot(27)
  const done = { id: db.id(), encounter_id: hospCamilo.id, patient_id: camilo.id, site_id: centro.id, room_id: qx1.id, priority: 'urgent' as const,
    scheduled_start: a0, scheduled_end: plus(a0, 90), pre_diagnosis: 'K358', status: 'completed' as const, started_at: plus(a0, 10),
    ended_at: plus(a0, 85), cancelled_at: null, cancel_reason: null, procedures: ['472101'],
    team: [{ user_id: ana.id, role: 'surgeon' }, { user_id: salazar.id, role: 'anesthesiologist' }, { user_id: carlos.id, role: 'instrument' }] }
  db.surgeries.push(done)
  db.descriptions.push({ id: db.id(), surgery_id: done.id, started_at: done.started_at, ended_at: done.ended_at,
    description: 'Neumoperitoneo con aguja de Veress y tres puertos. Se identifica el apéndice en posición retrocecal, se liga la base con endoloop y se extrae en bolsa. Lavado y revisión de hemostasia.',
    findings: 'Apéndice inflamado sin perforación; líquido seroso escaso en fosa ilíaca derecha.', complications: null, devices: null,
    medications: 'Cefazolina 2 g IV profiláctica', specimens: 1, specimens_note: 'Apéndice cecal a patología', post_diagnosis: 'K358',
    note: null, condition: 'alive', recorded_by: ana.id, recorded_at: plus(a0, 95), supersedes: null, correction_reason: null })
  db.anesthesia.push({ id: db.id(), surgery_id: done.id, technique: 'general', asa_class: 1, started_at: plus(a0, 5), ended_at: plus(a0, 90),
    medications: 'Propofol 150 mg IV; fentanilo 100 mcg IV; rocuronio 40 mg IV; sevoflurano; ondansetrón 4 mg IV', complications: null,
    condition: 'alive', recorded_by: salazar.id, recorded_at: plus(a0, 100), supersedes: null, correction_reason: null })
  const d0 = slot(25)
  db.surgeries.push({ id: db.id(), encounter_id: hospEsteban.id, patient_id: esteban.id, site_id: centro.id, room_id: qx2.id, priority: 'elective',
    scheduled_start: d0, scheduled_end: plus(d0, 60), pre_diagnosis: 'K409', status: 'cancelled', started_at: null, ended_at: null,
    cancelled_at: slot(30), cancel_reason: 'El paciente presentó fiebre la noche anterior', procedures: ['530101'],
    team: [{ user_id: torres.id, role: 'surgeon' }, { user_id: salazar.id, role: 'anesthesiologist' }] })
  const c0 = slot(1)
  db.surgeries.push({ id: db.id(), encounter_id: urgHernando.id, patient_id: hernando.id, site_id: centro.id, room_id: qx2.id, priority: 'emergency',
    scheduled_start: c0, scheduled_end: plus(c0, 150), pre_diagnosis: 'S720', status: 'in_progress', started_at: plus(c0, 20), ended_at: null,
    cancelled_at: null, cancel_reason: null, procedures: ['793501'],
    team: [{ user_id: torres.id, role: 'surgeon' }, { user_id: ana.id, role: 'anesthesiologist' }] })
  const b0 = slot(-3)
  db.surgeries.push({ id: db.id(), encounter_id: hospGloria.id, patient_id: gloria.id, site_id: centro.id, room_id: qx1.id, priority: 'elective',
    scheduled_start: b0, scheduled_end: plus(b0, 90), pre_diagnosis: 'K802', status: 'scheduled', started_at: null, ended_at: null,
    cancelled_at: null, cancel_reason: null, procedures: ['512301'],
    team: [{ user_id: ana.id, role: 'surgeon' }, { user_id: salazar.id, role: 'anesthesiologist' }, { user_id: carlos.id, role: 'instrument' }] })
  hospGloria.team.push({ user_id: salazar.id, role: 'consultant' }, { user_id: carlos.id, role: 'support' })

  // Inventario: bodega central, farmacia y cirugía, con lotes a distinto costo,
  // uno por vencer y un producto por debajo del mínimo en farmacia.
  const cen = { id: db.id(), site_id: centro.id, code: 'CEN', name: 'Bodega central', kind: 'central' as const, active: true }
  const far = { id: db.id(), site_id: centro.id, code: 'FAR', name: 'Farmacia', kind: 'pharmacy' as const, active: true }
  const cir = { id: db.id(), site_id: centro.id, code: 'CIR', name: 'Bodega de cirugía', kind: 'surgery' as const, active: true }
  db.warehouses.push(cen, far, cir)
  const product = (code: string, name: string, kind: 'medication' | 'supply' | 'device', unit: string, med: string | null, cum: string | null) => {
    const it = { id: db.id(), code, name, kind, unit, medication_code: med, cum, invima: med ? 'INVIMA 20XXM-000000 (ficticio)' : null,
      controlled: false, active: true }
    db.items.push(it)
    return it
  }
  const acet = product('ACET-500', 'Acetaminofén 500 mg tableta', 'medication', 'tableta', 'MUESTRA-001', '19900001-01')
  const ibu = product('IBU-400', 'Ibuprofeno 400 mg tableta', 'medication', 'tableta', 'MUESTRA-002', '19900002-01')
  const los = product('LOS-50', 'Losartán 50 mg tableta', 'medication', 'tableta', 'MUESTRA-003', '19900003-01')
  const amox = product('AMOX-500', 'Amoxicilina 500 mg cápsula', 'medication', 'cápsula', 'MUESTRA-005', '19900005-01')
  const gasa = product('GASA-10', 'Gasa estéril 10 × 10 cm', 'supply', 'sobre', null, null)
  const sutura = product('SUT-VIC-0', 'Sutura absorbible 0', 'supply', 'unidad', null, null)
  const trocar = product('TROC-10', 'Trocar de 10 mm desechable', 'device', 'unidad', null, null)
  const clz = product('CLZ-2', 'Clonazepam 2 mg tableta', 'medication', 'tableta', 'MUESTRA-007', '19900007-01')
  clz.controlled = true
  const inDays = (d: number) => new Date(Date.now() + d * 86400_000).toLocaleDateString('en-CA', { timeZone: 'America/Bogota' })
  const receipts: [typeof acet, string, number, number, number, { id: string }][] = [
    [acet, 'A2301', 400, 180, 80, cen], [acet, 'A2415', 600, 150, 420, cen], [ibu, 'I1188', 500, 220, 300, cen],
    [los, 'L0912', 300, 310, 250, cen], [amox, 'X5521', 240, 390, 60, cen], [gasa, 'G77', 800, 450, 700, cen],
    [sutura, 'S3340', 60, 9800, 500, cen], [trocar, 'T118', 30, 48000, 900, cen], [clz, 'C0417', 60, 900, 200, far],
  ]
  for (const [it, lotNumber, qty, cost, days, w] of receipts) {
    const lot = lotFor(db, it.id, lotNumber, inDays(days))
    move(db, sofia.id, w.id, lot, 'receipt', qty, cost, 'receipt', 'seed', 'Entrada FAC-PROV-1001')
  }
  const lotOf = (it: { id: string }, n: string) => db.lots.find((l) => l.item_id === it.id && l.lot_number === n)!.id
  for (const [it, n, qty] of [[acet, 'A2301', 120], [ibu, 'I1188', 60], [los, 'L0912', 40], [amox, 'X5521', 30]] as const) {
    const cost = move(db, diana.id, cen.id, lotOf(it, n), 'transfer_out', -qty, 0, 'transfer', 'seed', null)
    move(db, diana.id, far.id, lotOf(it, n), 'transfer_in', qty, cost, 'transfer', 'seed', null)
  }
  for (const [it, n, qty] of [[gasa, 'G77', 200], [sutura, 'S3340', 20], [trocar, 'T118', 10]] as const) {
    const cost = move(db, diana.id, cen.id, lotOf(it, n), 'transfer_out', -qty, 0, 'transfer', 'seed', null)
    move(db, diana.id, cir.id, lotOf(it, n), 'transfer_in', qty, cost, 'transfer', 'seed', null)
  }
  db.levels.set(`${far.id}|${acet.id}`, { min_qty: 100, max_qty: 400 })
  db.levels.set(`${far.id}|${ibu.id}`, { min_qty: 80, max_qty: 300 })
  db.levels.set(`${far.id}|${los.id}`, { min_qty: 30, max_qty: 200 })
  // Compras: una orden recibida y facturada con pago parcial (el saldo ya venció),
  // una aprobada por recibir y un borrador de Óscar que Mónica puede aprobar.
  const poYear = inDays(0).slice(0, 4)
  const mayorista = { id: db.id(), nit: '900123456', dv: 8, name: 'Droguería Mayorista del Valle S.A.S. (ficticia)', email: 'ventas@mayorista.example',
    terms_days: 30, active: true }
  const quirurgicos = { id: db.id(), nit: '830045678', dv: verificationDigit('830045678'), name: 'Insumos Quirúrgicos Andinos S.A.S. (ficticia)',
    email: null, terms_days: 45, active: true }
  db.suppliers.push(mayorista, quirurgicos)
  const poDone = { id: db.id(), site_id: centro.id, number: `OC-${poYear}-00001`, supplier_id: mayorista.id, status: 'received' as const,
    notes: null, created_by: oscar.id, created_at: ago(24 * 50), approved_by: monica.id, approved_at: ago(24 * 49), cancel_reason: null,
    lines: [{ line: 1, item_id: ibu.id, quantity: 200, unit_price: 210, tax_rate: 0 }, { line: 2, item_id: gasa.id, quantity: 300, unit_price: 380, tax_rate: 19 }] }
  db.purchaseOrders.push(poDone)
  const recDone = { id: db.id(), order_id: poDone.id, warehouse_id: cen.id, document: 'REM-4410', received_by: monica.id, received_at: ago(24 * 47), invoice_id: null as string | null,
    lines: [{ line: 1, lot_number: 'I2290', expires_on: inDays(500), quantity: 200 }, { line: 2, lot_number: 'G91', expires_on: inDays(800), quantity: 300 }] }
  db.poReceipts.push(recDone)
  move(db, monica.id, cen.id, lotFor(db, ibu.id, 'I2290', inDays(500)), 'receipt', 200, 210, 'purchase', poDone.id, 'Entrada REM-4410')
  move(db, monica.id, cen.id, lotFor(db, gasa.id, 'G91', inDays(800)), 'receipt', 300, 452.2, 'purchase', poDone.id, 'Entrada REM-4410')
  const invDone = { id: db.id(), supplier_id: mayorista.id, site_id: centro.id, number: 'FEMV-88213', cufe: null, issued_on: inDays(-46), due_on: inDays(-16),
    subtotal: 156000, tax: 21660, recorded_at: ago(24 * 45), payments: [{ id: db.id(), amount: 100000, paid_on: inDays(-20), reference: 'TRF-55120' }] }
  db.supplierInvoices.push(invDone)
  recDone.invoice_id = invDone.id
  db.purchaseOrders.push({ id: db.id(), site_id: centro.id, number: `OC-${poYear}-00002`, supplier_id: quirurgicos.id, status: 'approved',
    notes: 'Entregar en la bodega central', created_by: oscar.id, created_at: ago(30), approved_by: monica.id, approved_at: ago(28), cancel_reason: null,
    lines: [{ line: 1, item_id: sutura.id, quantity: 40, unit_price: 9500, tax_rate: 19 }, { line: 2, item_id: trocar.id, quantity: 20, unit_price: 46000, tax_rate: 19 }] })
  db.purchaseOrders.push({ id: db.id(), site_id: centro.id, number: `OC-${poYear}-00003`, supplier_id: mayorista.id, status: 'draft', notes: null,
    created_by: oscar.id, created_at: ago(2), approved_by: null, approved_at: null, cancel_reason: null,
    lines: [{ line: 1, item_id: acet.id, quantity: 500, unit_price: 145, tax_rate: 0 }, { line: 2, item_id: amox.id, quantity: 300, unit_price: 380, tax_rate: 0 }] })
  // Carros quirúrgicos por procedimiento y la hoja de gastos de la apendicectomía
  // de Camilo (con dos gasas devueltas) y de la cirugía en sala de Hernando.
  for (const [cups, name, items] of [
    ['472101', 'Apendicectomía laparoscópica', [[gasa, 10], [sutura, 2], [trocar, 3]]],
    ['512301', 'Colecistectomía laparoscópica', [[gasa, 10], [sutura, 2], [trocar, 4]]],
    ['793501', 'Reducción abierta de fractura de fémur', [[gasa, 20], [sutura, 4]]],
  ] as const) {
    db.kits.push({ id: db.id(), site_id: centro.id, cups_code: cups, name, updated_by: diana.id, updated_at: ago(24 * 7),
      items: items.map(([it, q]) => ({ item_id: it.id, quantity: q })) })
  }
  const consume = (g: typeof done, it: { id: string }, lot: string, qty: number, at: string, by = carlos.id) => {
    const cost = move(db, by, cir.id, lotOf(it, lot), 'issue', -qty, 0, 'surgery', g.id, null)
    const row = { id: db.id(), surgery_id: g.id, encounter_id: g.encounter_id, patient_id: g.patient_id, warehouse_id: cir.id, item_id: it.id,
      lot_id: lotOf(it, lot), quantity: qty, unit_cost: cost, returns_of: null, reason: null, recorded_by: by, recorded_at: at }
    db.supplies.push(row)
    return row
  }
  const gasaDone = consume(done, gasa, 'G77', 12, done.ended_at)
  consume(done, sutura, 'S3340', 2, done.ended_at)
  consume(done, trocar, 'T118', 3, done.ended_at)
  move(db, carlos.id, cir.id, gasaDone.lot_id, 'return', 2, gasaDone.unit_cost, 'surgery', done.id, null)
  db.supplies.push({ ...gasaDone, id: db.id(), quantity: -2, returns_of: gasaDone.id, reason: 'Dos sobres sin abrir al cierre del carro', recorded_at: done.ended_at })
  const inRoom = db.surgeries.find((g) => g.status === 'in_progress')!
  consume(inRoom as typeof done, gasa, 'G77', 8, inRoom.started_at!, torres.id)

  // Números de ingreso en el orden en que se abrieron, como los asigna el servidor.
  for (const e of [...db.encounters].sort((a, b) => a.opened_at.localeCompare(b.opened_at))) e.admission_number = db.nextAdmission(e.site_id, e.opened_at)
  // Cuenta abierta de la consulta de Rosa (Andina, contributivo, banda 2) con
  // la consulta y la glucosa cargadas, aún sin facturar.
  const andinaContract = db.contracts.find((x) => x.payer_id === andina.id)!
  const rosaAccount = { id: db.id(), encounter_id: consulta.id, admission_number: consulta.admission_number, patient_id: rosa.id, site_id: centro.id,
    payer_id: andina.id, contract_id: andinaContract.id, user_type: '01', regime: 'contributory' as const, income_band: 2, status: 'open' as const,
    opened_by: sofia.id, opened_at: ago(1.5) }
  db.accounts.push(rosaAccount)
  const charge = (cups: string, description: string, unit_price: number, price_source: string) => db.charges.push({ id: db.id(), seq: db.charges.length + 1,
    account_id: rosaAccount.id, source: 'service', cups_code: cups, item_id: null, description, quantity: 1, unit_price, price_source, created_by: sofia.id,
    created_at: ago(1.4), invoice_id: null, void_reason: null, voided_at: null })
  charge('890201', 'Consulta de primera vez por medicina general', 45000, 'own')
  charge('903841', 'Glucosa en suero u otro fluido diferente a orina', 8740, 'manual')
  // Cuenta de la hospitalización de Esteban con una factura parcial radicada
  // ayer y un abono de la EPS: aparece en la cartera de Andina.
  const estebanAccount = { id: db.id(), encounter_id: hospEsteban.id, admission_number: hospEsteban.admission_number, patient_id: esteban.id,
    site_id: centro.id, payer_id: andina.id, contract_id: andinaContract.id, user_type: '02', regime: 'contributory' as const, income_band: 1,
    status: 'open' as const, opened_by: sofia.id, opened_at: ago(48) }
  db.accounts.push(estebanAccount)
  const estebanInvoice = { id: db.id(), account_id: estebanAccount.id, number: `PF-${today.slice(0, 4)}-00001`, kind: 'partial' as const, cost_sharing: 'copay',
    exemption: null, subtotal: 304320, patient_share: 34997, issued_by: sofia.id, issued_at: ago(30) }
  db.invoices.push(estebanInvoice)
  for (const [cups, description, unit_price, price_source] of [['879111', 'Tomografía computada de cráneo simple', 285000, 'own'], ['902210', 'Hemograma IV automatizado', 19320, 'manual']] as const)
    db.charges.push({ id: db.id(), seq: db.charges.length + 1, account_id: estebanAccount.id, source: 'service', cups_code: cups, item_id: null, description,
      quantity: 1, unit_price, price_source, created_by: sofia.id, created_at: ago(40), invoice_id: estebanInvoice.id, void_reason: null, voided_at: null })
  db.filings.push({ invoice_id: estebanInvoice.id, filing_number: 'RAD-AND-55210', filed_on: bogotaDay(new Date(Date.now() - 20 * hour)), filed_by: lucia.id, filed_at: ago(20) })
  db.collections.push({ id: db.id(), invoice_id: estebanInvoice.id, amount: 150000, paid_on: bogotaDay(new Date(Date.now() - 2 * hour)), reference: 'TRF-AND-9931', recorded_by: lucia.id, recorded_at: ago(2) })
  // Escalas de su paso por cuidado intensivo: APACHE II al ingreso y SOFA diaria.
  const sofaIn = (gcs: number, nor: number, plt: number, pf: number): SofaIn => ({ pao2_mmhg: pf * 0.4, fio2: 0.4, respiratory_support: pf < 250,
    platelets_k_ul: plt, bilirubin_mg_dl: 1.1, map_mmhg: 68, norepinephrine_ug_kg_min: nor, gcs, creatinine_mg_dl: 1.3, urine_output_ml_day: 1400 })
  const assess = (scale: 'sofa' | 'apache2', inputs: SofaIn | ApacheIn, h: number) => {
    const at = ago(h)
    const [components, total] = scale === 'sofa' ? sofa(inputs as SofaIn) : apache(inputs as ApacheIn, ageAt(esteban.birth_date, at))
    db.assessments.push({ id: db.id(), encounter_id: hospEsteban.id, scale, version: scale === 'sofa' ? 'vincent-1996' : 'knaus-1985', measured_at: at,
      inputs: inputs as Record<string, unknown>, components, total, recorded_by: ana.id, recorded_at: ago(h - 0.3), supersedes: null, correction_reason: null })
  }
  assess('apache2', { temperature_c: 38.7, map_mmhg: 66, heart_rate: 118, respiratory_rate: 24, fio2: 0.4, pao2_mmhg: 68, arterial_ph: 7.31,
    sodium_mmol_l: 133, potassium_mmol_l: 3.6, creatinine_mg_dl: 1.3, acute_renal_failure: false, hematocrit_pct: 34, wbc_k_ul: 16.2, gcs: 13,
    chronic_health: 'none' }, 48)
  assess('sofa', sofaIn(13, 0.06, 140, 210), 47.5)
  assess('sofa', sofaIn(15, 0, 165, 320), 23.5)
  // Accidentes de tránsito de urgencias: una moto con SOAT y un peatón arrollado por un vehículo que huyó.
  const day = (h: number) => new Date(Date.now() - h * hour).toLocaleDateString('en-CA', { timeZone: 'America/Bogota' })
  db.accidents.push({
    encounter_id: urgencias.id, patient_id: julian.id, code_version: FUR_VERSION, nature: '01', victim_condition: '01', occurred_on: day(5.5),
    zone: '02', municipality_code: '05001', address: 'CL 33 # 65-20',
    description: 'El paciente conducía su motocicleta por la calle 33 cuando un automóvil que salía de un parqueadero lo golpeó por el costado derecho y cayó sobre el pavimento con trauma en la rodilla',
    insured: true, plate: 'XYZ12F', vehicle_type: '10', insurer_code: 'AT1313', policy_number: 'SOAT-0099887766', policy_from: day(24 * 120),
    policy_to: day(-24 * 245), siras_number: 'SIRAS-2026-771234', osteosynthesis: false, care_type: '1',
    created_at: ago(4.8), updated_at: ago(4.8), updated_by: laura.id,
  })
  db.accidents.push({
    encounter_id: espera[1]!.id, patient_id: tomas.id, code_version: FUR_VERSION, nature: '01', victim_condition: '02', occurred_on: day(1),
    zone: '02', municipality_code: '05001', address: 'CR 52 # 44-10',
    description: 'El paciente cruzaba la carrera 52 por la cebra cuando una camioneta que no se detuvo lo golpeó y siguió su camino sin que nadie tomara la placa',
    insurance_status: '3', osteosynthesis: false, care_type: '6',
    transport: { service_type: '1', ambulance_plate: 'OBA456', receiving_provider: '050010000101', pickup_address: 'CR 52 # 44-10', destination_address: 'CL 50 # 40-10' },
    created_at: ago(0.7), updated_at: ago(0.7), updated_by: laura.id,
  })
  note(hospEsteban, ana, 'consultation', {
    reason: 'Dolor de cabeza intenso y vómito', current_illness: 'Cefalea holocraneana de dos días, peor en la mañana, con dos vómitos.',
    history: 'Migraña desde la adolescencia.', review_of_systems: 'Sin fiebre, sin alteraciones visuales.',
    vital_signs: 'PA 128/80 mmHg, FC 76 lpm, FR 16 rpm, T 36,7 °C, SatO2 97 %', physical_exam: 'Alerta, sin signos meníngeos, sin déficit focal.',
    analysis: 'Cefalea con vómito que requiere vigilancia y estudio de imagen.', plan: 'Hospitalizar, analgesia endovenosa y tomografía de cráneo.',
  }, 49, { diagnoses: [{ code: 'R51X', role: 'principal', type: 'presumptive' }] })
  stay(hospEsteban, 'UCI-2', 49.5, laura, null, 20)
  stay(hospEsteban, '302-A', 20, laura, 'Estable, sale de cuidado intensivo a piso')
  stay(hospGloria, '301-A', 5.5, laura)
  stay(urgencias, 'OBS-1', 4.3, laura)
  stay(hospMarta, '101', 29.5, laura)

  const as = (u: User) => ({ user: u, site: centro.id })
  api.record(as(laura), 'encounters.open', 'encounter', consulta.id, rosa.id)

  // Registro profesional (ficticio) y una orden y una fórmula en la consulta de Rosa.
  db.rethus.set(ana.id, 'RM-12345')
  db.rethus.set(pablo.id, 'RM-67890')
  db.orders.push({ id: db.id(), encounter_id: consulta.id, patient_id: rosa.id, author_id: ana.id, cups_code: '903841', quantity: 1,
    priority: 'routine', diagnosis_code: 'I10X', indication: 'Control metabólico en paciente hipertensa', created_at: ago(1), cancellation: null })
  const until = new Date(`${new Intl.DateTimeFormat('en-CA', { timeZone: 'America/Bogota' }).format(new Date())}T12:00:00Z`)
  until.setUTCDate(until.getUTCDate() + 30)
  db.prescriptions.push({
    id: db.id(), encounter_id: consulta.id, patient_id: rosa.id, site_id: centro.id, author_id: ana.id, prescriber_name: ana.full_name,
    prescriber_rethus: 'RM-12345', user_type: db.affiliations.find((a) => a.patient_id === rosa.id && a.valid_to === null)?.user_type ?? null,
    diagnosis_code: 'I10X', valid_until: until.toISOString().slice(0, 10), notes: 'Control en un mes con la toma de presión en casa',
    created_at: ago(1), cancellation: null,
    items: [{ line: 1, medication_code: 'MUESTRA-003', medication_version: 'muestra', dci: 'Losartán potásico', concentration: '50 mg', form: 'Tableta',
      route: 'oral', dose: '1 tableta', frequency_hours: 24, duration_days: 30, total_units: 30, total_units_words: unitsInWords(30), indications: 'En la mañana' }],
  })
  // Laboratorio: glucosa de Rosa validada (alta), hemograma urgente de Julián
  // sin muestra, creatinina de Esteban con resultado preliminar y VIH de Rosa por tomar.
  const labOrder = (e: { id: string }, pt: { id: string }, cups: string, priority: 'routine' | 'urgent', h: number, indication: string) => {
    const o = { id: db.id(), encounter_id: e.id, patient_id: pt.id, author_id: ana.id, cups_code: cups, quantity: 1, priority, diagnosis_code: 'R51X',
      indication, created_at: ago(h), cancellation: null }
    db.orders.push(o)
    return o
  }
  const labDay = (h: number) => new Date(Date.now() - h * hour).toLocaleDateString('en-CA', { timeZone: 'America/Bogota' }).slice(2).replaceAll('-', '')
  const glucoseOrder = db.orders.find((o) => o.patient_id === rosa.id && o.cups_code === '903841')!
  const sampleRosa = { id: db.id(), order_id: glucoseOrder.id, patient_id: rosa.id, encounter_id: consulta.id, site_id: centro.id, cups_code: '903841',
    accession: `L${labDay(20)}-0001`, specimen: 'Suero', container: 'Tubo tapa roja o amarilla', consent_by: null, collected_by: natalia.id,
    collected_at: ago(20), status: 'validated' as const, rejected_reason: null, rejected_at: null }
  db.samples.push(sampleRosa)
  db.labResults.push({ id: db.id(), sample_id: sampleRosa.id, version: 1, entered_by: natalia.id, entered_at: ago(18), comment: null, correction_reason: null,
    validated_by: natalia.id, validated_at: ago(17.5), critical_notified_to: null,
    values: [{ parameter: 'GLU', numeric_value: 112, text_value: null, unit: 'mg/dL', low: 70, high: 99, flag: 'H', range_version: 'muestra' }] })
  labOrder(urgencias, julian, '902210', 'urgent', 3, 'Dolor abdominal con fiebre: descartar infección')
  const creaOrder = labOrder(hospEsteban, esteban, '903895', 'routine', 9, 'Control de función renal')
  const sampleEsteban = { id: db.id(), order_id: creaOrder.id, patient_id: esteban.id, encounter_id: hospEsteban.id, site_id: centro.id, cups_code: '903895',
    accession: `L${labDay(8)}-0002`, specimen: 'Suero', container: 'Tubo tapa roja o amarilla', consent_by: null, collected_by: natalia.id,
    collected_at: ago(8), status: 'preliminary' as const, rejected_reason: null, rejected_at: null }
  db.samples.push(sampleEsteban)
  db.labResults.push({ id: db.id(), sample_id: sampleEsteban.id, version: 1, entered_by: natalia.id, entered_at: ago(6), comment: null, correction_reason: null,
    validated_by: null, validated_at: null, critical_notified_to: null,
    values: [{ parameter: 'CREA', numeric_value: 1.9, text_value: null, unit: 'mg/dL', low: 0.7, high: 1.3, flag: 'H', range_version: 'muestra' }] })
  labOrder(consulta, rosa, '906249', 'routine', 1, 'Tamización ofrecida en la consulta; acepta tras la asesoría')
  // Urocultivo de Gloria con E. coli y antibiograma (preliminar) y biopsia por reportar.
  const cultureOrder = labOrder(hospGloria, gloria, '901235', 'routine', 50, 'Disuria y fiebre: infección urinaria')
  const sampleGloria = { id: db.id(), order_id: cultureOrder.id, patient_id: gloria.id, encounter_id: hospGloria.id, site_id: centro.id, cups_code: '901235',
    accession: `L${labDay(48)}-0003`, specimen: 'Orina', container: 'Frasco estéril', consent_by: null, collected_by: natalia.id,
    collected_at: ago(48), status: 'preliminary' as const, rejected_reason: null, rejected_at: null }
  db.samples.push(sampleGloria)
  db.labResults.push({ id: db.id(), sample_id: sampleGloria.id, version: 1, entered_by: natalia.id, entered_at: ago(2), comment: null, correction_reason: null,
    validated_by: null, validated_at: null, critical_notified_to: null,
    values: [{ parameter: 'GROWTH', numeric_value: null, text_value: 'Crecimiento', unit: null, low: null, high: null, flag: null, range_version: null }],
    isolates: [{ position: 1, organism: 'Escherichia coli', count: '>100.000 UFC/mL', susceptibilities: [
      { antibiotic: 'AMP', mic: 32, interpretation: 'R' }, { antibiotic: 'CIP', mic: 4, interpretation: 'R' }, { antibiotic: 'CRO', mic: 1, interpretation: 'S' },
      { antibiotic: 'NIT', mic: 16, interpretation: 'S' }, { antibiotic: 'SXT', mic: null, interpretation: 'R' }] }], narrative: null })
  labOrder(hospEsteban, esteban, '898101', 'routine', 30, 'Lesión gástrica en la endoscopia')
  // Imágenes: TAC de cráneo urgente de Julián por realizar, radiografía de tórax
  // de Esteban realizada sin informe y ecografía de Gloria informada.
  labOrder(urgencias, julian, '879111', 'urgent', 2, 'Trauma craneoencefálico leve con cefalea persistente')
  const chest = labOrder(hospEsteban, esteban, '871121', 'routine', 7, 'Tos y fiebre: descartar neumonía')
  db.studies.push({ id: db.id(), order_id: chest.id, patient_id: esteban.id, encounter_id: hospEsteban.id, site_id: centro.id, cups_code: '871121',
    accession: `I${labDay(5)}-0001`, study_uid: '1.2.826.0.1.3680043.8.498.1', technique: 'PA y lateral de pie', dose_mgy: 0.1,
    performed_by: andres.id, performed_at: ago(5) })
  const echo = labOrder(hospGloria, gloria, '881302', 'routine', 5, 'Dolor en hipocondrio derecho')
  const echoStudy = { id: db.id(), order_id: echo.id, patient_id: gloria.id, encounter_id: hospGloria.id, site_id: centro.id, cups_code: '881302',
    accession: `I${labDay(4)}-0002`, study_uid: '1.2.826.0.1.3680043.8.498.2', technique: null, dose_mgy: null, performed_by: andres.id, performed_at: ago(4) }
  db.studies.push(echoStudy)
  db.imagingReports.push({ id: db.id(), study_id: echoStudy.id, version: 1, author_id: ana.id, signed_at: ago(3),
    findings: 'Vesícula distendida con múltiples imágenes ecogénicas con sombra acústica posterior, la mayor de 14 mm. Pared de 2 mm. Vía biliar de calibre normal. Hígado, páncreas y riñones sin alteraciones.',
    impression: 'Colelitiasis sin signos de colecistitis aguda', reason: null })
  // Fórmula de la hospitalización de Esteban con su kárdex: dipirona cada 6 horas
  // desde hace 20 horas; tres dosis registradas (una no dada, en ayuno) y la cuarta atrasada.
  const rxEsteban = db.id()
  db.prescriptions.push({
    id: rxEsteban, encounter_id: hospEsteban.id, patient_id: esteban.id, site_id: centro.id, author_id: ana.id, prescriber_name: ana.full_name,
    prescriber_rethus: 'RM-12345', user_type: null, diagnosis_code: 'R51X', valid_until: until.toISOString().slice(0, 10), notes: null,
    created_at: ago(20), cancellation: null,
    items: [{ line: 1, medication_code: 'MUESTRA-002', medication_version: 'muestra', dci: 'Dipirona', concentration: '1 g/2 mL', form: 'Solución inyectable',
      route: 'intravenous', dose: '1 g', frequency_hours: 6, duration_days: 3, total_units: 12, total_units_words: unitsInWords(12), indications: 'Si hay dolor o fiebre' }],
  })
  // Farmacia: amoxicilina de Esteban entregada a medias hace 60 horas (el
  // pendiente ya venció), y clonazepam de Julián sin reclamar.
  const rxAmox = db.id()
  db.prescriptions.push({
    id: rxAmox, encounter_id: vieja.id, patient_id: esteban.id, site_id: centro.id, author_id: ana.id, prescriber_name: ana.full_name,
    prescriber_rethus: 'RM-12345', user_type: null, diagnosis_code: 'J069', valid_until: until.toISOString().slice(0, 10), notes: null,
    created_at: ago(62), cancellation: null,
    items: [{ line: 1, medication_code: 'MUESTRA-005', medication_version: 'muestra', dci: 'Amoxicilina', concentration: '500 mg', form: 'Cápsula',
      route: 'oral', dose: '1 cápsula', frequency_hours: 8, duration_days: 7, total_units: 21, total_units_words: unitsInWords(21), indications: 'Completar el tratamiento' }],
  })
  const dispAmox = db.id()
  db.dispensations.push({ id: dispAmox, prescription_id: rxAmox, patient_id: esteban.id, site_id: centro.id, warehouse_id: far.id,
    received_by: 'Esteban Quintero', control_document: null, dispensed_by: diana.id, dispensed_at: ago(60) })
  const amoxCost = move(db, diana.id, far.id, lotOf(amox, 'X5521'), 'issue', -14, 0, 'dispensation', dispAmox, null)
  db.dispLines.push({ id: db.id(), seq: 0, dispensation_id: dispAmox, prescription_id: rxAmox, line: 1, item_id: amox.id, lot_id: lotOf(amox, 'X5521'),
    quantity: 14, unit_cost: amoxCost, pending_after: 7 })
  db.prescriptions.push({
    id: db.id(), encounter_id: urgencias.id, patient_id: julian.id, site_id: centro.id, author_id: ana.id, prescriber_name: ana.full_name,
    prescriber_rethus: 'RM-12345', user_type: null, diagnosis_code: 'R51X', valid_until: until.toISOString().slice(0, 10),
    notes: 'Fórmula de control especial', created_at: ago(3), cancellation: null,
    items: [{ line: 1, medication_code: 'MUESTRA-007', medication_version: 'muestra', dci: 'Clonazepam', concentration: '2 mg', form: 'Tableta',
      route: 'oral', dose: '1/2 tableta', frequency_hours: 24, duration_days: 20, total_units: 10, total_units_words: unitsInWords(10), indications: 'En la noche' }],
  })
  const given = (n: number, h: number, status: 'given' | 'not_given' = 'given') =>
    db.administrations.push({ id: db.id(), prescription_id: rxEsteban, line: 1, dose_number: n, encounter_id: hospEsteban.id, status,
      given_at: status === 'given' ? ago(h) : null, dose_given: status === 'given' ? '1 g' : null, reason: status === 'given' ? null : 'npo',
      notes: null, recorded_by: carlos.id, recorded_at: ago(h), supersedes: null, correction_reason: null })
  given(0, 19.9)
  given(1, 14, 'not_given')
  given(2, 7.8)
  api.record(as(carlos), 'records.sign', 'clinical_note', null, rosa.id)
  api.record(as(ana), 'records.sign', 'clinical_note', null, rosa.id)
  api.record(as(carlos), 'emergency_access.open', 'emergency_access', null, marta.id, 'Paciente trasladada desde Envigado')
  api.record(as(carlos), 'records.read_emergency', 'clinical_note', null, marta.id)
  api.record(as(ana), 'records.read_denied', 'clinical_note', null, marta.id)
}
