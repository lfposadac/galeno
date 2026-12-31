import { useMutation } from '@tanstack/react-query'
import { useState } from 'react'
import { useNavigate } from 'react-router'
import { api, siteHeader, unwrap } from '../api/client'
import { t } from '../i18n'
import { ErrorBox, Field } from '../ui/ui'

/**
 * Busca una atención por el número de ingreso. Un lector de códigos de barras
 * escribe el número y oprime Enter, así que escanear la manilla abre la atención.
 */
export function AdmissionSearch() {
  const navigate = useNavigate()
  const [number, setNumber] = useState('')
  const find = useMutation({
    mutationFn: async (n: string) =>
      unwrap(await api.GET('/v1/admissions/{number}', { params: { header: siteHeader(), path: { number: n } } })),
    onSuccess: (e) => void navigate(`/encounters/${e.id}`),
  })
  return (
    <form className="row compact" aria-label={t('Buscar por número de ingreso')}
      onSubmit={(ev) => { ev.preventDefault(); find.mutate(number.trim().toUpperCase()) }}>
      <Field label={t('Número de ingreso')} hint={t('Escribe o escanea la manilla')}>
        <input value={number} onChange={(ev) => setNumber(ev.target.value)} autoComplete="off" spellCheck={false}
          placeholder="SEDE-2026-000123" required />
      </Field>
      <button type="submit" disabled={find.isPending}>
        {t('Buscar')}
      </button>
      <ErrorBox error={find.error} />
    </form>
  )
}
