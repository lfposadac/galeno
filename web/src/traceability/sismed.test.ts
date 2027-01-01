import { describe, expect, it } from 'vitest'
import { sismedCsv } from './sismed'

const row = {
  month: '2026-12', item_id: 'x', code: 'ACET', name: 'Acetaminofén 500 mg', unit: 'tableta', cum: '19900001-1', invima: 'INVIMA 2020M-0000001',
  purchased_units: 40, purchase_value: 4400, min_unit_cost: 100, max_unit_cost: 120, dispensed_units: 8, dispensed_value: 880,
}

describe('sismedCsv', () => {
  it('tiene las mismas columnas que el servidor', () => {
    const [head, line] = sismedCsv([row]).trim().split('\n')
    expect(head).toBe('mes,cum,registro_invima,codigo,producto,unidad,unidades_compradas,valor_compras,costo_unitario_minimo,costo_unitario_maximo,unidades_entregadas,valor_entregado_al_costo')
    expect(line).toBe('2026-12,19900001-1,INVIMA 2020M-0000001,ACET,Acetaminofén 500 mg,tableta,40,4400,100,120,8,880')
  })
  it('no deja pasar fórmulas ni rompe las comas', () => {
    const line = sismedCsv([{ ...row, name: '=HYPERLINK("x")', invima: null, min_unit_cost: null, unit: 'caja, 10' }]).trim().split('\n')[1]
    expect(line).toBe(`2026-12,19900001-1,,ACET,"'=HYPERLINK(""x"")","caja, 10",40,4400,,120,8,880`)
  })
})
