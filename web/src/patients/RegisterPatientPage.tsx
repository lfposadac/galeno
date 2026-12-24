import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useNavigate } from 'react-router'
import { api, siteHeader, unwrap, type Schemas } from '../api/client'
import { t } from '../i18n'
import { PageHead } from '../ui/ui'
import { PatientForm } from './PatientForm'

export function RegisterPatientPage() {
  const navigate = useNavigate()
  const client = useQueryClient()
  const save = useMutation({
    mutationFn: async (body: Schemas['PatientInput']) =>
      unwrap(await api.POST('/v1/patients', { params: { header: siteHeader() }, body })),
    onSuccess: (p) => {
      void client.invalidateQueries({ queryKey: ['patients'] })
      void navigate(`/patients/${p.id}`)
    },
  })
  return (
    <section>
      <PageHead title={t('Registrar paciente')} />
      <PatientForm submitLabel={t('Registrar')} pending={save.isPending} error={save.error} onSubmit={(v) => save.mutate(v)} />
    </section>
  )
}
