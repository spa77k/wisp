'use strict'

// エンティティの確認。防具立て・アイテム・表示用・インタラクション・TNT が見えること、
// メタデータが届くこと、隠したプレイヤーが見えないこと、攻撃・右クリック・飛ぶものが
// サーバーに届くことを確かめる。サーバーは check/entity の main.go。
//
// 使い方: node check/entity/check.js [host] [port]
// クライアントの版は MINEFLAYER_VERSION（既定は 26.1.2）。
const mineflayer = require('mineflayer')

const host = process.argv[2] || '127.0.0.1'
const port = parseInt(process.argv[3] || '25583', 10)
const clientVersion = process.env.MINEFLAYER_VERSION || '26.1.2'

const results = []
function ok (name, detail) {
  results.push({ name, pass: true })
  console.log(`PASS ${name}${detail ? ': ' + detail : ''}`)
}
function ng (name, detail) {
  results.push({ name, pass: false })
  console.log(`FAIL ${name}${detail ? ': ' + detail : ''}`)
}
function wait (ms) { return new Promise(resolve => setTimeout(resolve, ms)) }

const messages = []
function sawMessage (re, ms) {
  const start = Date.now()
  return new Promise((resolve) => {
    const poll = () => {
      const hit = messages.find(m => re.test(m))
      if (hit) return resolve(hit)
      if (Date.now() - start > ms) return resolve(null)
      setTimeout(poll, 100)
    }
    poll()
  })
}

function create (name) {
  return new Promise((resolve, reject) => {
    const bot = mineflayer.createBot({ host, port, username: name, version: clientVersion, auth: 'offline' })
    bot.on('message', (m) => messages.push(m.toString()))
    bot.once('spawn', () => resolve(bot))
    bot.once('kicked', (reason) => reject(new Error('kicked: ' + JSON.stringify(reason))))
    bot.once('error', reject)
    bot.once('end', (reason) => reject(new Error('end: ' + reason)))
  })
}

function byType (bot, type) {
  return Object.values(bot.entities).find(e => e.name === type)
}

async function main () {
  let a, b
  const explosions = []
  try {
    a = await create('CheckerA')
    // the raw packet, so the explosion is checked even where mineflayer has no event for it
    a._client.on('explosion', (packet) => explosions.push(packet))
    ok('A が入れる', `position ${a.entity.position}`)
  } catch (e) {
    ng('A が入れる', e.message)
    process.exitCode = 1
    return
  }

  await wait(1000)

  // 防具立て（名前つき）
  {
    const e = byType(a, 'armor_stand')
    if (!e) {
      ng('防具立てが見える', 'no armor_stand')
    } else if (Math.abs(e.position.x - 3.5) > 0.6 || Math.abs(e.position.z - 0.5) > 0.6) {
      ng('防具立てが見える', `at ${e.position}`)
    } else {
      const name = e.metadata && e.metadata[2] ? JSON.stringify(e.metadata[2]) : ''
      if (/Stand/.test(name)) ok('防具立てが見える', `${e.position} name ${name}`)
      else ng('防具立ての名前が届く', name || 'no metadata[2]')
    }
  }

  // アイテム
  {
    const e = byType(a, 'item')
    if (!e) {
      ng('アイテムが見える', 'no item')
    } else {
      const item = e.metadata ? e.metadata[8] : null
      // the stack contents come from the shared item writer; the entry itself must be there
      if (item) ok('アイテムが見える', `${e.position} item ${JSON.stringify(item)}`)
      else ng('アイテムのメタデータ', 'no metadata[8]')
    }
  }

  // 表示用とインタラクション
  {
    const block = byType(a, 'block_display')
    const text = byType(a, 'text_display')
    const area = byType(a, 'interaction')
    if (block && text && area) {
      ok('表示用とインタラクションが見える', `block ${block.position} text ${text.position} interaction ${area.position}`)
    } else {
      ng('表示用とインタラクションが見える', `block=${!!block} text=${!!text} interaction=${!!area}`)
    }
    if (text) {
      const t = text.metadata ? text.metadata[23] : null
      if (/hi/.test(JSON.stringify(t || ''))) ok('表示用の文字が届く', JSON.stringify(t))
      else ng('表示用の文字が届く', JSON.stringify(t))
    }
  }

  // TNT は見えて、導火線が尽きると爆発する（クライアントが爆発のパケットを受け取る）
  {
    const e = byType(a, 'tnt')
    if (e) ok('TNT が見える', `${e.position}`)
    else ng('TNT が見える', 'no tnt')
    let seen = false
    for (let i = 0; i < 60; i++) {
      if (explosions.length) { seen = true; break }
      await wait(250)
    }
    if (seen) ok('TNT が爆発する', JSON.stringify(explosions[0]).slice(0, 120))
    else ng('TNT が爆発する', 'no explosion packet')
    let gone = false
    for (let i = 0; i < 20; i++) {
      if (!byType(a, 'tnt')) { gone = true; break }
      await wait(100)
    }
    if (gone) ok('TNT が消える', 'gone')
    else ng('TNT が消える', 'still there')
  }

  // 飛ぶものがブロックに当たる
  {
    const hit = await sawMessage(/projectile ender_pearl block/, 2000)
    if (hit) ok('エンダーパールが壁に当たる', hit)
    else ng('エンダーパールが壁に当たる', JSON.stringify(messages.slice(-6)))
  }

  // 攻撃と右クリック
  {
    const e = byType(a, 'armor_stand')
    if (!e) {
      ng('攻撃が届く', 'no armor_stand')
    } else {
      a.attack(e)
      const hit = await sawMessage(/attack armor_stand/, 2000)
      if (hit) ok('攻撃が届く', hit)
      else ng('攻撃が届く', JSON.stringify(messages.slice(-6)))
      a.activateEntity(e)
      const used = await sawMessage(/interact armor_stand/, 2000)
      if (used) ok('右クリックが届く', used)
      else ng('右クリックが届く', JSON.stringify(messages.slice(-6)))
    }
  }

  // 2 人目は 1 人目から隠される
  try {
    b = await create('CheckerB')
    ok('B が入れる', `position ${b.entity.position}`)
  } catch (e) {
    ng('B が入れる', e.message)
    process.exitCode = 1
    return
  }
  await wait(1500)
  {
    const aSeesB = Object.values(a.entities).find(e => e.username === 'CheckerB')
    const bSeesA = Object.values(b.entities).find(e => e.username === 'CheckerA')
    if (!aSeesB) ok('隠したプレイヤーが見えない', 'A does not see B')
    else ng('隠したプレイヤーが見えない', `A sees B at ${aSeesB.position}`)
    if (bSeesA) ok('隠していないプレイヤーは見える', 'B sees A')
    else ng('隠していないプレイヤーは見える', 'B does not see A')
  }

  const failed = results.filter(r => !r.pass)
  console.log('---')
  console.log(`passed ${results.length - failed.length}/${results.length}`)
  if (failed.length) process.exitCode = 1
  try { a.quit() } catch {}
  try { if (b) b.quit() } catch {}
  await wait(300)
}

main().catch(e => {
  console.error('fatal', e)
  process.exit(1)
})
