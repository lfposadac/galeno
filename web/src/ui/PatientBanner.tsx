import type { ReactNode } from 'react'
import { formatDate, t } from '../i18n'

/** Años cumplidos a una fecha civil (AAAA-MM-DD). */
export function ageOn(birth: string, today = new Date()): number {
  const [y, m, d] = birth.split('-').map(Number) as [number, number, number]
  let age = today.getFullYear() - y
  if (today.getMonth() + 1 < m || (today.getMonth() + 1 === m && today.getDate() < d)) age--
  return age
}

const sexLabel = (s: string) => ({ F: t('Femenino'), M: t('Masculino'), I: t('Indeterminado') })[s] ?? s

/**
 * Banda del paciente: fija arriba mientras se lee o se escribe su historia,
 * para que nunca haya duda de a quién pertenece lo que está en pantalla. Es el
 * patrón de seguridad de los sistemas clínicos (NHS, Oracle Health, Epic).
 */
export function PatientBanner(props: {
  name: string
  documentType: string
  documentNumber: string
  birthDate?: string
  sex?: string
  children?: ReactNode
}) {
  return (
    <section className="patient-banner" aria-label={t('Paciente')}>
      <div className="who">
        <h1>{props.name}</h1>
        <dl>
          <div>
            <dt>{t('Documento')}</dt>
            <dd>
              {props.documentType} {props.documentNumber}
            </dd>
          </div>
          {props.birthDate && (
            <div>
              <dt>{t('Edad')}</dt>
              <dd>
                {t('{n} años', { n: ageOn(props.birthDate) })} <span className="soft">({formatDate(props.birthDate)})</span>
              </dd>
            </div>
          )}
          {props.sex && (
            <div>
              <dt>{t('Sexo')}</dt>
              <dd>{sexLabel(props.sex)}</dd>
            </div>
          )}
        </dl>
      </div>
      {props.children && <div className="context">{props.children}</div>}
    </section>
  )
}
