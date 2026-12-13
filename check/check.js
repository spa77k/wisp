'use strict'

// スプリーフの動作確認。2 体の bot で順に確かめる。
//
// 使い方: node check.js [host] [port]
// クライアントの版は MINEFLAYER_VERSION（既定は 26.1.2）。
// 掘る場所は CHECK_OFFSET だけ x 方向にずらせる（続けて走らせると床が戻る前のため）。
const mineflayer = require('mineflayer')
const { Vec3 } = require('vec3')

const host = process.argv[2] || '127.0.0.1'
const port = parseInt(process.argv[3] || '25583', 10)
const clientVersion = process.env.MINEFLAYER_VERSION || '26.1.2'
const targetOffset = parseInt(process.env.CHECK_OFFSET || '0', 10)

const results = []
function ok (name, detail) {
  results.push({ name, pass: true, detail })
  console.log(`PASS ${name}${detail ? ': ' + detail : ''}`)
}
function ng (name, detail) {
  results.push({ name, pass: false, detail })
  console.log(`FAIL ${name}${detail ? ': ' + detail : ''}`)
}
function wait (ms) { return new Promise(resolve => setTimeout(resolve, ms)) }

function create (username) {
  return new Promise((resolve, reject) => {
    const bot = mineflayer.createBot({ host, port, username, version: clientVersion, auth: 'offline' })
    bot.once('spawn', () => resolve(bot))
    bot.once('kicked', (reason) => reject(new Error('kicked: ' + JSON.stringify(reason))))
    bot.once('error', reject)
    bot.once('end', (reason) => reject(new Error('end: ' + reason)))
  })
}

async function main () {
  const messages = []
  let a, b
  try {
    a = await create('CheckerA')
    ok('A が入れる', `position ${a.entity.position}`)
  } catch (e) {
    ng('A が入れる', e.message)
    process.exitCode = 1
    return
  }
  a.on('message', (msg) => messages.push(msg.toString()))

  // 足元が snow_block か
  await wait(500)
  {
    const pos = a.entity.position
    const below = a.blockAt(new Vec3(Math.floor(pos.x), 64, Math.floor(pos.z)))
    if (below && below.name === 'snow_block') ok('足元が snow_block', below.name)
    else ng('足元が snow_block', below ? below.name : 'null')
  }

  // 位置
  {
    const p = a.entity.position
    const near = Math.abs(p.x - 0.5) < 2 && Math.abs(p.z - 0.5) < 2 && Math.abs(p.y - 65) < 3
    if (near) ok('(0.5,65,0.5) 付近に出る', p.toString())
    else ng('(0.5,65,0.5) 付近に出る', p.toString())
  }

  // B が入れる
  try {
    b = await create('CheckerB')
    ok('B が入れる', `position ${b.entity.position}`)
  } catch (e) {
    ng('B が入れる', e.message)
    process.exitCode = 1
    return
  }
  b.on('message', (msg) => messages.push(msg.toString()))
  await wait(1000)

  // お互いの姿
  {
    const seenByA = Object.values(a.entities).find(e => e.username === 'CheckerB')
    const seenByB = Object.values(b.entities).find(e => e.username === 'CheckerA')
    if (seenByA && seenByB) ok('お互いの姿が見える', `A->B eid ${seenByA.id}, B->A eid ${seenByB.id}`)
    else ng('お互いの姿が見える', `A->B ${!!seenByA}, B->A ${!!seenByB}`)
  }

  // 移動が見える
  {
    const seen = () => {
      const e = Object.values(b.entities).find(e => e.username === 'CheckerA')
      return e ? e.position.clone() : null
    }
    const before = seen()
    a.setControlState('forward', true)
    await wait(1500)
    a.setControlState('forward', false)
    await wait(600)
    const after = seen()
    if (before && after && before.distanceTo(after) > 0.5) {
      ok('ほかのプレイヤーの移動が見える', `${before} -> ${after}`)
    } else {
      ng('ほかのプレイヤーの移動が見える', `before=${before} after=${after}`)
    }
  }

  // 床を掘る
  {
    const target = new Vec3(5 + targetOffset, 64, 5)
    const block = a.blockAt(target)
    if (!block || block.name !== 'snow_block') {
      ng('床を掘る', 'target is ' + (block && block.name))
    } else {
      try {
        await a.dig(block, true)
        await wait(1500)
        const seenA = a.blockAt(target)
        const seenB = b.blockAt(target)
        if (seenA && seenA.name === 'air' && seenB && seenB.name === 'air') {
          ok('掘った床が両方から air', `A=${seenA.name} B=${seenB.name}`)
        } else {
          ng('掘った床が両方から air', `A=${seenA && seenA.name} B=${seenB && seenB.name}`)
        }
      } catch (e) {
        ng('掘った床が両方から air', 'dig error: ' + e.message)
      }
    }
  }

  // 落ちて戻される
  {
    await a.lookAt(new Vec3(100, 65, 0.5), true)
    a.setControlState('forward', true)
    let fell = false
    for (let i = 0; i < 160; i++) {
      await wait(250)
      if (a.entity.position.y < 60) fell = true
      if (fell && a.entity.position.y > 60) break
    }
    a.setControlState('forward', false)
    await wait(1000)
    const p = a.entity.position
    const back = Math.abs(p.x - 0.5) < 3 && Math.abs(p.z - 0.5) < 3 && Math.abs(p.y - 65) < 4
    if (fell && back) ok('落ちると (0.5,65,0.5) に戻る', p.toString())
    else ng('落ちると (0.5,65,0.5) に戻る', `fell=${fell} pos=${p}`)
    if (messages.some(m => /CheckerA fell/.test(m))) ok('fell のチャットが届く', messages.filter(m => /fell/.test(m)).slice(-1)[0])
    else ng('fell のチャットが届く', JSON.stringify(messages.slice(-5)))
  }

  // 60 秒つないでも切断されない
  {
    const before = { a: a.entity.position.clone(), b: b.entity.position.clone() }
    let ended = false
    a.once('end', () => { ended = true })
    b.once('end', () => { ended = true })
    await wait(60000)
    if (!ended && a.entity && b.entity) {
      ok('60 秒つないでも切断されない', `A ${a.entity.position} B ${b.entity.position}`)
    } else {
      ng('60 秒つないでも切断されない', 'connection ended')
    }
    void before
  }

  // 結果
  const failed = results.filter(r => !r.pass)
  console.log('---')
  console.log(`passed ${results.length - failed.length}/${results.length}`)
  if (failed.length) process.exitCode = 1
  try { a.quit() } catch {}
  try { b.quit() } catch {}
  await wait(300)
}

main().catch(e => {
  console.error('fatal', e)
  process.exit(1)
})
