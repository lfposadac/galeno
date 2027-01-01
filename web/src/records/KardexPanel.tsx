import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { api, siteHeader, unwrap } from '../api/client'
import type { components } from '../api/schema'
import { useAuth } from '../auth/AuthContext'
import { formatDateTime, formatTime, t } from '../i18n'
import { routeLabel } from '../orders/api'
import { ErrorBox, Field } from '../ui/ui'

type Item = components['schemas']['KardexItem']
type Dose = Item['doses'][number]

export const doseStateLabel = (s: string) =>
  ({ given: t('Dada'), late: t('Dada tarde'), not_given: t('No dada'), due: t('Toca ahora'), overdue: t('Atrasada'), pending: t('Pendiente') })[s] ?? s

export const omissionLabel = (r: string) =>
  ({ refused: t('El paciente la rechazó'), npo: t('En ayuno'), unavailable: t('No había el medicamento'), held: t('Suspendida por orden médica'),
    absent: t('Paciente fuera del servicio'), other: t('Otro motivo') })[r] ?? r

const reasons = ['refused', 'npo', 'unavailable', 'held', 'absent', 'other'] as const

/** Hora local para <input type="datetime-local"> (Bogotá no tiene horario de verano). */
const localInput = (d: Date) => new Date(d.getTime() - d.getTimezoneOffset() * 60_000).toISOString().slice(0, 16)

// Kárdex: las dosis de las fórmulas vigentes en la ventana de doce horas atrás
// a doce adelante. Enfermería del equipo registra cada dosis una vez; cambiarla
// deja una corrección con su motivo.
export function KardexPanel({ encounterId, writable }: { encounterId: string; writable: boolean }) {
  const { site } = useAuth()
  const kardex = useQuery({
    queryKey: ['kardex', site, encounterId],
    queryFn: async () => unwrap(await api.GET('/v1/encounters/{id}/kardex', { params: { header: siteHeader(), path: { id: encounterId } } })),
    refetchInterval: 60_000,
  })
  const [picked, setPicked] = useState<{ item: Item; dose: Dose } | null>(null)
  const items = kardex.data ?? []
  const pendingNow = items.flatMap((i) => i.doses).filter((d) => d.state === 'due' || d.state === 'overdue').length

  return (
    <div className="panel">
      <div className="panel-head">
        <h2 className="flat">{t('Kárdex')}</h2>
        {pendingNow > 0 && <span className="kardex-alert">{t('{n} dosis por registrar', { n: pendingNow })}</span>}
      </div>
      <p className="sub">{t('Dosis de las últimas doce horas y las próximas doce.')}</p>
      <ErrorBox error={kardex.error} />
      {!kardex.isPending && items.length === 0 && <p>{t('No hay fórmulas vigentes en esta atención.')}</p>}
      {items.map((it) => (
        <div key={`${it.prescription_id}-${it.line}`} className="kardex-item">
          <div className="kardex-drug">
            <strong>{it.dci} {it.concentration}</strong>
            <span className="sub">
              {it.dose} · {routeLabel(it.route)} · {t('cada {h} h', { h: it.frequency_hours })} · {t('hasta {when}', { when: formatDateTime(it.ends_at) })}
            </span>
            <span className="sub">{t('Formuló {name}', { name: it.prescriber_name })}</span>
          </div>
          {it.doses.length === 0 ? (
            <p className="sub">{t('Sin dosis en esta ventana.')}</p>
          ) : (
            <ul className="doses">
              {it.doses.map((d) => {
                const label = `${formatTime(d.scheduled_at)} · ${doseStateLabel(d.state)}`
                const body = (
                  <>
                    <span className="dose-time">{formatTime(d.scheduled_at)}</span>
                    <span className="dose-state">{doseStateLabel(d.state)}</span>
                    {d.record?.status === 'given' && <span className="dose-by">{formatTime(d.record.given_at!)}</span>}
                    {d.record?.status === 'not_given' && d.record.reason && <span className="dose-by">{omissionLabel(d.record.reason)}</span>}
                    {d.corrections > 0 && <span className="dose-by">{t('Corregida')}</span>}
                  </>
                )
                const canAct = writable
                return (
                  <li key={d.number} className={`dose ${d.state}${picked?.dose.number === d.number && picked.item === it ? ' picked' : ''}`}>
                    {canAct ? (
                      <button type="button" aria-label={label} onClick={() => setPicked({ item: it, dose: d })}>{body}</button>
                    ) : (
                      <div aria-label={label}>{body}</div>
                    )}
                  </li>
                )
              })}
            </ul>
          )}
          {picked && picked.item.prescription_id === it.prescription_id && picked.item.line === it.line && (
            <DoseForm key={picked.dose.number} item={it} dose={picked.dose} onDone={() => setPicked(null)} />
          )}
        </div>
      ))}
    </div>
  )
}

function DoseForm({ item, dose, onDone }: { item: Item; dose: Dose; onDone: () => void }) {
  const client = useQueryClient()
  const rec = dose.record
  const [status, setStatus] = useState<'given' | 'not_given'>(rec?.status ?? 'given')
  const [when, setWhen] = useState(localInput(rec?.given_at ? new Date(rec.given_at) : new Date()))
  const [amount, setAmount] = useState(rec?.dose_given ?? item.dose)
  const [reason, setReason] = useState(rec?.reason ?? '')
  const [notes, setNotes] = useState(rec?.notes ?? '')
  const [correction, setCorrection] = useState('')
  const save = useMutation({
    mutationFn: async () =>
      unwrap(await api.POST('/v1/prescriptions/{id}/items/{line}/administrations', {
        params: { header: siteHeader(), path: { id: item.prescription_id, line: item.line } },
        body: {
          dose_number: dose.number, status,
          given_at: status === 'given' ? new Date(when).toISOString() : null,
          dose_given: status === 'given' ? amount : null,
          reason: status === 'not_given' ? (reason as (typeof reasons)[number]) : null,
          notes: notes.trim() || null,
          correction_reason: rec ? correction : null,
        },
      })),
    onSuccess: () => {
      void client.invalidateQueries({ queryKey: ['kardex'] })
      onDone()
    },
  })
  return (
    <form className="dose-form" onSubmit={(e) => { e.preventDefault(); save.mutate() }}>
      <h3 className="flat">
        {rec ? t('Corregir la dosis de las {time}', { time: formatTime(dose.scheduled_at) }) : t('Registrar la dosis de las {time}', { time: formatTime(dose.scheduled_at) })}
      </h3>
      {rec && (
        <p className="sub">
          {t('Registró {name} el {when}.', { name: rec.recorded_by_name, when: formatDateTime(rec.recorded_at) })}
        </p>
      )}
      <fieldset className="choice">
        <legend>{t('¿Se administró?')}</legend>
        <label><input type="radio" name="status" checked={status === 'given'} onChange={() => setStatus('given')} /> {t('Sí, se administró')}</label>
        <label><input type="radio" name="status" checked={status === 'not_given'} onChange={() => setStatus('not_given')} /> {t('No se administró')}</label>
      </fieldset>
      <div className="row">
        {status === 'given' ? (
          <>
            <Field label={t('Hora de administración')}>
              <input type="datetime-local" required value={when} max={localInput(new Date())} onChange={(e) => setWhen(e.target.value)} />
            </Field>
            <Field label={t('Dosis administrada')}>
              <input required maxLength={60} value={amount} onChange={(e) => setAmount(e.target.value)} />
            </Field>
          </>
        ) : (
          <Field label={t('Motivo')}>
            <select required value={reason} onChange={(e) => setReason(e.target.value)}>
              <option value="">{t('Elige…')}</option>
              {reasons.map((r) => <option key={r} value={r}>{omissionLabel(r)}</option>)}
            </select>
          </Field>
        )}
        <Field label={t('Nota')}>
          <input maxLength={500} required={status === 'not_given' && reason === 'other'} value={notes} onChange={(e) => setNotes(e.target.value)} />
        </Field>
      </div>
      {rec && (
        <Field label={t('Motivo de la corrección')}>
          <input required minLength={10} maxLength={500} value={correction} onChange={(e) => setCorrection(e.target.value)} />
        </Field>
      )}
      <div className="actions">
        <button type="submit" className="primary" disabled={save.isPending}>{rec ? t('Guardar corrección') : t('Registrar')}</button>
        <button type="button" onClick={onDone}>{t('Cancelar')}</button>
      </div>
      <ErrorBox error={save.error} />
    </form>
  )
}
