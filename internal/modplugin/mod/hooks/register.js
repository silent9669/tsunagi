// tsunagi's Claude Code mod: one pane that shows how the session is being
// routed — the channel it started on, every target's health, and the requests
// that fell through.
//
// It only exists inside a tsunagi session. tsunagi passes --plugin-dir to the
// Claude Code it starts; a plain `claude` never loads this file, so nothing
// here can read or change anything outside that session.

const PANE = 'tsunagi'
const TAB_KEYS = ['route', 'health', 'usage']

// State the pane draws from. Everything is replaced on each poll, so a
// dropped request leaves no stale row behind.
let tab = 'route'
let base = ''
let status = null
let lastError = ''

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
      description: 'Routing for this session: channel, target health, failovers',
      immediate: true,
    })
    if (clock) return next(e) // a reload registers the hooks again; one timer is enough
    clock = $.clock.every(2000, () => poll($))
    return next(e)
  })

  on('command.run', { command: 'tsunagi' }, async ($) => {
    await poll($)
    const opened = await $.ui.open({ id: PANE, title: 'tsunagi', focus: true, closeOnEscape: true, columns: 44 })
    return opened.isPlaced ? {} : { text: summary() }
  })

  on('ui.render', { component: 'Pane' }, async ($, e, next) => {
    if (e.requestId !== PANE) return next(e)
    const { Box, Text, Button } = $.ui.resolve(e) // eslint-disable-line no-unused-vars
    const redraw = () => $.ui.invalidate('ui.render')

    const tabButton = (key, label, hotkey) =>
      Button({
        key: 'tab-' + key,
        label,
        hotkey,
        plain: true,
        dimColor: tab !== key,
        onPress: () => {
          tab = key
          redraw()
        },
      })

    let body
    if (tab === 'route') body = routeTree(Box, Text)
    else if (tab === 'health') body = healthTree(Box, Text)
    else body = usageTree(Box, Text)

    return Box({
      flexDirection: 'column',
      children: [
        Box({ flexDirection: 'row', columnGap: 2, children: TAB_KEYS.map((k, i) => tabButton(k, tabLabel(k), String(i + 1))) }),
        Text({ children: [' '] }),
        ...body,
        Text({ children: [' '] }),
        Box({
          flexDirection: 'row',
          columnGap: 2,
          children: [
            Button({ key: 'refresh', label: 'Refresh', hotkey: 'r', onPress: () => { poll($) } }),
            Text({ dimColor: true, children: [lastError ? 'last error: ' + lastError : 'updates every 2s'] }),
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
    }
  } catch (err) {
    lastError = String(err && err.message ? err.message : err)
  }
  $.ui.invalidate('ui.render')
}

function summary() {
  if (!status) return 'tsunagi: router did not answer'
  const lines = ['tsunagi · ' + (status.model || 'claude')]
  for (const r of (status.recent || []).slice(-3)) {
    lines.push('  ' + r.provider + '/' + r.model + ' · ' + r.status + ' · ' + r.ms + 'ms')
  }
  return lines.join('\n')
}

// routeTree draws the last few routed requests, newest first.
function routeTree(Box, Text) {
  const recent = (status && status.recent) || []
  if (recent.length === 0) return [Text({ dimColor: true, children: ['No requests routed yet.'] })]
  const rows = [Text({ bold: true, children: ['CHANNEL  ' + ((status && status.model) || 'claude')] }), Text({ children: [' '] })]
  for (const r of recent.slice().reverse().slice(0, 12)) {
    const ok = r.status < 400
    const parts = [pad(r.provider + '/' + r.model, 30), pad(String(r.status), 4), pad(r.ms + 'ms', 8)]
    if (r.skipped) parts.push('+' + r.skipped + ' skipped')
    rows.push(Text({ color: ok ? 'green' : 'red', children: [ok ? '✓ ' : '✗ ', parts.join(' ')] }))
  }
  return rows
}

// healthTree draws each target's circuit: failures, open state, latency.
function healthTree(Box, Text) {
  const health = (status && status.health) || {}
  const keys = Object.keys(health).sort()
  if (keys.length === 0) return [Text({ dimColor: true, children: ['No target has been tried yet.'] })]
  const rows = [Text({ bold: true, children: ['TARGETS'] }), Text({ children: [' '] })]
  for (const k of keys) {
    const h = health[k]
    const state = h.open ? 'circuit open' : h.fails ? h.fails + ' failing' : 'ready'
    const colour = h.open ? 'red' : h.fails ? 'yellow' : 'green'
    rows.push(Text({ color: colour, children: [pad(k, 32), pad(state, 14), h.ms ? h.ms + 'ms' : ''] }))
  }
  return rows
}

// usageTree draws each provider's running total since the session began:
// requests, the tokens its replies reported, failures, and the accounts
// passed over before a request was served.
function usageTree(Box, Text) {
  const usage = (status && status.usage) || []
  if (usage.length === 0) return [Text({ dimColor: true, children: ['No provider has served a request yet.'] })]
  const rows = [Text({ bold: true, children: ['USAGE  since this session began'] }), Text({ children: [' '] })]
  for (const u of usage) {
    const parts = [pad(u.provider + (u.account && u.account !== u.provider ? '/' + u.account : ''), 30), pad(String(u.requests), 6), pad(fmtTokens(u.in + u.out), 12)]
    if (u.failures) parts.push(pad(u.failures + ' failed', 11))
    if (u.skipped) parts.push('+' + u.skipped + ' skipped')
    if (u.last_ms) parts.push(u.last_ms + 'ms')
    const colour = u.failures >= u.requests ? 'red' : u.failures ? 'yellow' : 'green'
    rows.push(Text({ color: colour, children: [parts.join(' ').trim()] }))
  }
  return rows
}

// fmtTokens keeps the token column narrow on a wide terminal.
function fmtTokens(n) {
  if (n >= 1000000) return (n / 1000000).toFixed(1) + 'M'
  if (n >= 1000) return (n / 1000).toFixed(1) + 'k'
  return String(n)
}

// pad right-fills a cell so columns line up in a terminal.
function pad(s, n) {
  s = String(s)
  return s.length >= n ? s.slice(0, n) : s + ' '.repeat(n - s.length)
}
