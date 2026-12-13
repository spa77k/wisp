#!/usr/bin/env node
// Generates server/ids_<version>.txt.gz from the vanilla registries.json reports: the names of
// the static registries the server sends ids of, in protocol id order, for each supported version.
// Each registry is a line with its name followed by one line per entry, and ends with an empty line.
//
// Usage: node tools/genids.js [refs dir] [outdir]
'use strict'

const fs = require('fs')
const path = require('path')
const zlib = require('zlib')

const refs = process.argv[2] || path.join(__dirname, '../../../.ref')
const outDir = process.argv[3] || path.join(__dirname, '../server')
const versions = ['26.2', '26.3', '26.4']
const registries = [
  'item', 'entity_type', 'sound_event', 'particle_type', 'mob_effect', 'attribute', 'menu',
  'data_component_type', 'block_entity_type', 'potion', 'villager_profession', 'villager_type'
]

for (const version of versions) {
  const src = JSON.parse(fs.readFileSync(path.join(refs, `vanilla-${version}/generated/reports/registries.json`), 'utf8'))
  const lines = []
  for (const reg of registries) {
    const entries = src['minecraft:' + reg].entries
    const names = Object.keys(entries).sort((a, b) => entries[a].protocol_id - entries[b].protocol_id)
    names.forEach((n, i) => {
      if (entries[n].protocol_id !== i) throw new Error(`${version} ${reg}: ids are not contiguous`)
    })
    lines.push(reg, ...names.map(n => n.replace(/^minecraft:/, '')), '')
  }
  const out = zlib.gzipSync(Buffer.from(lines.join('\n')), { level: 9, mtime: 0 })
  fs.writeFileSync(path.join(outDir, `ids_${version}.txt.gz`), out)
  console.log(`ids ${version}: ${out.length} bytes`)
}
