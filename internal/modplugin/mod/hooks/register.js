// tsunagi's Claude Code mod: one pane that shows how the session is being
// routed — the channel it started on, every target's health, what each
// provider has used, and the requests that fell through.
//
// It only exists inside a tsunagi session. tsunagi passes --plugin-dir to
// the Claude Code it starts; a plain `claude` never loads this file, so
// nothing here can read or change anything outside that session.

const PANE = 'tsunagi'
const TAB_KEYS = ['route', 'health', 'usage']
const PANE_WIDTH = 58
const RULE = '─'.repeat(PANE_WIDTH)

// State the pane draws from. Everything is replaced on each poll, so a
// dropped request leaves no stale row behind.
let tab = 'route'
let base = ''
let status = null
let lastError = ''
let lastPoll = ''

let clock = null

export function register(on) {
  on('session.start', async ($, e, next) => {
    // The router address is the base ANTHROPIC_BASE_URL: it already carries
    // the session token, so the status request needs no other credential.
    // The module has no process object; $.env is how a mod reads env vars.
    const url = await $.env.get('ANTHROPIC_BASE_URL')
    if (!url) return next(e) // not a tsunagi session: stay completely inert
    base = url.replace(/\/$/, '')
    await $.command.register({
      name: 'tsunagi',
      description: 'Routing for this session: channel, target health, usage, failovers',
      immediate: true,
    })
    if (clock) return next(e) // a reload registers the hooks again; one timer is enough
    clock = $.clock.every(2000, () => poll($))
    return next(e)
  })

  on('command.run', { command: 'tsunagi' }, async ($) => {
    await poll($)
    const opened = await $.ui.open({ id: PANE, title: 'tsunagi', focus: true, closeOnEscape: true, columns: PANE_WIDTH })
    return opened.isPlaced ? {} : { text: summary() }
  })

  on('ui.render', { component: 'Pane' }, async ($, e, next) => {
    if (e.requestId !== PANE) return next(e)
    const { Box, Text, Button } = $.ui.resolve(e)
    const redraw = () => $.ui.invalidate('ui.render')

    const tabButton = (key) =>
      Button({
        key: 'tab-' + key,
        label: (tab === key ? '▸ ' : '  ') + tabLabel(key),
        hotkey: String(TAB_KEYS.indexOf(key) + 1),
        plain: true,
        dimColor: tab !== key,
        onPress: () => {
          tab = key
          redraw()
        },
      })

    let body
    if (tab === 'route') body = routeTree(Box, Text)
    else if (tab === 'health') body = healthTree(Text)
    else body = usageTree(Box, Text)

    const channel = (status && status.model) || 'claude'
    const updated = lastError ? 'last error: ' + lastError : lastPoll ? 'up ' + lastPoll : 'updates every 2s'

    return Box({
      flexDirection: 'column',
      children: [
        Box({
          flexDirection: 'row',
          columnGap: 1,
          children: [
            Text({ bold: true, children: ['◆ tsunagi'] }),
            Text({ dimColor: true, children: ['·'] }),
            Text({ dimColor: true, children: ['channel'] }),
            Text({ children: [channel] }),
          ],
        }),
        Text({ dimColor: true, children: [RULE] }),
        Box({ flexDirection: 'row', columnGap: 1, children: TAB_KEYS.map(tabButton) }),
        Text({ children: [' '] }),
        ...body,
        Text({ children: [' '] }),
        Text({ dimColor: true, children: [RULE] }),
        Box({
          flexDirection: 'row',
          columnGap: 2,
          children: [
            Button({ key: 'refresh', label: 'Refresh', hotkey: 'r', onPress: () => { poll($) } }),
            Text({ dimColor: true, children: [updated] }),
          ],
        }),
      ],
    })
  })
}

function tabLabel(key) {
  if (key === 'route') return 'Route'
  if (key === 'health') return 'Health'
  return 'Usage'
}

// poll fetches the router's status and asks for a redraw when it changes.
async function poll($) {
  if (!base) return
  try {
    // $.http.fetch resolves to { status, ok, headers, text }; the body is
    // already read, so parse the text rather than calling Response.json.
    const res = await $.http.fetch(base + '/tsunagi/status')
    if (!res.ok) {
      lastError = 'HTTP ' + res.status
    } else {
      status = JSON.parse(res.text)
      lastError = ''
      lastPoll = clockNow()
    }
  } catch (err) {
    lastError = String(err && err.message ? err.message : err)
    lastPoll = clockNow()
  }
  $.ui.invalidate('ui.render')
}

// clockNow is the wall clock as HH:MM:SS, for the "up" time in the footer.
function clockNow() {
  const d = new Date()
  const p = (n) => String(n).padStart(2, '0')
  return p(d.getHours()) + ':' + p(d.getMinutes()) + ':' + p(d.getSeconds())
}

function summary() {
  if (!status) return 'tsunagi: router did not answer'
  const lines = ['◆ tsunagi · ' + (status.model || 'claude')]
  for (const r of (status.recent || []).slice(-3)) {
    const ok = r.status > 0 && r.status < 400
    lines.push('  ' + (ok ? '✓' : '✗') + ' ' + pad(String(r.status), 4) + pad(r.provider + '/' + r.model, 34) + r.ms + 'ms')
  }
  return lines.join('\n')
}

// headerRow is the dim column heading of a table, padded the same way as
// its rows so the two line up.
function headerRow(Text, cols) {
  return Text({ dimColor: true, children: [cols.map(([name, w]) => pad(name, w)).join('').trimEnd()] })
}

// routeTree draws the last few routed requests, newest first.
function routeTree(Box, Text) {
  const recent = (status && status.recent) || []
  const rows = [headerRow(Text, [['STATUS', 7], ['TIME', 7], ['REQUEST', 40]])]
  if (recent.length === 0) {
    rows.push(Text({ dimColor: true, children: ['  No requests routed yet.'] }))
    return rows
  }
  for (const r of recent.slice().reverse().slice(0, 12)) {
    const ok = r.status > 0 && r.status < 400
    const code = r.status ? String(r.status) : '--'
    const left = (ok ? '✓ ' : '✗ ') + pad(code, 5) + pad(r.ms + 'ms', 7) + r.provider + '/' + r.model
    const right = []
    if (r.skipped) right.push('+' + r.skipped + ' skipped')
    if (r.via && r.via !== r.provider + '/' + r.model) right.push('via ' + r.via)
    const children = [Text({ color: ok ? 'green' : 'red', children: [trunc(left, 54)] })]
    if (right.length) children.push(Text({ dimColor: true, children: [right.join(' · ')] }))
    rows.push(Box({ flexDirection: 'row', columnGap: 2, children }))
  }
  return rows
}

// healthTree draws each target's circuit: failures, open state, latency.
function healthTree(Text) {
  const health = (status && status.health) || {}
  const keys = Object.keys(health).sort()
  const rows = [headerRow(Text, [['', 2], ['TARGET', 30], ['STATE', 18], ['LATENCY', 8]])]
  if (keys.length === 0) {
    rows.push(Text({ dimColor: true, children: ['  No target has been tried yet.'] }))
    return rows
  }
  for (const k of keys) {
    const h = health[k]
    const state = h.open ? '● open until ' + timeOf(h.since) : h.fails ? '▲ ' + h.fails + ' failing' : '● ready'
    const colour = h.open ? 'red' : h.fails ? 'yellow' : 'green'
    const line = '  ' + pad(trunc(k, 30), 30) + pad(state, 18) + (h.ms ? h.ms + 'ms' : '')
    rows.push(Text({ color: colour, children: [line] }))
  }
  return rows
}

// usageTree draws each provider's running total since the session began:
// requests, the tokens its replies reported, failures, and the accounts
// passed over before a request was served.
function usageTree(Box, Text) {
  const usage = (status && status.usage) || []
  const rows = [headerRow(Text, [['', 2], ['PROVIDER', 24], ['', 2], ['REQUESTS', 9], ['TOKENS', 9], ['', 2], ['NOTE', 12]])]
  if (usage.length === 0) {
    rows.push(Text({ dimColor: true, children: ['  No provider has served a request yet.'] }))
    return rows
  }
  let totalReqs = 0
  let totalTokens = 0
  for (const u of usage) {
    const name = u.provider + (u.account && u.account !== u.provider ? '/' + u.account : '')
    const tokens = u.in + u.out
    totalReqs += u.requests
    totalTokens += tokens
    const note = []
    if (u.failures) note.push(u.failures + ' failed')
    if (u.skipped) note.push('+' + u.skipped + ' skipped')
    if (!note.length && u.last_ms) note.push(u.last_ms + 'ms')
    const colour = u.failures >= u.requests ? 'red' : u.failures ? 'yellow' : 'green'
    rows.push(Box({
      flexDirection: 'row',
      columnGap: 2,
      children: [
        Text({ color: colour, children: [(u.failures >= u.requests ? '✗ ' : '✓ ') + pad(trunc(name, 24), 24)] }),
        Text({ children: [pad(String(u.requests), 9) + pad(fmtTokens(tokens), 9)] }),
        Text({ dimColor: true, children: [note.join(' · ')] }),
      ],
    }))
  }
  rows.push(Text({ dimColor: true, children: ['  ' + RULE]}))
  rows.push(Text({ bold: true, children: ['  ' + pad('total', 24) + '  ' + pad(String(totalReqs), 9) + pad(fmtTokens(totalTokens), 9)] }))
  return rows
}

// timeOf turns an RFC3339 stamp into HH:MM:SS, or answers it unchanged
// when it is not one.
function timeOf(s) {
  if (!s) return ''
  const m = /T(\d\d:\d\d:\d\d)/.exec(s)
  return m ? m[1] : s
}

// fmtTokens keeps the token column narrow on a wide terminal.
function fmtTokens(n) {
  if (n >= 1000000) return (n / 1000000).toFixed(1) + 'M'
  if (n >= 1000) return (n / 1000).toFixed(1) + 'k'
  return String(n)
}

// trunc cuts a string to n characters with an ellipsis, so one long model
// name cannot push the columns after it off the pane.
function trunc(s, n) {
  s = String(s)
  return s.length > n ? s.slice(0, n - 1) + '…' : s
}

// pad right-fills a cell so columns line up in a terminal.
function pad(s, n) {
  s = String(s)
  const cut = s.length > n ? s.slice(0, n) : s
  return cut + ' '.repeat(Math.max(n - cut.length, 0))
}
