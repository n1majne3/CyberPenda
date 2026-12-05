import { readFileSync, writeFileSync } from 'node:fs'
import { dirname, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'

const root = resolve(dirname(fileURLToPath(import.meta.url)), '..')
const suppressionsPath = resolve(root, 'eslint-suppressions.json')
const baselinePath = resolve(root, 'eslint-suppressions-baseline.tsv')

function totalFromBaseline(text) {
  let total = 0
  for (const line of text.split('\n')) {
    if (!line.trim()) continue
    total += Number(line.split('\t')[1])
  }
  return total
}

const raw = JSON.parse(readFileSync(suppressionsPath, 'utf8'))
const rows = []
let nextTotal = 0
for (const path of Object.keys(raw).sort()) {
  const rules = raw[path]
  for (const rule of Object.keys(rules)) {
    if (rule !== 'local/no-comments') {
      throw new Error(`${path}: unexpected suppression rule ${rule}`)
    }
    const count = rules[rule].count
    nextTotal += count
    rows.push(`${path}\t${count}`)
  }
}

let previousTotal = Infinity
try {
  previousTotal = totalFromBaseline(readFileSync(baselinePath, 'utf8'))
} catch {
  previousTotal = Infinity
}

if (nextTotal > previousTotal) {
  throw new Error(
    `refusing to raise local/no-comments suppressions from ${previousTotal} to ${nextTotal}. Delete comments instead of suppressing them.`,
  )
}

writeFileSync(baselinePath, rows.join('\n') + '\n')
console.log(`wrote ${rows.length} rows (total ${nextTotal}, was ${previousTotal})`)
