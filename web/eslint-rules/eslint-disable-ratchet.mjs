import { readdirSync, readFileSync, statSync, writeFileSync } from 'node:fs'
import { dirname, join, relative, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'

const webRoot = resolve(dirname(fileURLToPath(import.meta.url)), '..')
const defaultSrcRoot = resolve(webRoot, 'src')
const defaultBaselinePath = resolve(webRoot, 'eslint-rules/eslint-disable-baseline.tsv')

const DIRECTIVE = /eslint-disable(?:-next-line|-line)?\b/g
const SOURCE_EXT = /\.(?:[cm]?[jt]sx?)$/

export function parseBaseline(text) {
  const counts = new Map()
  for (const line of text.split('\n')) {
    if (!line.trim()) continue
    const [path, countText] = line.split('\t')
    counts.set(path, Number(countText))
  }
  return counts
}

export function renderBaseline(counts) {
  return (
    [...counts.keys()]
      .sort()
      .map((path) => `${path}\t${counts.get(path)}`)
      .join('\n') + '\n'
  )
}

export function totalOf(counts) {
  return [...counts.values()].reduce((sum, count) => sum + count, 0)
}

function walkSources(dir, out = []) {
  for (const name of readdirSync(dir)) {
    const full = join(dir, name)
    const st = statSync(full)
    if (st.isDirectory()) {
      if (name === 'node_modules' || name === 'dist') continue
      walkSources(full, out)
    } else if (SOURCE_EXT.test(name)) {
      out.push(full)
    }
  }
  return out
}

export function countEslintDisablesInText(text) {
  const matches = text.match(DIRECTIVE)
  return matches ? matches.length : 0
}

export function countEslintDisables(srcRoot = defaultSrcRoot) {
  const counts = new Map()
  for (const full of walkSources(srcRoot)) {
    const n = countEslintDisablesInText(readFileSync(full, 'utf8'))
    if (n === 0) continue
    counts.set(relative(webRoot, full).split('\\').join('/'), n)
  }
  return counts
}

export function ratchetFailures(current, baseline) {
  const failures = []
  for (const [path, count] of current) {
    const allowed = baseline.get(path)
    if (allowed === undefined) {
      failures.push(
        `${path}: new eslint-disable directive has no budget. Fix the lint or remove the disable; do not silence react-hooks/set-state-in-effect by copying nearby examples.`,
      )
    } else if (count > allowed) {
      failures.push(
        `${path}: ${count} eslint-disable directives, budget allows ${allowed}. Fix the lint instead of adding another disable.`,
      )
    } else if (count < allowed) {
      failures.push(
        `${path}: ${count} eslint-disable directives, budget is stale at ${allowed}. Refresh with UPDATE_ESLINT_DISABLE_BASELINE=1.`,
      )
    }
  }
  for (const path of baseline.keys()) {
    if (!current.has(path)) {
      failures.push(
        `${path}: budget remains for a pruned eslint-disable. Refresh with UPDATE_ESLINT_DISABLE_BASELINE=1.`,
      )
    }
  }
  const currentTotal = totalOf(current)
  const baselineTotal = totalOf(baseline)
  if (currentTotal > baselineTotal) {
    failures.push(
      `refusing to raise eslint-disable directives from ${baselineTotal} to ${currentTotal}. Fix the lint instead of silencing it.`,
    )
  }
  return failures
}

export function prepareBaselineUpdate(current, previousBaselineText) {
  if (previousBaselineText === null) {
    return { baseline: renderBaseline(current), current, previous: new Map(), failures: [] }
  }
  const previous = parseBaseline(previousBaselineText)
  const failures = []
  for (const [path, count] of current) {
    const allowed = previous.get(path)
    if (allowed === undefined) {
      failures.push(`${path}: new eslint-disable directive has no budget`)
    } else if (count > allowed) {
      failures.push(`${path}: ${count} eslint-disable directives, budget allows ${allowed}`)
    }
  }
  if (totalOf(current) > totalOf(previous)) {
    failures.push(
      `refusing to raise eslint-disable directives from ${totalOf(previous)} to ${totalOf(current)}`,
    )
  }
  return {
    baseline: renderBaseline(current),
    current,
    previous,
    failures,
  }
}

export function readOptionalBaseline(path) {
  try {
    return readFileSync(path, 'utf8')
  } catch (error) {
    if (error && error.code === 'ENOENT') return null
    throw error
  }
}

export function writeBaselineUpdate(current, baselinePath) {
  const previousText = readOptionalBaseline(baselinePath)
  const prepared = prepareBaselineUpdate(current, previousText)
  if (prepared.failures.length > 0) {
    prepared.failures.sort()
    throw new Error(
      [
        'refusing to rewrite eslint-disable-baseline.tsv.',
        'Fix the lint. Do not transfer or add eslint-disable directives.',
        ...prepared.failures,
      ].join('\n'),
    )
  }
  writeFileSync(baselinePath, prepared.baseline)
  return prepared
}

export function main(argv = process.argv) {
  let srcRoot = defaultSrcRoot
  let baselinePath = defaultBaselinePath
  for (let i = 2; i < argv.length; i++) {
    if (argv[i] === '--src') srcRoot = resolve(argv[++i])
    else if (argv[i] === '--baseline') baselinePath = resolve(argv[++i])
    else throw new Error(`unexpected argument: ${argv[i]}`)
  }
  const prepared = writeBaselineUpdate(countEslintDisables(srcRoot), baselinePath)
  console.log(
    `wrote ${prepared.current.size} rows (total ${totalOf(prepared.current)}, was ${totalOf(prepared.previous)})`,
  )
}

const invokedDirectly =
  process.argv[1] !== undefined && resolve(process.argv[1]) === fileURLToPath(import.meta.url)
if (invokedDirectly) {
  main()
}
