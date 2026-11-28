// 校验代码中的 t('...') key 在 zh/en 双语均存在且非空
import fs from 'node:fs'
import path from 'node:path'

const locales = ['zh', 'en'].map((l) => ({
  name: l,
  data: JSON.parse(fs.readFileSync(path.join('i18n/locales', `${l}.json`), 'utf8')),
}))

const lookup = (obj, key) => key.split('.').reduce((o, k) => (o == null ? undefined : o[k]), obj)

const keys = new Set()
const walk = (dir) => {
  for (const f of fs.readdirSync(dir, { withFileTypes: true })) {
    const p = path.join(dir, f.name)
    if (f.isDirectory() && !['node_modules', '.next', 'out', 'lib'].includes(f.name)) walk(p)
    else if (/\.(tsx?|jsx?)$/.test(f.name)) {
      const src = fs.readFileSync(p, 'utf8')
      for (const m of src.matchAll(/[^a-zA-Z0-9_]t\(\s*['"`]([a-zA-Z0-9_.-]+)['"`]/g)) keys.add(m[1])
    }
  }
}
walk('components')
walk('pages')

let bad = 0
for (const key of [...keys].sort()) {
  for (const { name, data } of locales) {
    const v = lookup(data, key)
    if (v === undefined || v === '') {
      console.error(`MISSING [${name}] ${key}`)
      bad++
    }
  }
}
if (bad > 0) {
  console.error(`\n${bad} missing i18n entries`)
  process.exit(1)
}
console.log(`OK: ${keys.size} keys verified in zh+en`)
