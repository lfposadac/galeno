import type { Schemas } from '../api/client'
import { t } from '../i18n'

const num = (x: number) => x.toLocaleString('es-CO', { maximumFractionDigits: 4 })

export const areaLabel = (a: string) =>
  ({ hematology: t('Hematología'), chemistry: t('Química'), urinalysis: t('Uroanálisis'), immunology: t('Inmunología'), microbiology: t('Microbiología') })[a] ?? a

export const sampleStatusLabel = (s: string) =>
  ({ received: t('Recibida'), rejected: t('Rechazada'), preliminary: t('Resultado preliminar'), validated: t('Validado') })[s] ?? s

export function rangeText(r?: { low?: number | null; high?: number | null } | null) {
  if (!r || (r.low == null && r.high == null)) return '—'
  if (r.low != null && r.high != null) return `${num(r.low)} – ${num(r.high)}`
  return r.low != null ? `≥ ${num(r.low)}` : `≤ ${num(r.high!)}`
}

export function formatValue(v: Schemas['LabValue']) {
  if (v.numeric_value == null) return v.text_value ?? ''
  return `${num(v.numeric_value)}${v.unit ? ` ${v.unit}` : ''}`
}

/** Marca de un valor: por texto y color, nunca solo por color. */
export function FlagTag({ flag }: { flag: string | null }) {
  if (!flag || flag === 'N') return null
  const label = { LL: t('Crítico bajo'), L: t('Bajo'), H: t('Alto'), HH: t('Crítico alto') }[flag] ?? flag
  return <span className={flag === 'LL' || flag === 'HH' ? 'tag danger' : 'tag warn'}>{label}</span>
}
