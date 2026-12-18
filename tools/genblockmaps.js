#!/usr/bin/env node
// Builds the block state conversion tables the server embeds: for every 26.4 state, the state
// to send to 26.2 and to 26.3 (server/blocks_776.bin and server/blocks_777.bin, little-endian
// uint16 each). States are matched by block name and properties. A state missing in the older
// version becomes the block's default state there; a block missing becomes stone.
//
// Usage: node tools/genblockmaps.js 26.4-blocks.json 26.2-blocks.json 26.3-blocks.json [outdir]
'use strict'

const fs = require('fs')
const path = require('path')

const currentPath = process.argv[2]
const olderPaths = process.argv.slice(3, 5)
const outDir = process.argv[5] || path.join(__dirname, '../server')
if (!currentPath || olderPaths.length !== 2 || process.argv.length > 6) {
  console.error('usage: node tools/genblockmaps.js 26.4-blocks.json 26.2-blocks.json 26.3-blocks.json [outdir]')
  process.exit(2)
}

function load (file) {
  return JSON.parse(fs.readFileSync(file, 'utf8'))
}

function key (name, properties) {
  const props = Object.entries(properties || {}).sort(([a], [b]) => a.localeCompare(b))
  return name + '|' + props.map(([k, v]) => `${k}=${v}`).join(',')
}

const current = load(currentPath)
const states = []
for (const [rawName, block] of Object.entries(current)) {
  const name = rawName.replace(/^minecraft:/, '')
  for (const state of block.states) states[state.id] = { name, properties: state.properties || {} }
}

const outputs = [['26.2', 'blocks_776.bin'], ['26.3', 'blocks_777.bin']]
olderPaths.forEach((file, i) => {
  const [version, outFile] = outputs[i]
  const older = load(file)
  const byKey = new Map()
  const defaults = new Map()
  for (const [rawName, block] of Object.entries(older)) {
    const name = rawName.replace(/^minecraft:/, '')
    const def = block.states.find(s => s.default) || block.states[0]
    for (const state of block.states) byKey.set(key(name, state.properties), state.id)
    defaults.set(name, def.id)
  }
  const stone = defaults.get('stone')
  const out = Buffer.alloc(states.length * 2)
  let replaced = 0
  for (let id = 0; id < states.length; id++) {
    const state = states[id]
    let target = byKey.get(key(state.name, state.properties))
    if (target === undefined) target = defaults.get(state.name)
    if (target === undefined) {
      target = stone
      replaced++
    }
    out.writeUInt16LE(target, id * 2)
  }
  fs.writeFileSync(path.join(outDir, outFile), out)
  console.log(`${outFile}: ${states.length} states, ${replaced} became stone (${version})`)
})
