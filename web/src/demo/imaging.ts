// Imágenes diagnósticas en la demo, con las reglas del servidor
// (internal/modules/imaging). La demo no tiene PACS: los estudios no traen
// enlace al visor.
import type { DemoOrder } from './orders'

export const IMAGING_KINDS = [
  { cups_code: '871121', description: 'Radiografía de tórax (PA o AP y lateral, decúbito lateral, oblicuas o lateral)', modality: 'CR', body_part: 'Tórax', ionizing: true },
  { cups_code: '879111', description: 'Tomografía computada de cráneo simple', modality: 'CT', body_part: 'Cráneo', ionizing: true },
  { cups_code: '881302', description: 'Ecografía de abdomen total', modality: 'US', body_part: 'Abdomen', ionizing: false },
] as const

export interface DemoStudy {
  id: string; order_id: string; patient_id: string; encounter_id: string; site_id: string; cups_code: string; accession: string
  study_uid: string | null; technique: string | null; dose_mgy: number | null; performed_by: string; performed_at: string
}
export interface DemoImagingReport {
  id: string; study_id: string; version: number; author_id: string; findings: string; impression: string; reason: string | null; signed_at: string
}
export interface ImagingStore {
  orders: DemoOrder[]; studies: DemoStudy[]; imagingReports: DemoImagingReport[]; encounters: { id: string; site_id: string }[]; id: () => string
}

export interface ImagingCtx {
  db: ImagingStore; site: string; me: string
  is: (method: string, pattern: string) => boolean
  at: (i: number) => string
  body: <T>() => Promise<T>
  need: (permission: string) => void
  can: (permission: string) => boolean
  care: (patientId: string) => 'care_team' | 'emergency_access' | null
  record: (action: string, type: string, id: string | null, patient: string | null) => void
  name: (userId: string) => string
  patient: (id: string) => { full_name: string; document_type: string; document_number: string }
  error: (status: number, title: string, detail?: string) => Error
}

const len = (v: string, lo: number, hi: number) => [...v].length >= lo && [...v].length <= hi

export async function imaging(c: ImagingCtx): Promise<{ status: number; body?: unknown } | null> {
  const { db, is, at } = c
  const bad = (title: string, detail = '') => c.error(400, title, detail)
  const conflict = (title: string, detail = '') => c.error(409, title, detail)
  const notFound = () => c.error(404, 'No encontrado')
  const kind = (code: string) => IMAGING_KINDS.find((k) => k.cups_code === code)
  const siteOf = (o: DemoOrder) => db.encounters.find((e) => e.id === o.encounter_id)?.site_id
  const studyOut = (s: DemoStudy) => {
    const o = db.orders.find((x) => x.id === s.order_id)!
    const pt = c.patient(s.patient_id)
    return { ...kind(s.cups_code)!, id: s.id, order_id: s.order_id, encounter_id: s.encounter_id, patient_id: s.patient_id, patient_name: pt.full_name,
      patient_document: `${pt.document_type} ${pt.document_number}`, accession: s.accession, study_uid: s.study_uid, technique: s.technique,
      dose_mgy: s.dose_mgy, performed_by: c.name(s.performed_by), performed_at: s.performed_at, indication: o.indication, ordered_by: c.name(o.author_id),
      viewer_url: null,
      reports: db.imagingReports.filter((r) => r.study_id === s.id).sort((a, b) => b.version - a.version).map((r) => ({
        id: r.id, version: r.version, author_name: c.name(r.author_id), findings: r.findings, impression: r.impression, reason: r.reason, signed_at: r.signed_at })) }
  }
  const list = (action: string) => {
    const since = new Date(Date.now() - 14 * 86400_000).toISOString()
    c.record(action, 'site', c.site, null)
    return db.orders.filter((o) => siteOf(o) === c.site && !o.cancellation && o.created_at >= since && kind(o.cups_code)).map((o) => {
      const s = db.studies.find((x) => x.order_id === o.id)
      const pt = c.patient(o.patient_id)
      return { ...kind(o.cups_code)!, order_id: o.id, patient_name: pt.full_name, patient_document: `${pt.document_type} ${pt.document_number}`,
        priority: o.priority, ordered_by: c.name(o.author_id), ordered_at: o.created_at, indication: o.indication,
        study: s ? { id: s.id, accession: s.accession, performed_at: s.performed_at, reported: db.imagingReports.some((r) => r.study_id === s.id) } : null }
    }).sort((a, b) => (a.priority === 'urgent' ? 0 : 1) - (b.priority === 'urgent' ? 0 : 1) || a.ordered_at.localeCompare(b.ordered_at))
  }
  const readable = (s: DemoStudy | null, patientId: string, type: string, id: string) => {
    let action = ''
    if (c.can('imaging.perform')) action = 'imaging.read'
    else if (s && c.can('clinical.write')) {
      const reports = db.imagingReports.filter((r) => r.study_id === s.id)
      if (!reports.length || reports.some((r) => r.author_id === c.me)) action = 'imaging.read_for_report'
    }
    if (!action) {
      const care = c.care(patientId)
      action = care === 'care_team' ? 'imaging.read' : care === 'emergency_access' ? 'imaging.read_emergency' : ''
    }
    c.record(action || 'imaging.read_denied', type, id, patientId)
    if (!action) throw c.error(403, 'Sin relación de cuidado con este paciente', 'Debes estar en el equipo de una de sus atenciones en esta sede, o abrir un acceso de emergencia justificado')
  }

  if (is('GET', '/v1/imaging/catalog')) {
    c.need('patients.read')
    return { status: 200, body: IMAGING_KINDS }
  }
  if (is('GET', '/v1/imaging/worklist')) {
    c.need('imaging.perform')
    return { status: 200, body: list('imaging.worklist').filter((w) => !w.study) }
  }
  if (is('GET', '/v1/imaging/reading-list')) {
    c.need('clinical.write')
    return { status: 200, body: list('imaging.reading_list').filter((w) => w.study && !w.study.reported) }
  }
  if (is('POST', '/v1/orders/:id/studies')) {
    c.need('imaging.perform')
    const i = await c.body<{ study_uid?: string | null; technique?: string | null; dose_mgy?: number | null }>()
    const uid = (i.study_uid ?? '').trim() || null
    if (uid && (uid.length > 64 || !/^[0-9]+(\.[0-9]+)*$/.test(uid))) throw bad('StudyInstanceUID inválido', 'Dígitos separados por puntos, hasta 64 caracteres')
    const technique = (i.technique ?? '').trim() || null
    if (technique && !len(technique, 3, 500)) throw bad('Técnica inválida', 'De 3 a 500 caracteres')
    let dose = i.dose_mgy ?? null
    if (dose !== null && !(dose >= 0 && dose <= 100000)) throw bad('Dosis inválida')
    const o = db.orders.find((x) => x.id === at(2) && siteOf(x) === c.site)
    if (!o) throw notFound()
    if (o.cancellation) throw conflict('La orden está anulada', o.cancellation.reason)
    const k = kind(o.cups_code)
    if (!k) throw bad('No es un estudio de imágenes', o.cups_code)
    if (k.ionizing && dose === null) throw bad('Registra la dosis', 'Los estudios con radiación ionizante llevan la dosis en mGy')
    if (!k.ionizing) dose = null
    if (db.studies.some((x) => x.order_id === o.id)) throw conflict('La orden ya tiene su estudio')
    if (uid && db.studies.some((x) => x.study_uid === uid)) throw conflict('Ese StudyInstanceUID ya es de otro estudio')
    const now = new Date()
    const day = now.toLocaleDateString('en-CA', { timeZone: 'America/Bogota' }).slice(2).replaceAll('-', '')
    const n = db.studies.filter((x) => x.accession.startsWith(`I${day}-`)).length + 1
    const s: DemoStudy = { id: db.id(), order_id: o.id, patient_id: o.patient_id, encounter_id: o.encounter_id, site_id: c.site, cups_code: k.cups_code,
      accession: `I${day}-${String(n).padStart(4, '0')}`, study_uid: uid, technique, dose_mgy: dose, performed_by: c.me, performed_at: now.toISOString() }
    db.studies.push(s)
    c.record('imaging.perform', 'imaging_study', s.id, s.patient_id)
    return { status: 201, body: studyOut(s) }
  }
  if (is('GET', '/v1/studies/:id')) {
    c.need('patients.read')
    const s = db.studies.find((x) => x.id === at(2) && x.site_id === c.site)
    if (!s) throw notFound()
    readable(s, s.patient_id, 'imaging_study', s.id)
    return { status: 200, body: studyOut(s) }
  }
  if (is('POST', '/v1/studies/:id/reports')) {
    c.need('clinical.write')
    const i = await c.body<{ findings: string; impression: string; reason?: string | null }>()
    const findings = (i.findings ?? '').trim(), impression = (i.impression ?? '').trim()
    let reason = (i.reason ?? '').trim() || null
    if (!len(findings, 10, 8000)) throw bad('Escribe los hallazgos', 'De 10 a 8000 caracteres')
    if (!len(impression, 3, 2000)) throw bad('Escribe la impresión diagnóstica', 'De 3 a 2000 caracteres')
    const s = db.studies.find((x) => x.id === at(2) && x.site_id === c.site)
    if (!s) throw notFound()
    const n = db.imagingReports.filter((r) => r.study_id === s.id).length
    if (n > 0 && (!reason || !len(reason, 10, 500))) throw bad('Escribe por qué cambia el informe', 'Ya hay un informe firmado: la versión nueva explica qué amplía o corrige')
    if (n === 0) reason = null
    db.imagingReports.push({ id: db.id(), study_id: s.id, version: n + 1, author_id: c.me, findings, impression, reason, signed_at: new Date().toISOString() })
    c.record('imaging.report', 'imaging_study', s.id, s.patient_id)
    return { status: 201, body: studyOut(s) }
  }
  if (is('GET', '/v1/patients/:id/imaging')) {
    c.need('clinical.read')
    readable(null, at(2), 'patient', at(2))
    return { status: 200, body: db.studies.filter((s) => s.patient_id === at(2) && s.site_id === c.site)
      .sort((a, b) => b.performed_at.localeCompare(a.performed_at)).map(studyOut) }
  }
  return null
}
