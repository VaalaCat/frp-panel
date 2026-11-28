import assert from 'node:assert/strict'
import { readFile } from 'node:fs/promises'
import test from 'node:test'

import ts from 'typescript'

const terminalSource = await readFile(new URL('./terminal.ts', import.meta.url), 'utf8')
const transpiled = ts.transpileModule(terminalSource, {
  compilerOptions: {
    module: ts.ModuleKind.ES2020,
    target: ts.ScriptTarget.ES2020,
  },
  fileName: 'terminal.ts',
  reportDiagnostics: true,
})
const errors = (transpiled.diagnostics ?? []).filter(
  (diagnostic) => diagnostic.category === ts.DiagnosticCategory.Error,
)
assert.deepEqual(errors, [], 'terminal.ts must transpile without TypeScript errors')
const terminalModuleURL = `data:text/javascript;base64,${Buffer.from(transpiled.outputText).toString('base64')}`
const {
  createTerminalConnectionLifecycle,
  terminalConnectionIdentity,
  terminalWebsocketUrl,
} = await import(terminalModuleURL)

test('terminal websocket URL carries typed master client parameters', async (t) => {
  const cases = [
    { name: 'https frps', protocol: 'https:', clientType: 2, height: 20, width: 80, wantProtocol: 'wss:' },
    { name: 'http frpc', protocol: 'http:', clientType: 1, height: 24, width: 120, wantProtocol: 'ws:' },
    { name: 'zero dimensions', protocol: 'https:', clientType: 2, height: 0, width: 0, wantProtocol: 'wss:' },
  ]

  for (const testCase of cases) {
    await t.test(testCase.name, async () => {
      Object.defineProperty(globalThis, 'location', {
        configurable: true,
        value: { protocol: testCase.protocol, host: 'panel.example' },
      })

      const url = new URL(
        await terminalWebsocketUrl('server-a', testCase.clientType, testCase.height, testCase.width),
      )

      assert.equal(url.protocol, testCase.wantProtocol)
      assert.equal(url.pathname, '/api/v1/pty/server-a')
      assert.equal(url.searchParams.get('client_type'), testCase.clientType.toString())
      assert.equal(url.searchParams.get('height'), testCase.height.toString())
      assert.equal(url.searchParams.get('width'), testCase.width.toString())
    })
  }
})

test('terminal connection identity stays stable across equivalent status objects', () => {
  const first = terminalConnectionIdentity('client-a', 1, 'linux/amd64')
  const equivalent = terminalConnectionIdentity('client-a', 1, 'linux/amd64')
  const darwin = terminalConnectionIdentity('client-a', 1, 'darwin/arm64')
  const windows = terminalConnectionIdentity('client-a', 1, 'windows/amd64')

  assert.notEqual(first, equivalent)
  assert.equal(first.clientID, equivalent.clientID)
  assert.equal(first.clientType, equivalent.clientType)
  assert.equal(first.platform, equivalent.platform)
  assert.equal(first.windowsMode, equivalent.windowsMode)
  assert.equal(first.platform, 'linux/amd64')
  assert.notEqual(first.platform, darwin.platform)
  assert.equal(first.windowsMode, false)
  assert.equal(darwin.windowsMode, false)
  assert.equal(windows.windowsMode, true)
})

test('terminal connection lifecycle replaces typed targets and closes old sockets', async () => {
  Object.defineProperty(globalThis, 'location', {
    configurable: true,
    value: { protocol: 'https:', host: 'panel.example' },
  })
  const sockets = []
  const currentDuringClose = []
  let lifecycle
  lifecycle = createTerminalConnectionLifecycle((url) => {
    const socket = {
      url,
      closeCodes: [],
      close(code) {
        currentDuringClose.push(lifecycle.isCurrent(this))
        this.closeCodes.push(code)
      },
    }
    sockets.push(socket)
    return socket
  })

  const frpc = await lifecycle.connect('same-id', 1, 24, 80)
  const frps = await lifecycle.connect('same-id', 2, 24, 80)
  const otherID = await lifecycle.connect('other-id', 2, 24, 80)

  assert.equal(sockets.length, 3)
  assert.equal(new URL(frpc.url).searchParams.get('client_type'), '1')
  assert.equal(new URL(frps.url).searchParams.get('client_type'), '2')
  assert.equal(new URL(otherID.url).pathname, '/api/v1/pty/other-id')
  assert.deepEqual(frpc.closeCodes, [1000])
  assert.deepEqual(frps.closeCodes, [1000])
  assert.deepEqual(otherID.closeCodes, [])
  assert.deepEqual(currentDuringClose, [false, false])

  const statusEvents = []
  const recordIfCurrent = (socket, event) => {
    if (lifecycle.isCurrent(socket)) {
      statusEvents.push(event)
    }
  }
  recordIfCurrent(frpc, 'stale close')
  recordIfCurrent(frpc, 'stale error')
  recordIfCurrent(frpc, 'stale message')
  recordIfCurrent(otherID, 'current message')
  assert.deepEqual(statusEvents, ['current message'])

  lifecycle.close()
  assert.deepEqual(otherID.closeCodes, [1000])
  assert.deepEqual(currentDuringClose, [false, false, false])
})

test('terminal connection cleanup cancels a pending socket target', async () => {
  Object.defineProperty(globalThis, 'location', {
    configurable: true,
    value: { protocol: 'http:', host: 'panel.example' },
  })
  const openedURLs = []
  const lifecycle = createTerminalConnectionLifecycle((url) => {
    openedURLs.push(url)
    return { close() {} }
  })

  const pending = lifecycle.connect('client-a', 1, 24, 80)
  lifecycle.close()

  assert.equal(await pending, undefined)
  assert.deepEqual(openedURLs, [])
})
