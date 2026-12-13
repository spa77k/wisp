'use strict'

// 体力・被弾・設置・飲食・しゃがみ・走り・腕振り・死と復活がサーバーに届き、体力の表示が
// 合うことを mineflayer で確かめる。サーバーは check/combat/main.go（石の床と、受け取った
// 行動をチャットで知らせるモジュール）。
//
// 使い方: node check.js [host] [port]
// クライアントの版は MINEFLAYER_VERSION（既定は 26.1.2）。26.2・26.3 へは via.js が
// ViaProxy 越しにつなぐ。
const mineflayer = require('mineflayer')
const { Vec3 } = require('vec3')

const host = process.argv[2] || '127.0.0.1'
const port = parseInt(process.argv[3] || '25584', 10)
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
function waitFor (re, timeout = 10000) {
  return new Promise((resolve, reject) => {
    const seen = messages.slice()
    const found = seen.find(m => re.test(m))
    if (found) return resolve(found)
    const timer = setTimeout(() => {
      bot.removeListener('message', onMessage)
      reject(new Error(`no message ${re} (got ${JSON.stringify(messages.slice(-6))})`))
    }, timeout)
    function onMessage (msg) {
      const text = msg.toString()
      if (!re.test(text)) return
      clearTimeout(timer)
      bot.removeListener('message', onMessage)
      resolve(text)
    }
    bot.on('message', onMessage)
  })
}

let bot
function create (username) {
  return new Promise((resolve, reject) => {
    bot = mineflayer.createBot({ host, port, username, version: clientVersion, auth: 'offline' })
    bot.on('message', (msg) => messages.push(msg.toString()))
    bot.once('spawn', () => resolve(bot))
    bot.once('kicked', (reason) => reject(new Error('kicked: ' + JSON.stringify(reason))))
    bot.once('error', reject)
    bot.once('end', (reason) => reject(new Error('end: ' + reason)))
  })
}

async function main () {
  try {
    await create('CombatBot')
    ok('つながる', `position ${bot.entity.position}`)
  } catch (e) {
    ng('つながる', e.message)
    process.exitCode = 1
    return
  }
  await bot.waitForChunksToLoad()
  await wait(1000)

  // 体力と満腹度の表示
  if (bot.health === 15 && bot.food === 10) ok('体力と満腹度の表示が合う', `health ${bot.health} food ${bot.food}`)
  else ng('体力と満腹度の表示が合う', `health ${bot.health} food ${bot.food}`)
  if (bot.game.gameMode === 'survival') ok('サバイバルで入る', bot.game.gameMode)
  else ng('サバイバルで入る', bot.game.gameMode)
  if (bot.heldItem && bot.heldItem.name === 'stone') ok('持っている物が届く', bot.heldItem.name)
  else ng('持っている物が届く', bot.heldItem && bot.heldItem.name)

  // ブロックを置く
  try {
    // 床のうち、上が空いているところに置く（同じサーバーで続けて走らせても空きが見つかる）
    const spots = []
    for (let x = -4; x <= 4; x++) for (let z = -4; z <= 4; z++) spots.push([x, z])
    spots.sort((a, b) => (a[0] * a[0] + a[1] * a[1]) - (b[0] * b[0] + b[1] * b[1]))
    // 自分の体の中にはサーバーが置かせないので、体にかかる場所は除く
    const pos = bot.entity.position
    const hits = (x, z) => x < pos.x + 0.3 && x + 1 > pos.x - 0.3 && z < pos.z + 0.3 && z + 1 > pos.z - 0.3
    let ref = null
    let dest = null
    for (const [x, z] of spots) {
      if (hits(x, z)) continue
      const floor = bot.blockAt(new Vec3(x, 64, z))
      const above = bot.blockAt(new Vec3(x, 65, z))
      if (floor && floor.name === 'stone' && above && above.name === 'air') {
        ref = floor
        dest = new Vec3(x, 65, z)
        break
      }
    }
    if (!ref) throw new Error('no empty spot above the floor')
    await bot.placeBlock(ref, new Vec3(0, 1, 0))
    await waitFor(new RegExp(`^place ${dest.x} ${dest.y} ${dest.z} stone$`))
    const placed = bot.blockAt(dest)
    if (placed && placed.name === 'stone') ok('ブロックが置ける', `place ${dest.x} ${dest.y} ${dest.z} ${placed.name}`)
    else ng('ブロックが置ける', `block is ${placed && placed.name}`)
  } catch (e) {
    ng('ブロックが置ける', e.message)
  }

  // アイテムを使う（リンゴを食べる）
  try {
    bot.setQuickBarSlot(1)
    await wait(500)
    if (!bot.heldItem || bot.heldItem.name !== 'apple') throw new Error(`held item is ${bot.heldItem && bot.heldItem.name}`)
    bot.activateItem()
    await waitFor(/^used apple hand 0$/)
    ok('アイテムを使うと届く', 'used apple hand 0')
    await waitFor(/^ate apple health 20\.0 food 20$/, 15000)
    ok('食べ終わると消費され、体力と満腹度が上がる', `health ${bot.health} food ${bot.food}`)
    if (bot.health === 20 && bot.food === 20) ok('食べたあとの表示が合う', `health ${bot.health} food ${bot.food}`)
    else ng('食べたあとの表示が合う', `health ${bot.health} food ${bot.food}`)
    bot.deactivateItem()
  } catch (e) {
    ng('アイテムを使うと届く', e.message)
  }

  // 被弾（赤い点滅とダメージの向き）がクライアントで崩れない
  try {
    bot.chat('hurt')
    await waitFor(/^hurt health 18\.0$/)
    await wait(500)
    if (bot.health === 18) ok('被弾の表示が合う', `health ${bot.health}`)
    else ng('被弾の表示が合う', `health ${bot.health}`)
  } catch (e) {
    ng('被弾の表示が合う', e.message)
  }

  // しゃがむ
  try {
    bot.setControlState('sneak', true)
    await waitFor(/^sneak true$/)
    bot.setControlState('sneak', false)
    await waitFor(/^sneak false$/)
    ok('しゃがみが届く', 'sneak true / sneak false')
  } catch (e) {
    ng('しゃがみが届く', e.message)
  }

  // 走る（mineflayer は 26.x でも 1.8 の番号 3/4 を送るので、26.x の 1/2 を自分で送る）
  try {
    const entityAction = (actionId) => bot._client.write('entity_action', {
      entityId: bot.entity.id,
      actionId,
      jumpBoost: 0
    })
    entityAction(1) // start_sprinting
    await waitFor(/^sprint true$/)
    entityAction(2) // stop_sprinting
    await waitFor(/^sprint false$/)
    ok('走りが届く', 'sprint true / sprint false')
  } catch (e) {
    ng('走りが届く', e.message)
  }

  // 腕を振る
  try {
    bot.swingArm('right')
    await waitFor(/^swing$/)
    ok('腕振りが届く', 'swing')
  } catch (e) {
    ng('腕振りが届く', e.message)
  }

  // 死んで復活する
  try {
    bot.once('death', () => bot.respawn())
    bot.chat('die')
    await waitFor(/^respawn$/, 15000)
    await wait(1000)
    const alive = bot.health > 0 && bot.entity && Math.abs(bot.entity.position.y - 65) < 3
    if (alive) ok('死んで復活できる', `health ${bot.health} position ${bot.entity.position}`)
    else ng('死んで復活できる', `health ${bot.health} position ${bot.entity && bot.entity.position}`)
  } catch (e) {
    ng('死んで復活できる', e.message)
  }

  // 20 秒つないでも切断されない
  {
    let ended = false
    bot.once('end', () => { ended = true })
    await wait(20000)
    if (!ended && bot.entity) ok('20 秒つないでも切断されない', `${bot.entity.position}`)
    else ng('20 秒つないでも切断されない', 'connection ended')
  }

  const failed = results.filter(r => !r.pass)
  console.log('---')
  console.log(`passed ${results.length - failed.length}/${results.length}`)
  if (failed.length) process.exitCode = 1
  try { bot.quit() } catch {}
  await wait(300)
}

main().catch((e) => {
  console.error('fatal', e)
  process.exit(1)
})
