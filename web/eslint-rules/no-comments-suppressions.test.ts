import { spawnSync } from 'node:child_process'
import { mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join, resolve } from 'node:path'
import { describe, expect, it } from 'vitest'
import {
  prepareBaselineUpdate,
  renderBaseline,
} from './update-no-comments-suppressions-baseline.mjs'

const root = resolve(import.meta.dirname, '..')
const suppressionsPath = resolve(root, 'eslint-suppressions.json')
const baselinePath = resolve(root, 'eslint-suppressions-baseline.tsv')
const updaterPath = resolve(import.meta.dirname, 'update-no-comments-suppressions-baseline.mjs')

function readSuppressions(): Map<string, number> {
  const raw = JSON.parse(readFileSync(suppressionsPath, 'utf8')) as Record<
    string,
    Record<string, { count: number }>
  >
  const counts = new Map<string, number>()
  for (const [path, rules] of Object.entries(raw)) {
    for (const [rule, meta] of Object.entries(rules)) {
      if (rule !== 'local/no-comments') {
        throw new Error(
          `${path}: suppression for ${rule} is not allowed. Only local/no-comments debt is tracked, and new rules must not use eslint-suppressions.json.`,
        )
      }
      counts.set(path, meta.count)
    }
  }
  return counts
}

function readBaseline(): Map<string, number> {
  const counts = new Map<string, number>()
  for (const line of readFileSync(baselinePath, 'utf8').split('\n')) {
    if (!line.trim()) continue
    const [path, countText] = line.split('\t')
    counts.set(path, Number(countText))
  }
  return counts
}

function suppressionsJson(counts: Record<string, number>) {
  const raw: Record<string, Record<string, { count: number }>> = {}
  for (const [path, count] of Object.entries(counts)) {
    raw[path] = { 'local/no-comments': { count } }
  }
  return raw
}

function runUpdater(suppressionsFile: string, baselineFile: string) {
  return spawnSync(process.execPath, [updaterPath, '--suppressions', suppressionsFile, '--baseline', baselineFile], {
    encoding: 'utf8',
  })
}

function withFixture(previous: Record<string, number>, next: Record<string, number>) {
  const dir = mkdtempSync(join(tmpdir(), 'no-comments-baseline-'))
  const baselineFile = join(dir, 'eslint-suppressions-baseline.tsv')
  const suppressionsFile = join(dir, 'eslint-suppressions.json')
  const previousText = renderBaseline(new Map(Object.entries(previous)))
  writeFileSync(baselineFile, previousText)
  writeFileSync(suppressionsFile, `${JSON.stringify(suppressionsJson(next), null, 2)}\n`)
  const result = runUpdater(suppressionsFile, baselineFile)
  const baselineAfter = readFileSync(baselineFile, 'utf8')
  rmSync(dir, { recursive: true, force: true })
  return { result, previousText, baselineAfter }
}

describe('local/no-comments suppressions ratchet', () => {
  it('forbids new or increased local/no-comments suppressions', () => {
    const current = readSuppressions()
    const baseline = readBaseline()
    const failures: string[] = []

    for (const [path, count] of current) {
      const allowed = baseline.get(path)
      if (allowed === undefined) {
        failures.push(`${path}: new local/no-comments suppression has no budget`)
      } else if (count > allowed) {
        failures.push(`${path}: ${count} suppressions, budget allows ${allowed}`)
      } else if (count < allowed) {
        failures.push(`${path}: ${count} suppressions, budget is stale at ${allowed}`)
      }
    }
    for (const path of baseline.keys()) {
      if (!current.has(path)) {
        failures.push(`${path}: budget remains for a pruned suppression`)
      }
    }

    if (failures.length > 0) {
      failures.sort()
      throw new Error(
        [
          'local/no-comments suppressions ratchet failed.',
          'Delete the comments. Do not add eslint-suppressions.json entries for local/no-comments.',
          'After you delete comments, prune suppressions and refresh the baseline:',
          '  npx eslint . --prune-suppressions',
          '  node eslint-rules/update-no-comments-suppressions-baseline.mjs',
          ...failures,
        ].join('\n'),
      )
    }
  })

  it('keeps an exact total so the baseline cannot hide growth elsewhere', () => {
    const current = readSuppressions()
    const baseline = readBaseline()
    const currentTotal = [...current.values()].reduce((a, b) => a + b, 0)
    const baselineTotal = [...baseline.values()].reduce((a, b) => a + b, 0)
    expect(currentTotal).toBe(baselineTotal)
  })
})

describe('update-no-comments-suppressions-baseline', () => {
  it('rejects raising one file while lowering another with the same total', () => {
    const previous = { 'src/a.ts': 2, 'src/b.ts': 2 }
    const next = { 'src/a.ts': 3, 'src/b.ts': 1 }
    const prepared = prepareBaselineUpdate(suppressionsJson(next), renderBaseline(new Map(Object.entries(previous))))
    expect(prepared.failures).toContain('src/a.ts: 3 suppressions, budget allows 2')
    expect(prepared.failures.some((failure) => failure.includes('raise'))).toBe(false)

    const { result, previousText, baselineAfter } = withFixture(previous, next)
    expect(result.status).not.toBe(0)
    expect(result.stderr).toContain('src/a.ts: 3 suppressions, budget allows 2')
    expect(baselineAfter).toBe(previousText)
  })

  it('rejects a new path even when an existing file is lowered by the same amount', () => {
    const previous = { 'src/a.ts': 2 }
    const next = { 'src/a.ts': 1, 'src/new.ts': 1 }
    const prepared = prepareBaselineUpdate(suppressionsJson(next), renderBaseline(new Map(Object.entries(previous))))
    expect(prepared.failures).toContain('src/new.ts: new local/no-comments suppression has no budget')
    expect(prepared.failures.some((failure) => failure.includes('raise'))).toBe(false)

    const { result, previousText, baselineAfter } = withFixture(previous, next)
    expect(result.status).not.toBe(0)
    expect(result.stderr).toContain('src/new.ts: new local/no-comments suppression has no budget')
    expect(baselineAfter).toBe(previousText)
  })

  it('rewrites the baseline when a file count drops or a path is removed', () => {
    const previous = { 'src/a.ts': 2, 'src/b.ts': 1 }
    const next = { 'src/a.ts': 1 }
    const { result, baselineAfter } = withFixture(previous, next)
    expect(result.status).toBe(0)
    expect(baselineAfter).toBe(renderBaseline(new Map(Object.entries(next))))
  })
})
