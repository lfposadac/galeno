import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { api, siteHeader, unwrap, type Schemas } from '../api/client'
import { useAuth } from '../auth/AuthContext'
import { formatDateTime, t } from '../i18n'
import { Empty, ErrorBox, Field, Loading } from '../ui/ui'

type Kit = Schemas['SurgeryKit']

/** Plantillas del carro quirúrgico por procedimiento CUPS, para la sede. */
export function KitsPage() {
  const { site } = useAuth()
  const kits = useQuery({
    queryKey: ['surgery-kits', site],
    queryFn: async () => unwrap(await api.GET('/v1/surgery-kits', { params: { header: siteHeader() } })),
  })
  const [editing, setEditing] = useState<Kit | 'new' | null>(null)
  return (
    <section>
      <div className="page-head">
        <h1>{t('Carros quirúrgicos')}</h1>
        {!editing && <div className="actions"><button type="button" className="primary" onClick={() => setEditing('new')}>{t('Nuevo carro')}</button></div>}
      </div>
      <p className="lead">{t('Qué insumos lleva cada procedimiento. La hoja de gastos de la cirugía parte de aquí.')}</p>
      {editing && <KitForm kit={editing === 'new' ? null : editing} onDone={() => setEditing(null)} />}
      <ErrorBox error={kits.error} />
      {kits.isPending ? <Loading /> : (kits.data ?? []).length === 0 ? <Empty>{t('La sede aún no tiene carros quirúrgicos.')}</Empty> : (
        <ul className="kits">
          {kits.data!.map((k) => (
            <li key={k.id} className="panel">
              <div className="kit-head">
                <h2 className="flat">{k.name}</h2>
                <button type="button" onClick={() => setEditing(k)}>{t('Editar')}</button>
              </div>
              <p className="sub">{k.cups_code} · {k.description} · {t('actualizó {a} el {d}', { a: k.updated_by, d: formatDateTime(k.updated_at) })}</p>
              <ul>
                {k.items.map((i) => <li key={i.item_id}>{i.name}: {i.quantity.toLocaleString('es-CO')} {i.unit}</li>)}
              </ul>
            </li>
          ))}
        </ul>
      )}
    </section>
  )
}

function KitForm({ kit, onDone }: { kit: Kit | null; onDone: () => void }) {
  const client = useQueryClient()
  const items = useQuery({
    queryKey: ['items'],
    queryFn: async () => unwrap(await api.GET('/v1/items', { params: { header: siteHeader(), query: {} } })),
  })
  const [cups, setCups] = useState(kit?.cups_code ?? '')
  const [term, setTerm] = useState('')
  const found = useQuery({
    queryKey: ['cups', term],
    enabled: !kit && term.trim().length >= 3,
    queryFn: async () => unwrap(await api.GET('/v1/reference/cups', { params: { header: siteHeader(), query: { q: term } } })),
  })
  const [name, setName] = useState(kit?.name ?? '')
  const [lines, setLines] = useState<{ item_id: string; quantity: string }[]>(
    kit?.items.map((i) => ({ item_id: i.item_id, quantity: String(i.quantity) })) ?? [{ item_id: '', quantity: '1' }])
  const save = useMutation({
    mutationFn: async () => unwrap(await api.PUT('/v1/surgery-kits/{cups}', {
      params: { header: siteHeader(), path: { cups } },
      body: { name, items: lines.filter((l) => l.item_id).map((l) => ({ item_id: l.item_id, quantity: Number(l.quantity) })) },
    })),
    onSuccess: () => { void client.invalidateQueries({ queryKey: ['surgery-kits'] }); onDone() },
  })
  const active = (items.data ?? []).filter((i) => i.active)
  return (
    <form className="panel" onSubmit={(e) => { e.preventDefault(); save.mutate() }}>
      <h2 className="flat">{kit ? t('Editar carro') : t('Nuevo carro')}</h2>
      <div className="row">
        {kit ? (
          <p><strong>{kit.cups_code}</strong> · {kit.description}</p>
        ) : (
          <Field label={t('Procedimiento CUPS')} hint={t('Escribe al menos tres letras o el código')}>
            <input list="kit-cups" required value={term} onChange={(e) => {
              setTerm(e.target.value)
              const hit = found.data?.find((c) => `${c.code} · ${c.description}` === e.target.value)
              setCups(hit?.code ?? '')
            }} />
          </Field>
        )}
        <datalist id="kit-cups">{found.data?.map((c) => <option key={c.code} value={`${c.code} · ${c.description}`} />)}</datalist>
        <Field label={t('Nombre del carro')}><input required minLength={3} maxLength={120} value={name} onChange={(e) => setName(e.target.value)} /></Field>
      </div>
      {lines.map((l, i) => (
        <div className="row receipt-line" key={i}>
          <Field label={t('Insumo')}>
            <select required value={l.item_id} onChange={(e) => setLines(lines.map((x, j) => (j === i ? { ...x, item_id: e.target.value } : x)))}>
              <option value="">{t('Elige')}</option>
              {active.map((it) => <option key={it.id} value={it.id}>{it.name} ({it.unit})</option>)}
            </select>
          </Field>
          <Field label={t('Cantidad')}>
            <input className="qty" type="number" required min={0.001} step="any" value={l.quantity}
              onChange={(e) => setLines(lines.map((x, j) => (j === i ? { ...x, quantity: e.target.value } : x)))} />
          </Field>
          {lines.length > 1 && (
            <button type="button" className="link" onClick={() => setLines(lines.filter((_, j) => j !== i))}>{t('Quitar')}</button>
          )}
        </div>
      ))}
      <div className="actions">
        <button type="button" onClick={() => setLines([...lines, { item_id: '', quantity: '1' }])}>{t('Otro insumo')}</button>
        <button type="submit" className="primary" disabled={save.isPending || !cups}>{t('Guardar carro')}</button>
        <button type="button" onClick={onDone}>{t('Cancelar')}</button>
      </div>
      <ErrorBox error={save.error ?? items.error} />
    </form>
  )
}
