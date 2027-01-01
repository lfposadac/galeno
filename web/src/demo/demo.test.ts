import { describe, expect, it } from 'vitest'
import { DEMO_CODE, DEMO_PASSWORD, demoFetch } from './server'

const base = 'https://demo.example'

async function call<T = unknown>(method: string, path: string, opts: { body?: unknown; token?: string; site?: string } = {}) {
  const headers: Record<string, string> = { 'Content-Type': 'application/json' }
  if (opts.token) headers.Authorization = `Bearer ${opts.token}`
  if (opts.site) headers['X-Site-ID'] = opts.site
  const res = await demoFetch(new Request(base + path, { method, headers, body: opts.body === undefined ? undefined : JSON.stringify(opts.body) }))
  return { status: res.status, data: (res.status === 204 ? null : await res.json()) as T }
}

async function signIn(email: string) {
  const step = await call<{ challenge: string }>('POST', '/v1/auth/login', { body: { email, password: DEMO_PASSWORD } })
  expect(step.status).toBe(200)
  expect((await call('POST', '/v1/auth/mfa/verify', { body: { challenge: step.data.challenge, code: '000000' } })).status).toBe(401)
  const again = await call<{ challenge: string }>('POST', '/v1/auth/login', { body: { email, password: DEMO_PASSWORD } })
  const tokens = await call<{ access_token: string }>('POST', '/v1/auth/mfa/verify', { body: { challenge: again.data.challenge, code: DEMO_CODE } })
  const token = tokens.data.access_token
  const roles = await call<{ site_id: string; site_name: string }[]>('GET', '/v1/me/roles', { token })
  const site = roles.data.find((r) => r.site_name === 'Sede Centro')?.site_id ?? roles.data[0]!.site_id
  return { token, site }
}

type Summary = { id: string; full_name: string }
type Note = { id: string; status: string; kind: string; supersedes: string | null; superseded_by: string | null; diagnoses: { code: string; description: string }[] }

describe('la API de la demo de Galeno', () => {
  it('pide contraseña y segundo factor', async () => {
    expect((await call('POST', '/v1/auth/login', { body: { email: 'medica@clinica.example', password: 'otra' } })).status).toBe(401)
    expect((await call('GET', '/v1/me')).status).toBe(401)
  })

  it('la médica lee la historia de su paciente, con la corrección enlazada', async () => {
    const s = await signIn('medica@clinica.example')
    const found = await call<Summary[]>('GET', '/v1/patients?name=juli', s)
    const julian = found.data[0]!
    const record = await call<Note[]>('GET', `/v1/patients/${julian.id}/record`, s)
    expect(record.status).toBe(200)
    const amended = record.data.find((n) => n.supersedes)!
    expect(amended.diagnoses[0]!.code).toBe('A09X')
    expect(record.data.find((n) => n.id === amended.supersedes)!.superseded_by).toBe(amended.id)
  })

  it('sin relación de cuidado no hay historia, y el intento queda en la bitácora', async () => {
    const s = await signIn('medica@clinica.example')
    const marta = (await call<Summary[]>('GET', '/v1/patients?name=marta', s)).data[0]!
    expect((await call('GET', `/v1/patients/${marta.id}/record`, s)).status).toBe(403)
    // Acceso de emergencia: exige justificación y abre la historia por dos horas.
    expect((await call('POST', `/v1/patients/${marta.id}/emergency-access`, { ...s, body: { reason: 'corto' } })).status).toBe(400)
    const reason = 'Llega remitida en mal estado y necesito ver alergias y medicación'
    expect((await call('POST', `/v1/patients/${marta.id}/emergency-access`, { ...s, body: { reason } })).status).toBe(201)
    expect((await call('GET', `/v1/patients/${marta.id}/record`, s)).status).toBe(200)

    const audit = await signIn('auditoria@clinica.example')
    const events = await call<{ action: string; patient_id: string }[]>('GET', `/v1/audit/events?patient_id=${marta.id}`, audit)
    const actions = events.data.map((e) => e.action)
    expect(actions).toContain('records.read_denied')
    expect(actions).toContain('records.read_emergency')
    // Auditoría no lee historias: su rol no tiene clinical.read.
    expect((await call('GET', `/v1/patients/${marta.id}/record`, audit)).status).toBe(403)
  })

  it('admisiones no ve la historia clínica; el enfermero no escribe notas médicas', async () => {
    const adm = await signIn('admisiones@clinica.example')
    const rosa = (await call<Summary[]>('GET', '/v1/patients?name=rosa', adm)).data[0]!
    expect((await call('GET', `/v1/patients/${rosa.id}`, adm)).status).toBe(200)
    expect((await call('GET', `/v1/patients/${rosa.id}/record`, adm)).status).toBe(403)

    const nurse = await signIn('enfermero@clinica.example')
    const [enc] = (await call<{ id: string }[]>('GET', '/v1/encounters/mine', nurse)).data
    const medical = await call('POST', `/v1/encounters/${enc!.id}/notes`, { ...nurse, body: { kind: 'consultation', content: { reason: 'x' } } })
    expect(medical.status).toBe(403)
    const nursing = await call<Note>('POST', `/v1/encounters/${enc!.id}/notes`, { ...nurse, body: { kind: 'nursing', content: { nursing_note: 'Control de signos' } } })
    expect(nursing.status).toBe(201)
  })

  it('una nota firmada no cambia: se corrige con otra', async () => {
    const s = await signIn('medica@clinica.example')
    const [enc] = (await call<{ id: string; patient: { full_name: string } }[]>('GET', '/v1/encounters/mine', s)).data
    const draft = await call<Note>('POST', `/v1/encounters/${enc!.id}/notes`, { ...s, body: { kind: 'consultation', content: { reason: 'Control' } } })
    // Sin diagnóstico principal no se firma una consulta.
    expect((await call('POST', `/v1/notes/${draft.data.id}/sign`, s)).status).toBe(400)
    await call('PUT', `/v1/notes/${draft.data.id}`, { ...s, body: { content: { reason: 'Control' }, diagnoses: [{ code: 'I10X', role: 'principal', type: 'confirmed_repeat' }] } })
    expect((await call<Note>('POST', `/v1/notes/${draft.data.id}/sign`, s)).data.status).toBe('signed')
    expect((await call('PUT', `/v1/notes/${draft.data.id}`, { ...s, body: { content: { reason: 'cambio' } } })).status).toBe(409)
    const fix = await call<Note>('POST', `/v1/notes/${draft.data.id}/amend`, { ...s, body: { reason: 'Faltó el plan de manejo', content: { reason: 'Control', plan: 'Seguir igual' }, diagnoses: [{ code: 'I10X', role: 'principal', type: 'confirmed_repeat' }] } })
    expect(fix.status).toBe(201)
    expect(fix.data.supersedes).toBe(draft.data.id)
  })

  it('auditoría revisa accesos de emergencia, nunca los propios', async () => {
    const s = await signIn('auditoria@clinica.example')
    const pending = await call<{ id: string }[]>('GET', '/v1/emergency-access', s)
    expect(pending.data.length).toBeGreaterThan(0)
    const ok = await call('POST', `/v1/emergency-access/${pending.data[0]!.id}/review`, { ...s, body: { justified: true, note: 'Traslado documentado en la remisión' } })
    expect(ok.status).toBe(204)
  })
  it('admisiones registra un traslado de EPS y la afiliación anterior se cierra; facturación maneja los pagadores', async () => {
    const adm = await signIn('admisiones@clinica.example')
    const rosa = (await call<Summary[]>('GET', '/v1/patients?name=rosa', adm)).data[0]!
    const payers = await call<{ id: string; code: string }[]>('GET', '/v1/payers', adm)
    const caribe = payers.data.find((x) => x.code === 'EPSX02')!
    expect((await call('POST', '/v1/payers', { ...adm, body: { code: 'EPSX09', name: 'Otra', kind: 'eps' } })).status).toBe(403)
    expect((await call('POST', `/v1/patients/${rosa.id}/affiliations`, { ...adm, body: { user_type: '04', valid_from: '2026-01-01' } })).status).toBe(400)
    const moved = await call('POST', `/v1/patients/${rosa.id}/affiliations`, { ...adm, body: { payer_id: caribe.id, user_type: '04', valid_from: '2026-01-01' } })
    expect(moved.status).toBe(201)
    const list = await call<{ valid_from: string; valid_to: string | null }[]>('GET', `/v1/patients/${rosa.id}/affiliations`, adm)
    expect(list.data.map((a) => [a.valid_from, a.valid_to])).toEqual([['2026-01-01', null], ['2015-02-01', '2025-12-31']])

    const bill = await call('POST', '/v1/payers', { ...(await signIn('facturacion@clinica.example')), body: { code: 'epsx09', name: 'EPS Norte (ficticia)', kind: 'eps' } })
    expect(bill.status).toBe(201)
  })
  it('admisiones asigna, reprograma y cancela citas sin cruces; la médica ve su agenda', async () => {
    const adm = await signIn('admisiones@clinica.example')
    const services = await call<{ id: string; name: string }[]>('GET', '/v1/services', adm)
    const general = services.data.find((x) => x.name === 'Medicina general')!
    const from = new Date().toLocaleDateString('en-CA', { timeZone: 'America/Bogota' })
    const to = new Date(Date.now() + 13 * 864e5).toLocaleDateString('en-CA', { timeZone: 'America/Bogota' })
    const slots = await call<{ block_id: string; starts_at: string }[]>('GET', `/v1/schedule/slots?service_id=${general.id}&from=${from}&to=${to}`, adm)
    expect(slots.data.length).toBeGreaterThan(10)
    const esteban = (await call<Summary[]>('GET', '/v1/patients?name=esteban', adm)).data[0]!
    const [first, second] = slots.data
    const body = { patient_id: esteban.id, block_id: first!.block_id, starts_at: first!.starts_at, channel: 'phone', desired_date: from }
    const booked = await call<{ id: string }>('POST', '/v1/appointments', { ...adm, body })
    expect(booked.status).toBe(201)
    expect((await call('POST', '/v1/appointments', { ...adm, body })).status).toBe(409)
    const doctor = await signIn('medica@clinica.example')
    expect((await call('POST', '/v1/appointments', { ...doctor, body: { ...body, starts_at: second!.starts_at } })).status).toBe(403)

    const moved = await call<{ id: string; rescheduled_from: string }>('POST', `/v1/appointments/${booked.data.id}/reschedule`, {
      ...adm, body: { block_id: second!.block_id, starts_at: second!.starts_at, by: 'institution' },
    })
    expect(moved.status).toBe(201)
    expect(moved.data.rescheduled_from).toBe(booked.data.id)
    expect((await call('POST', `/v1/appointments/${moved.data.id}/cancel`, { ...adm, body: { reason: 'Prueba', by: 'patient' } })).status).toBe(200)

    const month = from.slice(0, 7)
    const report = await call<{ service_name: string; assigned: number }[]>('GET', `/v1/reports/appointment-opportunity?month=${month}`, adm)
    expect(report.status).toBe(200)
    expect(report.data.find((r) => r.service_name === 'Medicina general')!.assigned).toBeGreaterThanOrEqual(2)
  })

  it('cada atención tiene su número de ingreso; con él se encuentra, pero solo quien la puede ver', async () => {
    const adm = await signIn('admisiones@clinica.example')
    type Enc = { id: string; admission_number: string; opened_at: string; patient_id: string }
    const open = await call<Enc[]>('GET', '/v1/encounters', adm)
    expect(open.status).toBe(200)
    const sorted = [...open.data].sort((a, b) => a.opened_at.localeCompare(b.opened_at))
    for (const e of sorted) expect(e.admission_number).toMatch(/^[A-Z0-9-]{1,20}-\d{4}-\d{6}$/)
    const numbers = sorted.map((e) => Number(e.admission_number.slice(-6)))
    expect(numbers).toEqual([...numbers].sort((a, b) => a - b))

    const target = sorted[0]!
    const found = await call<Enc>('GET', `/v1/admissions/${target.admission_number}`, adm)
    expect(found.data.id).toBe(target.id)
    expect((await call('GET', '/v1/admissions/1000000002', adm)).status).toBe(400)

    // El enfermero encuentra por número solo las atenciones en cuyo equipo está.
    const nurse = await signIn('enfermero@clinica.example')
    const seen = await Promise.all(sorted.map((e) => call('GET', `/v1/admissions/${e.admission_number}`, nurse)))
    expect(seen.some((r) => r.status === 404)).toBe(true)
    expect(seen.some((r) => r.status === 200)).toBe(true)

    const patient = (await call<Summary[]>('GET', '/v1/patients?name=marta', adm)).data[0]!
    const next = await call<Enc>('POST', '/v1/encounters', {
      ...adm,
      body: { patient_id: patient.id, scope: 'outpatient', service: 'Medicina general', attending_id: (await call<{ user_id: string }[]>('GET', '/v1/clinicians', adm)).data[0]!.user_id },
    })
    expect(next.status).toBe(201)
    const last = Math.max(...sorted.filter((e) => e.admission_number.startsWith(next.data.admission_number.slice(0, -6))).map((e) => Number(e.admission_number.slice(-6))))
    expect(Number(next.data.admission_number.slice(-6))).toBe(last + 1)
  })

  it('admisiones toma la foto del paciente; se revisa el contenido, no solo el tipo declarado', async () => {
    const adm = await signIn('admisiones@clinica.example')
    const doctor = await signIn('medica@clinica.example')
    const rosa = (await call<(Summary & { has_photo: boolean })[]>('GET', '/v1/patients?name=rosa', adm)).data[0]!
    expect(rosa.has_photo).toBe(false)
    const put = (s: { token: string; site: string }, type: string, bytes: Uint8Array) =>
      demoFetch(new Request(`${base}/v1/patients/${rosa.id}/photo`, {
        method: 'PUT', body: bytes.slice().buffer,
        headers: { Authorization: `Bearer ${s.token}`, 'X-Site-ID': s.site, 'Content-Type': type },
      }))
    const jpeg = new Uint8Array([0xff, 0xd8, 0xff, 0xe0, 0, 16, 0x4a, 0x46, 0x49, 0x46])
    expect((await put(doctor, 'image/jpeg', jpeg)).status).toBe(403)
    expect((await put(adm, 'image/jpeg', jpeg)).status).toBe(409)
    const consent = (granted: boolean) => call('POST', `/v1/patients/${rosa.id}/consents`, { ...adm, body: { purpose: 'photo', granted } })
    expect((await consent(true)).status).toBe(201)
    expect((await put(adm, 'image/svg+xml', new TextEncoder().encode('<svg onload=alert(1)>'))).status).toBe(415)
    expect((await put(adm, 'image/jpeg', new TextEncoder().encode('<svg onload=alert(1)>'))).status).toBe(415)
    expect((await put(adm, 'image/jpeg', jpeg)).status).toBe(204)

    const encounter = (await call<{ patient: { has_photo: boolean } }[]>('GET', '/v1/encounters/mine', doctor)).data
    expect(encounter.some((e) => e.patient.has_photo)).toBe(true)
    const photo = await demoFetch(new Request(`${base}/v1/patients/${rosa.id}/photo`, {
      headers: { Authorization: `Bearer ${doctor.token}`, 'X-Site-ID': doctor.site },
    }))
    expect(photo.status).toBe(200)
    expect(photo.headers.get('Cache-Control')).toBe('private, no-store')
    expect(new Uint8Array(await photo.arrayBuffer()).slice(0, 2)).toEqual(new Uint8Array([0xff, 0xd8]))

    expect((await consent(false)).status).toBe(201)
    const after = (await call<{ has_photo: boolean }>('GET', `/v1/patients/${rosa.id}`, adm)).data
    expect(after.has_photo).toBe(false)
  })

  it('la médica ordena y formula en su atención; enfermería no; la fórmula lleva lo que pide la norma', async () => {
    const doctor = await signIn('medica@clinica.example')
    const nurse = await signIn('enfermero@clinica.example')
    const enc = (await call<{ id: string; patient_id: string; patient: { full_name: string } }[]>('GET', '/v1/encounters/mine', doctor)).data
      .find((e) => e.patient.full_name.startsWith('Rosa'))!
    const order = { cups_code: '903841', quantity: 1, priority: 'routine', diagnosis_code: 'R51X', indication: 'Control de glucemia' }
    expect((await call('POST', `/v1/encounters/${enc.id}/orders`, { ...nurse, body: order })).status).toBe(403)
    expect((await call('POST', `/v1/encounters/${enc.id}/orders`, { ...doctor, body: { ...order, cups_code: '999999' } })).status).toBe(400)
    const o = await call<{ id: string; procedure: { version: string } }>('POST', `/v1/encounters/${enc.id}/orders`, { ...doctor, body: order })
    expect(o.status).toBe(201)
    expect(o.data.procedure.version).toBe('muestra')

    type Rx = { id: string; prescriber_rethus: string; items: { dci: string; total_units_words: string }[]; cancellation: unknown }
    const rx = await call<Rx>('POST', `/v1/encounters/${enc.id}/prescriptions`, {
      ...doctor,
      body: { diagnosis_code: 'R51X', valid_days: 30, items: [{ medication_code: 'MUESTRA-001', route: 'oral', dose: '1 tableta', frequency_hours: 8, duration_days: 5, total_units: 15 }] },
    })
    expect(rx.status).toBe(201)
    expect(rx.data.prescriber_rethus).toBe('RM-12345')
    expect(rx.data.items[0]).toMatchObject({ dci: 'Acetaminofén', total_units_words: 'quince' })

    expect((await call('POST', `/v1/prescriptions/${rx.data.id}/cancel`, { ...doctor, body: { reason: 'corto' } })).status).toBe(400)
    expect((await call('POST', `/v1/prescriptions/${rx.data.id}/cancel`, { ...doctor, body: { reason: 'Se formuló al paciente equivocado' } })).status).toBe(204)
    const list = await call<Rx[]>('GET', `/v1/patients/${enc.patient_id}/prescriptions`, doctor)
    expect(list.data.find((p) => p.id === rx.data.id)!.cancellation).toBeTruthy()
  })

  it('urgencias: sala de espera sin datos clínicos, triage, reclasificación e inicio de la consulta', async () => {
    const nurse = await signIn('enfermero@clinica.example')
    type Waiting = { encounter_id: string; level: number | null; overdue: boolean; target_minutes: number | null; patient: { full_name: string } }
    const queue = await call<Waiting[]>('GET', '/v1/emergency/queue', nurse)
    expect(queue.status).toBe(200)
    expect(queue.data.map((w) => w.level)).toEqual([null, 2, 4])
    expect(queue.data[1]!.overdue).toBe(true)
    expect(queue.data[2]).toMatchObject({ overdue: false, target_minutes: 120 })
    expect(JSON.stringify(queue.data)).not.toContain('Dificultad respiratoria')

    const waiting = queue.data[0]!
    expect((await call('GET', `/v1/encounters/${waiting.encounter_id}`, nurse)).status).toBe(404)
    const bad = await call('POST', `/v1/encounters/${waiting.encounter_id}/triage`, { ...nurse, body: { level: 3, reason: 'Fiebre', vitals: { systolic_mmhg: 80, diastolic_mmhg: 90 } } })
    expect(bad.status).toBe(400)
    const first = await call<{ id: string; classified_by_name: string }>('POST', `/v1/encounters/${waiting.encounter_id}/triage`,
      { ...nurse, body: { level: 4, reason: 'Fiebre de un día', vitals: { temperature_c: 38.44 } } })
    expect(first.status).toBe(201)
    expect(first.data.classified_by_name).toBe('Carlos Mejía')
    // Quien clasifica entra al equipo y ya puede ver la atención.
    expect((await call('GET', `/v1/encounters/${waiting.encounter_id}`, nurse)).status).toBe(200)
    const second = await call<{ supersedes: string; vitals: { temperature_c: number } }>('POST', `/v1/encounters/${waiting.encounter_id}/triage`,
      { ...nurse, body: { level: 3, reason: 'Fiebre de un día, ahora con escalofrío', vitals: { temperature_c: 39.1 } } })
    expect(second.data.supersedes).toBe(first.data.id)

    const doctor = await signIn('medica@clinica.example')
    const history = await call<{ level: number }[]>('GET', `/v1/encounters/${waiting.encounter_id}/triage`, doctor)
    expect(history.data.map((h) => h.level)).toEqual([3, 4])
    expect((await call('POST', `/v1/encounters/${waiting.encounter_id}/attend`, nurse)).status).toBe(403)
    const attended = await call<{ attended_at: string | null }>('POST', `/v1/encounters/${waiting.encounter_id}/attend`, doctor)
    expect(attended.data.attended_at).toBeTruthy()
    expect((await call('POST', `/v1/encounters/${waiting.encounter_id}/triage`, { ...nurse, body: { level: 2, reason: 'Empeora' } })).status).toBe(409)
    expect((await call<Waiting[]>('GET', '/v1/emergency/queue', nurse)).data).toHaveLength(2)

    // Tiempos de la sede: solo administración los fija; gerencia ve las cifras.
    const admin = await signIn('admin@clinica.example')
    expect((await call('PUT', `/v1/sites/${nurse.site}/triage-targets`, { ...nurse, body: { level3_minutes: 1, level4_minutes: 2, level5_minutes: 3 } })).status).toBe(403)
    expect((await call('PUT', `/v1/sites/${admin.site}/triage-targets`, { ...admin, body: { level3_minutes: 90, level4_minutes: 60, level5_minutes: 240 } })).status).toBe(400)
    expect((await call('PUT', `/v1/sites/${admin.site}/triage-targets`, { ...admin, body: { level3_minutes: 45, level4_minutes: 90, level5_minutes: 180 } })).status).toBe(200)
    const boss = await signIn('gerencia@clinica.example')
    const day = new Intl.DateTimeFormat('en-CA', { timeZone: 'America/Bogota' }).format(new Date())
    const times = await call<{ level: number; count: number; within_target: number | null }[]>('GET',
      `/v1/emergency/times?site_id=${boss.site}&from=${day}&to=${day}`, boss)
    expect(times.status).toBe(200)
    expect(times.data).toHaveLength(5)
    expect(times.data.reduce((n, r) => n + r.count, 0)).toBeGreaterThan(0)
    expect((await call('GET', `/v1/emergency/times?site_id=${nurse.site}&from=${day}&to=${day}`, nurse)).status).toBe(403)
  })

  it('camas: mapa, traslado con motivo, desinfección, egreso al cerrar y censo', async () => {
    type Bed = { id: string; code: string; state: string; occupant: { encounter_id: string; full_name: string } | null }
    const adm = await signIn('admisiones@clinica.example')
    const map = await call<Bed[]>('GET', '/v1/beds', adm)
    expect(map.status).toBe(200)
    const by = (code: string) => map.data.find((b) => b.code === code)!
    expect(by('301-A').occupant?.full_name).toContain('Gloria')
    expect(by('301-B').state).toBe('cleaning')
    expect(map.data.some((b) => b.code === '101')).toBe(false)
    const enc = by('301-A').occupant!.encounter_id

    expect((await call('PUT', `/v1/encounters/${enc}/bed`, { ...adm, body: { bed_id: by('303-A').id } })).status).toBe(400)
    expect((await call('PUT', `/v1/encounters/${enc}/bed`, { ...adm, body: { bed_id: by('301-B').id, reason: 'Ventana' } })).status).toBe(409)
    const nurse = await signIn('enfermero@clinica.example')
    expect((await call('PUT', `/v1/encounters/${enc}/bed`, { ...nurse, body: { bed_id: by('303-A').id, reason: 'Ventana' } })).status).toBe(403)
    type Stay = { bed_code: string; transfer_reason: string | null; end_reason: string | null }
    const moved = await call<Stay[]>('PUT', `/v1/encounters/${enc}/bed`, { ...adm, body: { bed_id: by('303-A').id, reason: 'Habitación individual por aislamiento' } })
    expect(moved.status).toBe(200)
    expect(moved.data.map((x) => x.bed_code)).toEqual(['303-A', '301-A'])
    expect(moved.data[1]!.end_reason).toBe('transfer')
    expect((await call<Bed[]>('GET', '/v1/beds', adm)).data.find((b) => b.code === '301-A')!.state).toBe('cleaning')
    expect((await call('POST', `/v1/beds/${by('301-A').id}/state`, { ...adm, body: { state: 'available' } })).status).toBe(200)

    const doctor = await signIn('medica@clinica.example')
    expect((await call('POST', `/v1/encounters/${enc}/close`, doctor)).status).toBe(409)
    const epi = await call<{ id: string }>('POST', `/v1/encounters/${enc}/notes`, { ...doctor, body: { kind: 'epicrisis',
      content: { reason: 'Dolor', current_illness: 'Un día', history: 'Ninguno', review_of_systems: 'Negativa', vital_signs: 'Normales',
        physical_exam: 'Normal', conduct: 'Observación', discharge_plan: 'Control' },
      diagnoses: [{ code: 'R51X', role: 'principal', type: 'confirmed_new' }], discharge: { condition: 'alive', incapacity_days: null } } })
    expect((await call('POST', `/v1/notes/${epi.data.id}/sign`, doctor)).status).toBe(200)
    expect((await call('POST', `/v1/encounters/${enc}/close`, doctor)).status).toBe(200)
    const after = await call<Stay[]>('GET', `/v1/encounters/${enc}/stays`, doctor)
    expect(after.data[0]!.end_reason).toBe('discharge')
    expect((await call<Bed[]>('GET', '/v1/beds', adm)).data.find((b) => b.code === '303-A')!.state).toBe('cleaning')

    const day = new Intl.DateTimeFormat('en-CA', { timeZone: 'America/Bogota' }).format(new Date())
    type Row = { ward_code: string; beds: number; transfers_in: number; transfers_out: number; discharges: number; census: number }
    const census = await call<Row[]>('GET', `/v1/reports/census?date=${day}`, adm)
    const floor = census.data.find((r) => r.ward_code === 'HOSP-3')!
    expect(floor).toMatchObject({ beds: 6, transfers_out: 1, discharges: 1 })
    expect(floor.transfers_in).toBeGreaterThanOrEqual(1) // el traslado de la UCI de anoche puede caer hoy
    expect((await call('GET', `/v1/reports/census?date=${day}`, nurse)).status).toBe(403)
  })

  it('indicadores de camas: solo gerencia, sin pacientes, con ocupación, giro y estancia', async () => {
    const boss = await signIn('gerencia@clinica.example')
    const day = (d: number) => new Intl.DateTimeFormat('en-CA', { timeZone: 'America/Bogota' }).format(new Date(Date.now() - d * 86_400_000))
    type Row = { ward_code: string; beds: number; discharges: number; occupancy: number | null; average_stay_days: number | null }
    const r = await call<{ wards: Row[]; site: Row }>('GET', `/v1/reports/bed-indicators?site_id=${boss.site}&from=${day(29)}&to=${day(0)}`, boss)
    expect(r.status).toBe(200)
    expect(r.data.wards.map((w) => w.ward_code)).toEqual(['HOSP-3', 'OBS-URG', 'UCI-A'])
    expect(r.data.site.discharges).toBeGreaterThanOrEqual(4) // cuatro del seed y los egresos de otras pruebas
    expect(r.data.site.occupancy).toBeGreaterThan(0)
    expect(r.data.site.average_stay_days).toBeGreaterThan(1)
    expect(JSON.stringify(r.data)).not.toMatch(/Rosa|Cárdenas/)
    const adm = await signIn('admisiones@clinica.example')
    expect((await call('GET', `/v1/reports/bed-indicators?site_id=${adm.site}&from=${day(29)}&to=${day(0)}`, adm)).status).toBe(403)
    expect((await call('GET', `/v1/reports/bed-indicators?site_id=${boss.site}&from=${day(0)}&to=${day(3)}`, boss)).status).toBe(400)
  })

  it('kárdex: dosis programadas, registro de enfermería, corrección y reglas', async () => {
    const nurse = await signIn('enfermero@clinica.example')
    const adm = await signIn('admisiones@clinica.example')
    type Enc = { id: string; scope: string; opened_at: string }
    const hosp = (await call<Enc[]>('GET', '/v1/encounters', adm)).data.filter((e) => e.scope === 'inpatient')
      .sort((a, b) => a.opened_at.localeCompare(b.opened_at))[0]!
    type Dose = { number: number; state: string; corrections: number }
    type Item = { prescription_id: string; line: number; dci: string; doses: Dose[] }
    const k = await call<Item[]>('GET', `/v1/encounters/${hosp.id}/kardex`, nurse)
    expect(k.status).toBe(200)
    const item = k.data[0]!
    expect(item.dci).toBe('Dipirona')
    expect(item.doses.map((d) => d.state)).toContain('given')
    expect(item.doses.map((d) => d.state)).toContain('overdue')
    const overdue = item.doses.find((d) => d.state === 'overdue')!
    const path = `/v1/prescriptions/${item.prescription_id}/items/${item.line}/administrations`
    expect((await call('POST', path, { ...nurse, body: { dose_number: overdue.number, status: 'given', dose_given: '1 g' } })).status).toBe(400)
    const doctor = await signIn('medica@clinica.example')
    expect((await call('POST', path, { ...doctor, body: { dose_number: overdue.number, status: 'given', given_at: new Date().toISOString(), dose_given: '1 g' } })).status).toBe(403)
    const rec = await call<{ id: string }>('POST', path, { ...nurse, body: { dose_number: overdue.number, status: 'given', given_at: new Date().toISOString(), dose_given: '1 g' } })
    expect(rec.status).toBe(201)
    expect((await call('POST', path, { ...nurse, body: { dose_number: overdue.number, status: 'not_given', reason: 'refused' } })).status).toBe(409)
    const fix = await call<{ supersedes: string }>('POST', path, { ...nurse, body: { dose_number: overdue.number, status: 'not_given', reason: 'refused',
      correction_reason: 'La paciente la rechazó; se había registrado por error' } })
    expect(fix.data.supersedes).toBe(rec.data.id)
    const again = (await call<Item[]>('GET', `/v1/encounters/${hosp.id}/kardex`, nurse)).data[0]!.doses.find((d) => d.number === overdue.number)!
    expect(again).toMatchObject({ state: 'not_given', corrections: 1 })
  })

  it('epicrisis: se escribe en la hospitalización, se firma completa y sin ella no hay egreso', async () => {
    const doctor = await signIn('medica@clinica.example')
    const adm = await signIn('admisiones@clinica.example')
    type Enc = { id: string; scope: string; opened_at: string; status: string }
    const hosp = (await call<Enc[]>('GET', '/v1/encounters', adm)).data.filter((e) => e.scope === 'inpatient')
      .sort((a, b) => a.opened_at.localeCompare(b.opened_at))[0]!
    expect((await call('POST', `/v1/encounters/${hosp.id}/close`, doctor)).status).toBe(409)
    const content = { reason: 'Cefalea', current_illness: 'Dos días', history: 'Migraña', review_of_systems: 'Negativa', vital_signs: 'Normales',
      physical_exam: 'Sin déficit', conduct: 'Analgesia', discharge_plan: 'Control en una semana' }
    const draft = await call<{ id: string }>('POST', `/v1/encounters/${hosp.id}/notes`, { ...doctor, body: { kind: 'epicrisis', content,
      diagnoses: [{ code: 'R51X', role: 'principal', type: 'confirmed_new' }] } })
    expect(draft.status).toBe(201)
    expect((await call('POST', `/v1/encounters/${hosp.id}/notes`, { ...doctor, body: { kind: 'epicrisis', content } })).status).toBe(409)
    const incomplete = await call<{ detail: string }>('POST', `/v1/notes/${draft.data.id}/sign`, doctor)
    expect(incomplete.status).toBe(409)
    expect(incomplete.data.detail).toContain('condición al egreso')
    expect((await call('PUT', `/v1/notes/${draft.data.id}`, { ...doctor, body: { content, diagnoses: [{ code: 'R51X', role: 'principal', type: 'confirmed_new' }],
      discharge: { condition: 'dead', incapacity_days: 3 } } })).status).toBe(400)
    expect((await call('PUT', `/v1/notes/${draft.data.id}`, { ...doctor, body: { content, diagnoses: [{ code: 'R51X', role: 'principal', type: 'confirmed_new' }],
      discharge: { condition: 'alive', incapacity_days: 4 } } })).status).toBe(200)
    expect((await call('POST', `/v1/notes/${draft.data.id}/sign`, doctor)).status).toBe(200)
    type Doc = { admission_diagnoses: { code: string }[]; note: { id: string; discharge: { incapacity_days: number } }; patient: { age_years: number } }
    const doc = await call<Doc>('GET', `/v1/encounters/${hosp.id}/epicrisis`, doctor)
    expect(doc.status).toBe(200)
    expect(doc.data.admission_diagnoses[0]?.code).toBe('R51X')
    expect(doc.data.note.discharge.incapacity_days).toBe(4)
    expect(doc.data.patient.age_years).toBeGreaterThan(0)
    expect((await call('POST', `/v1/encounters/${hosp.id}/close`, doctor)).status).toBe(200)
  })

  it('escalas de riesgo: el servidor calcula SOFA y APACHE II con las mismas tablas', async () => {
    const doctor = await signIn('medica@clinica.example')
    const adm = await signIn('admisiones@clinica.example')
    type Enc = { id: string; scope: string; opened_at: string }
    // Otras pruebas dan egreso a las hospitalizaciones; las escalas también van en urgencias.
    const hosp = (await call<Enc[]>('GET', '/v1/encounters', adm)).data.find((e) => e.scope === 'emergency')!
    const path = `/v1/encounters/${hosp.id}/assessments`
    const now = new Date().toISOString()
    const sofa = { pao2_mmhg: 80, fio2: 0.5, respiratory_support: true, platelets_k_ul: 90, bilirubin_mg_dl: 2.5, map_mmhg: 65,
      norepinephrine_ug_kg_min: 0.08, gcs: 13, creatinine_mg_dl: 1.6, urine_output_ml_day: 900 }
    const out = await call<{ total: number; components: Record<string, number> }>('POST', path, { ...doctor, body: { scale: 'sofa', measured_at: now, sofa } })
    expect(out.status).toBe(201)
    // Los mismos valores y el mismo total que la prueba del servidor.
    expect(out.data.components).toEqual({ respiration: 3, coagulation: 2, liver: 2, cardiovascular: 3, cns: 1, renal: 1 })
    expect(out.data.total).toBe(12)
    const apache2 = { temperature_c: 38.6, map_mmhg: 65, heart_rate: 115, respiratory_rate: 26, fio2: 0.4, pao2_mmhg: 65, arterial_ph: 7.3,
      sodium_mmol_l: 134, potassium_mmol_l: 3.3, creatinine_mg_dl: 1.7, acute_renal_failure: true, hematocrit_pct: 28, wbc_k_ul: 17, gcs: 13,
      chronic_health: 'nonoperative' }
    const ap = await call<{ components: Record<string, number>; total: number }>('POST', path, { ...doctor, body: { scale: 'apache2', measured_at: now, apache2 } })
    expect(ap.status).toBe(201)
    const { age = 0, chronic_health = 0, ...aps } = ap.data.components
    expect(Object.values(aps).reduce((a, b) => a + b, 0)).toBe(19)
    expect(chronic_health).toBe(5)
    expect(ap.data.total).toBe(19 + 5 + age)
    expect((await call('POST', path, { ...doctor, body: { scale: 'apache2', measured_at: now, apache2: { ...apache2, hco3_mmol_l: 20 } } })).status).toBe(400)
    const nurse = await signIn('enfermero@clinica.example')
    expect((await call('POST', path, { ...nurse, body: { scale: 'sofa', measured_at: now, sofa } })).status).toBe(403)
  })

  it('accidentes y eventos: reglas del FUR, a quién se reclama y qué falta para radicar', async () => {
    const adm = await signIn('admisiones@clinica.example')
    type Row = { encounter_id: string; payer: string; missing: number }
    const list = await call<Row[]>('GET', '/v1/accidents', adm)
    expect(list.status).toBe(200)
    expect(list.data.map((r) => r.payer).sort()).toEqual(['adres', 'soat'])
    const phantom = list.data.find((r) => r.payer === 'adres')!
    type Ev = { payer: string; missing: string[]; plate: string | null }
    const got = await call<Ev>('GET', `/v1/encounters/${phantom.encounter_id}/accident`, adm)
    expect(got.data.missing).toContain('el número de la factura, que llega con el módulo de facturación')
    expect(got.data.missing).not.toContain('la placa del vehículo')
    const story = 'Motociclista colisiona contra vehículo particular en la intersección y cae sobre la vía '.repeat(2)
    const body = { nature: '01', victim_condition: '01', occurred_on: '2026-12-01', zone: '02', municipality_code: '05001', address: 'CL 10 # 43-20',
      description: story, insured: false, insurance_status: '2', plate: 'abc-12d', vehicle_type: '10', osteosynthesis: false, care_type: '1' }
    const saved = await call<Ev>('PUT', `/v1/encounters/${phantom.encounter_id}/accident`, { ...adm, body })
    expect(saved.status).toBe(200)
    expect(saved.data.plate).toBe('ABC12D')
    expect(saved.data.missing).toContain('los datos del propietario')
    for (const bad of [{ description: 'Choque' }, { description: `${story}, y más` }, { insured: true }, { care_type: '6' }, { nature: '02' }]) {
      expect((await call('PUT', `/v1/encounters/${phantom.encounter_id}/accident`, { ...adm, body: { ...body, ...bad } })).status).toBe(400)
    }
    const doctor = await signIn('medica@clinica.example')
    expect((await call('GET', '/v1/accidents', doctor)).status).toBe(403)
  })

  it('cirugía: tablero, equipo, entrada a sala, descripción, anestesia e indicadores', async () => {
    const doctor = await signIn('medica@clinica.example')
    const adm = await signIn('admisiones@clinica.example')
    const today = new Date().toLocaleDateString('en-CA', { timeZone: 'America/Bogota' })
    type G = { id: string; status: string; team: { user_id: string; role: string }[]; encounter_id: string; room_id: string; scheduled_end: string }
    // Las cirugías de la semilla caen hoy o, cerca de la medianoche, el día anterior o el siguiente.
    const days = [-1, 0, 1].map((d) => new Date(Date.now() + d * 86400_000).toLocaleDateString('en-CA', { timeZone: 'America/Bogota' }))
    const boards = await Promise.all(days.map((d) => call<G[]>('GET', `/v1/surgeries?date=${d}`, doctor)))
    expect(boards.every((b) => b.status === 200)).toBe(true)
    const all = boards.flatMap((b) => b.data)
    const mine = all.find((g) => g.status === 'scheduled')!
    const running = all.find((g) => g.status === 'in_progress')!
    // La médica es anestesióloga en la que está en sala: registra la anestesia, no la descripción.
    const now = new Date().toISOString()
    const anes = { technique: 'regional', asa_class: 3, started_at: new Date(Date.now() - 30 * 60_000).toISOString(), ended_at: now,
      medications: 'Bupivacaína pesada 12 mg intratecal', condition: 'alive' }
    expect((await call('POST', `/v1/surgeries/${running.id}/anesthesia`, { ...doctor, body: anes })).status).toBe(201)
    expect((await call('POST', `/v1/surgeries/${running.id}/anesthesia`, { ...doctor, body: anes })).status).toBe(409)
    expect((await call('POST', `/v1/surgeries/${running.id}/complete`, { ...doctor, body: { ended_at: now } })).status).toBe(403)
    // En la suya es cirujana: entra a sala y la termina con la descripción.
    expect((await call('POST', `/v1/surgeries/${mine.id}/complete`, { ...doctor, body: {} })).status).toBe(409)
    expect((await call('POST', `/v1/surgeries/${mine.id}/start`, doctor)).status).toBe(200)
    const desc = { ended_at: new Date(Date.now() + 1000).toISOString(), description: 'Colecistectomía por laparoscopia con cuatro puertos sin incidentes',
      findings: 'Vesícula con múltiples cálculos', specimens: 1, specimens_note: 'Vesícula biliar', post_diagnosis: 'K802', condition: 'alive' }
    await new Promise((r) => setTimeout(r, 1100))
    expect((await call('POST', `/v1/surgeries/${mine.id}/complete`, { ...doctor, body: { ...desc, specimens: 0 } })).status).toBe(400)
    const done = await call<G>('POST', `/v1/surgeries/${mine.id}/complete`, { ...doctor, body: { ...desc, ended_at: new Date().toISOString() } })
    expect(done.status).toBe(200)
    expect(done.data.status).toBe('completed')
    type D = { description: { id: string; findings: string } | null; anesthesia: unknown }
    const detail = await call<D>('GET', `/v1/surgeries/${mine.id}`, doctor)
    expect(detail.data.description?.findings).toBe('Vesícula con múltiples cálculos')
    // La sala no se cruza y un médico sin cuidado no lee.
    const clash = await call('POST', '/v1/surgeries', { ...adm, body: { encounter_id: running.encounter_id, room_id: running.room_id, priority: 'urgent',
      scheduled_start: new Date(Date.now() + 10 * 60_000).toISOString(), duration_minutes: 30, pre_diagnosis: 'S720', procedures: ['793501'],
      team: [{ user_id: running.team.find((m) => m.role === 'surgeon')!.user_id, role: 'surgeon' }] } })
    expect(clash.status).toBe(409)
    const boss = await signIn('gerencia@clinica.example')
    const me = await call<{ sites: { id: string }[] }>('GET', '/v1/me', boss)
    const site = me.data.sites?.[0]?.id ?? boss.site
    const report = await call<{ rooms: { completed: number }[] }>('GET', `/v1/reports/surgery?site_id=${site}&from=${days[0]}&to=${today}`, boss)
    expect(report.status).toBe(200)
    expect(report.data.rooms.reduce((s, r) => s + r.completed, 0)).toBeGreaterThanOrEqual(1)
  })

  it('inventario: entradas, costo promedio, traslados, ajustes con motivo y kárdex', async () => {
    const pharma = await signIn('farmacia@clinica.example')
    const doctor = await signIn('medica@clinica.example')
    expect((await call('GET', '/v1/warehouses', doctor)).status).toBe(403)
    type W = { id: string; code: string }
    const ws = (await call<W[]>('GET', '/v1/warehouses', pharma)).data
    const cen = ws.find((w) => w.code === 'CEN')!, far = ws.find((w) => w.code === 'FAR')!
    const item = await call<{ id: string }>('POST', '/v1/items', { ...pharma, body: { code: 'CLX-1', name: 'Clorhexidina 2 % frasco', kind: 'supply', unit: 'frasco' } })
    expect(item.status).toBe(201)
    const next = new Date(Date.now() + 400 * 86400_000).toISOString().slice(0, 10)
    const later = new Date(Date.now() + 700 * 86400_000).toISOString().slice(0, 10)
    const rec = (lot: string, exp: string, q: number, cost: number) => call<{ total: number }>('POST', '/v1/inventory/receipts', { ...pharma,
      body: { warehouse_id: cen.id, document: 'FAC-9', lines: [{ item_id: item.data.id, lot_number: lot, expires_on: exp, quantity: q, unit_cost: cost }] } })
    expect((await rec('c-1', next, 100, 200)).data.total).toBe(20000)
    expect((await rec('C-2', later, 300, 100)).status).toBe(201)
    expect((await rec('C-1', later, 1, 1)).status).toBe(409)
    type S = { item: { id: string }; quantity: number; average_cost: number; lots: { lot_id: string; lot_number: string }[]; below_min: boolean }
    const stock = async (w: string) => (await call<S[]>('GET', `/v1/warehouses/${w}/stock`, pharma)).data.find((r) => r.item.id === item.data.id)!
    const s = await stock(cen.id)
    expect(s.quantity).toBe(400)
    expect(s.average_cost).toBe(125)
    expect(s.lots[0]!.lot_number).toBe('C-1')
    const lot = s.lots[0]!.lot_id
    expect((await call('POST', '/v1/inventory/transfers', { ...pharma, body: { from_warehouse_id: cen.id, to_warehouse_id: far.id, lines: [{ lot_id: lot, quantity: 101 }] } })).status).toBe(409)
    expect((await call('POST', '/v1/inventory/transfers', { ...pharma, body: { from_warehouse_id: cen.id, to_warehouse_id: far.id, lines: [{ lot_id: lot, quantity: 40 }] } })).status).toBe(201)
    expect((await stock(far.id)).average_cost).toBe(125)
    expect((await call('POST', '/v1/inventory/adjustments', { ...pharma, body: { warehouse_id: far.id, lot_id: lot, quantity: -2, reason: 'corto' } })).status).toBe(400)
    expect((await call('POST', '/v1/inventory/adjustments', { ...pharma, body: { warehouse_id: far.id, lot_id: lot, quantity: -2, reason: 'Frascos rotos en el conteo' } })).status).toBe(204)
    type M = { kind: string; balance_after: number; total_cost: number }
    const k = (await call<M[]>('GET', `/v1/warehouses/${far.id}/items/${item.data.id}/kardex`, pharma)).data
    expect(k[0]).toMatchObject({ kind: 'adjustment_out', balance_after: 38, total_cost: -250 })
    // La semilla deja un producto bajo el mínimo en farmacia.
    const all = (await call<S[]>('GET', `/v1/warehouses/${far.id}/stock`, pharma)).data
    expect(all.some((r) => r.below_min)).toBe(true)
  })

  it('farmacia: cola, lote que vence antes, pendiente a 48 horas, control especial y devoluciones', async () => {
    const pharma = await signIn('farmacia@clinica.example')
    const doctor = await signIn('medica@clinica.example')
    expect((await call('GET', '/v1/pharmacy/queue', doctor)).status).toBe(403)
    type Q = { prescription_id: string; patient_name: string; overdue: boolean; started: boolean; pending_units: number }
    const queue = (await call<Q[]>('GET', '/v1/pharmacy/queue', pharma)).data
    expect(queue[0]).toMatchObject({ overdue: true, started: true, pending_units: 7 })
    type W = { id: string; code: string }
    const far = (await call<W[]>('GET', '/v1/warehouses', pharma)).data.find((w) => w.code === 'FAR')!
    type L = { pending: number; dispensed: number; returned: number; due_at: string | null; available: number | null; controlled: boolean; dci: string }
    type D = { complete: boolean; lines: L[]; dispensations: { id: string; control_document: string | null; lines: { id: string; lot_number: string | null; quantity: number }[] }[] }
    const find = async (dci: string) => {
      for (const r of queue) {
        const d = (await call<D>('GET', `/v1/prescriptions/${r.prescription_id}/dispensing?warehouse_id=${far.id}`, pharma)).data
        if (d.lines[0]!.dci === dci) return { id: r.prescription_id, d }
      }
      throw new Error(dci)
    }
    const los = await find('Losartán potásico')
    expect(los.d.lines[0]).toMatchObject({ pending: 30, available: 40, controlled: false })
    const give = (id: string, quantity: number, extra: object = {}) => call<D>('POST', `/v1/prescriptions/${id}/dispensations`,
      { ...pharma, body: { warehouse_id: far.id, received_by: 'Rosa Elena', lines: [{ line: 1, quantity }], ...extra } })
    expect((await give(los.id, 31)).status).toBe(409)
    const partial = await give(los.id, 25)
    expect(partial.status).toBe(201)
    expect(partial.data.lines[0]).toMatchObject({ dispensed: 25, pending: 5 })
    expect(partial.data.lines[0]!.due_at).not.toBeNull()
    const rest = await give(los.id, 5)
    expect((await give(los.id, 1)).status).toBe(409)
    expect(rest.data.complete).toBe(true)
    const full = (await call<D>('GET', `/v1/prescriptions/${los.id}/dispensing`, pharma)).data
    expect(full.complete).toBe(true)

    // Devolución: vuelve al lote, no reabre el pendiente.
    const line = full.dispensations[0]!.lines[0]!
    expect((await call('POST', `/v1/dispensations/${full.dispensations[0]!.id}/returns`, { ...pharma, body: { reason: 'corto', lines: [{ line_id: line.id, quantity: 1 }] } })).status).toBe(400)
    const back = await call<D>('POST', `/v1/dispensations/${full.dispensations[0]!.id}/returns`,
      { ...pharma, body: { reason: 'Cambio de tratamiento en el control', lines: [{ line_id: line.id, quantity: 3 }] } })
    expect(back.status).toBe(201)
    expect(back.data.lines[0]).toMatchObject({ returned: 3, pending: 0 })

    // Control especial: recetario obligatorio.
    const clz = await find('Clonazepam')
    expect(clz.d.lines[0]!.controlled).toBe(true)
    expect((await give(clz.id, 10)).status).toBe(400)
    const ok = await give(clz.id, 10, { control_document: 'ro-778' })
    expect(ok.status).toBe(201)
    expect(ok.data.dispensations[0]!.control_document).toBe('RO-778')
    const today = new Date().toLocaleDateString('en-CA', { timeZone: 'America/Bogota' })
    type B = { kind: string; balance_after: number }
    const book = (await call<B[]>('GET', `/v1/warehouses/${far.id}/controlled?from=2020-01-01&to=${today}`, pharma)).data
    expect(book.map((m) => m.kind)).toEqual(['receipt', 'issue'])
    expect(book[1]!.balance_after).toBe(50)
  })

  it('cirugía: carro por procedimiento, hoja de gastos con descargue al kárdex, devolución y cargo a la cuenta', async () => {
    const nurse = await signIn('enfermero@clinica.example')
    const pharma = await signIn('farmacia@clinica.example')
    const billing = await signIn('facturacion@clinica.example')
    type G = { id: string; status: string; encounter_id: string; procedures: { code: string }[] }
    const days = [-1, 0, 1].map((d) => new Date(Date.now() + d * 86400_000).toLocaleDateString('en-CA', { timeZone: 'America/Bogota' }))
    const all: G[] = []
    for (const d of days) all.push(...(await call<G[]>('GET', `/v1/surgeries?date=${d}`, nurse)).data)
    const done = all.find((g) => g.status === 'completed')!
    type Sheet = { kit: { item_id: string; quantity: number; used: number; available: number | null }[]; lines: { id: string; quantity: number; code: string }[]; total: number; warehouses: { id: string }[] }
    const sheet = await call<Sheet>('GET', `/v1/surgeries/${done.id}/supplies`, nurse)
    expect(sheet.status).toBe(200)
    expect(sheet.data.kit).toHaveLength(3)
    expect(sheet.data.lines.filter((l) => l.quantity < 0)).toHaveLength(1)
    const cir = sheet.data.warehouses[0]!.id
    expect((await call('PUT', '/v1/surgery-kits/472101', { ...nurse, body: { name: 'Otro', items: [] } })).status).toBe(403)
    const gasa = sheet.data.kit.find((k) => k.used === 10)!.item_id
    expect((await call('POST', `/v1/surgeries/${done.id}/supplies`, { ...nurse, body: { warehouse_id: cir, lines: [{ item_id: gasa, quantity: 1 }] } })).status).toBe(409)
    const surgeon = await signIn('ortopedia@clinica.example')
    const live = all.find((g) => g.status === 'in_progress')!
    const more = await call<Sheet>('POST', `/v1/surgeries/${live.id}/supplies`, { ...surgeon, body: { warehouse_id: cir, lines: [{ item_id: gasa, quantity: 3 }] } })
    expect(more.status).toBe(201)
    expect(more.data.lines.reduce((a, l) => a + l.quantity, 0)).toBe(11)
    const charges = await call<{ code: string; quantity: number }[]>('GET', `/v1/encounters/${done.encounter_id}/surgery-charges`, billing)
    expect(charges.status).toBe(200)
    expect(charges.data.find((c) => c.code === 'GASA-10')!.quantity).toBe(10)
    expect((await call('GET', `/v1/encounters/${done.encounter_id}/surgery-charges`, nurse)).status).toBe(403)
    const kits = await call<{ cups_code: string }[]>('GET', '/v1/surgery-kits', pharma)
    expect(kits.data.map((k) => k.cups_code)).toContain('472101')
  })

  it('laboratorio: lista de trabajo, consentimiento, resultado con críticos, validación y lectura del médico', async () => {
    const lab = await signIn('laboratorio@clinica.example')
    const doctor = await signIn('medica@clinica.example')
    expect((await call('GET', '/v1/lab/worklist', doctor)).status).toBe(403)
    type W = { order_id: string; cups_code: string; priority: string; sample: { id: string; status: string } | null; patient_id: string }
    const list = (await call<W[]>('GET', '/v1/lab/worklist', lab)).data
    expect(list[0]).toMatchObject({ cups_code: '902210', priority: 'urgent', sample: null })
    const hiv = list.find((w) => w.cups_code === '906249')!
    expect((await call('POST', `/v1/orders/${hiv.order_id}/samples`, { ...lab, body: {} })).status).toBe(400)
    expect((await call('POST', `/v1/orders/${hiv.order_id}/samples`, { ...lab, body: { consent_by: 'Rosa Cárdenas' } })).status).toBe(201)

    type S = { id: string; status: string; accession: string; results: { version: number; critical: boolean; values: { flag: string | null }[] }[] }
    const s = await call<S>('POST', `/v1/orders/${list[0]!.order_id}/samples`, { ...lab, body: {} })
    expect(s.status).toBe(201)
    expect(s.data.accession).toMatch(/^L\d{6}-\d{4}$/)
    const vals = [['HGB', '6,8'], ['HCT', '40'], ['WBC', '15'], ['PLT', '300']].map(([parameter, value]) => ({ parameter, value }))
    const r = await call<S>('POST', `/v1/samples/${s.data.id}/results`, { ...lab, body: { values: vals } })
    expect(r.status).toBe(201)
    expect(r.data.results[0]!.critical).toBe(true)
    expect(r.data.results[0]!.values.map((v) => v.flag)).toContain('LL')
    expect((await call('POST', `/v1/samples/${s.data.id}/validate`, { ...lab, body: {} })).status).toBe(400)
    expect((await call('POST', `/v1/samples/${s.data.id}/validate`, { ...lab, body: { critical_notified_to: 'Dra. Restrepo' } })).status).toBe(200)

    type R = { cups_code: string; result: { values: { numeric_value: number | null }[] } }
    const results = await call<R[]>('GET', `/v1/patients/${list[0]!.patient_id}/lab-results`, doctor)
    expect(results.status).toBe(200)
    expect(results.data[0]!.result.values[0]!.numeric_value).toBe(6.8)
  })

  it('imágenes: el tecnólogo realiza con dosis, el médico informa y corrige con motivo', async () => {
    const tech = await signIn('imagenes@clinica.example')
    const doctor = await signIn('medica@clinica.example')
    expect((await call('GET', '/v1/imaging/worklist', doctor)).status).toBe(403)
    type W = { order_id: string; cups_code: string; priority: string; ionizing: boolean; study: { id: string } | null }
    const work = (await call<W[]>('GET', '/v1/imaging/worklist', tech)).data
    expect(work[0]).toMatchObject({ cups_code: '879111', priority: 'urgent', ionizing: true })
    expect((await call('POST', `/v1/orders/${work[0]!.order_id}/studies`, { ...tech, body: {} })).status).toBe(400)
    type S = { id: string; accession: string; reports: { version: number }[]; viewer_url: string | null }
    const st = await call<S>('POST', `/v1/orders/${work[0]!.order_id}/studies`, { ...tech, body: { study_uid: '1.2.3.4', dose_mgy: 52 } })
    expect(st.status).toBe(201)
    expect(st.data.viewer_url).toBeNull()
    const reading = (await call<W[]>('GET', '/v1/imaging/reading-list', doctor)).data
    expect(reading.some((w) => w.study?.id === st.data.id)).toBe(true)
    expect((await call('POST', `/v1/studies/${st.data.id}/reports`, { ...tech, body: { findings: 'Sin hallazgos relevantes', impression: 'Normal' } })).status).toBe(403)
    const body = { findings: 'Sin colecciones ni desviación de la línea media.', impression: 'Normal' }
    expect((await call<S>('POST', `/v1/studies/${st.data.id}/reports`, { ...doctor, body })).status).toBe(201)
    expect((await call('POST', `/v1/studies/${st.data.id}/reports`, { ...doctor, body })).status).toBe(400)
    const v2 = await call<S>('POST', `/v1/studies/${st.data.id}/reports`, { ...doctor, body: { ...body, reason: 'Se revisó la ventana ósea sin fracturas' } })
    expect(v2.data.reports[0]!.version).toBe(2)
  })

  it('fórmula: un medicamento no financiado con la UPC exige el número MIPRES', async () => {
    const doctor = await signIn('medica@clinica.example')
    type M = { code: string; upc_funded: boolean }
    const meds = (await call<M[]>('GET', '/v1/reference/medications?q=medicamento', doctor)).data
    expect(meds[0]).toMatchObject({ code: 'MUESTRA-008', upc_funded: false })
    type E = { id: string; status: string }
    const mine = (await call<E[]>('GET', '/v1/encounters/mine', doctor)).data.find((e) => e.status === 'open')!
    const item = { medication_code: 'MUESTRA-008', route: 'oral', dose: '1 tableta', frequency_hours: 24, duration_days: 30, total_units: 30 }
    const rx = (it: object) => call<{ items: { mipres_number: string | null }[] }>('POST', `/v1/encounters/${mine.id}/prescriptions`,
      { ...doctor, body: { diagnosis_code: 'I10X', valid_days: 30, items: [it] } })
    expect((await rx(item)).status).toBe(400)
    const ok = await rx({ ...item, mipres_number: '20261231123456789012', mipres_justification: 'Falla terapéutica documentada con las alternativas del plan' })
    expect(ok.status).toBe(201)
    expect(ok.data.items[0]!.mipres_number).toBe('20261231123456789012')
  })

  it('compras: aprobación por otra persona, recepción al inventario, factura que cuadra y pagos', async () => {
    const buyer = await signIn('compras@clinica.example')
    const pharma = await signIn('farmacia@clinica.example')
    expect((await call('GET', '/v1/suppliers', pharma)).status).toBe(403)
    expect((await call('POST', '/v1/suppliers', { ...buyer, body: { nit: '900123456', dv: 1, name: 'Otra' } })).status).toBe(400)
    type O = { id: string; status: string; total: number; lines: { line: number; quantity: number }[]; receipts: { id: string; invoice_id: string | null; subtotal: number; tax: number }[]; supplier: { id: string } }
    const list = (await call<O[]>('GET', '/v1/purchase-orders', buyer)).data
    const draft = list.find((o) => o.status === 'draft')!
    const approved = await call<O>('POST', `/v1/purchase-orders/${draft.id}/approve`, buyer)
    expect(approved.status).toBe(200)
    type W = { id: string; code: string }
    const cen = (await call<W[]>('GET', '/v1/warehouses', buyer)).data.find((w) => w.code === 'CEN')!
    const year = new Date(Date.now() + 400 * 86400_000).toISOString().slice(0, 10)
    const rec = await call<O>('POST', `/v1/purchase-orders/${draft.id}/receipts`, { ...buyer, body: { warehouse_id: cen.id, document: 'REM-1',
      lines: approved.data.lines.map((l) => ({ line: l.line, quantity: l.quantity, lot_number: `P${l.line}`, expires_on: year })) } })
    expect(rec.status).toBe(201)
    expect(rec.data.status).toBe('received')
    const r = rec.data.receipts[0]!
    const today = new Date().toLocaleDateString('en-CA', { timeZone: 'America/Bogota' })
    const inv = { supplier_id: rec.data.supplier.id, receipt_ids: [r.id], number: 'FE-9', issued_on: today, total: 1 }
    expect((await call('POST', '/v1/supplier-invoices', { ...buyer, body: inv })).status).toBe(409)
    type I = { id: string; balance: number }
    const ok = await call<I>('POST', '/v1/supplier-invoices', { ...buyer, body: { ...inv, total: r.subtotal + r.tax } })
    expect(ok.status).toBe(201)
    const paid = await call<I>('POST', `/v1/supplier-invoices/${ok.data.id}/payments`, { ...buyer, body: { amount: ok.data.balance, paid_on: today, reference: 'TRF-1' } })
    expect(paid.data.balance).toBe(0)
    type A = { total: number; days_1_30: number }
    const aging = (await call<A[]>('GET', '/v1/payables', buyer)).data
    expect(aging[0]!.days_1_30).toBeCloseTo(77660, 2)
  })

  it('trazabilidad: rastreo del lote, pacientes solo para farmacia con motivo y consolidado SISMED', async () => {
    const buyer = await signIn('compras@clinica.example')
    const pharma = await signIn('farmacia@clinica.example')
    type It = { id: string; code: string }
    const amox = (await call<It[]>('GET', '/v1/items', buyer)).data.find((i) => i.code === 'AMOX-500')!
    type Tr = { lot: { cum: string; on_hand: number }; patients: number; dispensed: number; movements: unknown[] }
    const tr = await call<Tr>('GET', `/v1/lot-trace?item_id=${amox.id}&lot_number=x5521`, buyer)
    expect(tr.status).toBe(200)
    expect(tr.data.lot.cum).toBe('19900005-01')
    expect(tr.data.patients).toBe(1)
    expect(tr.data.dispensed).toBe(14)
    expect((await call('GET', `/v1/lot-trace?item_id=${amox.id}&lot_number=NOPE`, buyer)).status).toBe(404)
    const body = { item_id: amox.id, lot_number: 'X5521', reason: 'Alerta sanitaria del INVIMA por el lote X5521' }
    expect((await call('POST', '/v1/lot-trace/recipients', { ...buyer, body })).status).toBe(403)
    expect((await call('POST', '/v1/lot-trace/recipients', { ...pharma, body: { ...body, reason: 'corto' } })).status).toBe(400)
    type R = { patient: { full_name: string }; source: string; quantity: number }
    const list = await call<R[]>('POST', '/v1/lot-trace/recipients', { ...pharma, body })
    expect(list.status).toBe(200)
    expect(list.data).toHaveLength(1)
    expect(list.data[0]!.source).toBe('dispensation')
    const now = new Date(new Date().toLocaleString('en-US', { timeZone: 'America/Bogota' }))
    type S = { rows: { cum: string; purchased_units: number }[]; due_on: string }
    const rep = await call<S>('GET', `/v1/reports/sismed?year=${now.getFullYear()}&quarter=${Math.floor(now.getMonth() / 3) + 1}`, buyer)
    expect(rep.status).toBe(200)
    expect(rep.data.rows.some((r) => r.cum === '19900001-01')).toBe(true)
    expect((await call('GET', `/v1/reports/sismed?year=${now.getFullYear() + 1}&quarter=1`, buyer)).status).toBe(400)
  })

  it('laboratorio: antibiograma del cultivo, patología y resultados del LIS por HL7', async () => {
    const lab = await signIn('laboratorio@clinica.example')
    type W = { order_id: string; cups_code: string; sample: { id: string; accession: string } | null }
    const list = (await call<W[]>('GET', '/v1/lab/worklist?all=true', lab)).data
    type S = { id: string; accession: string; status: string; results: { version: number; isolates: { organism: string; susceptibilities: { name: string; interpretation: string }[] }[]; narrative: { diagnosis: string } | null; correction_reason: string | null }[] }
    const culture = (await call<S>('GET', `/v1/samples/${list.find((w) => w.cups_code === '901235')!.sample!.id}`, lab)).data
    expect(culture.results[0]!.isolates[0]!.organism).toBe('Escherichia coli')
    expect(culture.results[0]!.isolates[0]!.susceptibilities.find((x) => x.name === 'Ciprofloxacina')!.interpretation).toBe('R')

    const biopsy = list.find((w) => w.cups_code === '898101')!
    const bs = await call<S>('POST', `/v1/orders/${biopsy.order_id}/samples`, { ...lab, body: {} })
    expect(bs.status).toBe(201)
    expect((await call('POST', `/v1/samples/${bs.data.id}/results`, { ...lab, body: { values: [] } })).status).toBe(400)
    const rep = await call<S>('POST', `/v1/samples/${bs.data.id}/results`, { ...lab, body: { values: [],
      narrative: { macroscopic: 'Fragmento de 0,5 cm', microscopic: 'Mucosa gástrica con inflamación crónica', diagnosis: 'Gastritis crónica leve' } } })
    expect(rep.data.results[0]!.narrative!.diagnosis).toBe('Gastritis crónica leve')

    const doctor = await signIn('medica@clinica.example')
    const [enc] = (await call<{ id: string }[]>('GET', '/v1/encounters/mine', doctor)).data
    const hemo = await call<{ id: string }>('POST', `/v1/encounters/${enc!.id}/orders`, { ...doctor, body: { cups_code: '902210', quantity: 1, priority: 'routine',
      diagnosis_code: 'R51X', indication: 'Control del hemograma' } })
    expect(hemo.status).toBe(201)
    const hs = await call<S>('POST', `/v1/orders/${hemo.data.id}/samples`, { ...lab, body: {} })
    expect(hs.status).toBe(201)
    const orm = await demoFetch(new Request(base + '/v1/samples/' + hs.data.id + '/hl7', { headers: { Authorization: `Bearer ${lab.token!}`, 'X-Site-ID': lab.site! } }))
    expect(orm.status, await orm.clone().text()).toBe(200)
    expect(await orm.text()).toContain(`ORC|NW|${hemo.data.id}|${hs.data.accession}`)
    const oru = (st: string, hgb: string) => `MSH|^~\\&|LIS||GALENO||20261231||ORU^R01|M${st}|P|2.5.1\rOBR|1||${hs.data.accession}|902210\r` +
      `OBX|1|NM|HGB||${hgb}||||||${st}\rOBX|2|NM|HCT||40||||||${st}\rOBX|3|NM|WBC||7||||||${st}\rOBX|4|NM|PLT||250||||||${st}\r`
    type H = { ack: string; sample: S }
    const first = await call<H>('POST', '/v1/lab/hl7', { ...lab, body: { message: oru('F', '12') } })
    expect(first.status).toBe(201)
    expect(first.data.ack).toContain('MSA|AA|MF')
    expect((await call('POST', '/v1/lab/hl7', { ...lab, body: { message: oru('F', '13') } })).status).toBe(409)
    const fix = await call<H>('POST', '/v1/lab/hl7', { ...lab, body: { message: oru('C', '13') } })
    expect(fix.data.sample.results[0]!.version).toBe(2)
  })

  it('contratos: precio por manual con ajuste, precio propio, servicios y capitación', async () => {
    const billing = await signIn('facturacion@clinica.example')
    const doctor = await signIn('medica@clinica.example')
    expect((await call('GET', '/v1/contracts', doctor)).status).toBe(403)
    type C = { id: string; number: string; modality: string; expiring: boolean; payer_id: string }
    const list = (await call<C[]>('GET', '/v1/contracts', billing)).data
    const andina = list.find((c) => c.number === 'AND-2026-114')!
    expect(andina.expiring).toBe(true)
    type Q = { source: string; price: number | null }
    const own = await call<Q>('GET', `/v1/contracts/${andina.id}/price?cups=890201`, billing)
    expect(own.data).toMatchObject({ source: 'own', price: 45000 })
    const manual = await call<Q>('GET', `/v1/contracts/${andina.id}/price?cups=902210`, billing)
    expect(manual.data).toMatchObject({ source: 'manual', price: 19320 })
    expect((await call('GET', `/v1/contracts/${andina.id}/price?cups=906249`, billing)).status).toBe(409)
    const cap = list.find((c) => c.modality === 'capitation')!
    expect((await call<Q>('GET', `/v1/contracts/${cap.id}/price?cups=890201`, billing)).data.source).toBe('included')
    expect((await call('PUT', `/v1/contracts/${cap.id}/services`, { ...billing, body: { services: [{ cups_code: '890201', price: 100 }] } })).status).toBe(400)
    const from = new Date().toLocaleDateString('en-CA', { timeZone: 'America/Bogota' })
    const bad = await call('POST', '/v1/contracts', { ...billing, body: { payer_id: andina.payer_id, number: 'X-1', modality: 'event', adjustment_pct: 5, valid_from: from, valid_to: from } })
    expect(bad.status).toBe(400)
    const ok = await call<C>('POST', '/v1/contracts', { ...billing, body: { payer_id: andina.payer_id, number: 'x-1', modality: 'package', manual: 'ISS-MUESTRA', valid_from: from, valid_to: from } })
    expect(ok.status).toBe(201)
    expect(ok.data.number).toBe('X-1')
    const end = await call<{ status: string }>('POST', `/v1/contracts/${ok.data.id}/terminate`, { ...billing, body: { reason: 'Registrado por error en la demo' } })
    expect(end.data.status).toBe('terminated')
  })

  it('cuentas: cargos con el precio del contrato, anulación y factura con cuota moderadora y copago', async () => {
    const billing = await signIn('facturacion@clinica.example')
    type A = { id: string; admission_number: string; status: string; pending: number; charges: { id: string; total: number; invoice_id: string | null }[]; invoices: { number: string; patient_share: number; payer_total: number }[] }
    const [rosa] = (await call<A[]>('GET', '/v1/accounts', billing)).data
    expect(rosa!.pending).toBe(53740)
    expect((await call('POST', '/v1/accounts', { ...billing, body: { admission_number: rosa!.admission_number, income_band: 2 } })).status).toBe(409)
    const add = await call<A>('POST', `/v1/accounts/${rosa!.id}/charges`, { ...billing, body: { cups_code: '902210', quantity: 1 } })
    expect(add.status).toBe(201)
    expect(add.data.pending).toBe(53740 + 19320)
    expect((await call('POST', `/v1/accounts/${rosa!.id}/charges`, { ...billing, body: { cups_code: '906249', quantity: 1 } })).status).toBe(409)
    const last = add.data.charges.at(-1)!
    expect((await call<A>('POST', `/v1/charges/${last.id}/void`, { ...billing, body: { reason: 'Cargado por error en la demo' } })).data.pending).toBe(53740)
    const inv = await call<A>('POST', `/v1/accounts/${rosa!.id}/invoices`, { ...billing, body: { kind: 'partial', cost_sharing: 'moderating_fee' } })
    expect(inv.status).toBe(201)
    expect(inv.data.invoices[0]).toMatchObject({ patient_share: 20100, payer_total: 33640 })
    expect((await call('POST', `/v1/accounts/${rosa!.id}/invoices`, { ...billing, body: { kind: 'partial', cost_sharing: 'copay' } })).status).toBe(409)
    const fin = await call<A>('POST', `/v1/accounts/${rosa!.id}/invoices`, { ...billing, body: { kind: 'final', cost_sharing: 'none', exemption: 'Cierre de la cuenta sin cargos nuevos' } })
    expect(fin.data.status).toBe('closed')
  })

  it('cartera: edades por pagador, radicación y pagos sin pasar del saldo', async () => {
    const cartera = await signIn('cartera@clinica.example')
    const billing = await signIn('facturacion@clinica.example')
    expect((await call('GET', '/v1/receivables', billing)).status).toBe(403)
    type R = { invoice_id: string; balance: number; filed_on: string | null; payer_name: string }
    const list = (await call<R[]>('GET', '/v1/receivables', cartera)).data
    const filed = list.find((r) => r.filed_on)!
    expect(filed.balance).toBe(304320 - 34997 - 150000)
    expect((await call('POST', `/v1/receivables/${filed.invoice_id}/collections`, { ...cartera, body: { amount: filed.balance + 1, paid_on: new Date().toLocaleDateString('en-CA', { timeZone: 'America/Bogota' }), reference: 'TRF-X' } })).status).toBe(409)
    type A = { payer_name: string; total: number }
    const aging = (await call<A[]>('GET', '/v1/receivables/aging', cartera)).data
    expect(aging.find((a) => a.payer_name === filed.payer_name)!.total).toBeGreaterThanOrEqual(filed.balance)
    expect((await call('POST', `/v1/receivables/${filed.invoice_id}/filing`, { ...cartera, body: { filing_number: 'RAD-2', filed_on: '2026-12-31' } })).status).toBe(409)
  })
})
