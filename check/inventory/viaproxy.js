'use strict'

// check/inventory/check.js を ViaProxy 越しに 26.2 と 26.3 で走らせる。
//
// サーバーは先に起動しておく（例:
// `ONLINE_MODE=false LOGIN_THROTTLE_MS=0 SERVER_PORT=25584 go run ./check/inventorycheck/cmd/wisp-inventory-check`）。
// ViaProxy は Docker で動き、ホストのサーバーにつなぎに行く。
//
// 使い方: node viaproxy.js [server host] [server port]
const { spawnSync } = require('child_process')
const crypto = require('crypto')
const fs = require('fs')
const net = require('net')
const path = require('path')

const VIA_PROXY_VERSION = '3.4.14'
const VIA_PROXY_URL = `https://github.com/ViaVersion/ViaProxy/releases/download/v${VIA_PROXY_VERSION}/ViaProxy-${VIA_PROXY_VERSION}.jar`
const VIA_PROXY_SHA256 = '2894bbfb2f4342f8fde887af6c689313efd5b0e46a8006775eea0e21e2948ab5'
const JAVA_IMAGE = 'eclipse-temurin:25-jre'
const PROXY_IMAGE_PORT = 25568
const CLIENT_VERSION = '26.1.2'
const TARGETS = ['26.2', '26.3'] // ViaProxy 3.4.14 does not know 26.4

const serverHost = process.argv[2] || '127.0.0.1'
const serverPort = parseInt(process.argv[3] || '25584', 10)

const dir = path.join(__dirname, '..', '.viaproxy')
const jar = path.join(dir, `ViaProxy-${VIA_PROXY_VERSION}.jar`)

function run (cmd, args, options = {}) {
  return spawnSync(cmd, args, { encoding: 'utf8', ...options })
}

function sha256 (file) {
  return crypto.createHash('sha256').update(fs.readFileSync(file)).digest('hex')
}

function download () {
  fs.mkdirSync(dir, { recursive: true })
  if (fs.existsSync(jar) && sha256(jar) === VIA_PROXY_SHA256) return
  console.log(`downloading ViaProxy ${VIA_PROXY_VERSION}`)
  const r = run('curl', ['-fL', '-o', jar, VIA_PROXY_URL])
  if (r.status !== 0) {
    console.error(r.stderr || 'download failed')
    process.exit(1)
  }
  if (sha256(jar) !== VIA_PROXY_SHA256) {
    console.error('SHA-256 mismatch')
    process.exit(1)
  }
}

function waitForPort (port, timeoutMs) {
  const start = Date.now()
  return new Promise((resolve) => {
    const attempt = () => {
      const s = net.connect(port, '127.0.0.1')
      s.once('connect', () => { s.destroy(); resolve(true) })
      s.once('error', () => {
        s.destroy()
        if (Date.now() - start > timeoutMs) resolve(false)
        else setTimeout(attempt, 500)
      })
    }
    attempt()
  })
}

async function checkVersion (target, index) {
  const name = `wisp-inventory-viaproxy-${target.replace('.', '')}`
  const port = 25630 + index
  run('docker', ['rm', '-f', name])
  console.log(`--- ${target} (client ${CLIENT_VERSION} through ViaProxy)`)
  const start = run('docker', [
    'run', '-d', '--rm', '--name', name,
    '--add-host=host.docker.internal:host-gateway',
    '-p', `127.0.0.1:${port}:${PROXY_IMAGE_PORT}`,
    '-v', `${dir}:/viaproxy`, '-w', '/viaproxy',
    JAVA_IMAGE, 'java', '-jar', path.basename(jar), 'cli',
    '--target-address', `host.docker.internal:${serverPort}`,
    '--target-version', target,
    '--bind-address', `0.0.0.0:${PROXY_IMAGE_PORT}`
  ])
  if (start.status !== 0) {
    console.error(start.stderr || 'could not start ViaProxy')
    return false
  }
  try {
    if (!await waitForPort(port, 30000)) {
      console.error('ViaProxy did not start')
      return false
    }
    await new Promise((resolve) => setTimeout(resolve, 3000))
    const check = run('node', [path.join(__dirname, 'check.js'), serverHost, String(port)], {
      stdio: 'inherit',
      env: { ...process.env, MINEFLAYER_VERSION: CLIENT_VERSION }
    })
    return check.status === 0
  } finally {
    run('docker', ['rm', '-f', name])
  }
}

async function main () {
  if (run('docker', ['info']).status !== 0) {
    console.error('docker is not available')
    process.exit(1)
  }
  download()
  const results = []
  for (const [i, target] of TARGETS.entries()) {
    results.push([target, await checkVersion(target, i)])
  }
  console.log('---')
  for (const [target, pass] of results) console.log(`${pass ? 'PASS' : 'FAIL'} ${target}`)
  if (results.some(([, pass]) => !pass)) process.exitCode = 1
}

main().catch((e) => { console.error(e); process.exit(1) })
