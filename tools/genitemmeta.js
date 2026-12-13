#!/usr/bin/env node
// Generates server/itemstack.tsv: the items whose default maximum stack size is not 64,
// with that size. The server reads it when it first needs a stack size (see server/ids.go
// for the same lazy idea).
//
// The values come from the data Minestom uses, which its generator reads from the vanilla
// server: net/minestom/data/item.json in the net.minestom:data jar of the matching version
// (26.4-rv1 for 26.4). Extract it first, then run this with the JSON path:
//
//   unzip -p ~/.gradle/caches/.../data-26.4-rv1.jar net/minestom/data/item.json > item.json
//   node tools/genitemmeta.js item.json
'use strict'

const fs = require('fs')
const path = require('path')

const src = process.argv[2]
const outDir = process.argv[3] || path.join(__dirname, '../server')
if (!src) {
  console.error('usage: node tools/genitemmeta.js <item.json> [outdir]')
  process.exit(1)
}

const items = JSON.parse(fs.readFileSync(src, 'utf8'))
const rows = []
for (const [key, value] of Object.entries(items)) {
  const components = value.components || {}
  const max = components['minecraft:max_stack_size'] ?? 64
  if (max === 64) continue
  const name = key.replace(/^minecraft:/, '')
  if (!/^[a-z0-9_]+$/.test(name)) throw new Error(`odd item name ${name}`)
  rows.push([name, max])
}
rows.sort((a, b) => (a[0] < b[0] ? -1 : a[0] > b[0] ? 1 : 0))
const header = '# item<TAB>max_stack_size, for items that are not 64 (from net.minestom:data 26.4-rv1)\n'
fs.writeFileSync(path.join(outDir, 'itemstack.tsv'), header + rows.map(r => r.join('\t')).join('\n') + '\n')
console.log(`itemstack.tsv: ${rows.length} items`)
