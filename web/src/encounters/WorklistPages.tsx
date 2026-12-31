import { useQuery } from '@tanstack/react-query'
import { api, siteHeader, unwrap } from '../api/client'
import { useAuth } from '../auth/AuthContext'
import { t } from '../i18n'
import { ErrorBox, Loading, PageHead } from '../ui/ui'
import { AdmissionSearch } from './AdmissionSearch'
import { EncounterList } from './EncounterList'

/** Atenciones abiertas en las que estoy en el equipo. */
export function MyEncountersPage() {
  const { site } = useAuth()
  const q = useQuery({
    queryKey: ['encounters', site, 'mine'],
    queryFn: async () => unwrap(await api.GET('/v1/encounters/mine', { params: { header: siteHeader() } })),
  })
  return (
    <section>
      <PageHead title={t('Mis atenciones')} />
      <AdmissionSearch />
      <ErrorBox error={q.error} />
      {q.isPending ? <Loading /> : q.data && <EncounterList items={q.data} />}
    </section>
  )
}

/** Atenciones abiertas de la sede (admisiones). */
export function SiteEncountersPage() {
  const { site } = useAuth()
  const q = useQuery({
    queryKey: ['encounters', site, 'all'],
    queryFn: async () => unwrap(await api.GET('/v1/encounters', { params: { header: siteHeader() } })),
  })
  return (
    <section>
      <PageHead title={t('Atenciones abiertas')} />
      <p className="hint">{t('Para abrir una atención, busca al paciente y entra a su ficha.')}</p>
      <AdmissionSearch />
      <ErrorBox error={q.error} />
      {q.isPending ? <Loading /> : q.data && <EncounterList items={q.data} />}
    </section>
  )
}
