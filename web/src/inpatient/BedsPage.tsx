import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { Link } from 'react-router'
import { api, siteHeader, unwrap } from '../api/client'
import type { components } from '../api/schema'
import { useAuth } from '../auth/AuthContext'
import { formatDateTime, t } from '../i18n'
import { Empty, ErrorBox, Field, Loading, PageHead } from '../ui/ui'
import { bedStateLabel, CARE_TYPES, careTypeLabel, complexityLabel } from './labels'

type Bed = components['schemas']['Bed']
type Ward = components['schemas']['Ward']
type WardInput = Pick<Ward, 'code' | 'name' | 'care_type' | 'complexity'>

export function useBeds() {
  const { site } = useAuth()
  return useQuery({
    queryKey: ['beds', site],
    queryFn: async () => unwrap(await api.GET('/v1/beds', { params: { header: siteHeader() } })),
  })
}

export function useWards() {
  const { site } = useAuth()
  return useQuery({
    queryKey: ['wards', site],
    queryFn: async () => unwrap(await api.GET('/v1/wards', { params: { header: siteHeader() } })),
  })
}

// Mapa de camas: cada unidad con sus camas, el estado de cada una y quién la
// ocupa. Lo que sigue a "ocupada" es solo para ubicar al paciente.
export function BedsPage() {
  const { can } = useAuth()
  const beds = useBeds()
  const wards = useWards()
  const [setup, setSetup] = useState(false)
  const list = beds.data ?? []
  const count = (s: string) => list.filter((b) => b.active && b.state === s).length

  return (
    <section>
      <PageHead
        title={t('Camas')}
        actions={can('admissions.manage') && (
          <button type="button" aria-expanded={setup} onClick={() => setSetup(!setup)}>
            {t('Unidades y camas')}
          </button>
        )}
      />
      {setup && wards.data && <Setup wards={wards.data} />}
      <ErrorBox error={beds.error ?? wards.error} />
      {beds.isPending || wards.isPending ? (
        <Loading />
      ) : wards.data?.length === 0 ? (
        <Empty>{t('La sede aún no tiene unidades de hospitalización ni de observación.')}</Empty>
      ) : (
        <>
          <p className="lede">
            {t('{o} ocupadas, {a} disponibles, {c} en desinfección y {m} en mantenimiento.', {
              o: count('occupied'), a: count('available'), c: count('cleaning'), m: count('maintenance'),
            })}
          </p>
          {wards.data?.map((w) => <WardBlock key={w.id} ward={w} beds={list.filter((b) => b.ward_id === w.id)} />)}
        </>
      )}
    </section>
  )
}

function WardBlock({ ward, beds }: { ward: Ward; beds: Bed[] }) {
  const busy = beds.filter((b) => b.state === 'occupied').length
  return (
    <div className="ward">
      <div className="ward-head">
        <h2 className="flat">{ward.name}</h2>
        <p>
          {[ward.code, careTypeLabel(ward.care_type) !== ward.name && careTypeLabel(ward.care_type), complexityLabel(ward.complexity),
            t('{o} de {n} ocupadas', { o: busy, n: beds.length })].filter(Boolean).join(' · ')}
        </p>
      </div>
      {beds.length === 0 ? (
        <p className="hint">{t('Sin camas.')}</p>
      ) : (
        <ul className="bed-grid">
          {beds.map((b) => <BedTile key={b.id} bed={b} />)}
        </ul>
      )}
    </div>
  )
}

const NEXT: Record<string, { state: 'available' | 'cleaning' | 'maintenance'; label: () => string }[]> = {
  available: [{ state: 'maintenance', label: () => t('A mantenimiento') }],
  cleaning: [{ state: 'available', label: () => t('Lista para usar') }],
  maintenance: [{ state: 'available', label: () => t('Habilitar') }],
}

function BedTile({ bed }: { bed: Bed }) {
  const { can } = useAuth()
  const client = useQueryClient()
  const change = useMutation({
    mutationFn: async (state: 'available' | 'cleaning' | 'maintenance') =>
      unwrap(await api.POST('/v1/beds/{id}/state', { params: { header: siteHeader(), path: { id: bed.id } }, body: { state } })),
    onSuccess: () => void client.invalidateQueries({ queryKey: ['beds'] }),
  })
  const o = bed.occupant
  return (
    <li className={`bed ${bed.state}`}>
      <div className="bed-top">
        <strong className="bed-code">{bed.code}</strong>
        <span className="bed-state">{bedStateLabel(bed.state)}</span>
      </div>
      {o ? (
        <>
          <Link to={`/encounters/${o.encounter_id}`} className="bed-patient">{o.full_name}</Link>
          <span className="sub">{o.document_type} {o.document_number}</span>
          <span className="sub">{t('Desde {when}', { when: formatDateTime(o.since) })}</span>
        </>
      ) : (
        <span className="sub">{t('Desde {when}', { when: formatDateTime(bed.state_changed_at) })}</span>
      )}
      {can('admissions.manage') && NEXT[bed.state]?.map((n) => (
        <button key={n.state} type="button" className="link" disabled={change.isPending} onClick={() => change.mutate(n.state)}>
          {n.label()}
        </button>
      ))}
      <ErrorBox error={change.error} />
    </li>
  )
}

function Setup({ wards }: { wards: Ward[] }) {
  const client = useQueryClient()
  const [ward, setWard] = useState<WardInput>({ code: '', name: '', care_type: 'adult', complexity: 'medium' })
  const [bed, setBed] = useState({ ward_id: '', code: '', room: '' })
  const createWard = useMutation({
    mutationFn: async () => unwrap(await api.POST('/v1/wards', { params: { header: siteHeader() }, body: ward })),
    onSuccess: (w) => {
      setWard({ code: '', name: '', care_type: 'adult', complexity: 'medium' })
      setBed({ ...bed, ward_id: w.id })
      void client.invalidateQueries({ queryKey: ['wards'] })
    },
  })
  const createBed = useMutation({
    mutationFn: async () =>
      unwrap(await api.POST('/v1/beds', { params: { header: siteHeader() }, body: { ward_id: bed.ward_id, code: bed.code, room: bed.room || null } })),
    onSuccess: () => {
      setBed({ ...bed, code: '' })
      void client.invalidateQueries({ queryKey: ['beds'] })
    },
  })
  return (
    <div className="panel">
      <form aria-label={t('Nueva unidad')} onSubmit={(e) => { e.preventDefault(); createWard.mutate() }}>
        <h2 className="flat">{t('Nueva unidad')}</h2>
        <div className="row">
          <Field label={t('Código')} hint={t('Mayúsculas, números y guiones')}>
            <input required pattern="[A-Za-z0-9\-]{1,20}" value={ward.code} onChange={(e) => setWard({ ...ward, code: e.target.value })} />
          </Field>
          <Field label={t('Nombre')}>
            <input required minLength={2} maxLength={120} value={ward.name} onChange={(e) => setWard({ ...ward, name: e.target.value })} />
          </Field>
          <Field label={t('Tipo de cuidado')}>
            <select value={ward.care_type} onChange={(e) => setWard({ ...ward, care_type: e.target.value as WardInput['care_type'] })}>
              {CARE_TYPES.map((c) => <option key={c} value={c}>{careTypeLabel(c)}</option>)}
            </select>
          </Field>
          <Field label={t('Complejidad')}>
            <select value={ward.complexity} onChange={(e) => setWard({ ...ward, complexity: e.target.value as WardInput['complexity'] })}>
              {(['low', 'medium', 'high'] as const).map((c) => <option key={c} value={c}>{complexityLabel(c)}</option>)}
            </select>
          </Field>
        </div>
        <ErrorBox error={createWard.error} />
        <button type="submit" disabled={createWard.isPending}>{t('Crear unidad')}</button>
      </form>
      <form aria-label={t('Nueva cama')} onSubmit={(e) => { e.preventDefault(); createBed.mutate() }}>
        <h2>{t('Nueva cama')}</h2>
        <div className="row">
          <Field label={t('Unidad')}>
            <select required value={bed.ward_id} onChange={(e) => setBed({ ...bed, ward_id: e.target.value })}>
              <option value="">{t('Elige…')}</option>
              {wards.map((w) => <option key={w.id} value={w.id}>{w.name}</option>)}
            </select>
          </Field>
          <Field label={t('Código de la cama')}>
            <input required pattern="[A-Za-z0-9\-]{1,20}" value={bed.code} onChange={(e) => setBed({ ...bed, code: e.target.value })} />
          </Field>
          <Field label={t('Habitación')} hint={t('Opcional')}>
            <input maxLength={40} value={bed.room} onChange={(e) => setBed({ ...bed, room: e.target.value })} />
          </Field>
        </div>
        <ErrorBox error={createBed.error} />
        <button type="submit" disabled={createBed.isPending}>{t('Crear cama')}</button>
      </form>
    </div>
  )
}
