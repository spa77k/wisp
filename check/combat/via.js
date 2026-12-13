'use strict'

// Runs check/combat/check.js through ViaProxy for 26.2 and 26.3, as check/viaproxy.js does for
// the protocol checks. The server must already be running (for example
// `ONLINE_MODE=false LOGIN_THROTTLE_MS=0 SERVER_PORT=25584 go run ./check/combat`).
//
// 使い方: node via.js [server host] [server port]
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

const serverHost = process.argv[2] || '127.0.0.1'
const serverPort = parseInt(process.argv[3] || '25584', 10)
const targets = ['26.2', '26.3']
const clientVersion = '26.1.2'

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
  if (fs.existsSync(jar) && sha256(jar) === VIA_PROXY_SHA256) return true
  console.log(`downloading ViaProxy ${VIA_PROXY_VERSION}`)
  const r = run('curl', ['-fL', '-o', jar, VIA_PROXY_URL])
  if (r.status !== 0) {
    console.error(r.stderr || 'download failed')
    return false
  }
  const got = sha256(jar)
  if (got !== VIA_PROXY_SHA256) {
    console.error(`SHA-256 mismatch: ${got}, want ${VIA_PROXY_SHA256}`)
    return false
  }
  return true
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
  const name = `wisp-act-viaproxy-${target.replace('.', '')}`
  const port = 25600 + index
  // The first connection through a freshly started proxy is sometimes reset before it reaches
  // the server, so a check that never got to the server is run once more.
  for (let attempt = 1; attempt <= 2; attempt++) {
    const result = await runProxy(target, index, name, port, attempt)
    if (result.connectFailed && attempt === 1) {
      console.log(`--- ${target}: could not connect through ViaProxy, trying again`)
      continue
    }
    return result.pass
  }
  return false
}

async function runProxy (target, index, name, port, attempt) {
  run('docker', ['rm', '-f', name])
  console.log(`--- ${target} (client ${clientVersion} through ViaProxy${attempt > 1 ? ', attempt ' + attempt : ''})`)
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
    return { pass: false }
  }
  try {
    if (!await waitForPort(port, 30000)) {
      console.error('ViaProxy did not start')
      return { pass: false }
    }
    await new Promise((resolve) => setTimeout(resolve, 5000)) // let ViaProxy finish loading
    const check = run('node', [path.join(__dirname, 'check.js'), serverHost, String(port)], {
      env: { ...process.env, MINEFLAYER_VERSION: clientVersion }
    })
    process.stdout.write(check.stdout || '')
    process.stderr.write(check.stderr || '')
    return {
      pass: check.status === 0,
      connectFailed: /FAIL つながる:/.test(check.stdout || '')
    }
  } finally {
    run('docker', ['rm', '-f', name])
  }
}

async function main () {
  if (run('docker', ['info']).status !== 0) {
    console.error('docker is not available')
    process.exit(1)
  }
  if (!download()) process.exit(1)
  const results = []
  for (const [i, target] of targets.entries()) {
    results.push([target, await checkVersion(target, i)])
  }
  console.log('---')
  for (const [target, pass] of results) console.log(`${pass ? 'PASS' : 'FAIL'} ${target}`)
  if (results.some(([, pass]) => !pass)) process.exitCode = 1
}

main().catch((e) => { console.error(e); process.exit(1) })
