import { readdirSync, readFileSync, statSync } from 'node:fs'
import { join } from 'node:path'
import { describe, expect, it } from 'vitest'
import { en } from './en'
import { setLang, t } from './index'

function sources(dir: string): string[] {
  return readdirSync(dir).flatMap((f) => {
    const p = join(dir, f)
    if (statSync(p).isDirectory()) return sources(p)
    return /\.tsx?$/.test(f) && !f.endsWith('.test.ts') ? [p] : []
  })
}

const keys = new Set(
  sources(join(__dirname, '..')).flatMap((f) =>
    [...readFileSync(f, 'utf8').matchAll(/\bt\(\s*'((?:[^'\\]|\\.)*)'/g)].map((m) => m[1]!.replace(/\\'/g, "'")),
  ),
)

describe('i18n', () => {
  it('todo texto visible tiene traducción al inglés', () => {
    const missing = [...keys].filter((k) => !(k in en))
    expect(missing).toEqual([])
  })

  it('no hay traducciones huérfanas', () => {
    expect(Object.keys(en).filter((k) => !keys.has(k))).toEqual([])
  })

  it('interpola variables en ambos idiomas', () => {
    setLang('en')
    expect(t('Hola, {name}', { name: 'Ana' })).toBe('Hello, Ana')
    setLang('es')
    expect(t('Hola, {name}', { name: 'Ana' })).toBe('Hola, Ana')
  })
})
