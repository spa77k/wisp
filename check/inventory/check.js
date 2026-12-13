'use strict'

// アイテム・インベントリ・メニューの動作確認。mineflayer（26.1.2 のクライアント）で
// サーバーにつなぎ、アイテムが届くこと、収納メニューで物を出し入れできること、
// 見ている人全員に反映されること、メニューのクリックが通知されることを確かめる。
//
// 使い方: node check.js [host] [port]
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

function create (username) {
  return new Promise((resolve, reject) => {
    const bot = mineflayer.createBot({ host, port, username, version: clientVersion, auth: 'offline' })
    bot.once('spawn', () => resolve(bot))
    bot.once('kicked', (reason) => reject(new Error('kicked: ' + JSON.stringify(reason))))
    bot.once('error', reject)
    bot.once('end', (reason) => reject(new Error('end: ' + reason)))
  })
}

function count (bot, name) {
  return bot.inventory.items().filter(i => i.name === name).reduce((n, i) => n + i.count, 0)
}

async function main () {
  const messages = []
  let a, b
  try {
    a = await create('InvA')
    ok('A が入れる', `position ${a.entity.position}`)
  } catch (e) {
    ng('A が入れる', e.message)
    process.exitCode = 1
    return
  }
  a.on('message', (msg) => messages.push(msg.toString()))
  await wait(1000)

  // アイテムが届く
  a.chat('/inv give stone 10')
  await wait(500)
  if (count(a, 'stone') === 10) ok('アイテムが inventory に届く', `stone=${count(a, 'stone')}`)
  else ng('アイテムが inventory に届く', JSON.stringify(a.inventory.items().map(i => `${i.name}x${i.count}`)))

  // データコンポーネントの付いたアイテムが読める
  a.chat('/inv fancy')
  await wait(700)
  {
    const item = a.inventory.items().find(i => i.name === 'diamond_sword')
    const map = item && item.components
      ? Object.fromEntries(item.components.map(c => [c.type, c.data === undefined ? true : c.data]))
      : {}
    const customName = map.custom_name && map.custom_name.value && map.custom_name.value.text && map.custom_name.value.text.value
    const problems = []
    if (!item) problems.push('no sword')
    if (customName !== 'Check Sword') problems.push('custom_name=' + JSON.stringify(map.custom_name))
    if (map.custom_name && map.custom_name.value && map.custom_name.value.italic &&
        map.custom_name.value.italic.value !== 0) problems.push('italic')
    if (map.max_stack_size !== 8) problems.push('max_stack_size=' + map.max_stack_size)
    if (map.item_model !== 'spa77:rifle') problems.push('item_model=' + map.item_model)
    if (map.enchantment_glint_override !== true) problems.push('glint')
    if (map.unbreakable === undefined) problems.push('unbreakable')
    if (!map.enchantments || !/"id":\s*\d+/.test(JSON.stringify(map.enchantments)) || !/"level":\s*5/.test(JSON.stringify(map.enchantments))) problems.push('enchantments=' + JSON.stringify(map.enchantments))
    if (!map.lore || !/a line of lore/.test(JSON.stringify(map.lore))) problems.push('lore')
    if (!map.attribute_modifiers || !/inventorycheck:gun/.test(JSON.stringify(map.attribute_modifiers))) problems.push('attributes')
    if (!map.tooltip_display || !map.tooltip_display.hiddenComponents || !map.tooltip_display.hiddenComponents.length) problems.push('tooltip_display')
    if (map.dyed_color === undefined) problems.push('dyed_color')
    if (problems.length) ng('データコンポーネントの付いたアイテムが読める', problems.join(', '))
    else ok('データコンポーネントの付いたアイテムが読める', Object.keys(map).join(','))
  }

  // 収納メニューを開くと中身が読める
  a.chat('/inv storage')
  await wait(1000)
  const win = a.currentWindow
  if (win && win.slots) {
    const stone = win.slots[0]
    const diamond = win.slots[1]
    if (stone && stone.name === 'stone' && stone.count === 10 && diamond && diamond.name === 'diamond' && diamond.count === 3) {
      ok('収納メニューの中身が読める', `0=${stone.name}x${stone.count} 1=${diamond.name}x${diamond.count}`)
    } else {
      ng('収納メニューの中身が読める', JSON.stringify(win.slots.slice(0, 2)))
    }
    // 自分のインベントリの部分に stone が並んでいる
    if (win.slots[9 + 27] && win.slots[9 + 27].name === 'stone') {
      ok('メニューに自分のインベントリが出る')
    } else {
      ng('メニューに自分のインベントリが出る', JSON.stringify(win.slots.slice(9, 12)))
    }
  } else {
    ng('収納メニューの中身が読める', 'no window')
  }

  // メニューから持ち上げて自分のインベントリへ移す
  if (a.currentWindow) {
    try {
      // スロット 1（diamond x3）を左クリックで持ち上げる
      await a.clickWindow(1, 0, 0)
      await wait(300)
      const carried = a.currentWindow && a.currentWindow.slots[1]
      // メニューのスロットが空になったか、カーソルに載ったか
      a.chat('/inv items')
      await wait(400)
      // プレイヤーのインベントリの最初の空きスロット（メニューでは 9+27 から）
      let target = -1
      for (let i = 9; i < 45; i++) {
        if (a.currentWindow && !a.currentWindow.slots[i]) { target = i; break }
      }
      if (target >= 0) {
        await a.clickWindow(target, 0, 0)
        await wait(400)
      }
      // the player's part of the window: menu slots 9..44
      let got = 0
      for (let i = 9; i < 45; i++) {
        const slot = a.currentWindow && a.currentWindow.slots[i]
        if (slot && slot.name === 'diamond') got += slot.count
      }
      if (got === 3) ok('メニューから自分のインベントリへ移せる', `diamond=${got}`)
      else ng('メニューから自分のインベントリへ移せる', `diamond=${got} slot1=${carried && carried.name} target=${target} slots=${JSON.stringify((a.currentWindow ? a.currentWindow.slots.slice(9, 12) : []))}`)
    } catch (e) {
      ng('メニューから自分のインベントリへ移せる', 'click error: ' + e.message)
    }
  }

  // もう 1 人が同じメニューを開き、片方の操作がもう片方に見える
  try {
    b = await create('InvB')
    b.on('message', (msg) => messages.push(msg.toString()))
    await wait(800)
    b.chat('/inv storage')
    await wait(1000)
    if (b.currentWindow && b.currentWindow.slots[0] && b.currentWindow.slots[0].name === 'stone') {
      ok('2 人目も同じメニューを開ける')
    } else {
      ng('2 人目も同じメニューを開ける', JSON.stringify(b.currentWindow && b.currentWindow.slots.slice(0, 2)))
    }
    // A がスロット 0 の stone を shift クリックで持ち出す
    if (a.currentWindow && a.currentWindow.slots[0]) {
      await a.clickWindow(0, 0, 1)
      await wait(600)
      const seen = b.currentWindow && b.currentWindow.slots[0]
      if (!seen) ok('片方の操作がもう片方に見える', 'slot 0 is now empty')
      else ng('片方の操作がもう片方に見える', `slot 0 = ${seen.name}x${seen.count}`)
    }
  } catch (e) {
    ng('2 人目も同じメニューを開ける', e.message)
  }

  // メニューを閉じられる
  if (a.currentWindow) {
    a.closeWindow(a.currentWindow)
    await wait(400)
    if (!a.currentWindow) ok('メニューを閉じられる')
    else ng('メニューを閉じられる', 'still open')
  }

  // クリックを取り消すメニューはクリックが通知されるだけで中身が変わらない
  a.chat('/inv menu')
  await wait(800)
  if (a.currentWindow) {
    try {
      await a.clickWindow(0, 0, 0)
      await wait(500)
      const clicked = messages.some(m => /^clicked 0 type 0/.test(m))
      const still = a.currentWindow && a.currentWindow.slots[0]
      if (clicked && still && still.name === 'stone') ok('取り消すメニューはクリックを通知して中身を保つ', JSON.stringify(still))
      else ng('取り消すメニューはクリックを通知して中身を保つ', `clicked=${clicked} slot0=${JSON.stringify(still)}`)
      a.closeWindow(a.currentWindow)
      await wait(300)
    } catch (e) {
      ng('取り消すメニューはクリックを通知して中身を保つ', 'click error: ' + e.message)
    }
  } else {
    ng('取り消すメニューはクリックを通知して中身を保つ', 'no window')
  }

  // クールダウンを送っても切断されない
  a.chat('/inv cooldown ender_pearl')
  await wait(800)
  if (a.entity) ok('クールダウンを送っても切断されない')
  else ng('クールダウンを送っても切断されない', 'connection ended')

  // 結果
  const failed = results.filter(r => !r.pass)
  console.log('---')
  console.log(`passed ${results.length - failed.length}/${results.length}`)
  if (failed.length) process.exitCode = 1
  try { a.quit() } catch {}
  try { b && b.quit() } catch {}
  await wait(300)
}

main().catch(e => {
  console.error('fatal', e)
  process.exit(1)
})
