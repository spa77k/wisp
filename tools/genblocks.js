#!/usr/bin/env node
// Converts the vanilla data generator's blocks report (generated/reports/blocks.json) into
// server/blocks.tsv: name, default state, first state, last state and the properties.
// Properties are sorted by name; each is "name=value1,value2,...", joined with ";".
// A state id is the first state plus the index of the values, the first property being the
// most significant digit.
//
// Usage: node tools/genblocks.js path/to/blocks.json [outdir]
'use strict'

const fs = require('fs')
const path = require('path')

const src = process.argv[2]
const outDir = process.argv[3] || path.join(__dirname, '../server')
if (!src) {
  console.error('usage: node tools/genblocks.js path/to/blocks.json [outdir]')
  process.exit(2)
}

const report = JSON.parse(fs.readFileSync(src, 'utf8'))
const rows = Object.entries(report).map(([id, b]) => {
  const ids = b.states.map(s => s.id)
  const def = b.states.find(s => s.default) || b.states[0]
  const props = Object.keys(b.properties || {}).sort().map(k => `${k}=${b.properties[k].join(',')}`).join(';')
  return [id.replace(/^minecraft:/, ''), def.id, Math.min(...ids), Math.max(...ids), props]
})
rows.sort((a, b) => a[2] - b[2])
fs.writeFileSync(path.join(outDir, 'blocks.tsv'), rows.map(r => r.join('\t')).join('\n') + '\n')
console.log(`${rows.length} blocks`)
