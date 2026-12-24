import { describe, expect, it } from 'vitest'
import { ageOn } from './PatientBanner'

describe('ageOn', () => {
  it('cuenta los años cumplidos, no los del calendario', () => {
    expect(ageOn('1990-05-01', new Date(2026, 3, 30))).toBe(35)
    expect(ageOn('1990-05-01', new Date(2026, 4, 1))).toBe(36)
    expect(ageOn('2026-12-24', new Date(2026, 11, 24))).toBe(0)
  })
})
