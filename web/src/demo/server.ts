// API de demostración en el navegador para la demo pública de Galeno. Responde
// las rutas de openapi.yaml con pacientes y personal ficticios en memoria y
// aplica las mismas reglas de acceso que el servidor: permisos por rol y sede
// (internal/modules/access/roles.go), relación de cuidado
// (encounters.HasCare), notas firmadas inmutables y bitácora de cada lectura.
// Nada sale del navegador.
import { scheduling, type Appointment, type Block, type ClinicService, type Room, type Unmet } from './scheduling'
import { emergency, type DemoTargets, type DemoTriage } from './emergency'
import { kardex, type DemoAdministration } from './kardex'
import { EPICRISIS_SECTIONS, ageAt, checkDischarge, closeBlocked, epicrisisMissing } from './epicrisis'
import { apache, sofa, validateApache, validateSofa, type ApacheIn, type SofaIn } from './scores'
import { FUR_CODES, FUR_VERSION, missingOf, payerOf, validateAccident, type AccidentInput } from './accidents'
import { imaging, type DemoImagingReport, type DemoStudy } from './imaging'
import { lab, type DemoResult, type DemoSample } from './lab'
import { supplies, type DemoKit, type DemoSupply } from './supplies'
import { traceability } from './traceability'
import { contracts, type DemoContract } from './contracts'
import { billing, type DemoAccount, type DemoCharge, type DemoCollection, type DemoFiling, type DemoInvoice } from './billing'
import { purchasing, type DemoPO, type DemoPOReceipt, type DemoSupplier, type DemoSupplierInvoice } from './purchasing'
import { pharmacy, type DemoDispensation, type DemoDispLine, type DemoReturn } from './pharmacy'
import { inventory, StockError, type DemoItem, type DemoLot, type DemoMovement, type DemoWarehouse } from './inventory'
import { surgery, type DemoAnesthesia, type DemoDescription, type DemoRoom, type DemoSurgery } from './surgery'
import { discharge, inpatient, type DemoBed, type DemoStay, type DemoWard } from './inpatient'
import { CUPS, MEDICATIONS, orders, type DemoOrder, type DemoPrescription } from './orders'
import { seed } from './seed'
import { fillTemplate, TEMPLATES } from './templates'

export type Role =
  | 'doctor' | 'nurse' | 'nursing_assistant' | 'lab_scientist' | 'pharmacist' | 'pharmacy_technician' | 'imaging_technologist' | 'admissions' | 'billing'
  | 'claims_auditor' | 'receivables' | 'accounting' | 'purchasing' | 'human_resources' | 'legal' | 'management'
  | 'internal_audit' | 'system_admin'

const AT_SITE = new Set([
  'clinical.read', 'clinical.write', 'clinical.order', 'clinical.prescribe', 'nursing.write', 'emergency.triage', 'lab.results',
  'pharmacy.dispense', 'pharmacy.controlled', 'patients.read', 'patients.register', 'admissions.manage', 'billing.manage',
  'purchasing.manage',
])

export const GRANTS: Record<Role, string[]> = {
  doctor: ['patients.read', 'clinical.read', 'clinical.write', 'clinical.order', 'clinical.prescribe', 'emergency.triage'],
  nurse: ['patients.read', 'clinical.read', 'nursing.write', 'emergency.triage'],
  nursing_assistant: ['patients.read', 'nursing.write'],
  lab_scientist: ['patients.read', 'lab.results'],
  pharmacist: ['patients.read', 'pharmacy.dispense', 'pharmacy.controlled', 'inventory.manage'],
  pharmacy_technician: ['patients.read', 'pharmacy.dispense'],
  imaging_technologist: ['patients.read', 'imaging.perform'],
  admissions: ['patients.read', 'patients.register', 'admissions.manage'],
  billing: ['patients.read', 'billing.manage'],
  claims_auditor: ['claims.review'],
  receivables: ['receivables.manage', 'claims.review'],
  accounting: ['accounting.manage'],
  purchasing: ['purchasing.manage', 'inventory.manage'],
  human_resources: ['staff.manage'],
  legal: ['legal.manage'],
  management: ['reports.aggregate'],
  internal_audit: ['audit.read'],
  system_admin: ['users.manage', 'sites.manage'],
}

export interface User {
  id: string
  email: string
  full_name: string
  active: boolean
}
export interface Site {
  id: string
  code: string
  name: string
  municipality_code: string
  active: boolean
}
export interface Assignment {
  id: string
  user_id: string
  site_id: string
  role: Role
  starts_at: string
  ends_at: string | null
}
export interface Patient {
  id: string
  document_type: string
  document_number: string
  first_name: string
  middle_name: string | null
  first_surname: string
  second_surname: string | null
  birth_date: string
  sex: 'M' | 'F' | 'I'
  country_code: string
  municipality_code: string | null
  address: string | null
  phone: string | null
  email: string | null
  updated_at: string
}
export interface Member {
  user_id: string
  role: 'attending' | 'consultant' | 'nursing' | 'support' | 'triage'
}
export interface Encounter {
  id: string
  admission_number: string
  patient_id: string
  site_id: string
  scope: 'outpatient' | 'emergency' | 'inpatient'
  service: string
  status: 'open' | 'closed' | 'cancelled'
  opened_at: string
  closed_at: string | null
  /** Inicio de la consulta médica tras el triage (urgencias). */
  attended_at: string | null
  team: Member[]
}
export interface Diagnosis {
  code: string
  description?: string
  role: 'principal' | 'related'
  type: 'presumptive' | 'confirmed_new' | 'confirmed_repeat'
}
export interface Note {
  id: string
  encounter_id: string
  patient_id: string
  author_id: string
  kind: 'consultation' | 'evolution' | 'nursing' | 'epicrisis'
  content: Record<string, string>
  diagnoses: Diagnosis[]
  status: 'draft' | 'signed'
  created_at: string
  signed_at: string | null
  supersedes: string | null
  amend_reason: string | null
  template?: { code: string; version: number } | null
  fields?: Record<string, string> | null
  discharge?: { condition: 'alive' | 'dead'; incapacity_days: number | null } | null
}
export type DemoAccident = AccidentInput & {
  encounter_id: string; patient_id: string; code_version: string; created_at: string; updated_at: string; updated_by: string
}
export interface DemoAssessment {
  id: string
  encounter_id: string
  scale: 'sofa' | 'apache2'
  version: string
  measured_at: string
  inputs: Record<string, unknown>
  components: Record<string, number>
  total: number
  recorded_by: string
  recorded_at: string
  supersedes: string | null
  correction_reason: string | null
}
export interface Emergency {
  id: string
  user_id: string
  patient_id: string
  site_id: string
  reason: string
  granted_at: string
  expires_at: string
  reviewed_at: string | null
  justified: boolean | null
  review_note: string | null
}
export interface Consent {
  id: string
  patient_id: string
  purpose: 'care' | 'interoperability' | 'contact' | 'research' | 'photo'
  granted: boolean
  recorded_at: string
}
interface AuditEntry {
  seq: number
  at: string
  actor_id: string | null
  action: string
  resource_type: string
  resource_id: string | null
  patient_id: string | null
  site_id: string | null
  reason: string | null
  request_id: string | null
}

export interface Payer {
  id: string
  code: string
  name: string
  kind: 'eps' | 'adapted' | 'arl' | 'soat' | 'voluntary' | 'territorial' | 'other'
  active: boolean
}

export interface Affiliation {
  id: string
  patient_id: string
  payer_id: string | null
  user_type: string
  valid_from: string
  valid_to: string | null
}

// Tabla RIPSTipoUsuarioVersion2, la misma de la migración 0009. El tercer
// valor dice si el tipo de usuario lleva pagador.
export const USER_TYPES: [string, string, boolean][] = [
  ['01', 'Contributivo cotizante', true], ['02', 'Contributivo beneficiario', true], ['03', 'Contributivo adicional', true],
  ['04', 'Subsidiado', true], ['05', 'No afiliado', false], ['06', 'Especial o excepción cotizante', true],
  ['07', 'Especial o excepción beneficiario', true], ['08', 'Personas privadas de la libertad a cargo del Fondo Nacional de Salud', true],
  ['09', 'Tomador / amparado ARL', true], ['10', 'Tomador / amparado SOAT', true],
  ['11', 'Tomador / amparado planes voluntarios de salud', true], ['12', 'Particular', false],
  ['13', 'Especial o excepción no cotizante Ley 352 de 1997', true],
]

export const DOCUMENT_TYPES = [
  ['CC', 'Cédula de ciudadanía', true], ['TI', 'Tarjeta de identidad', true], ['RC', 'Registro civil', false],
  ['CN', 'Certificado de nacido vivo', true], ['CE', 'Cédula de extranjería', false], ['PA', 'Pasaporte', false],
  ['CD', 'Carné diplomático', false], ['SC', 'Salvoconducto de permanencia', false], ['PE', 'Permiso especial de permanencia', false],
  ['PT', 'Permiso por protección temporal', false], ['DE', 'Documento extranjero', false], ['AS', 'Adulto sin identificar', false],
  ['MS', 'Menor sin identificar', false], ['SI', 'Sin identificación', false],
] as const

// Tabla de muestra, la misma de la migración 0007 (no es la CIE-10 completa).
export const ICD10: [string, string][] = [
  ['A09X', 'Diarrea y gastroenteritis de presunto origen infeccioso'],
  ['E119', 'Diabetes mellitus no insulinodependiente, sin mención de complicación'],
  ['I10X', 'Hipertensión esencial (primaria)'],
  ['J069', 'Infección aguda de las vías respiratorias superiores, no especificada'],
  ['K297', 'Gastritis, no especificada'],
  ['R51X', 'Cefalea'],
  // De la migración 0021, para cirugía.
  ['K358', 'Apendicitis aguda, otra y la no especificada'],
  ['K802', 'Cálculo de la vesícula biliar sin colecistitis'],
  ['K409', 'Hernia inguinal unilateral o no especificada, sin obstrucción ni gangrena'],
  ['S720', 'Fractura del cuello del fémur'],
]

const SECTIONS = new Set(['reason', 'current_illness', 'history', 'review_of_systems', 'physical_exam', 'vital_signs', 'analysis', 'plan', 'nursing_note'])
const CARE_WINDOW_MS = 72 * 3600_000
const EMERGENCY_MS = 2 * 3600_000

export class Store {
  users: User[] = []
  sites: Site[] = []
  assignments: Assignment[] = []
  patients: Patient[] = []
  consents: Consent[] = []
  payers: Payer[] = []
  affiliations: Affiliation[] = []
  services: ClinicService[] = []
  rooms: Room[] = []
  blocks: Block[] = []
  appointments: Appointment[] = []
  unmet: Unmet[] = []
  encounters: Encounter[] = []
  notes: Note[] = []
  emergencies: Emergency[] = []
  audit: AuditEntry[] = []
  outbox = { pending: 0, sent: 0, dead: 0 }
  admissionCounters = new Map<string, number>()
  /** Fotos de pacientes: solo en la memoria de esta pestaña. */
  photos = new Map<string, ArrayBuffer>()
  orders: DemoOrder[] = []
  prescriptions: DemoPrescription[] = []
  dispensations: DemoDispensation[] = []
  dispLines: DemoDispLine[] = []
  pharmacyReturns: DemoReturn[] = []
  kits: DemoKit[] = []
  suppliers: DemoSupplier[] = []
  contracts: DemoContract[] = []
  accounts: DemoAccount[] = []
  charges: DemoCharge[] = []
  invoices: DemoInvoice[] = []
  filings: DemoFiling[] = []
  collections: DemoCollection[] = []
  purchaseOrders: DemoPO[] = []
  poReceipts: DemoPOReceipt[] = []
  supplierInvoices: DemoSupplierInvoice[] = []
  samples: DemoSample[] = []
  labResults: DemoResult[] = []
  studies: DemoStudy[] = []
  imagingReports: DemoImagingReport[] = []
  supplies: DemoSupply[] = []
  administrations: DemoAdministration[] = []
  assessments: DemoAssessment[] = []
  accidents: DemoAccident[] = []
  orRooms: DemoRoom[] = []
  warehouses: DemoWarehouse[] = []
  items: DemoItem[] = []
  lots: DemoLot[] = []
  movements: DemoMovement[] = []
  balances = new Map<string, number>()
  costs = new Map<string, { quantity: number; average_cost: number }>()
  levels = new Map<string, { min_qty: number; max_qty: number }>()
  surgeries: DemoSurgery[] = []
  descriptions: DemoDescription[] = []
  anesthesia: DemoAnesthesia[] = []
  /** Registro profesional (ReTHUS) de los profesionales de la demo. */
  rethus = new Map<string, string>()
  triage: DemoTriage[] = []
  wards: DemoWard[] = []
  beds: DemoBed[] = []
  stays: DemoStay[] = []
  /** Tiempos de atención de la sede para triage III, IV y V. */
  triageTargets = new Map<string, DemoTargets>()

  /** Número de ingreso CODIGO-SEDE-AAAA-NNNNNN, consecutivo por sede y año de Bogotá (como el servidor). */
  nextAdmission(siteId: string, at: string): string {
    const code = this.sites.find((x) => x.id === siteId)?.code ?? 'SEDE'
    const year = new Intl.DateTimeFormat('en-CA', { timeZone: 'America/Bogota', year: 'numeric' }).format(new Date(at))
    const key = `${siteId}|${year}`
    const n = (this.admissionCounters.get(key) ?? 0) + 1
    this.admissionCounters.set(key, n)
    return `${code}-${year}-${String(n).padStart(6, '0')}`
  }

  id(): string {
    return crypto.randomUUID()
  }
}

class HttpError extends Error {
  constructor(
    public status: number,
    public title: string,
    public detail = '',
  ) {
    super(title)
  }
}
const notFound = () => new HttpError(404, 'No encontrado')
const forbidden = () => new HttpError(403, 'Tu rol no permite esta acción en esta sede')
const bad = (title: string, detail = '') => new HttpError(400, title, detail)

function json(status: number, body?: unknown): Response {
  if (status === 204) return new Response(null, { status })
  return new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } })
}

/**
 * Como el servidor: gira según EXIF, reduce a 480 px por lado y vuelve a
 * codificar en JPEG, lo que borra los metadatos. Donde no hay canvas (pruebas
 * en Node) se guarda tal cual.
 */
async function reencodePhoto(bytes: Uint8Array, type: string): Promise<ArrayBuffer> {
  const copy = bytes.slice().buffer
  if (typeof createImageBitmap !== 'function' || typeof OffscreenCanvas === 'undefined') return copy
  const bitmap = await createImageBitmap(new Blob([copy], { type }), { imageOrientation: 'from-image' })
  const scale = Math.min(1, 480 / Math.max(bitmap.width, bitmap.height))
  const canvas = new OffscreenCanvas(Math.round(bitmap.width * scale), Math.round(bitmap.height * scale))
  canvas.getContext('2d')!.drawImage(bitmap, 0, 0, canvas.width, canvas.height)
  bitmap.close()
  return (await canvas.convertToBlob({ type: 'image/jpeg', quality: 0.85 })).arrayBuffer()
}

export const DEMO_PASSWORD = 'demo-galeno-2026'
export const DEMO_CODE = '246810'

interface Principal {
  user: User
  site: string
}

export class DemoApi {
  private challenges = new Map<string, string>()

  constructor(private db: Store) {}

  // ---------- reglas ----------

  private active(a: Assignment, at = Date.now()) {
    return Date.parse(a.starts_at) <= at && (a.ends_at === null || Date.parse(a.ends_at) > at)
  }

  can(userId: string, permission: string, site: string): boolean {
    return this.db.assignments.some(
      (a) => a.user_id === userId && this.active(a) && GRANTS[a.role].includes(permission) && (!AT_SITE.has(permission) || a.site_id === site),
    )
  }

  private need(p: Principal, permission: string) {
    if (!this.can(p.user.id, permission, p.site)) throw forbidden()
  }

  /** encounters.HasCare: equipo de una atención abierta (o cerrada hace menos de 72 h) en la sede, o acceso de emergencia vigente. */
  care(userId: string, patientId: string, site: string): 'care_team' | 'emergency_access' | '' {
    const now = Date.now()
    const team = this.db.encounters.some(
      (e) =>
        e.patient_id === patientId &&
        e.site_id === site &&
        e.team.some((m) => m.user_id === userId) &&
        (e.status === 'open' || (e.status === 'closed' && e.closed_at !== null && Date.parse(e.closed_at) > now - CARE_WINDOW_MS)),
    )
    if (team) return 'care_team'
    const emergency = this.db.emergencies.some((a) => a.user_id === userId && a.patient_id === patientId && a.site_id === site && Date.parse(a.expires_at) > now)
    return emergency ? 'emergency_access' : ''
  }

  record(p: Principal | null, action: string, resourceType: string, resourceId: string | null, patientId: string | null, reason: string | null = null) {
    this.db.audit.push({
      seq: this.db.audit.length + 1,
      at: new Date().toISOString(),
      actor_id: p?.user.id ?? null,
      action,
      resource_type: resourceType,
      resource_id: resourceId,
      patient_id: patientId,
      site_id: p?.site ?? null,
      reason,
      request_id: crypto.randomUUID(),
    })
  }

  private readable(p: Principal, patientId: string, resourceId: string) {
    const c = this.care(p.user.id, patientId, p.site)
    if (c === 'care_team') return this.record(p, 'records.read', 'clinical_note', resourceId, patientId)
    if (c === 'emergency_access') return this.record(p, 'records.read_emergency', 'clinical_note', resourceId, patientId)
    this.record(p, 'records.read_denied', 'clinical_note', resourceId, patientId)
    throw new HttpError(403, 'Sin relación de cuidado con este paciente', 'Debes estar en el equipo de una de sus atenciones en esta sede, o abrir un acceso de emergencia justificado')
  }

  // ---------- salidas ----------

  private name(userId: string) {
    return this.db.users.find((u) => u.id === userId)?.full_name ?? ''
  }

  private fullName(p: Patient) {
    return [p.first_name, p.middle_name, p.first_surname, p.second_surname].filter(Boolean).join(' ')
  }

  private summary(p: Patient) {
    return { id: p.id, document_type: p.document_type, document_number: p.document_number, full_name: this.fullName(p), birth_date: p.birth_date, sex: p.sex, has_photo: this.db.photos.has(p.id) }
  }

  private patientOut(p: Patient) {
    return { ...p, has_photo: this.db.photos.has(p.id) }
  }

  private encounterOut(e: Encounter) {
    const p = this.db.patients.find((x) => x.id === e.patient_id)!
    const { team, ...rest } = e
    return {
      ...rest,
      patient: { document_type: p.document_type, document_number: p.document_number, full_name: this.fullName(p), birth_date: p.birth_date, sex: p.sex, has_photo: this.db.photos.has(p.id) },
      care_team: team.map((m) => ({ user_id: m.user_id, full_name: this.name(m.user_id), role: m.role })),
    }
  }

  private noteOut(n: Note) {
    const desc = (code: string) => ICD10.find(([c]) => c === code)?.[1] ?? ''
    return {
      ...n,
      author_name: this.name(n.author_id),
      diagnoses: n.diagnoses.map((d) => ({ ...d, description: desc(d.code) })),
      superseded_by: this.db.notes.find((x) => x.supersedes === n.id)?.id ?? null,
      template: n.template ?? null,
      fields: n.fields ?? null,
      discharge: n.discharge ?? null,
    }
  }

  private assignmentOut(a: Assignment) {
    return { ...a, site_name: this.db.sites.find((s) => s.id === a.site_id)?.name ?? '', active: this.active(a) }
  }

  private affiliationOut(a: Affiliation) {
    const payer = this.db.payers.find((x) => x.id === a.payer_id)
    const type = USER_TYPES.find(([c]) => c === a.user_type)
    return {
      id: a.id, patient_id: a.patient_id, payer: payer ? { id: payer.id, code: payer.code, name: payer.name } : null,
      user_type: a.user_type, user_type_name: type?.[1] ?? '', valid_from: a.valid_from, valid_to: a.valid_to,
    }
  }

  private consentOut(c: Consent) {
    return { id: c.id, purpose: c.purpose, granted: c.granted, recorded_at: c.recorded_at }
  }

  private userSummary(u: User) {
    return { id: u.id, email: u.email, full_name: u.full_name, active: u.active, mfa_enrolled: true, locked: false }
  }

  // ---------- notas ----------

  private noteInput(body: { content?: Record<string, unknown>; diagnoses?: Diagnosis[]; template?: { code: string; version: number } | null; fields?: Record<string, unknown>; discharge?: Note['discharge'] }, kind: Note['kind']) {
    const content: Record<string, string> = {}
    for (const [k, v] of Object.entries(body.content ?? {})) {
      if (!(kind === 'epicrisis' ? EPICRISIS_SECTIONS : SECTIONS).has(k)) throw bad('Sección desconocida', k)
      if (typeof v !== 'string' || v.length > 20000) throw bad('Sección inválida', k)
      if (v.trim()) content[k] = v.trim()
    }
    const diagnoses = (body.diagnoses ?? []).map((d) => {
      if (!ICD10.some(([c]) => c === d.code)) throw bad('Diagnóstico no encontrado en la tabla CIE-10', d.code)
      return { code: d.code, role: d.role, type: d.type }
    })
    if (diagnoses.filter((d) => d.role === 'principal').length > 1) throw bad('Solo un diagnóstico principal')
    const discharge = kind === 'epicrisis' ? checkDischarge(body.discharge ?? null, bad) : null
    if (kind !== 'epicrisis' && body.discharge) throw bad('Solo la epicrisis lleva datos de egreso')
    if (!body.template) {
      if (body.fields && Object.keys(body.fields).length) throw bad('Campos sin modelo', 'Elige el modelo de historia que los define')
      return { content, diagnoses, template: null, fields: null, discharge }
    }
    const tpl = TEMPLATES.find((x) => x.code === body.template!.code && x.version === body.template!.version)
    if (!tpl) throw bad('Modelo de historia no encontrado')
    if (!tpl.active) throw bad('Ese modelo de historia fue retirado', 'Usa la versión vigente')
    if (tpl.kind !== kind) throw bad('El modelo no corresponde a este tipo de nota')
    const fields = fillTemplate(tpl, body.fields ?? {}, (title, detail) => bad(title, detail))
    return { content, diagnoses, template: { code: tpl.code, version: tpl.version }, fields }
  }

  private writePermission(kind: Note['kind']) {
    return kind === 'nursing' ? 'nursing.write' : 'clinical.write'
  }

  // ---------- rutas ----------

  async handle(req: Request): Promise<Response> {
    try {
      return await this.route(req)
    } catch (e) {
      const err = e instanceof HttpError ? e : new HttpError(500, 'Error inesperado', e instanceof Error ? e.message : '')
      return new Response(JSON.stringify({ type: 'about:blank', title: err.title, status: err.status, detail: err.detail || undefined }), {
        status: err.status,
        headers: { 'Content-Type': 'application/problem+json' },
      })
    }
  }

  private principal(req: Request): Principal {
    const token = req.headers.get('Authorization')?.replace(/^Bearer /, '') ?? ''
    const [kind, id] = token.split('.')
    const user = kind === 'demo-access' ? this.db.users.find((u) => u.id === id && u.active) : undefined
    if (!user) throw new HttpError(401, 'Inicia sesión')
    return { user, site: req.headers.get('X-Site-ID') ?? '' }
  }

  private tokens(u: User) {
    return { access_token: `demo-access.${u.id}`, token_type: 'Bearer', expires_in: 900, refresh_token: `demo-refresh.${u.id}` }
  }

  private async route(req: Request): Promise<Response> {
    const url = new URL(req.url)
    const path = url.pathname.replace(/^.*?(\/v1\/)/, '/v1/')
    const seg = path.split('/').filter(Boolean)
    const at = (i: number) => seg[i] ?? ''
    const is = (m: string, pattern: string) => {
      if (m !== req.method) return false
      const p = pattern.split('/').filter(Boolean)
      return p.length === seg.length && p.every((x, i) => x.startsWith(':') || x === seg[i])
    }
    const body = async <T>() => (await req.json().catch(() => ({}))) as T
    const q = (k: string) => url.searchParams.get(k) ?? ''
    const db = this.db
    const now = () => new Date().toISOString()

    // Sesión: contraseña y segundo factor, como en el servidor.
    if (is('POST', '/v1/auth/login')) {
      const { email = '', password = '' } = await body<{ email: string; password: string }>()
      const u = db.users.find((x) => x.email === email.trim().toLowerCase() && x.active)
      if (!u || password !== DEMO_PASSWORD) throw new HttpError(401, 'Correo o contraseña incorrectos')
      const challenge = crypto.randomUUID()
      this.challenges.set(challenge, u.id)
      return json(200, { challenge, mfa_enrolled: true })
    }
    if (is('POST', '/v1/auth/mfa/verify')) {
      const { challenge = '', code = '' } = await body<{ challenge: string; code: string }>()
      const userId = this.challenges.get(challenge)
      const u = db.users.find((x) => x.id === userId)
      if (!u || code.trim() !== DEMO_CODE) throw new HttpError(401, 'Código incorrecto')
      this.challenges.delete(challenge)
      this.record({ user: u, site: '' }, 'auth.login', 'user', u.id, null)
      return json(200, this.tokens(u))
    }
    if (is('POST', '/v1/auth/mfa/setup')) throw new HttpError(409, 'Las cuentas de la demo ya tienen el segundo factor')
    if (is('POST', '/v1/auth/refresh')) {
      const { refresh_token = '' } = await body<{ refresh_token: string }>()
      const [kind, id] = refresh_token.split('.')
      const u = kind === 'demo-refresh' ? db.users.find((x) => x.id === id && x.active) : undefined
      if (!u) throw new HttpError(401, 'La sesión venció')
      return json(200, this.tokens(u))
    }
    if (is('POST', '/v1/auth/logout')) return json(204)

    const p = this.principal(req)
    const me = p.user

    if (is('GET', '/v1/me')) return json(200, { id: me.id, email: me.email, full_name: me.full_name })
    if (is('GET', '/v1/roles')) return json(200, Object.entries(GRANTS).map(([role, permissions]) => ({ role, permissions })))
    if (is('GET', '/v1/me/roles')) return json(200, db.assignments.filter((a) => a.user_id === me.id).map((a) => this.assignmentOut(a)))
    if (is('GET', '/v1/sites')) return json(200, db.sites)
    if (is('POST', '/v1/sites')) {
      if (!this.can(me.id, 'sites.manage', p.site)) throw forbidden()
      const { code = '', name = '', municipality_code = '' } = await body<Partial<Site>>()
      if (!/^[A-Z0-9-]{2,20}$/.test(code.trim().toUpperCase()) || name.trim().length < 3 || !/^\d{5}$/.test(municipality_code))
        throw bad('Datos de la sede inválidos', 'Código de 2 a 20 caracteres, nombre y código DIVIPOLA de 5 dígitos')
      if (db.sites.some((s) => s.code === code.trim().toUpperCase())) throw new HttpError(409, 'Ya existe una sede con ese código')
      const s: Site = { id: db.id(), code: code.trim().toUpperCase(), name: name.trim(), municipality_code, active: true }
      db.sites.push(s)
      this.record(p, 'sites.create', 'site', s.id, null)
      return json(201, s)
    }

    // Personal
    const usersManage = () => {
      if (!this.can(me.id, 'users.manage', p.site)) throw forbidden()
    }
    if (is('GET', '/v1/users')) {
      usersManage()
      const limit = Math.min(Number(q('limit')) || 50, 200)
      const offset = Number(q('offset')) || 0
      return json(200, { items: db.users.slice(offset, offset + limit).map((u) => this.userSummary(u)), total: db.users.length, limit, offset })
    }
    if (is('POST', '/v1/users')) {
      usersManage()
      const { email = '', full_name = '', password = '' } = await body<{ email: string; full_name: string; password: string }>()
      if (!/^[^@\s]+@[^@\s]+\.[^@\s]+$/.test(email) || full_name.trim().length < 3 || password.length < 12)
        throw bad('Datos inválidos', 'Correo válido, nombre y contraseña de al menos 12 caracteres')
      if (db.users.some((u) => u.email === email.toLowerCase())) throw new HttpError(409, 'Ya existe una cuenta con ese correo')
      const u: User = { id: db.id(), email: email.toLowerCase(), full_name: full_name.trim(), active: true }
      db.users.push(u)
      this.record(p, 'users.create', 'user', u.id, null)
      return json(201, { id: u.id })
    }
    if (is('GET', '/v1/users/:id')) {
      usersManage()
      const u = db.users.find((x) => x.id === at(2))
      if (!u) throw notFound()
      return json(200, this.userSummary(u))
    }
    if (is('PATCH', '/v1/users/:id')) {
      usersManage()
      const u = db.users.find((x) => x.id === at(2))
      if (!u) throw notFound()
      const { active } = await body<{ active: boolean }>()
      if (u.id === me.id && !active) throw new HttpError(409, 'No puedes desactivar tu propia cuenta')
      u.active = Boolean(active)
      this.record(p, active ? 'users.activate' : 'users.deactivate', 'user', u.id, null)
      return json(204)
    }
    if (is('GET', '/v1/users/:id/roles')) {
      usersManage()
      return json(200, db.assignments.filter((a) => a.user_id === at(2)).map((a) => this.assignmentOut(a)))
    }
    if (is('POST', '/v1/users/:id/roles')) {
      usersManage()
      if (!db.users.some((u) => u.id === at(2))) throw notFound()
      const g = await body<{ role: Role; site_id: string; starts_at?: string | null; ends_at?: string | null }>()
      if (!(g.role in GRANTS)) throw bad('Rol inválido')
      if (!db.sites.some((s) => s.id === g.site_id)) throw bad('Sede inválida')
      const a: Assignment = { id: db.id(), user_id: at(2), site_id: g.site_id, role: g.role, starts_at: g.starts_at || now(), ends_at: g.ends_at || null }
      db.assignments.push(a)
      this.record(p, 'roles.grant', 'role_assignment', a.id, null)
      return json(201, this.assignmentOut(a))
    }
    if (is('DELETE', '/v1/users/:id/roles/:a')) {
      usersManage()
      const a = db.assignments.find((x) => x.id === at(4) && x.user_id === at(2))
      if (!a) throw notFound()
      a.ends_at = now()
      this.record(p, 'roles.revoke', 'role_assignment', a.id, null)
      return json(204)
    }
    if (is('PUT', '/v1/practitioners/:id')) {
      if (!this.can(me.id, 'staff.manage', p.site)) throw forbidden()
      const input = await body<Record<string, unknown>>()
      return json(200, { ...input, user_id: at(2) })
    }
    if (is('GET', '/v1/clinicians')) {
      if (!this.can(me.id, 'patients.read', p.site)) throw forbidden()
      const byUser = new Map<string, Role[]>()
      for (const a of db.assignments.filter((x) => x.site_id === p.site && this.active(x) && (GRANTS[x.role].includes('clinical.write') || GRANTS[x.role].includes('nursing.write')))) {
        byUser.set(a.user_id, [...(byUser.get(a.user_id) ?? []), a.role])
      }
      return json(200, [...byUser].map(([user_id, roles]) => ({ user_id, full_name: this.name(user_id), roles })))
    }

    // Auditoría
    if (is('GET', '/v1/audit/events')) {
      this.need(p, 'audit.read')
      const limit = Math.min(Number(q('limit')) || 50, 200)
      const before = Number(q('before_seq')) || Infinity
      const rows = db.audit
        .filter((e) => e.seq < before && (!q('actor_id') || e.actor_id === q('actor_id')) && (!q('patient_id') || e.patient_id === q('patient_id')) && (!q('action') || e.action === q('action')))
        .reverse()
        .slice(0, limit)
      return json(200, rows)
    }
    if (is('GET', '/v1/audit/verify')) {
      this.need(p, 'audit.read')
      return json(200, { intact: true, broken_seq: null })
    }
    if (is('GET', '/v1/interop/outbox')) {
      this.need(p, 'audit.read')
      return json(200, [{ topic: 'ihce.rda', ...db.outbox }])
    }
    if (is('GET', '/v1/emergency-access')) {
      this.need(p, 'audit.read')
      return json(200, db.emergencies.filter((a) => a.reviewed_at === null))
    }
    if (is('POST', '/v1/emergency-access/:id/review')) {
      this.need(p, 'audit.read')
      const a = db.emergencies.find((x) => x.id === at(2))
      if (!a) throw notFound()
      if (a.user_id === me.id) throw new HttpError(403, 'Nadie revisa su propio acceso de emergencia')
      if (a.reviewed_at) throw new HttpError(409, 'Ya fue revisado')
      const { justified, note = '' } = await body<{ justified: boolean; note: string }>()
      if (note.trim().length < 5) throw bad('Escribe la conclusión de la revisión', 'Entre 5 y 500 caracteres')
      Object.assign(a, { reviewed_at: now(), justified: Boolean(justified), review_note: note.trim() })
      this.record(p, 'emergency_access.review', 'emergency_access', a.id, a.patient_id)
      return json(204)
    }

    // Referencias
    if (is('GET', '/v1/reference/document-types')) {
      return json(200, DOCUMENT_TYPES.map(([code, name, numeric]) => ({ code, name, numeric, source: 'TipoIdPISIS; Circular 24 de 2019' })))
    }
    if (is('GET', '/v1/templates')) {
      this.need(p, 'patients.read')
      const kind = q('kind')
      return json(200, TEMPLATES.filter((x) => x.active && (!kind || x.kind === kind)))
    }
    if (is('GET', '/v1/templates/:code/versions/:version')) {
      this.need(p, 'patients.read')
      const tpl = TEMPLATES.find((x) => x.code === at(2) && x.version === Number(at(4)))
      if (!tpl) throw notFound()
      return json(200, tpl)
    }
    if (is('GET', '/v1/reference/icd10')) {
      this.need(p, 'patients.read')
      const term = q('q').toLowerCase()
      return json(200, ICD10.filter(([c, d]) => !term || c.toLowerCase().includes(term) || d.toLowerCase().includes(term)).map(([code, description]) => ({ code, description, role: 'principal', type: 'presumptive' })))
    }

    // Urgencias: triage, sala de espera y tiempos
    const em = await emergency({
      db, site: p.site, me: me.id, is, at, q, body,
      need: (perm) => this.need(p, perm),
      can: (perm) => this.can(me.id, perm, p.site),
      encounter: (id) => {
        const e = db.encounters.find((x) => x.id === id && x.site_id === p.site)
        if (!e) throw notFound()
        return e
      },
      care: (patientId) => !!this.care(me.id, patientId, p.site),
      record: (action, type, id, patient) => this.record(p, action, type, id, patient),
      encounterOut: (e) => this.encounterOut(e as Encounter),
      name: (id) => this.name(id),
      siteExists: (id) => db.sites.some((x) => x.id === id),
      patient: (id) => {
        const x = db.patients.find((y) => y.id === id)!
        return { document_type: x.document_type, document_number: x.document_number, full_name: this.fullName(x), birth_date: x.birth_date, sex: x.sex, has_photo: db.photos.has(x.id) }
      },
      error: (status, title, detail) => new HttpError(status, title, detail),
    })
    if (em) return json(em.status, em.body)

    // Camas y censo
    const inp = await inpatient({
      db, site: p.site, me: me.id, is, at, q, body,
      need: (perm) => this.need(p, perm),
      view: (id) => {
        const e = db.encounters.find((x) => x.id === id && x.site_id === p.site)
        if (!e || (!this.can(me.id, 'admissions.manage', p.site) && !this.care(me.id, e.patient_id, p.site))) throw notFound()
        return e
      },
      record: (action, type, id, patient) => this.record(p, action, type, id, patient),
      name: (id) => this.name(id),
      patient: (id) => {
        const x = db.patients.find((y) => y.id === id)!
        return { full_name: this.fullName(x), document_type: x.document_type, document_number: x.document_number }
      },
      error: (status, title, detail) => new HttpError(status, title, detail),
    })
    if (inp) return json(inp.status, inp.body)

    // Farmacia e inventario
    try {
      const ph = await pharmacy({
        db, site: p.site, me: me.id, is, at, q, body,
        need: (perm) => this.need(p, perm),
        can: (perm) => this.can(me.id, perm, p.site),
        record: (action, type, id, patient) => this.record(p, action, type, id, patient),
        name: (id) => this.name(id),
        prescriptionOut: (rx) => {
          const x = db.patients.find((y) => y.id === rx.patient_id)
          return { ...rx, items: rx.items.map((it) => ({ ...it, mipres_number: it.mipres_number ?? null, mipres_justification: it.mipres_justification ?? null })),
            patient_name: x ? this.fullName(x) : '', patient_document: x ? `${x.document_type} ${x.document_number}` : '',
            site_name: db.sites.find((y) => y.id === rx.site_id)?.name ?? '' }
        },
      })
      if (ph) return json(ph.status, ph.body)
      const pu = await purchasing({
        db, site: p.site, me: me.id, is, at, body,
        need: (perm) => this.need(p, perm),
        record: (action, type, id) => this.record(p, action, type, id, null),
        name: (id) => this.name(id),
      })
      if (pu) return json(pu.status, pu.body)
      const ct = await contracts({
        db, me: me.id, is, at, q, body,
        need: (perm) => this.need(p, perm),
        record: (action, type, id) => this.record(p, action, type, id, null),
        name: (id) => this.name(id),
        cups: (code) => {
          const x = CUPS.find(([k]) => k === code)
          return x && { description: x[1] }
        },
        error: (status, title, detail) => new HttpError(status, title, detail),
      })
      if (ct) return json(ct.status, ct.body)
      const bl = await billing({
        db, site: p.site, me: me.id, is, at, q, body,
        need: (perm) => this.need(p, perm),
        record: (action, type, id, patient) => this.record(p, action, type, id, patient),
        name: (id) => this.name(id),
        patientName: (id) => this.fullName(db.patients.find((x) => x.id === id)!),
        cups: (code) => {
          const x = CUPS.find(([k]) => k === code)
          return x && { description: x[1] }
        },
        supplies: (encounterId) => {
          const by = new Map<string, { quantity: number; total_cost: number }>()
          for (const s of db.supplies.filter((x) => x.encounter_id === encounterId)) {
            const a = by.get(s.item_id) ?? { quantity: 0, total_cost: 0 }
            a.quantity += s.quantity
            a.total_cost = Math.round((a.total_cost + s.quantity * s.unit_cost) * 100) / 100
            by.set(s.item_id, a)
          }
          return [...by.entries()].filter(([, a]) => a.quantity > 0).map(([id, a]) => {
            const it = db.items.find((x) => x.id === id)!
            return { item_id: id, name: it.name, unit: it.unit, ...a }
          })
        },
        error: (status, title, detail) => new HttpError(status, title, detail),
      })
      if (bl) return json(bl.status, bl.body)
      const tr = await traceability({
        db, site: p.site, is, q, body,
        need: (perm) => this.need(p, perm),
        record: (action, type, id, patient, reason) => this.record(p, action, type, id, patient, reason),
        patient: (id) => {
          const x = db.patients.find((y) => y.id === id)!
          return { id: x.id, document_type: x.document_type, document_number: x.document_number, full_name: this.fullName(x), birth_date: x.birth_date, sex: x.sex, has_photo: db.photos.has(x.id) }
        },
      })
      if (tr) return json(tr.status, tr.body)
      const sp = await supplies({
        db, site: p.site, me: me.id, is, at, q, body,
        need: (perm) => this.need(p, perm),
        can: (perm) => this.can(me.id, perm, p.site),
        readable: (patientId, resourceId) => this.readable(p, patientId, resourceId),
        record: (action, type, id, patient) => this.record(p, action, type, id, patient),
        name: (id) => this.name(id),
        cups: (code) => {
          const c = CUPS.find(([x]) => x === code)
          return c && { description: c[1] }
        },
      })
      if (sp) return json(sp.status, sp.body)
      const iv = await inventory({
        db, site: p.site, me: me.id, is, at, q, body,
        need: (perm) => this.need(p, perm),
        record: (action, type, id) => this.record(p, action, type, id, null),
        name: (id) => this.name(id),
        medication: (code) => MEDICATIONS.some((m) => m.code === code),
      })
      if (iv) return json(iv.status, iv.body)
    } catch (e) {
      if (e instanceof StockError) throw new HttpError(e.status, e.message, e.detail)
      throw e
    }

    // Laboratorio
    const lb = await lab({
      db, site: p.site, me: me.id, is, at, q, body,
      need: (perm) => this.need(p, perm),
      care: (patientId) => this.care(me.id, patientId, p.site) || null,
      record: (action, type, id, patient) => this.record(p, action, type, id, patient),
      name: (id) => this.name(id),
      patient: (id) => {
        const x = db.patients.find((y) => y.id === id)!
        return { full_name: this.fullName(x), document_type: x.document_type, document_number: x.document_number, birth_date: x.birth_date, sex: x.sex }
      },
      error: (status, title, detail) => new HttpError(status, title, detail),
    })
    if (lb) return lb.text !== undefined ? new Response(lb.text, { status: lb.status, headers: { 'Content-Type': 'application/hl7-v2; charset=utf-8' } }) : json(lb.status, lb.body)

    // Imágenes diagnósticas
    const im = await imaging({
      db, site: p.site, me: me.id, is, at, body,
      need: (perm) => this.need(p, perm),
      can: (perm) => this.can(me.id, perm, p.site),
      care: (patientId) => this.care(me.id, patientId, p.site) || null,
      record: (action, type, id, patient) => this.record(p, action, type, id, patient),
      name: (id) => this.name(id),
      patient: (id) => {
        const x = db.patients.find((y) => y.id === id)!
        return { full_name: this.fullName(x), document_type: x.document_type, document_number: x.document_number }
      },
      error: (status, title, detail) => new HttpError(status, title, detail),
    })
    if (im) return json(im.status, im.body)

    // Cirugía
    const sx = await surgery({
      db, site: p.site, me: me.id, is, at, q, body,
      need: (perm) => this.need(p, perm),
      can: (perm) => this.can(me.id, perm, p.site),
      readable: (patientId, resourceId) => this.readable(p, patientId, resourceId),
      record: (action, type, id, patient) => this.record(p, action, type, id, patient),
      name: (id) => this.name(id),
      fullName: (id) => this.fullName(db.patients.find((x) => x.id === id)!),
      cups: (code) => {
        const c = CUPS.find(([x]) => x === code)
        return c && { description: c[1], version: 'muestra' }
      },
      icd10: (code) => ICD10.some(([c]) => c === code),
      error: (status, title, detail) => new HttpError(status, title, detail),
    })
    if (sx) return json(sx.status, sx.body)

    // Kárdex de enfermería
    const kx = await kardex({
      db, site: p.site, me: me.id, is, at, q, body,
      need: (perm) => this.need(p, perm),
      readable: (patientId) => this.readable(p, patientId, patientId),
      record: (action, type, id, patient) => this.record(p, action, type, id, patient),
      name: (id) => this.name(id),
      error: (status, title, detail) => new HttpError(status, title, detail),
    })
    if (kx) return json(kx.status, kx.body)

    // Órdenes y fórmula médica
    const ord = await orders({
      db, site: p.site, siteName: db.sites.find((x) => x.id === p.site)?.name ?? '', me: me.id, is, at, q, body,
      need: (perm) => this.need(p, perm),
      encounter: (id) => {
        const e = db.encounters.find((x) => x.id === id && x.site_id === p.site)
        if (!e) throw notFound()
        return e
      },
      readable: (patientId) => this.readable(p, patientId, patientId),
      record: (action, type, id, patient) => this.record(p, action, type, id, patient),
      name: (id) => this.name(id),
      patient: (id) => {
        const x = db.patients.find((y) => y.id === id)
        return x && { full_name: this.fullName(x), document_type: x.document_type, document_number: x.document_number }
      },
      userType: (patientId, day) =>
        db.affiliations.find((a) => a.patient_id === patientId && a.valid_from <= day && (a.valid_to === null || a.valid_to >= day))?.user_type ?? null,
      icd10: (code) => ICD10.some(([c]) => c === code),
      error: (status, title, detail) => new HttpError(status, title, detail),
    })
    if (ord) return json(ord.status, ord.body)

    // Citas
    const sched = await scheduling({
      db, site: p.site, is, at, q, body,
      need: (perm) => this.need(p, perm),
      record: (action, type, id, patient) => this.record(p, action, type, id, patient),
      name: (id) => this.name(id),
      patient: (id) => {
        const x = db.patients.find((y) => y.id === id)
        return x && { id: x.id, document_type: x.document_type, document_number: x.document_number, full_name: this.fullName(x) }
      },
      clinicians: () => db.assignments
        .filter((a) => a.site_id === p.site && this.active(a) && (GRANTS[a.role].includes('clinical.write') || GRANTS[a.role].includes('nursing.write')))
        .map((a) => a.user_id),
      error: (status, title, detail) => new HttpError(status, title, detail),
    })
    if (sched) return json(sched.status, sched.body)

    // Aseguramiento
    if (is('GET', '/v1/reference/user-types')) {
      this.need(p, 'patients.read')
      return json(200, USER_TYPES.map(([code, name, needs_payer]) => ({
        code, name, needs_payer, version: 'RIPSTipoUsuarioVersion2 2024-09-21', source: 'SISPRO; lineamientos FEV-RIPS de MinSalud',
      })))
    }
    if (is('GET', '/v1/payers')) {
      this.need(p, 'patients.read')
      return json(200, [...db.payers].sort((a, b) => Number(b.active) - Number(a.active) || a.name.localeCompare(b.name)))
    }
    if (is('POST', '/v1/payers')) {
      this.need(p, 'billing.manage')
      const { code = '', name = '', kind = 'eps' } = await body<Partial<Payer>>()
      const c = code.trim().toUpperCase()
      if (!/^[A-Z0-9-]{3,12}$/.test(c)) throw bad('Dato inválido: código', 'El código de la entidad ante la Superintendencia de Salud: 3 a 12 letras, números o guiones')
      if (name.trim().length < 3 || name.trim().length > 120) throw bad('Dato inválido: nombre', 'Entre 3 y 120 caracteres')
      if (!['eps', 'adapted', 'arl', 'soat', 'voluntary', 'territorial', 'other'].includes(kind)) throw bad('Dato inválido: tipo')
      if (db.payers.some((x) => x.code === c)) throw new HttpError(409, 'Ya existe un pagador con ese código')
      const out: Payer = { id: db.id(), code: c, name: name.trim(), kind, active: true }
      db.payers.push(out)
      this.record(p, 'coverage.payer_create', 'payer', out.id, null)
      return json(201, out)
    }
    if (is('PUT', '/v1/payers/:id')) {
      this.need(p, 'billing.manage')
      const payer = db.payers.find((x) => x.id === at(2))
      if (!payer) throw notFound()
      const { active } = await body<{ active?: boolean }>()
      if (typeof active !== 'boolean') throw bad('Dato inválido: active', 'true para activarlo, false para desactivarlo')
      payer.active = active
      this.record(p, 'coverage.payer_update', 'payer', payer.id, null)
      return json(200, payer)
    }
    if (is('GET', '/v1/patients/:id/affiliations')) {
      this.need(p, 'patients.read')
      if (!db.patients.some((x) => x.id === at(2))) throw notFound()
      this.record(p, 'coverage.read', 'patient', at(2), at(2))
      return json(200, db.affiliations.filter((a) => a.patient_id === at(2)).sort((a, b) => b.valid_from.localeCompare(a.valid_from)).map((a) => this.affiliationOut(a)))
    }
    if (is('POST', '/v1/patients/:id/affiliations')) {
      this.need(p, 'patients.register')
      const pt = db.patients.find((x) => x.id === at(2))
      if (!pt) throw notFound()
      const { payer_id = null, user_type = '', valid_from = '' } = await body<{ payer_id?: string | null; user_type?: string; valid_from?: string }>()
      const type = USER_TYPES.find(([c]) => c === user_type)
      if (!type) throw bad('Dato inválido: tipo de usuario', 'No está en la tabla RIPSTipoUsuarioVersion2')
      if (!/^\d{4}-\d{2}-\d{2}$/.test(valid_from) || Number.isNaN(Date.parse(valid_from))) throw bad('Dato inválido: vigente desde', 'Formato AAAA-MM-DD')
      if (valid_from < pt.birth_date) throw bad('Dato inválido: vigente desde', 'No puede ser anterior al nacimiento')
      if (type[2] && !payer_id) throw bad('Dato inválido: pagador', 'Este tipo de usuario lo paga una entidad: elige cuál')
      if (!type[2] && payer_id) throw bad('Dato inválido: pagador', 'Un paciente particular o no afiliado no tiene pagador')
      if (payer_id) {
        const payer = db.payers.find((x) => x.id === payer_id)
        if (!payer) throw bad('Dato inválido: pagador', 'No existe')
        if (!payer.active) throw bad('Dato inválido: pagador', 'Está inactivo')
      }
      const mine = db.affiliations.filter((a) => a.patient_id === pt.id).sort((a, b) => b.valid_from.localeCompare(a.valid_from))
      const last = mine[0]
      if (last && valid_from <= last.valid_from)
        throw new HttpError(409, 'Ya hay una afiliación desde esa fecha o una posterior', 'Una afiliación nueva empieza después de la última registrada')
      if (last && (last.valid_to === null || last.valid_to >= valid_from)) {
        const d = new Date(valid_from + 'T00:00:00Z')
        d.setUTCDate(d.getUTCDate() - 1)
        last.valid_to = d.toISOString().slice(0, 10)
      }
      const a: Affiliation = { id: db.id(), patient_id: pt.id, payer_id, user_type, valid_from, valid_to: null }
      db.affiliations.push(a)
      this.record(p, 'coverage.record', 'affiliation', a.id, pt.id)
      return json(201, this.affiliationOut(a))
    }

    // Pacientes
    if (is('GET', '/v1/patients')) {
      this.need(p, 'patients.read')
      const dt = q('document_type'), dn = q('document_number').toUpperCase(), name = q('name').toLowerCase()
      if (!(dt && dn) && name.length < 3) throw bad('Busca por documento exacto o por al menos 3 letras del nombre')
      const found = db.patients.filter((x) => (dt && dn ? x.document_type === dt && x.document_number === dn : this.fullName(x).toLowerCase().includes(name)))
      this.record(p, 'patients.search', 'patient', null, null)
      return json(200, found.slice(0, 50).map((x) => this.summary(x)))
    }
    if (is('POST', '/v1/patients')) {
      this.need(p, 'patients.register')
      const input = await body<Partial<Patient>>()
      const pt = this.validPatient(input)
      if (db.patients.some((x) => x.document_type === pt.document_type && x.document_number === pt.document_number))
        throw new HttpError(409, 'Ya existe un paciente con ese documento')
      const full: Patient = { ...pt, id: db.id(), updated_at: now() }
      db.patients.push(full)
      this.record(p, 'patients.create', 'patient', full.id, full.id)
      return json(201, this.patientOut(full))
    }
    if (is('GET', '/v1/patients/:id')) {
      this.need(p, 'patients.read')
      const pt = db.patients.find((x) => x.id === at(2))
      if (!pt) throw notFound()
      this.record(p, 'patients.read', 'patient', pt.id, pt.id)
      return json(200, this.patientOut(pt))
    }
    if (is('GET', '/v1/patients/:id/photo')) {
      this.need(p, 'patients.read')
      const photo = db.photos.get(at(2))
      if (!photo) throw new HttpError(404, 'Sin foto')
      this.record(p, 'patients.photo_read', 'patient', at(2), at(2))
      return new Response(photo, { status: 200, headers: { 'Content-Type': 'image/jpeg', 'Cache-Control': 'private, no-store' } })
    }
    if (is('PUT', '/v1/patients/:id/photo')) {
      this.need(p, 'patients.register')
      if (!db.patients.some((x) => x.id === at(2))) throw notFound()
      const photoConsent = db.consents.filter((c) => c.patient_id === at(2) && c.purpose === 'photo').at(-1)
      if (!photoConsent?.granted) throw new HttpError(409, 'El paciente no ha autorizado la foto', 'Registra primero su autorización para la foto: es un dato sensible y es opcional')
      const type = (req.headers.get('Content-Type') ?? '').split(';')[0]!.trim()
      const bytes = new Uint8Array(await req.arrayBuffer())
      if (bytes.length > 5 * 1024 * 1024) throw new HttpError(413, 'La foto es muy pesada', 'Máximo 5 MB')
      const isJpeg = bytes[0] === 0xff && bytes[1] === 0xd8
      const isPng = bytes[0] === 0x89 && bytes[1] === 0x50 && bytes[2] === 0x4e && bytes[3] === 0x47
      if (!((type === 'image/jpeg' && isJpeg) || (type === 'image/png' && isPng))) throw new HttpError(415, 'Formato de imagen no admitido', 'Sube una foto JPEG o PNG')
      db.photos.set(at(2), await reencodePhoto(bytes, type))
      this.record(p, 'patients.photo_set', 'patient', at(2), at(2))
      return json(204)
    }
    if (is('DELETE', '/v1/patients/:id/photo')) {
      this.need(p, 'patients.register')
      if (!db.photos.delete(at(2))) throw new HttpError(404, 'Sin foto')
      this.record(p, 'patients.photo_delete', 'patient', at(2), at(2))
      return json(204)
    }
    if (is('PUT', '/v1/patients/:id')) {
      this.need(p, 'patients.register')
      const pt = db.patients.find((x) => x.id === at(2))
      if (!pt) throw notFound()
      Object.assign(pt, this.validPatient(await body<Partial<Patient>>()), { updated_at: now() })
      this.record(p, 'patients.update', 'patient', pt.id, pt.id)
      return json(200, this.patientOut(pt))
    }
    if (is('GET', '/v1/patients/:id/consents')) {
      this.need(p, 'patients.read')
      const latest = new Map<string, Consent>()
      for (const c of db.consents.filter((x) => x.patient_id === at(2))) latest.set(c.purpose, c)
      return json(200, [...latest.values()].map((c) => this.consentOut(c)))
    }
    if (is('POST', '/v1/patients/:id/consents')) {
      this.need(p, 'patients.register')
      if (!db.patients.some((x) => x.id === at(2))) throw notFound()
      const { purpose, granted } = await body<{ purpose: Consent['purpose']; granted: boolean }>()
      if (!['care', 'interoperability', 'contact', 'research', 'photo'].includes(purpose)) throw bad('Finalidad inválida')
      if (purpose === 'photo' && !granted && db.photos.delete(at(2))) this.record(p, 'patients.photo_delete', 'patient', at(2), at(2))
      const c: Consent = { id: db.id(), patient_id: at(2), purpose, granted: Boolean(granted), recorded_at: now() }
      db.consents.push(c)
      this.record(p, 'patients.consent', 'consent', c.id, c.patient_id)
      return json(201, this.consentOut(c))
    }
    if (is('POST', '/v1/patients/:id/emergency-access')) {
      this.need(p, 'clinical.read')
      if (!db.patients.some((x) => x.id === at(2))) throw notFound()
      const { reason = '' } = await body<{ reason: string }>()
      if (reason.trim().length < 20) throw bad('Justificación insuficiente', 'Explica la urgencia en 20 a 500 caracteres; auditoría interna la revisará')
      const a: Emergency = {
        id: db.id(), user_id: me.id, patient_id: at(2), site_id: p.site, reason: reason.trim(), granted_at: now(),
        expires_at: new Date(Date.now() + EMERGENCY_MS).toISOString(), reviewed_at: null, justified: null, review_note: null,
      }
      db.emergencies.push(a)
      this.record(p, 'emergency_access.open', 'emergency_access', a.id, a.patient_id, a.reason)
      return json(201, a)
    }
    if (is('GET', '/v1/patients/:id/record')) {
      this.need(p, 'clinical.read')
      const pt = db.patients.find((x) => x.id === at(2))
      if (!pt) throw notFound()
      this.readable(p, pt.id, pt.id)
      const notes = db.notes.filter((n) => n.patient_id === pt.id && (n.status === 'signed' || n.author_id === me.id))
      return json(200, notes.sort((a, b) => b.created_at.localeCompare(a.created_at)).map((n) => this.noteOut(n)))
    }

    // Atenciones
    const encounter = (id: string) => {
      const e = db.encounters.find((x) => x.id === id && x.site_id === p.site)
      if (!e) throw notFound()
      return e
    }
    if (is('GET', '/v1/encounters')) {
      this.need(p, 'admissions.manage')
      return json(200, db.encounters.filter((e) => e.site_id === p.site && e.status === 'open').map((e) => this.encounterOut(e)))
    }
    if (is('GET', '/v1/encounters/mine')) {
      this.need(p, 'patients.read')
      return json(200, db.encounters.filter((e) => e.site_id === p.site && e.status === 'open' && e.team.some((m) => m.user_id === me.id)).map((e) => this.encounterOut(e)))
    }
    if (is('POST', '/v1/encounters')) {
      this.need(p, 'admissions.manage')
      const { patient_id = '', scope, service = '', attending_id = '' } = await body<{ patient_id: string; scope: Encounter['scope']; service: string; attending_id: string }>()
      if (!db.patients.some((x) => x.id === patient_id)) throw bad('Paciente no encontrado')
      if (!['outpatient', 'emergency', 'inpatient'].includes(scope)) throw bad('Ámbito inválido')
      if (service.trim().length < 2) throw bad('Escribe el servicio')
      if (!this.can(attending_id, 'clinical.write', p.site)) throw bad('El tratante debe tener un rol clínico vigente en la sede')
      const opened = now()
      const e: Encounter = { id: db.id(), admission_number: db.nextAdmission(p.site, opened), patient_id, site_id: p.site, scope, service: service.trim(), status: 'open', opened_at: opened, closed_at: null, attended_at: null, team: [{ user_id: attending_id, role: 'attending' }] }
      db.encounters.push(e)
      this.record(p, 'encounters.open', 'encounter', e.id, patient_id)
      return json(201, this.encounterOut(e))
    }
    if (is('GET', '/v1/admissions/:number')) {
      this.need(p, 'patients.read')
      const number = at(2)
      if (!/^[A-Z0-9-]{1,20}-[0-9]{4}-[0-9]{6,}$/.test(number)) throw bad('Número de ingreso inválido', 'Formato: CODIGO-SEDE-AAAA-NNNNNN')
      const e = db.encounters.find((x) => x.admission_number === number && x.site_id === p.site)
      if (!e) throw notFound()
      if (!this.can(me.id, 'admissions.manage', p.site) && !this.care(me.id, e.patient_id, p.site)) throw notFound()
      return json(200, this.encounterOut(e))
    }
    if (is('GET', '/v1/encounters/:id')) {
      this.need(p, 'patients.read')
      const e = encounter(at(2))
      if (!this.can(me.id, 'admissions.manage', p.site) && !this.care(me.id, e.patient_id, p.site)) throw notFound()
      return json(200, this.encounterOut(e))
    }
    if (is('POST', '/v1/encounters/:id/care-team')) {
      this.need(p, 'admissions.manage')
      const e = encounter(at(2))
      if (e.status !== 'open') throw new HttpError(409, 'La atención está cerrada')
      const { user_id = '', role } = await body<Member>()
      if (!['consultant', 'nursing', 'support'].includes(role)) throw bad('Rol en el equipo inválido', 'consultant, nursing o support')
      if (!db.assignments.some((a) => a.user_id === user_id && a.site_id === p.site && this.active(a))) throw bad('Esa persona no tiene un rol vigente en la sede')
      if (!e.team.some((m) => m.user_id === user_id)) e.team.push({ user_id, role })
      this.record(p, 'encounters.team_add', 'encounter', e.id, e.patient_id)
      return json(204)
    }
    if (is('DELETE', '/v1/encounters/:id/care-team/:user')) {
      this.need(p, 'admissions.manage')
      const e = encounter(at(2))
      const m = e.team.find((x) => x.user_id === at(4))
      if (!m) throw notFound()
      if (m.role === 'attending') throw new HttpError(409, 'El tratante no se retira del equipo')
      e.team = e.team.filter((x) => x !== m)
      this.record(p, 'encounters.team_remove', 'encounter', e.id, e.patient_id)
      return json(204)
    }
    if (is('POST', '/v1/encounters/:id/close')) {
      this.need(p, 'clinical.write')
      const e = encounter(at(2))
      if (!e.team.some((m) => m.user_id === me.id && m.role === 'attending')) throw new HttpError(403, 'Solo el tratante cierra la atención')
      if (e.status !== 'open') throw new HttpError(409, 'La atención ya está cerrada')
      const blocked = closeBlocked(db.notes, e.id, e.scope)
      if (blocked) throw new HttpError(409, blocked[0], blocked[1])
      Object.assign(e, { status: 'closed', closed_at: now() })
      discharge(db, e.id, e.closed_at!, me.id)
      this.record(p, 'encounters.close', 'encounter', e.id, e.patient_id)
      return json(200, this.encounterOut(e))
    }

    // Notas
    if (is('POST', '/v1/encounters/:id/notes')) {
      const e = encounter(at(2))
      const input = await body<{ kind: Note['kind']; content?: Record<string, unknown>; diagnoses?: Diagnosis[] }>()
      if (!['consultation', 'evolution', 'nursing', 'epicrisis'].includes(input.kind)) throw bad('Tipo de nota inválido')
      this.need(p, this.writePermission(input.kind))
      if (e.status !== 'open') throw new HttpError(409, 'La atención está cerrada')
      if (!e.team.some((m) => m.user_id === me.id)) throw new HttpError(403, 'Solo el equipo tratante escribe en esta atención')
      if (input.kind === 'epicrisis') {
        if (e.scope === 'outpatient') throw new HttpError(409, 'La epicrisis es de urgencias y hospitalización')
        if (db.notes.some((x) => x.encounter_id === e.id && x.kind === 'epicrisis')) throw new HttpError(409, 'Esta atención ya tiene epicrisis', 'Edita el borrador o, si está firmada, corrígela')
      }
      const n: Note = { id: db.id(), encounter_id: e.id, patient_id: e.patient_id, author_id: me.id, kind: input.kind, ...this.noteInput(input, input.kind), status: 'draft', created_at: now(), signed_at: null, supersedes: null, amend_reason: null }
      db.notes.push(n)
      this.record(p, 'records.draft', 'clinical_note', n.id, n.patient_id)
      return json(201, this.noteOut(n))
    }
    const note = (id: string) => {
      const n = db.notes.find((x) => x.id === id)
      if (!n || (n.status === 'draft' && n.author_id !== me.id)) throw notFound()
      return n
    }
    if (is('GET', '/v1/notes/:id')) {
      this.need(p, 'clinical.read')
      const n = note(at(2))
      this.readable(p, n.patient_id, n.id)
      return json(200, this.noteOut(n))
    }
    if (is('PUT', '/v1/notes/:id')) {
      const n = note(at(2))
      if (n.author_id !== me.id) throw new HttpError(403, 'Solo el autor modifica o firma su borrador')
      if (n.status !== 'draft') throw new HttpError(409, 'Una nota firmada no se modifica', 'Corrígela con una nota nueva que la reemplace')
      Object.assign(n, this.noteInput(await body(), n.kind))
      this.record(p, 'records.draft_update', 'clinical_note', n.id, n.patient_id)
      return json(200, this.noteOut(n))
    }
    if (is('POST', '/v1/notes/:id/sign')) {
      const n = note(at(2))
      if (n.author_id !== me.id) throw new HttpError(403, 'Solo el autor modifica o firma su borrador')
      if (n.status !== 'draft') throw new HttpError(409, 'La nota ya está firmada')
      this.need(p, this.writePermission(n.kind))
      if (n.kind === 'consultation' && !n.diagnoses.some((d) => d.role === 'principal')) throw bad('Falta el diagnóstico principal', 'Las notas de consulta se firman con un diagnóstico principal')
      if (n.kind === 'epicrisis') {
        const missing = epicrisisMissing(n)
        if (missing.length) throw new HttpError(409, 'La epicrisis está incompleta', `Falta ${missing.join(', ')}`)
      }
      if (!Object.keys(n.content).length) throw bad('La nota está vacía')
      Object.assign(n, { status: 'signed', signed_at: now() })
      db.outbox.pending++
      this.record(p, 'records.sign', 'clinical_note', n.id, n.patient_id)
      return json(200, this.noteOut(n))
    }
    if (is('POST', '/v1/notes/:id/amend')) {
      const n = note(at(2))
      if (n.status !== 'signed') throw new HttpError(409, 'Solo se corrige una nota firmada')
      if (db.notes.some((x) => x.supersedes === n.id)) throw new HttpError(409, 'Esta nota ya tiene una corrección')
      if (n.author_id !== me.id) throw new HttpError(403, 'Solo el autor corrige su nota')
      this.need(p, this.writePermission(n.kind))
      const input = await body<{ reason?: string; content?: Record<string, unknown>; diagnoses?: Diagnosis[]; discharge?: Note['discharge'] }>()
      const reason = (input.reason ?? '').trim()
      if (reason.length < 10 || reason.length > 500) throw bad('Explica la corrección', 'Entre 10 y 500 caracteres')
      const amended: Note = { ...n, id: db.id(), ...this.noteInput(input, n.kind), status: 'draft', created_at: now(), signed_at: null, supersedes: n.id, amend_reason: reason }
      db.notes.push(amended)
      this.record(p, 'records.amend', 'clinical_note', amended.id, n.patient_id, reason)
      return json(201, this.noteOut(amended))
    }

    // Accidentes de tránsito y eventos catastróficos
    const accidentOut = (a: DemoAccident) => {
      const pt = db.patients.find((x) => x.id === a.patient_id)!
      return { other_description: null, victim_condition: null, insurance_status: null, plate: null, vehicle_type: null, insurer_code: null,
        policy_number: null, policy_from: null, policy_to: null, siras_number: null, tope_exhausted: null, owner: null, driver: null,
        remission: null, transport: null, ...a, payer: payerOf(a), missing: missingOf(a, pt) }
    }
    if (is('GET', '/v1/reference/fur-codes')) {
      this.need(p, 'patients.read')
      return json(200, FUR_CODES.map(([list, code, name]) => ({ list, code, name, version: FUR_VERSION })))
    }
    if (is('GET', '/v1/accidents')) {
      this.need(p, 'admissions.manage')
      this.record(p, 'accidents.list', 'accident_event', null, null)
      return json(200, db.accidents.filter((a) => db.encounters.some((e) => e.id === a.encounter_id && e.site_id === p.site))
        .sort((a, b) => b.occurred_on.localeCompare(a.occurred_on) || b.updated_at.localeCompare(a.updated_at))
        .map((a) => {
          const e = db.encounters.find((x) => x.id === a.encounter_id)!
          const pt = db.patients.find((x) => x.id === a.patient_id)!
          return { encounter_id: a.encounter_id, admission_number: e.admission_number, patient_name: this.fullName(pt), nature: a.nature,
            occurred_on: a.occurred_on, payer: payerOf(a), missing: missingOf(a, pt).length, updated_at: a.updated_at }
        }))
    }
    if (is('GET', '/v1/encounters/:id/accident')) {
      this.need(p, 'admissions.manage')
      const e = encounter(at(2))
      const a = db.accidents.find((x) => x.encounter_id === e.id)
      if (!a) throw notFound()
      this.record(p, 'accidents.read', 'accident_event', e.id, e.patient_id)
      return json(200, accidentOut(a))
    }
    if (is('PUT', '/v1/encounters/:id/accident')) {
      this.need(p, 'admissions.manage')
      const e = encounter(at(2))
      const input = await body<AccidentInput>()
      const err = validateAccident(input, new Date().toLocaleDateString('en-CA', { timeZone: 'America/Bogota' }))
      if (err) throw bad(err)
      const prev = db.accidents.find((x) => x.encounter_id === e.id)
      const a: DemoAccident = { ...input, encounter_id: e.id, patient_id: e.patient_id, code_version: FUR_VERSION,
        created_at: prev?.created_at ?? now(), updated_at: now(), updated_by: me.id }
      db.accidents = db.accidents.filter((x) => x !== prev).concat(a)
      this.record(p, prev ? 'accidents.update' : 'accidents.create', 'accident_event', e.id, e.patient_id)
      return json(200, accidentOut(a))
    }

    // Escalas de riesgo
    const assessmentOut = (a: DemoAssessment) => ({ ...a, recorded_by_name: this.name(a.recorded_by),
      superseded_by: db.assessments.find((x) => x.supersedes === a.id)?.id ?? null })
    if (is('POST', '/v1/encounters/:id/assessments')) {
      this.need(p, 'clinical.write')
      const e = encounter(at(2))
      if (!e.team.some((m) => m.user_id === me.id)) throw new HttpError(403, 'No estás en el equipo de esta atención')
      if (e.status !== 'open') throw new HttpError(409, 'La atención está cerrada')
      if (e.scope === 'outpatient') throw new HttpError(409, 'Las escalas de riesgo son de urgencias y hospitalización')
      const input = await body<{ scale: string; measured_at: string; sofa?: SofaIn; apache2?: ApacheIn; supersedes?: string | null; correction_reason?: string | null }>()
      const measured = new Date(input.measured_at ?? '')
      if (Number.isNaN(measured.getTime())) throw bad('Falta la fecha y hora de la medición')
      if (measured.getTime() > Date.now() + 60_000) throw bad('La medición no puede ser futura')
      const reason = input.correction_reason?.trim() || null
      if (!!input.supersedes !== !!reason) throw bad('Una corrección lleva la escala que reemplaza y su motivo')
      if (reason && (reason.length < 10 || reason.length > 500)) throw bad('Explica la corrección', 'Entre 10 y 500 caracteres')
      let components: Record<string, number>, total: number, version: string, inputs: Record<string, unknown>
      if (input.scale === 'sofa') {
        if (!input.sofa || input.apache2) throw bad('Envía los valores de la SOFA')
        const err = validateSofa(input.sofa)
        if (err) throw bad(err)
        ;[components, total] = sofa(input.sofa)
        version = 'vincent-1996'
        inputs = input.sofa
      } else if (input.scale === 'apache2') {
        if (!input.apache2 || input.sofa) throw bad('Envía los valores del APACHE II')
        const err = validateApache(input.apache2)
        if (err) throw bad(err)
        const pt = db.patients.find((x) => x.id === e.patient_id)!
        ;[components, total] = apache(input.apache2, ageAt(pt.birth_date, measured.toISOString()))
        version = 'knaus-1985'
        inputs = input.apache2
      } else throw bad('Escala desconocida', 'sofa o apache2')
      if (input.supersedes) {
        const old = db.assessments.find((x) => x.id === input.supersedes && x.encounter_id === e.id && x.scale === input.scale)
        if (!old) throw bad('La escala que se corrige no es de esta atención')
        if (db.assessments.some((x) => x.supersedes === old.id)) throw new HttpError(409, 'Esa escala ya fue corregida', 'Corrige la versión más reciente')
      }
      const a: DemoAssessment = { id: db.id(), encounter_id: e.id, scale: input.scale, version, measured_at: measured.toISOString(), inputs, components, total,
        recorded_by: me.id, recorded_at: now(), supersedes: input.supersedes ?? null, correction_reason: reason }
      db.assessments.push(a)
      this.record(p, input.supersedes ? 'records.assessment_correct' : 'records.assessment', 'assessment', a.id, e.patient_id)
      return json(201, assessmentOut(a))
    }
    if (is('GET', '/v1/encounters/:id/assessments')) {
      this.need(p, 'patients.read')
      const e = encounter(at(2))
      this.readable(p, e.patient_id, e.id)
      return json(200, db.assessments.filter((a) => a.encounter_id === e.id)
        .sort((a, b) => b.measured_at.localeCompare(a.measured_at) || b.recorded_at.localeCompare(a.recorded_at)).map(assessmentOut))
    }

    if (is('GET', '/v1/encounters/:id/epicrisis')) {
      this.need(p, 'patients.read')
      const e = encounter(at(2))
      const current = db.notes.filter((n) => n.encounter_id === e.id && n.kind === 'epicrisis' && n.status === 'signed' &&
        !db.notes.some((r) => r.supersedes === n.id && r.status === 'signed')).sort((a, b) => b.signed_at!.localeCompare(a.signed_at!))[0]
      this.readable(p, e.patient_id, current?.id ?? e.id)
      if (!current) throw new HttpError(404, 'Aún no hay epicrisis firmada')
      const pt = db.patients.find((x) => x.id === e.patient_id)!
      let admission = db.notes.filter((n) => n.encounter_id === e.id && n.kind === 'consultation' && n.status === 'signed' && !n.supersedes)
        .sort((a, b) => a.signed_at!.localeCompare(b.signed_at!))[0]
      while (admission) {
        const next = db.notes.find((r) => r.supersedes === admission!.id && r.status === 'signed')
        if (!next) break
        admission = next
      }
      return json(200, {
        encounter_id: e.id, admission_number: e.admission_number, scope: e.scope, service: e.service, opened_at: e.opened_at, closed_at: e.closed_at,
        patient: { full_name: this.fullName(pt), document_type: pt.document_type, document_number: pt.document_number, sex: pt.sex, age_years: ageAt(pt.birth_date, e.opened_at) },
        admission_diagnoses: admission ? this.noteOut(admission).diagnoses : [],
        note: this.noteOut(current),
        author_rethus: db.rethus.get(current.author_id) ?? null,
      })
    }

    throw notFound()
  }

  private validPatient(input: Partial<Patient>): Omit<Patient, 'id' | 'updated_at'> {
    const t = (v: unknown) => (typeof v === 'string' && v.trim() ? v.trim() : null)
    const document_number = (t(input.document_number) ?? '').toUpperCase()
    if (!DOCUMENT_TYPES.some(([c]) => c === input.document_type)) throw bad('Tipo de documento inválido')
    if (!/^[A-Z0-9-]{4,20}$/.test(document_number)) throw bad('Número de documento inválido', '4 a 20 letras, números o guiones')
    if (!t(input.first_name) || !t(input.first_surname)) throw bad('Faltan el nombre o el primer apellido')
    if (!input.birth_date || Number.isNaN(Date.parse(input.birth_date)) || Date.parse(input.birth_date) > Date.now()) throw bad('Fecha de nacimiento inválida')
    if (!['M', 'F', 'I'].includes(input.sex ?? '')) throw bad('Sexo inválido', 'M, F o I')
    return {
      document_type: input.document_type!,
      document_number,
      first_name: t(input.first_name)!,
      middle_name: t(input.middle_name),
      first_surname: t(input.first_surname)!,
      second_surname: t(input.second_surname),
      birth_date: input.birth_date,
      sex: input.sex as Patient['sex'],
      country_code: t(input.country_code) ?? 'CO',
      municipality_code: t(input.municipality_code),
      address: t(input.address),
      phone: t(input.phone),
      email: t(input.email),
    }
  }
}

let api: DemoApi | null = null

/** fetch de la demo: lo usa el cliente de la API cuando VITE_DEMO=true. */
export async function demoFetch(input: Request): Promise<Response> {
  if (!api) {
    const db = new Store()
    api = new DemoApi(db)
    seed(db, api)
  }
  return api.handle(input)
}
