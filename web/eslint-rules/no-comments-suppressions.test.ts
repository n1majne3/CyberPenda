import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { describe, expect, it } from 'vitest'

const root = resolve(import.meta.dirname, '..')
const suppressionsPath = resolve(root, 'eslint-suppressions.json')
const baselinePath = resolve(root, 'eslint-suppressions-baseline.tsv')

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
