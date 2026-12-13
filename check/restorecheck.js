'use strict'

// 120 秒ごとの床の復元を確かめる（1 体で 1 ブロック掘って待つ）。
const mineflayer = require('mineflayer')
const { Vec3 } = require('vec3')

const host = process.argv[2] || '127.0.0.1'
const port = parseInt(process.argv[3] || '25583', 10)
const target = new Vec3(-10, 64, -10)

function wait (ms) { return new Promise(r => setTimeout(r, ms)) }

async function main () {
  const bot = mineflayer.createBot({ host, port, username: 'RestoreBot', version: '26.1.2', auth: 'offline' })
  await new Promise((resolve, reject) => {
    bot.once('spawn', resolve)
    bot.once('kicked', r => reject(new Error('kicked ' + JSON.stringify(r))))
    bot.once('error', reject)
    bot.once('end', r => reject(new Error('end ' + r)))
  })
  await wait(500)
  const before = bot.blockAt(target)
  if (!before || before.name !== 'snow_block') {
    console.log('FAIL 最初から snow_block でない:', before && before.name)
    process.exit(1)
  }
  await bot.dig(before, true)
  await wait(1000)
  const after = bot.blockAt(target)
  if (!after || after.name !== 'air') {
    console.log('FAIL 掘っても air にならない:', after && after.name)
    process.exit(1)
  }
  console.log('PASS 掘ると air')
  const start = Date.now()
  let restored = false
  while (Date.now() - start < 130000) {
    await wait(2000)
    const b = bot.blockAt(target)
    if (b && b.name === 'snow_block') { restored = true; break }
  }
  if (restored) {
    console.log(`PASS 床が戻る (${((Date.now() - start) / 1000).toFixed(0)} 秒後)`)
  } else {
    console.log('FAIL 130 秒待っても床が戻らない')
    process.exitCode = 1
  }
  bot.quit()
  await wait(300)
}

main().catch(e => { console.error('fatal', e); process.exit(1) })
