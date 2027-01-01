import type { Schemas } from '../api/client'

type Row = Schemas['SismedRow']

const HEADER = ['mes', 'cum', 'registro_invima', 'codigo', 'producto', 'unidad', 'unidades_compradas', 'valor_compras',
  'costo_unitario_minimo', 'costo_unitario_maximo', 'unidades_entregadas', 'valor_entregado_al_costo']

/** Celda CSV: entre comillas si hace falta y con apóstrofo si abriría una fórmula. */
function cell(v: string | number | null) {
  let s = v === null ? '' : String(v)
  if (typeof v === 'string' && /^[=+\-@\t\r]/.test(s)) s = `'${s}`
  return /[",\n\r]/.test(s) ? `"${s.replace(/"/g, '""')}"` : s
}

/** El mismo CSV que GET /v1/reports/sismed?format=csv. */
export function sismedCsv(rows: Row[]) {
  const lines = [HEADER.join(',')]
  for (const r of rows) {
    lines.push([r.month, r.cum, r.invima, r.code, r.name, r.unit, r.purchased_units, r.purchase_value, r.min_unit_cost, r.max_unit_cost,
      r.dispensed_units, r.dispensed_value].map(cell).join(','))
  }
  return lines.join('\n') + '\n'
}
