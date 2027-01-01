import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState, type FormEvent } from 'react'
import { Link } from 'react-router'
import { api, siteHeader, unwrap } from '../api/client'
import { useAuth } from '../auth/AuthContext'
import { bogotaDate, formatTime, t } from '../i18n'
import { Empty, ErrorBox, Field, Loading } from '../ui/ui'
import { priorityLabel, surgeryRoleLabel, surgeryStatusLabel, useSurgeryBoard, useSurgeryRooms, type Surgery } from './api'

// Tablero de cirugías del día por sala. Admisiones programa y configura salas;
// quien lee pacientes ve quién se opera, dónde y con quién.
export function SurgeryBoardPage() {
  const { can } = useAuth()
  const [day, setDay] = useState(bogotaDate())
  const rooms = useSurgeryRooms()
  const board = useSurgeryBoard(day)
  const [panel, setPanel] = useState<'schedule' | 'room' | null>(null)
  const admit = can('admissions.manage')
  const byRoom = (id: string) => (board.data ?? []).filter((g) => g.room_id === id)

  return (
    <section>
      <div className="page-head">
        <h1>{t('Cirugía')}</h1>
        {admit && !panel && (
          <div className="actions">
            <button type="button" onClick={() => setPanel('room')}>{t('Nueva sala')}</button>
            <button type="button" className="primary" onClick={() => setPanel('schedule')} disabled={!rooms.data?.some((r) => r.active)}>
              {t('Programar cirugía')}
            </button>
          </div>
        )}
      </div>
      <div className="row compact">
        <Field label={t('Día')}>
          <input type="date" value={day} onChange={(e) => e.target.value && setDay(e.target.value)} />
        </Field>
      </div>
      {panel === 'room' && <RoomForm onDone={() => setPanel(null)} />}
      {panel === 'schedule' && <ScheduleForm day={day} onDone={() => setPanel(null)} />}
      <ErrorBox error={rooms.error ?? board.error} />
      {rooms.isPending || board.isPending ? <Loading /> : (rooms.data ?? []).length === 0 ? (
        <Empty>{t('La sede aún no tiene salas de cirugía.')}</Empty>
      ) : (
        <div className="or-board">
          {rooms.data!.filter((r) => r.active).map((r) => (
            <section key={r.id} className="or-room" aria-label={r.name}>
              <h2 className="flat">{r.code} <span className="sub">{r.name}</span></h2>
              {byRoom(r.id).length === 0 ? <p className="sub">{t('Sin cirugías este día.')}</p> : (
                <ol className="or-list">{byRoom(r.id).map((g) => <SurgeryCard key={g.id} g={g} />)}</ol>
              )}
            </section>
          ))}
        </div>
      )}
    </section>
  )
}

function SurgeryCard({ g }: { g: Surgery }) {
  const surgeon = g.team?.find((m) => m.role === 'surgeon')
  return (
    <li className={`or-case ${g.status}`}>
      <div className="or-time">
        <strong>{formatTime(g.scheduled_start)}</strong>
        <span className="sub">{formatTime(g.scheduled_end)}</span>
      </div>
      <div>
        <Link to={`/surgeries/${g.id}`}><strong>{g.patient_name}</strong></Link>
        <span className="sub">{g.procedures?.map((p) => p.description).join(' · ')}</span>
        <span className="sub">{surgeon ? `${surgeryRoleLabel('surgeon')}: ${surgeon.full_name}` : ''}</span>
      </div>
      <div className="or-state">
        <span>{surgeryStatusLabel(g.status)}</span>
        {g.priority !== 'elective' && <span className="sub">{priorityLabel(g.priority)}</span>}
      </div>
    </li>
  )
}

function RoomForm({ onDone }: { onDone: () => void }) {
  const client = useQueryClient()
  const [code, setCode] = useState('')
  const [name, setName] = useState('')
  const [hours, setHours] = useState('12')
  const save = useMutation({
    mutationFn: async () => unwrap(await api.POST('/v1/surgery-rooms', { params: { header: siteHeader() }, body: { code, name, hours_per_day: Number(hours) } })),
    onSuccess: () => {
      void client.invalidateQueries({ queryKey: ['surgery-rooms'] })
      onDone()
    },
  })
  return (
    <form className="panel" onSubmit={(e) => { e.preventDefault(); save.mutate() }}>
      <h2 className="flat">{t('Nueva sala')}</h2>
      <div className="row">
        <Field label={t('Código')}><input required maxLength={20} value={code} onChange={(e) => setCode(e.target.value)} /></Field>
        <Field label={t('Nombre')}><input required minLength={2} maxLength={120} value={name} onChange={(e) => setName(e.target.value)} /></Field>
        <Field label={t('Horas de funcionamiento al día')}><input type="number" min={1} max={24} value={hours} onChange={(e) => setHours(e.target.value)} /></Field>
      </div>
      <div className="actions">
        <button type="submit" className="primary" disabled={save.isPending}>{t('Crear sala')}</button>
        <button type="button" onClick={onDone}>{t('Cancelar')}</button>
      </div>
      <ErrorBox error={save.error} />
    </form>
  )
}

const roles = ['surgeon', 'assistant', 'anesthesiologist', 'instrument', 'circulating'] as const

function ScheduleForm({ day, onDone }: { day: string; onDone: () => void }) {
  const client = useQueryClient()
  const { site } = useAuth()
  const rooms = useSurgeryRooms()
  const encounters = useQuery({
    queryKey: ['encounters', site],
    queryFn: async () => unwrap(await api.GET('/v1/encounters', { params: { header: siteHeader() } })),
  })
  const clinicians = useQuery({
    queryKey: ['clinicians', site],
    queryFn: async () => unwrap(await api.GET('/v1/clinicians', { params: { header: siteHeader() } })),
  })
  const [encounter, setEncounter] = useState('')
  const [room, setRoom] = useState('')
  const [time, setTime] = useState('07:00')
  const [minutes, setMinutes] = useState('90')
  const [priority, setPriority] = useState<'elective' | 'urgent' | 'emergency'>('elective')
  const [dx, setDx] = useState('')
  const [procedures, setProcedures] = useState('')
  const [team, setTeam] = useState<Record<string, string>>({})
  const save = useMutation({
    mutationFn: async () => unwrap(await api.POST('/v1/surgeries', {
      params: { header: siteHeader() },
      body: {
        encounter_id: encounter, room_id: room, priority, scheduled_start: new Date(`${day}T${time}:00-05:00`).toISOString(),
        duration_minutes: Number(minutes), pre_diagnosis: dx,
        procedures: procedures.split(/[\s,;]+/).map((x) => x.trim()).filter(Boolean),
        team: Object.entries(team).filter(([, u]) => u).map(([role, user_id]) => ({ user_id, role: role as 'surgeon' })),
      },
    })),
    onSuccess: () => {
      void client.invalidateQueries({ queryKey: ['surgeries'] })
      onDone()
    },
  })
  const submit = (e: FormEvent) => {
    e.preventDefault()
    save.mutate()
  }
  const open = (encounters.data ?? []).filter((e) => e.scope !== 'outpatient')
  return (
    <form className="panel" onSubmit={submit} aria-label={t('Programar cirugía')}>
      <h2 className="flat">{t('Programar cirugía')}</h2>
      <div className="fur-grid">
        <Field label={t('Paciente y atención')}>
          <select required value={encounter} onChange={(e) => setEncounter(e.target.value)}>
            <option value="">{t('Elige…')}</option>
            {open.map((e) => <option key={e.id} value={e.id}>{e.patient.full_name} · {e.admission_number}</option>)}
          </select>
        </Field>
        <Field label={t('Sala')}>
          <select required value={room} onChange={(e) => setRoom(e.target.value)}>
            <option value="">{t('Elige…')}</option>
            {rooms.data?.filter((r) => r.active).map((r) => <option key={r.id} value={r.id}>{r.code} · {r.name}</option>)}
          </select>
        </Field>
        <Field label={t('Hora de inicio')}><input type="time" required value={time} onChange={(e) => setTime(e.target.value)} /></Field>
        <Field label={t('Duración (minutos)')}><input type="number" required min={15} max={1440} step={5} value={minutes} onChange={(e) => setMinutes(e.target.value)} /></Field>
        <Field label={t('Prioridad')}>
          <select value={priority} onChange={(e) => setPriority(e.target.value as 'elective')}>
            {(['elective', 'urgent', 'emergency'] as const).map((p) => <option key={p} value={p}>{priorityLabel(p)}</option>)}
          </select>
        </Field>
        <Field label={t('Diagnóstico prequirúrgico (CIE-10)')}><input required value={dx} onChange={(e) => setDx(e.target.value)} placeholder="K358" /></Field>
        <Field label={t('Procedimientos (CUPS)')} hint={t('Uno o varios códigos separados por espacio')}>
          <input required value={procedures} onChange={(e) => setProcedures(e.target.value)} placeholder="472101" />
        </Field>
      </div>
      <fieldset className="fur-section">
        <legend>{t('Equipo quirúrgico')}</legend>
        <div className="fur-grid">
          {roles.map((r) => (
            <Field key={r} label={surgeryRoleLabel(r)}>
              <select required={r === 'surgeon'} value={team[r] ?? ''} onChange={(e) => setTeam((x) => ({ ...x, [r]: e.target.value }))}>
                <option value="">{r === 'surgeon' ? t('Elige…') : t('Nadie')}</option>
                {clinicians.data?.map((c) => <option key={c.user_id} value={c.user_id}>{c.full_name}</option>)}
              </select>
            </Field>
          ))}
        </div>
      </fieldset>
      <div className="actions">
        <button type="submit" className="primary" disabled={save.isPending}>{t('Programar')}</button>
        <button type="button" onClick={onDone}>{t('Cancelar')}</button>
      </div>
      <ErrorBox error={save.error} />
    </form>
  )
}
