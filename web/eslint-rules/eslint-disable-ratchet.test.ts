import { mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join, resolve } from 'node:path'
import { describe, expect, it } from 'vitest'
import {
  countEslintDisables,
  countEslintDisablesInText,
  parseBaseline,
  prepareBaselineUpdate,
  ratchetFailures,
  renderBaseline,
  totalOf,
  writeBaselineUpdate,
} from './eslint-disable-ratchet.mjs'

const root = resolve(import.meta.dirname, '..')
const srcRoot = resolve(root, 'src')
const baselinePath = resolve(root, 'eslint-rules/eslint-disable-baseline.tsv')

describe('eslint-disable ratchet', () => {
  it('counts disable, disable-next-line, and disable-line only', () => {
    const text = [
      '/* eslint-disable react-hooks/set-state-in-effect */',
      '// eslint-disable-next-line react-hooks/exhaustive-deps',
      '// eslint-disable-line no-console',
      '/* eslint-enable react-hooks/set-state-in-effect */',
      'const x = 1 // not a directive',
    ].join('\n')
    expect(countEslintDisablesInText(text)).toBe(3)
  })

  it('matches the committed baseline exactly', () => {
    if (process.env.UPDATE_ESLINT_DISABLE_BASELINE === '1') {
      writeBaselineUpdate(countEslintDisables(srcRoot), baselinePath)
      return
    }
    const current = countEslintDisables(srcRoot)
    const baseline = parseBaseline(readFileSync(baselinePath, 'utf8'))
    const failures = ratchetFailures(current, baseline)
    if (failures.length > 0) {
      failures.sort()
      throw new Error(
        [
          'eslint-disable ratchet failed.',
          'Fix the lint. Do not add eslint-disable (especially react-hooks/set-state-in-effect).',
          'After you remove disables, refresh the baseline:',
          '  UPDATE_ESLINT_DISABLE_BASELINE=1 npx vitest run eslint-rules/eslint-disable-ratchet.test.ts',
          '  # or: node eslint-rules/eslint-disable-ratchet.mjs',
          ...failures,
        ].join('\n'),
      )
    }
    expect(totalOf(current)).toBe(totalOf(baseline))
    expect(totalOf(baseline)).toBe(13)
  })

  it('fails on a past mistake: adding a disable on a new file', () => {
    const baseline = parseBaseline(readFileSync(baselinePath, 'utf8'))
    const current = new Map(baseline)
    current.set('src/pages/BrandNewPage.tsx', 1)
    const failures = ratchetFailures(current, baseline)
    expect(failures.some((f) => f.includes('BrandNewPage.tsx') && f.includes('no budget'))).toBe(
      true,
    )
    expect(failures.some((f) => f.includes('refusing to raise'))).toBe(true)
  })

  it('fails on a past mistake: raising an existing file by copying a nearby disable', () => {
    const baseline = parseBaseline(readFileSync(baselinePath, 'utf8'))
    const path = 'src/pages/ProjectListPage.tsx'
    expect(baseline.get(path)).toBe(1)
    const current = new Map(baseline)
    current.set(path, 2)
    const failures = ratchetFailures(current, baseline)
    expect(failures.some((f) => f.includes(path) && f.includes('budget allows 1'))).toBe(true)
  })

  it('rejects transferring a disable to a new path when rewriting the baseline', () => {
    const previous = renderBaseline(
      new Map([
        ['src/a.tsx', 1],
        ['src/b.tsx', 1],
      ]),
    )
    const current = new Map([['src/c.tsx', 1]])
    const prepared = prepareBaselineUpdate(current, previous)
    expect(prepared.failures.some((f) => f.includes('src/c.tsx') && f.includes('no budget'))).toBe(
      true,
    )
  })

  it('leaves the baseline file unchanged when a same-total transfer is rejected', () => {
    const dir = mkdtempSync(join(tmpdir(), 'eslint-disable-baseline-'))
    const file = join(dir, 'eslint-disable-baseline.tsv')
    const previousText = renderBaseline(
      new Map([
        ['src/a.tsx', 1],
        ['src/b.tsx', 1],
      ]),
    )
    writeFileSync(file, previousText)
    const transferred = new Map([['src/c.tsx', 1]])
    expect(() => writeBaselineUpdate(transferred, file)).toThrow(/src\/c\.tsx: new eslint-disable/)
    expect(readFileSync(file, 'utf8')).toBe(previousText)
    rmSync(dir, { recursive: true, force: true })
  })
})
