import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useEffect, useMemo, useRef } from 'react'
import { api, ApiError, ok, siteHeader } from '../api/client'
import { useAuth } from '../auth/AuthContext'
import { t } from '../i18n'
import { ErrorBox } from '../ui/ui'

/**
 * Foto del paciente. Se pide con el token de la sesión (no es una URL pública)
 * y se muestra desde un blob en memoria, que se libera al salir.
 */
export function PatientPhoto({ patientId, hasPhoto, size = 64 }: { patientId: string; hasPhoto: boolean; size?: number }) {
  const { site } = useAuth()
  const photo = useQuery({
    queryKey: ['photo', site, patientId],
    enabled: hasPhoto,
    staleTime: Infinity,
    queryFn: async () => {
      const r = await api.GET('/v1/patients/{id}/photo', { params: { header: siteHeader(), path: { id: patientId } }, parseAs: 'blob' })
      if (!r.response.ok || !r.data) throw new ApiError(r.response.status, { title: t('No se pudo cargar la foto') })
      return r.data
    },
  })
  const url = useMemo(() => (photo.data ? URL.createObjectURL(photo.data) : null), [photo.data])
  useEffect(() => () => {
    if (url) URL.revokeObjectURL(url)
  }, [url])

  const style = { width: size, height: size }
  if (!hasPhoto || !url) {
    return (
      <span className="photo empty" style={style} role="img" aria-label={t('Sin foto')}>
        <svg viewBox="0 0 24 24" aria-hidden="true">
          <circle cx="12" cy="9" r="4" />
          <path d="M4 21c1.5-4 4.5-6 8-6s6.5 2 8 6" />
        </svg>
      </span>
    )
  }
  return <img className="photo" style={style} src={url} alt={t('Foto del paciente')} />
}

/** Tomar, cambiar o quitar la foto (admisiones). En el celular abre la cámara. */
export function PhotoControls({ patientId, hasPhoto, allowed }: { patientId: string; hasPhoto: boolean; allowed: boolean }) {
  const { site } = useAuth()
  const client = useQueryClient()
  const input = useRef<HTMLInputElement>(null)
  const params = { header: siteHeader(), path: { id: patientId } }
  const refresh = () => {
    void client.invalidateQueries({ queryKey: ['photo', site, patientId] })
    void client.invalidateQueries({ queryKey: ['patient', site, patientId] })
    void client.invalidateQueries({ queryKey: ['encounter'] })
  }
  const upload = useMutation({
    mutationFn: async (file: File) => {
      if (file.type !== 'image/jpeg' && file.type !== 'image/png') throw new ApiError(415, { title: t('Sube una foto JPEG o PNG') })
      if (file.size > 5 * 1024 * 1024) throw new ApiError(413, { title: t('La foto es muy pesada'), detail: t('Máximo 5 MB') })
      ok(await api.PUT('/v1/patients/{id}/photo', {
        params,
        body: file as unknown as string,
        bodySerializer: (b: unknown) => b as File,
        headers: { 'Content-Type': file.type },
      }))
    },
    onSuccess: refresh,
  })
  const remove = useMutation({
    mutationFn: async () => ok(await api.DELETE('/v1/patients/{id}/photo', { params })),
    onSuccess: refresh,
  })
  return (
    <div className="photo-controls">
      <input ref={input} type="file" accept="image/jpeg,image/png" capture="user" className="sr-only" tabIndex={-1}
        aria-label={t('Foto del paciente')}
        onChange={(e) => {
          const f = e.target.files?.[0]
          if (f) upload.mutate(f)
          e.target.value = ''
        }} />
      {allowed ? (
        <button type="button" disabled={upload.isPending} onClick={() => input.current?.click()}>
          {hasPhoto ? t('Cambiar foto') : t('Tomar foto')}
        </button>
      ) : (
        <span className="hint">{t('Para tomar la foto, registra abajo la autorización del paciente. Es opcional.')}</span>
      )}
      {hasPhoto && (
        <button type="button" className="link" disabled={remove.isPending} onClick={() => remove.mutate()}>
          {t('Quitar foto')}
        </button>
      )}
      <ErrorBox error={upload.error ?? remove.error} />
    </div>
  )
}
