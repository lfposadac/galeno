import { describe, expect, it } from 'vitest'
import { code128, encodable } from './code128'

describe('code128', () => {
  it('matches a known Code 128 B example (PJJ123C, checksum 54)', () => {
    expect(code128('PJJ123C')).toBe(
      '1101001000011101110110101101110001011011100010011100110110011100101100101110010001000110111010001101100011101011',
    )
  })

  it('starts with Start B, ends with Stop and a quiet bar, and has 11 modules per symbol', () => {
    const m = code128('PRINCIPAL-2026-000123')
    expect(m.startsWith('11010010000')).toBe(true)
    expect(m.endsWith('1100011101011')).toBe(true)
    expect(m.length).toBe(11 * (1 + 21 + 1) + 13)
  })

  it('rejects text the B set cannot carry', () => {
    expect(encodable('')).toBe(false)
    expect(encodable('Ñ')).toBe(false)
    expect(() => code128('año')).toThrow()
  })
})
