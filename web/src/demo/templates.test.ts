// @vitest-environment node
import { readFileSync } from 'node:fs'
import { describe, expect, it } from 'vitest'
import { fillTemplate, TEMPLATES } from './templates'

describe('modelos de historia de la demo', () => {
  it('son los mismos de la migración del servidor', () => {
    const sql = readFileSync(new URL('../../../internal/platform/database/migrations/0014_note_templates.sql', import.meta.url), 'utf8')
    for (const t of TEMPLATES) {
      const start = sql.indexOf(`('${t.code}', ${t.version}, '${t.name}'`)
      expect(start, t.code).toBeGreaterThan(-1)
      const block = sql.slice(start, sql.indexOf("]')", start))
      for (const f of t.fields) expect(block, `${t.code}.${f.key}`).toContain(`"key": "${f.key}"`)
      expect(block.match(/"key":/g)?.length).toBe(t.fields.length)
    }
  })

  it('validan y calculan como el servidor', () => {
    const general = TEMPLATES.find((t) => t.code === 'medicina-general')!
    const err = (title: string) => new Error(title)
    const ok = fillTemplate(general, { weight_kg: '70', height_cm: '175', systolic_mmhg: '120', diastolic_mmhg: '80', heart_rate: '72', tobacco: 'No fuma', bmi: '10' }, err)
    expect(ok).toMatchObject({ bmi: '22.9', map_mmhg: '93' })
    expect(() => fillTemplate(general, { weight_kg: '70' }, err)).toThrow('Falta')
    expect(() => fillTemplate(general, { ...ok, systolic_mmhg: '900' }, err)).toThrow('fuera de rango')
    expect(() => fillTemplate(general, { ...ok, tobacco: 'A veces' }, err)).toThrow('opción inválida')
  })
})
