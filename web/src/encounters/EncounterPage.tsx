import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { Link, useParams } from 'react-router'
import { api, ok, siteHeader, unwrap } from '../api/client'
import { useAuth } from '../auth/AuthContext'
import { formatDateTime, t } from '../i18n'
import { NoteEditor, type EditorMode } from '../records/NoteEditor'
import { NoteView } from '../records/NoteView'
import { permissionOf, scopeLabel, teamRoleLabel, type Kind } from '../records/sections'
import { PatientBanner } from '../ui/PatientBanner'
import { Empty, ErrorBox, Field, Loading } from '../ui/ui'
import { useClinicians, useEncounter, useRecord } from './api'
import { OrdersPanel } from '../orders/OrdersPanel'
import { LabResultsPanel } from '../lab/LabResultsPanel'
import { ImagingPanel } from '../imaging/ImagingPanel'
import { TriagePanel } from './triage'
import { BedPanel } from '../inpatient/BedPanel'
import { KardexPanel } from '../records/KardexPanel'
import { ScoresPanel } from '../records/ScoresPanel'
import { SurgeriesPanel } from '../surgery/SurgeriesPanel'

const teamRoles = ['consultant', 'nursing', 'support'] as const

export function EncounterPage() {
  const { id = '' } = useParams()
  const { user, can } = useAuth()
  const client = useQueryClient()
  const encounter = useEncounter(id)
  const clinical = can('clinical.read') || can('nursing.write')
  const record = useRecord(encounter.data?.patient_id ?? '', clinical && !!encounter.data)
  const [editor, setEditor] = useState<EditorMode | null>(null)
  const [confirmClose, setConfirmClose] = useState(false)

  const close = useMutation({
    mutationFn: async () => unwrap(await api.POST('/v1/encounters/{id}/close', { params: { header: siteHeader(), path: { id } } })),
    onSuccess: (e) => {
      client.setQueryData(['encounter', e.site_id, id], e)
      void client.invalidateQueries({ queryKey: ['encounters'] })
      setConfirmClose(false)
    },
  })

  if (encounter.isPending) return <Loading />
  if (encounter.error) return <ErrorBox error={encounter.error} />
  const e = encounter.data
  const open = e.status === 'open'
  const inTeam = e.care_team.some((m) => m.user_id === user.id)
  const attending = e.care_team.some((m) => m.user_id === user.id && m.role === 'attending')
  const kinds = (['consultation', 'evolution', 'nursing'] as Kind[]).filter((k) => can(permissionOf[k]))
  const notes = record.data?.filter((n) => n.encounter_id === id) ?? []
  const writable = open && inTeam && kinds.length > 0
  // Epicrisis: una por atención, en urgencias y hospitalización. Arranca con los
  // datos de ingreso de la primera nota de consulta firmada.
  const discharges = e.scope === 'inpatient' || e.scope === 'emergency'
  const epicrisis = notes.find((n) => n.kind === 'epicrisis' && n.supersedes === null)
  const admissionNote = [...notes].reverse().find((n) => n.kind === 'consultation' && n.status === 'signed' && n.superseded_by === null)
  const prefill = admissionNote
    ? Object.fromEntries(['reason', 'current_illness', 'history', 'review_of_systems', 'vital_signs', 'physical_exam']
        .filter((k) => admissionNote.content[k]).map((k) => [k, admissionNote.content[k]!]))
    : {}
  const signedEpicrisis = notes.some((n) => n.kind === 'epicrisis' && n.status === 'signed')

  return (
    <section>
      <PatientBanner name={e.patient.full_name} documentType={e.patient.document_type} documentNumber={e.patient.document_number}
        birthDate={e.patient.birth_date} sex={e.patient.sex} patientId={e.patient_id} hasPhoto={e.patient.has_photo}>
        <span className={`status ${open ? 'open' : 'closed'}`}>{open ? t('Atención abierta') : t('Atención cerrada')}</span>
        <span>
          {e.service} · {scopeLabel(e.scope)}
        </span>
        <span className="admission">{t('Ingreso {n}', { n: e.admission_number })}</span>
      </PatientBanner>
      <div className="actionbar">
        <dl className="inline">
          <div>
            <dt>{t('Estado')}</dt>
            <dd>{open ? t('Abierta desde {when}', { when: formatDateTime(e.opened_at) }) : t('Cerrada {when}', { when: formatDateTime(e.closed_at ?? e.opened_at) })}</dd>
          </div>
          <div>
            <dt>{t('Equipo')}</dt>
            <dd>{e.care_team.map((m) => `${m.full_name} (${teamRoleLabel(m.role)})`).join(', ')}</dd>
          </div>
        </dl>
        <div className="actions">
          <Link className="button" to={`/patients/${e.patient_id}`}>{t('Datos del paciente')}</Link>
          {open && <Link className="button" to={`/encounters/${id}/wristband`}>{t('Manilla')}</Link>}
          {can('admissions.manage') && <Link className="button" to={`/encounters/${id}/accident`}>{t('Accidente o evento')}</Link>}
          {attending && open && can('clinical.write') && (
            confirmClose ? (
              <>
                <span>
                  {e.scope === 'inpatient'
                    ? t('¿Dar egreso? Se cierra la atención, se libera la cama y se envía el Resumen Digital de Atención.')
                    : t('¿Cerrar la atención? Se enviará el Resumen Digital de Atención.')}
                </span>
                <button type="button" className="primary" disabled={close.isPending} onClick={() => close.mutate()}>
                  {t('Sí, cerrar')}
                </button>
                <button type="button" onClick={() => setConfirmClose(false)}>
                  {t('No')}
                </button>
              </>
            ) : (
              <button type="button" onClick={() => setConfirmClose(true)}
                disabled={e.scope === 'inpatient' && !signedEpicrisis}
                title={e.scope === 'inpatient' && !signedEpicrisis ? t('Firma la epicrisis para dar egreso') : undefined}>
                {e.scope === 'inpatient' ? t('Dar egreso') : t('Cerrar atención')}
              </button>
            )
          )}
        </div>
      </div>
      <ErrorBox error={close.error} />
      {attending && open && e.scope === 'inpatient' && !signedEpicrisis && (
        <p className="hint">{t('Para dar egreso, escribe y firma la epicrisis.')}</p>
      )}

      {e.scope === 'emergency' && (can('clinical.read') || can('emergency.triage')) && (
        <TriagePanel encounterId={id} open={open} attendedAt={e.attended_at} />
      )}

      {(e.scope === 'inpatient' || e.scope === 'emergency') && <BedPanel encounterId={id} open={open} />}

      {can('admissions.manage') && open && <CareTeam encounterId={id} team={e.care_team} />}

      {clinical && (
        <>
          <div className="page-head sub">
            <h2>{t('Notas de esta atención')}</h2>
            <div className="actions">
              {writable && !editor && discharges && !epicrisis && can('clinical.write') && (
                <button type="button" onClick={() => setEditor({ kind: 'new', encounterId: id, kinds: ['epicrisis'], prefill })}>
                  {t('Escribir epicrisis')}
                </button>
              )}
              {writable && !editor && (
                <button type="button" className="primary" onClick={() => setEditor({ kind: 'new', encounterId: id, kinds })}>
                  {t('Nueva nota')}
                </button>
              )}
            </div>
          </div>
          {editor && <NoteEditor key={JSON.stringify(editor)} mode={editor} onDone={() => setEditor(null)} />}
          <ErrorBox error={record.error} />
          {record.isPending ? (
            <Loading />
          ) : notes.length === 0 ? (
            <Empty>{t('Aún no hay notas.')}</Empty>
          ) : (
            notes.map((n) => (
              <NoteView key={n.id} note={n} canWrite={inTeam && !editor}
                onEdit={() => setEditor({ kind: 'draft', note: n })} onAmend={() => setEditor({ kind: 'amend', note: n })} />
            ))
          )}
          {can('clinical.read') && <SurgeriesPanel encounterId={id} />}
          {discharges && can('clinical.read') && (
            <ScoresPanel encounterId={id} writable={open && inTeam && can('clinical.write')} />
          )}
          {(e.scope === 'inpatient' || e.scope === 'emergency') && (
            <KardexPanel encounterId={id} writable={open && inTeam && can('nursing.write')} />
          )}
          {can('clinical.read') && <OrdersPanel encounterId={id} patientId={e.patient_id} writable={open && inTeam} />}
          {can('clinical.read') && <LabResultsPanel patientId={e.patient_id} />}
          {can('clinical.read') && <ImagingPanel patientId={e.patient_id} />}
        </>
      )}
    </section>
  )
}

function CareTeam({ encounterId, team }: { encounterId: string; team: { user_id: string; full_name: string; role: string }[] }) {
  const client = useQueryClient()
  const clinicians = useClinicians(true)
  const [member, setMember] = useState('')
  const [role, setRole] = useState<(typeof teamRoles)[number]>('nursing')
  const path = { header: siteHeader(), path: { id: encounterId } }
  const refresh = () => client.invalidateQueries({ queryKey: ['encounter'] })
  const add = useMutation({
    mutationFn: async () => ok(await api.POST('/v1/encounters/{id}/care-team', { params: path, body: { user_id: member, role } })),
    onSuccess: () => {
      setMember('')
      void refresh()
    },
  })
  const remove = useMutation({
    mutationFn: async (user: string) =>
      ok(await api.DELETE('/v1/encounters/{id}/care-team/{user}', { params: { header: siteHeader(), path: { id: encounterId, user } } })),
    onSuccess: refresh,
  })
  const candidates = clinicians.data?.filter((c) => !team.some((m) => m.user_id === c.user_id)) ?? []

  return (
    <div className="panel">
      <h2>{t('Equipo tratante')}</h2>
      <ul className="team">
        {team.map((m) => (
          <li key={m.user_id}>
            {m.full_name} · {teamRoleLabel(m.role)}
            {m.role !== 'attending' && (
              <button type="button" className="link" disabled={remove.isPending} onClick={() => remove.mutate(m.user_id)}>
                {t('Retirar')}
              </button>
            )}
          </li>
        ))}
      </ul>
      <form className="row" aria-label={t('Sumar al equipo')} onSubmit={(ev) => { ev.preventDefault(); add.mutate() }}>
        <Field label={t('Persona')}>
          <select required value={member} onChange={(ev) => setMember(ev.target.value)}>
            <option value="">{t('Elige…')}</option>
            {candidates.map((c) => (
              <option key={c.user_id} value={c.user_id}>
                {c.full_name}
              </option>
            ))}
          </select>
        </Field>
        <Field label={t('Rol en el equipo')}>
          <select value={role} onChange={(ev) => setRole(ev.target.value as (typeof teamRoles)[number])}>
            {teamRoles.map((r) => (
              <option key={r} value={r}>
                {teamRoleLabel(r)}
              </option>
            ))}
          </select>
        </Field>
        <button type="submit" disabled={add.isPending}>
          {t('Sumar al equipo')}
        </button>
      </form>
      <ErrorBox error={add.error ?? remove.error} />
    </div>
  )
}
