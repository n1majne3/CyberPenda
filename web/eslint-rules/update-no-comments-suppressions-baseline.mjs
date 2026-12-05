import { readFileSync, writeFileSync } from 'node:fs'
import { dirname, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'

const root = resolve(dirname(fileURLToPath(import.meta.url)), '..')
const defaultSuppressionsPath = resolve(root, 'eslint-suppressions.json')
const defaultBaselinePath = resolve(root, 'eslint-suppressions-baseline.tsv')

export function parseBaseline(text) {
  const counts = new Map()
  for (const line of text.split('\n')) {
    if (!line.trim()) continue
    const [path, countText] = line.split('\t')
    counts.set(path, Number(countText))
  }
  return counts
}

export function countsFromSuppressions(raw) {
  const counts = new Map()
  for (const path of Object.keys(raw)) {
    const rules = raw[path]
    for (const rule of Object.keys(rules)) {
      if (rule !== 'local/no-comments') {
        throw new Error(`${path}: unexpected suppression rule ${rule}`)
      }
      counts.set(path, rules[rule].count)
    }
  }
  return counts
}

export function totalOf(counts) {
  return [...counts.values()].reduce((sum, count) => sum + count, 0)
}

export function renderBaseline(counts) {
  return (
    [...counts.keys()]
      .sort()
      .map((path) => `${path}\t${counts.get(path)}`)
      .join('\n') + '\n'
  )
}

export function baselineUpdateFailures(previous, next) {
  const failures = []
  for (const [path, count] of next) {
    const allowed = previous.get(path)
    if (allowed === undefined) {
      failures.push(`${path}: new local/no-comments suppression has no budget`)
    } else if (count > allowed) {
      failures.push(`${path}: ${count} suppressions, budget allows ${allowed}`)
    }
  }
  const nextTotal = totalOf(next)
  const previousTotal = totalOf(previous)
  if (nextTotal > previousTotal) {
    failures.push(
      `refusing to raise local/no-comments suppressions from ${previousTotal} to ${nextTotal}. Delete comments instead of suppressing them.`,
    )
  }
  return failures
}

export function prepareBaselineUpdate(suppressionsRaw, previousBaselineText) {
  const next = countsFromSuppressions(suppressionsRaw)
  if (previousBaselineText === null) {
    return { baseline: renderBaseline(next), next, previous: new Map(), failures: [] }
  }
  const previous = parseBaseline(previousBaselineText)
  return {
    baseline: renderBaseline(next),
    next,
    previous,
    failures: baselineUpdateFailures(previous, next),
  }
}

export function parseUpdaterArgs(argv, defaults = { suppressions: defaultSuppressionsPath, baseline: defaultBaselinePath }) {
  let suppressions = defaults.suppressions
  let baseline = defaults.baseline
  for (let i = 2; i < argv.length; i++) {
    if (argv[i] === '--suppressions') {
      suppressions = argv[++i]
    } else if (argv[i] === '--baseline') {
      baseline = argv[++i]
    } else {
      throw new Error(`unexpected argument: ${argv[i]}`)
    }
  }
  return { suppressions: resolve(suppressions), baseline: resolve(baseline) }
}

function readOptionalBaseline(path) {
  try {
    return readFileSync(path, 'utf8')
  } catch (error) {
    if (error && error.code === 'ENOENT') return null
    throw error
  }
}

export function main(argv = process.argv) {
  const paths = parseUpdaterArgs(argv)
  const prepared = prepareBaselineUpdate(
    JSON.parse(readFileSync(paths.suppressions, 'utf8')),
    readOptionalBaseline(paths.baseline),
  )
  if (prepared.failures.length > 0) {
    prepared.failures.sort()
    throw new Error(
      [
        'refusing to rewrite eslint-suppressions-baseline.tsv.',
        'Delete comments. Do not transfer or add local/no-comments suppressions.',
        ...prepared.failures,
      ].join('\n'),
    )
  }
  writeFileSync(paths.baseline, prepared.baseline)
  console.log(
    `wrote ${prepared.next.size} rows (total ${totalOf(prepared.next)}, was ${totalOf(prepared.previous)})`,
  )
}

const invokedDirectly =
  process.argv[1] !== undefined && resolve(process.argv[1]) === fileURLToPath(import.meta.url)
if (invokedDirectly) {
  main()
}
