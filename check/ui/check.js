'use strict'

// 画面表示（タイトル・タブ・ボスバー・サイドバー・チーム・効果・属性・経験値・音・パーティクル・
// 時間・天気・看板・タブの表示名）の動作確認。check/ui/server のモジュールと組み合わせて使う。
//
// 使い方:
//   go run ./check/ui/server   （別の端末で。ONLINE_MODE=false)
//   node check/ui/check.js [host] [port]
//
// クライアントの版は MINEFLAYER_VERSION（既定は 26.1.2）。
const mineflayer = require('mineflayer')
const { Vec3 } = require('vec3')

const host = process.argv[2] || '127.0.0.1'
const port = parseInt(process.argv[3] || '25583', 10)
const clientVersion = process.env.MINEFLAYER_VERSION || '26.1.2'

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
function check (name, condition, detail) {
  if (condition) ok(name, detail)
  else ng(name, detail)
}

// 最初の 1 体で受け取ったものを集める。
const got = {
  objective: null,
  display: null,
  scores: [],
  bossBars: new Map(),
  effects: [],
  sounds: [],
  particles: [],
  blockEntities: 0
}

async function main () {
  let bot
  try {
    // イベントは spawn より前に来るので、作る前に受け口を用意する
    bot = mineflayer.createBot({ host, port, username: 'UiCheck', version: clientVersion, auth: 'offline' })
    const spawned = new Promise((resolve, reject) => {
      bot.once('spawn', resolve)
      bot.once('kicked', (reason) => reject(new Error('kicked: ' + JSON.stringify(reason))))
      bot.once('error', reject)
      bot.once('end', (reason) => reject(new Error('end: ' + reason)))
    })
    bot.on('bossBarCreated', (bar) => got.bossBars.set(bar._entityUUID, bar))
    bot.on('bossBarUpdated', (bar) => got.bossBars.set(bar._entityUUID, bar))
    bot.on('entityEffect', (entity, effect) => got.effects.push(effect))
    bot.on('soundEffectHeard', (name, pt, volume, pitch) => got.sounds.push({ name, pt, volume, pitch }))
    bot.on('particle', (p) => got.particles.push(p))
    // mineflayer のスコアボードとタイトルの扱いは版によって欠けるので、届いたパケットも見る
    bot._client.on('set_title_text', (p) => { got.titlePacket = p })
    bot._client.on('set_title_subtitle', (p) => { got.subtitlePacket = p })
    bot._client.on('scoreboard_objective', (p) => { if (p.name === 'wisp_sidebar') got.objective = p })
    bot._client.on('scoreboard_display_objective', (p) => { if (p.position === 1) got.display = p })
    bot._client.on('scoreboard_score', (p) => { if (p.scoreName === 'wisp_sidebar') got.scores.push(p) })
    bot.on('blockEntityData', () => { got.blockEntities++ })

    await spawned
    await wait(4000) // タイトル・看板の更新・効果などを待つ

    // タイトル
    check('title', nbtText(got.titlePacket && got.titlePacket.text) === 'UI Title',
      nbtText(got.titlePacket && got.titlePacket.text))
    check('subtitle', nbtText(got.subtitlePacket && got.subtitlePacket.text) === 'UI Subtitle',
      nbtText(got.subtitlePacket && got.subtitlePacket.text))

    // タブ一覧のヘッダーとフッター
    check('tab list header', bot.tablist.header.toString().includes('UI header'), bot.tablist.header.toString())
    check('tab list footer', bot.tablist.footer.toString().includes('UI footer'), bot.tablist.footer.toString())

    // タブの表示名
    const self = bot.players[bot.username]
    check('list name', self && self.displayName && self.displayName.toString().includes('Ranked'),
      self && self.displayName && self.displayName.toString())

    // ボスバー
    const bar = [...got.bossBars.values()].find(b => b && b.title && b.title.toString().includes('UI Boss'))
    check('boss bar', !!bar, bar && `${bar.title} ${bar._health} ${bar._color}`)
    if (bar) {
      check('boss bar progress', Math.abs(bar._health - 0.75) < 0.01, String(bar._health))
      check('boss bar color', bar._color === 'red', bar._color)
      check('boss bar style', bar._dividers === 10, String(bar._dividers))
    }

    // サイドバー: 目標・表示枠・各行のスコアと表示名
    check('sidebar', !!got.objective && nbtText(got.objective.displayText) === 'UI board',
      got.objective && nbtText(got.objective.displayText))
    check('sidebar slot', !!got.display && got.display.name === 'wisp_sidebar',
      got.display && got.display.name)
    const lines = {}
    for (const s of got.scores) lines[s.itemName] = s
    check('sidebar lines', !!lines['#0'] && !!lines['#1'] && lines['#0'].value === 15 && lines['#1'].value === 14,
      Object.keys(lines).join(','))
    check('sidebar line text',
      !!lines['#0'] && nbtText(lines['#0'].display_name) === 'first line' &&
      !!lines['#1'] && nbtText(lines['#1'].display_name) === 'second line',
      (lines['#0'] && nbtText(lines['#0'].display_name)) + '|' + (lines['#1'] && nbtText(lines['#1'].display_name)))

    // チーム
    const team = bot.teamMap[bot.username]
    check('team', !!team && team.prefix.toString().includes('[UI]'), team && team.prefix.toString())
    check('team color', team && team.color === 'aqua', team && team.color)
    check('team suffix', team && team.suffix.toString().includes('done'), team && team.suffix.toString())

    // 効果と属性
    const effects = Object.values(bot.entity.effects || {})
    const speed = effects.find(e => (bot.registry.effects[e.id].name || '').toLowerCase() === 'speed')
    check('effect', !!speed && speed.amplifier === 1, speed && JSON.stringify(speed))
    const attrs = Object.keys(bot.entity.attributes || {})
    check('attribute', attrs.some(k => k.includes('movement_speed')), attrs.join(','))

    // 経験値
    check('experience', bot.experience.level === 5 && Math.abs(bot.experience.progress - 0.5) < 0.01,
      `${bot.experience.level} ${bot.experience.progress}`)

    // 音とパーティクル
    // 音の名前は版の間の id 対応で変わりうるので、鳴った位置と音量で確かめる
    const near = got.sounds.find(s => Math.abs(s.pt.x - 0.5) <= 0.5 && Math.abs(s.pt.z - 0.5) <= 0.5 && s.volume === 1)
    check('sound', !!near, got.sounds.map(s => `${s.name}@${s.pt.x},${s.pt.y},${s.pt.z}`).join(' '))
    check('particle', got.particles.length > 0, String(got.particles.length))

    // 時間と天気
    check('time', bot.time.timeOfDay === 6000 && bot.time.doDaylightCycle === false,
      `timeOfDay ${bot.time.timeOfDay}, cycle ${bot.time.doDaylightCycle}`)
    check('rain', bot.isRaining === true, String(bot.isRaining))

    // 看板: 最初のチャンクに入っている文字と、あとから届いた更新の両方
    const sign = bot.blockAt(new Vec3(2, 65, 0))
    check('sign in chunk', !!sign && !!sign.entity, sign && (sign.entity ? 'nbt' : 'なし'))
    if (sign && sign.entity) {
      const text = signText(sign.entity)
      check('sign text', text.includes('Welcome') && text.includes('UI check'), text.join('|'))
    }
    check('sign update', got.blockEntities > 0, String(got.blockEntities))
    const updated = bot.blockAt(new Vec3(3, 65, 0))
    if (updated && updated.entity) {
      const text = signText(updated.entity)
      check('sign updated text', text.includes('Updated') && text.includes('sign text'), text.join('|'))
    } else {
      ng('sign updated text', 'no block entity')
    }
  } catch (e) {
    ng('session', e.message)
  } finally {
    if (bot) bot.end()
  }
  console.log('---')
  const failed = results.filter(r => !r.pass)
  for (const r of results) if (!r.pass) console.log(`FAIL ${r.name}${r.detail ? ': ' + r.detail : ''}`)
  console.log(`${failed.length === 0 ? 'PASS' : 'FAIL'} ${results.length - failed.length}/${results.length}`)
  process.exitCode = failed.length === 0 ? 0 : 1
}

// prismarine-nbt の木からテキスト部品の文字を取り出す。
function nbtText (tag) {
  if (tag === null || tag === undefined) return ''
  if (typeof tag === 'string') {
    try {
      const parsed = JSON.parse(tag)
      return typeof parsed === 'string' ? parsed : (parsed.text || '')
    } catch {
      return tag
    }
  }
  if (tag.type === 'string') return tag.value
  if (tag.type === 'compound') {
    const v = tag.value || {}
    if (v.text) return nbtText(v.text)
    if (v.translate) return nbtText(v.translate)
    return ''
  }
  return ''
}

// prismarine-nbt の木から看板の文字（front_text.messages）を取り出す。
function signText (nbt) {
  const root = nbt && nbt.value ? nbt.value : nbt
  const front = root && root.front_text
  const list = front && front.value && front.value.messages
  const values = list && list.value && list.value.value
  if (!Array.isArray(values)) return []
  return values.map(v => {
    const s = typeof v === 'string' ? v : (v && v.value) || ''
    try {
      const parsed = JSON.parse(s)
      return typeof parsed === 'string' ? parsed : (parsed.text || '')
    } catch {
      return s
    }
  })
}

main().catch((e) => { console.error(e); process.exit(1) })
