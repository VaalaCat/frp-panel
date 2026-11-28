import assert from 'node:assert/strict'
import { mkdtemp, readFile, rm, writeFile } from 'node:fs/promises'
import { tmpdir } from 'node:os'
import path from 'node:path'
import { spawnSync } from 'node:child_process'
import test from 'node:test'
import { fileURLToPath } from 'node:url'

import ts from 'typescript'

const displaySource = await readFile(new URL('./wg-display.ts', import.meta.url), 'utf8')
const transpiled = ts.transpileModule(displaySource, {
  compilerOptions: {
    module: ts.ModuleKind.ES2020,
    target: ts.ScriptTarget.ES2020,
  },
  fileName: 'wg-display.ts',
  reportDiagnostics: true,
})
const errors = (transpiled.diagnostics ?? []).filter(
  (diagnostic) => diagnostic.category === ts.DiagnosticCategory.Error,
)
assert.deepEqual(errors, [], 'wg-display.ts must transpile without TypeScript errors')
const displayModuleURL = `data:text/javascript;base64,${Buffer.from(transpiled.outputText).toString('base64')}`
const {
  acceptLoadedReadableItem,
  buildWireGuardEditConfig,
  chooseReadableItem,
  createLocalAddress,
  createReadableChoiceState,
  keepReadableChoiceOnLoadFailure,
  isValidIPv4OrCIDR,
  endpointAddress,
  endpointOwnerLabel,
  linkMemberDisplay,
  nextDefaultDisplayName,
  parseRouteChangeSummary,
  readableChoiceOptions,
  routeMemberDisplayLabel,
  routeMemberLabel,
  updateReadableChoiceID,
  wireGuardDownloadName,
  wireGuardFormErrorKey,
  wireGuardLabel,
  wireGuardSecondaryText,
} = await import(displayModuleURL)

test('endpointAddress prefers a trimmed URI over host and port', () => {
  assert.equal(endpointAddress({ uri: '  relay://edge.example  ', host: 'ignored.example', port: 51820 }), 'relay://edge.example')
})

test('endpointAddress formats a complete host and valid port', () => {
  assert.equal(endpointAddress({ uri: '', host: '  edge.example  ', port: 51820 }), 'edge.example:51820')
})

test('endpointAddress rejects incomplete and invalid host-port pairs', () => {
  for (const endpoint of [
    { uri: '', host: 'edge.example', port: 0 },
    { uri: '', host: '', port: 51820 },
    { uri: '', host: 'edge.example', port: -1 },
    { uri: '', host: 'edge.example', port: 65536 },
    { uri: '', host: 'edge.example', port: 1.5 },
    { uri: '   ', host: '   ', port: 0 },
  ]) {
    assert.equal(endpointAddress(endpoint), '')
  }
})

test('endpointAddress accepts both valid port boundaries', () => {
  assert.equal(endpointAddress({ uri: '', host: 'edge.example', port: 1 }), 'edge.example:1')
  assert.equal(endpointAddress({ uri: '', host: 'edge.example', port: 65535 }), 'edge.example:65535')
})

test('endpointOwnerLabel uses only a trimmed owner name or unavailable semantics', () => {
  assert.equal(endpointOwnerLabel('  Beijing edge  ', 'Name unavailable'), 'Beijing edge')
  assert.equal(endpointOwnerLabel('   ', 'Name unavailable'), 'Name unavailable')
  assert.equal(endpointOwnerLabel(undefined, 'Name unavailable'), 'Name unavailable')
})

test('linkMemberDisplay distinguishes named, unnamed, and missing members', () => {
  assert.deepEqual(linkMemberDisplay('  Beijing edge  ', true, 'Unnamed member', 'Missing member'), {
    label: 'Beijing edge',
    navigable: true,
  })
  assert.deepEqual(linkMemberDisplay('', true, 'Unnamed member', 'Missing member'), {
    label: 'Unnamed member',
    navigable: true,
  })
  assert.deepEqual(linkMemberDisplay('stale name', false, 'Unnamed member', 'Missing member'), {
    label: 'Missing member',
    navigable: false,
  })
})

test('parseRouteChangeSummary returns added and removed edges from valid JSON', () => {
  assert.deepEqual(
    parseRouteChangeSummary(JSON.stringify({
      added: [{ from: 1, to: 2 }],
      removed: [{ from: 3, to: 4 }],
    })),
    { added: [{ from: 1, to: 2 }], removed: [{ from: 3, to: 4 }] },
  )
})

test('parseRouteChangeSummary treats undefined and empty input as no changes', () => {
  assert.deepEqual(parseRouteChangeSummary(), { added: [], removed: [] })
  assert.deepEqual(parseRouteChangeSummary(''), { added: [], removed: [] })
  assert.deepEqual(parseRouteChangeSummary('   '), { added: [], removed: [] })
})

test('parseRouteChangeSummary treats malformed JSON as no changes', () => {
  assert.deepEqual(parseRouteChangeSummary('{not-json'), { added: [], removed: [] })
  assert.deepEqual(parseRouteChangeSummary('null'), { added: [], removed: [] })
  assert.deepEqual(parseRouteChangeSummary('[]'), { added: [], removed: [] })
})

test('parseRouteChangeSummary replaces non-array fields with empty arrays', () => {
  assert.deepEqual(
    parseRouteChangeSummary(JSON.stringify({ added: 'invalid', removed: [{ from: 3, to: 4 }] })),
    { added: [], removed: [{ from: 3, to: 4 }] },
  )
  assert.deepEqual(
    parseRouteChangeSummary(JSON.stringify({ added: [{ from: 1, to: 2 }], removed: {} })),
    { added: [{ from: 1, to: 2 }], removed: [] },
  )
})

test('parseRouteChangeSummary filters invalid edge entries independently', () => {
  const tooLarge = Number.MAX_SAFE_INTEGER + 1
  const summary = parseRouteChangeSummary(JSON.stringify({
    added: [
      { from: 1, to: 2 },
      null,
      'edge',
      {},
      { from: 3 },
      { from: 0, to: 2 },
      { from: -1, to: 2 },
      { from: 1.5, to: 2 },
      { from: tooLarge, to: 2 },
    ],
    removed: [
      { from: 7, to: 8 },
      { from: 7, to: 0 },
      { from: 7, to: -8 },
      { from: 7, to: 8.5 },
      { from: 7, to: tooLarge },
      { from: {}, to: 8 },
    ],
  }))

  assert.deepEqual(summary, {
    added: [{ from: 1, to: 2 }],
    removed: [{ from: 7, to: 8 }],
  })
})

test('wireGuardLabel uses a trimmed display name', () => {
  assert.equal(wireGuardLabel({ displayName: '北京入口' }, '未命名成员'), '北京入口')
  assert.equal(wireGuardLabel({ displayName: '  北京入口  ' }, '未命名成员'), '北京入口')
})

test('wireGuardLabel uses the unnamed label without technical fallbacks', () => {
  assert.equal(wireGuardLabel({ displayName: '   ' }, '未命名成员'), '未命名成员')
  assert.equal(wireGuardLabel({ id: 12 }, '未命名成员'), '未命名成员')
  assert.equal(wireGuardLabel({}, '未命名成员'), '未命名成员')
})

test('routeMemberLabel distinguishes named, unnamed, and deleted members', () => {
  const names = { 12: '北京入口', 19: '' }

  assert.equal(routeMemberLabel(12, names, '未命名成员', '已删除成员'), '北京入口')
  assert.equal(routeMemberLabel(19, names, '未命名成员', '已删除成员'), '未命名成员')
  assert.equal(routeMemberLabel(27, names, '未命名成员', '已删除成员'), '已删除成员')
})

test('routeMemberDisplayLabel prefers response names and supports partial legacy maps', () => {
  assert.equal(
    routeMemberDisplayLabel(12, { 12: '响应名称' }, { displayName: '当前名称' }, '未命名成员', '已删除成员'),
    '响应名称',
  )
  assert.equal(
    routeMemberDisplayLabel(12, {}, { displayName: '当前名称' }, '未命名成员', '已删除成员'),
    '当前名称',
  )
})

test('routeMemberDisplayLabel preserves unnamed semantics for known members', () => {
  assert.equal(
    routeMemberDisplayLabel(12, { 12: '' }, { displayName: '当前名称' }, '未命名成员', '已删除成员'),
    '未命名成员',
  )
  assert.equal(
    routeMemberDisplayLabel(12, {}, { displayName: '   ' }, '未命名成员', '已删除成员'),
    '未命名成员',
  )
})

test('routeMemberDisplayLabel marks only genuinely missing members as deleted', () => {
  assert.equal(
    routeMemberDisplayLabel(12, {}, undefined, '未命名成员', '已删除成员'),
    '已删除成员',
  )
})

test('wireGuardSecondaryText joins only available technical information', () => {
  assert.equal(
    wireGuardSecondaryText({ interfaceName: 'wg0', localAddress: '10.20.0.2/24' }),
    'wg0 · 10.20.0.2/24',
  )
  assert.equal(wireGuardSecondaryText({ interfaceName: ' ', localAddress: '10.20.0.2/24' }), '10.20.0.2/24')
  assert.equal(wireGuardSecondaryText({ interfaceName: '', localAddress: '' }), '')
})

test('createLocalAddress keeps auto empty and trims manual input', () => {
  assert.equal(createLocalAddress('auto', '10.20.0.2/24'), '')
  assert.equal(createLocalAddress('manual', ' 10.20.0.2/24 '), '10.20.0.2/24')
  assert.equal(createLocalAddress('manual', '   '), '')
})

test('nextDefaultDisplayName follows the selected client until the user edits it', () => {
  assert.equal(nextDefaultDisplayName('', false, 'client-a'), 'client-a')
  assert.equal(nextDefaultDisplayName('client-a', false, 'client-b'), 'client-b')
  assert.equal(nextDefaultDisplayName('北京入口', true, 'client-b'), '北京入口')
})

test('isValidIPv4OrCIDR accepts valid addresses and prefix boundaries', () => {
  assert.equal(isValidIPv4OrCIDR('10.0.0.1'), true)
  assert.equal(isValidIPv4OrCIDR('10.0.0.1/0'), true)
  assert.equal(isValidIPv4OrCIDR('255.255.255.255/32'), true)
})

test('isValidIPv4OrCIDR rejects out-of-range address parts and prefixes', () => {
  assert.equal(isValidIPv4OrCIDR('999.999.999.999/99'), false)
  assert.equal(isValidIPv4OrCIDR('256.0.0.1'), false)
  assert.equal(isValidIPv4OrCIDR('10.0.0.1/33'), false)
})

test('isValidIPv4OrCIDR rejects empty, signed, and extra-segment inputs', () => {
  assert.equal(isValidIPv4OrCIDR(''), false)
  assert.equal(isValidIPv4OrCIDR('-1.0.0.1'), false)
  assert.equal(isValidIPv4OrCIDR('10.0.0.1.2'), false)
})

test('wireGuardFormErrorKey classifies stable backend error fragments', () => {
  assert.equal(wireGuardFormErrorKey('network office already contains member edge'), 'wg.form.displayNameConflict')
  assert.equal(wireGuardFormErrorKey('address out of range in network 10.0.0.0/24'), 'wg.form.localAddrNotInCidr')
  assert.equal(wireGuardFormErrorKey('address already in use in network 10.0.0.0/24'), 'wg.form.addressConflict')
  assert.equal(wireGuardFormErrorKey('no address available; network may be exhausted'), 'wg.form.networkExhausted')
})

test('wireGuardFormErrorKey preserves unknown errors', () => {
  assert.equal(wireGuardFormErrorKey('permission denied'), undefined)
  assert.equal(wireGuardFormErrorKey(''), undefined)
  assert.equal(wireGuardFormErrorKey('Already contains member'), undefined)
})

test('wireGuardDownloadName uses readable names without ID fallbacks and removes path characters', () => {
  assert.equal(wireGuardDownloadName({ displayName: '北京入口' }, '名称不可用'), '北京入口')
  assert.equal(wireGuardDownloadName({ displayName: 'branch/office\\router' }, 'Name unavailable'), 'branch-office-router')
  assert.equal(wireGuardDownloadName({ displayName: '   ' }, 'Name unavailable'), 'Name unavailable')
})

const editValues = (overrides = {}) => ({
  displayName: 'edge',
  ifName: 'wg0',
  localAddr: '10.0.0.2/24',
  privateKey: 'private',
  listenPort: 51820,
  mtu: 1420,
  dnsServers: [],
  wsListenPort: 0,
  tags: ['site-a'],
  useGvisorNet: false,
  backendType: 'embedded',
  advertisedRoutes: ['192.168.1.0/24'],
  advertisedRoutesMasquerade: true,
  ...overrides,
})

test('buildWireGuardEditConfig allows panel-generated and BYOK external identities', () => {
  const base = { id: 7, networkId: 3, memberKind: 'external' }
  const panelGenerated = buildWireGuardEditConfig(base, '', editValues({ ifName: '', localAddr: '', privateKey: 'panel-key' }), [])
  const byok = buildWireGuardEditConfig(base, '', editValues({ ifName: '', localAddr: '', privateKey: '' }), [])

  const expected = {
    id: 7,
    networkId: 3,
    memberKind: 'external',
    displayName: 'edge',
    advertisedRoutes: ['192.168.1.0/24'],
    advertisedRoutesMasquerade: true,
    tags: ['site-a'],
  }
  assert.deepEqual(panelGenerated, expected)
  assert.deepEqual(byok, expected)
})

test('buildWireGuardEditConfig keeps the managed update mapping complete', () => {
  const endpoint = { id: 11, host: 'edge.example', port: 51820 }
  const result = buildWireGuardEditConfig(
    { id: 7, networkId: 3, memberKind: 'managed' },
    'client-a',
    editValues(),
    [endpoint],
  )

  assert.equal(result.clientId, 'client-a')
  assert.equal(result.interfaceName, 'wg0')
  assert.equal(result.localAddress, '10.0.0.2/24')
  assert.equal(result.privateKey, 'private')
  assert.deepEqual(result.advertisedEndpoints, [endpoint])
})

test('buildWireGuardEditConfig enforces external display name boundaries', () => {
  const base = { id: 7, networkId: 3, memberKind: 'external' }
  assert.throws(() => buildWireGuardEditConfig(base, '', editValues({ displayName: '   ' }), []), /display name/)
  assert.equal(
    buildWireGuardEditConfig(base, '', editValues({ displayName: 'a'.repeat(255) }), []).displayName.length,
    255,
  )
  assert.throws(() => buildWireGuardEditConfig(base, '', editValues({ displayName: 'a'.repeat(256) }), []), /display name/)
})

test('buildWireGuardEditConfig rejects missing managed identity fields', () => {
  const base = { id: 7, networkId: 3, memberKind: 'managed' }
  assert.throws(() => buildWireGuardEditConfig(base, '', editValues(), []), /managed client ID/)
  assert.throws(() => buildWireGuardEditConfig(base, 'client-a', editValues({ ifName: '' }), []), /interface name/)
  assert.throws(() => buildWireGuardEditConfig(base, 'client-a', editValues({ privateKey: '' }), []), /private key/)
  assert.throws(() => buildWireGuardEditConfig(base, 'client-a', editValues({ localAddr: '' }), []), /local address/)
})

test('member creation forms preserve automatic addressing and readable names', async () => {
  const joinWizard = await readFile(
    new URL('../components/wg/join-network-wizard.tsx', import.meta.url),
    'utf8',
  )
  const externalWizard = await readFile(
    new URL('../components/wg/external-device-wizard.tsx', import.meta.url),
    'utf8',
  )

  assert.match(joinWizard, /displayName:\s*z\.string\(\)\.trim\(\)\.max\(255\)\.default\(''\)/)
  assert.match(joinWizard, /addressMode:\s*z\.enum\(\['auto',\s*'manual'\]\)\.default\('auto'\)/)
  assert.match(joinWizard, /localAddress:\s*createLocalAddress\(values\.addressMode, values\.localAddr\)/)
  assert.match(joinWizard, /isValidIPv4OrCIDR\(values\.localAddr\.trim\(\)\)/)
  assert.match(joinWizard, /wireGuardFormErrorKey\(/)
  assert.match(joinWizard, /nextDefaultDisplayName\(/)
  assert.doesNotMatch(joinWizard, /\bgetNextAddress\b|\bGetNextAddressRequest\b/)

  assert.match(externalWizard, /displayName:\s*z\.string\(\)\.trim\(\)\.min\(1\)\.max\(255\)/)
  assert.match(externalWizard, /displayName:\s*values\.displayName\.trim\(\)/)
  assert.match(externalWizard, /interfaceName:\s*''/)
  assert.match(externalWizard, /localAddress:\s*''/)
  assert.match(externalWizard, /wireGuardFormErrorKey\(/)
  assert.match(externalWizard, /\{w\.displayName\}\s*\(\{w\.localAddress\}\)/)
  assert.doesNotMatch(externalWizard, /values\.name|name="name"/)
})

test('member edit preserves displayName through initialization and update', async () => {
  const formSource = await readFile(
    new URL('../components/wg/wireguard-form.tsx', import.meta.url),
    'utf8',
  )
  const dialogSource = await readFile(
    new URL('../components/wg/wireguard-edit-dialog.tsx', import.meta.url),
    'utf8',
  )
  const confSource = await readFile(
    new URL('../components/wg/external-device-conf.tsx', import.meta.url),
    'utf8',
  )

  assert.match(formSource, /displayName:\s*wg\.displayName\s*\?\?\s*''/)
  assert.match(formSource, /buildWireGuardEditConfig\(/)
  assert.match(formSource, /wireGuardFormErrorKey\(/)
  assert.match(formSource, /name="displayName"/)
  assert.match(formSource, /isManaged\s*&&/)
  assert.match(
    formSource,
    /useEffect\(\(\) => \{\s*form\.reset\(toFormValues\(wg\)\)\s*setConfirmOpen\(false\)\s*setPendingValues\(null\)\s*setRecreateFields\(\[\]\)[\s\S]*?\}, \[wg\]\)/,
  )
  assert.match(dialogSource, /<WireGuardForm\s+clientId=\{clientId\}\s+wg=\{wg\}/)
  assert.match(confSource, /wireGuardLabel\(/)
  assert.match(confSource, /wireGuardDownloadName\(/)
  assert.doesNotMatch(confSource, /interfaceName\s*\|\||wireguard-\$\{wireguardId\}/)
})

test('readable choice state separates loading and errors from change notifications', () => {
  let state = createReadableChoiceState(12)

  assert.deepEqual(
    readableChoiceOptions(state, [], '名称不可用', (item) => item.displayName),
    [{ value: '12', label: '名称不可用' }],
  )

  let update = acceptLoadedReadableItem(state, { id: 12, displayName: '北京入口' })
  state = update.state
  assert.deepEqual(update.change, { notify: true, item: { id: 12, displayName: '北京入口' } })
  assert.deepEqual(
    readableChoiceOptions(state, [], '名称不可用', (item) => item.displayName),
    [{ value: '12', label: '北京入口' }],
  )

  update = acceptLoadedReadableItem(state, { id: 12, displayName: '北京入口更新' })
  state = update.state
  assert.deepEqual(update.change, { notify: false })
  assert.equal(state.item.displayName, '北京入口更新')

  update = keepReadableChoiceOnLoadFailure(state)
  state = update.state
  assert.deepEqual(update.change, { notify: false })
  assert.equal(state.controlledId, 12)
  assert.equal(state.item.displayName, '北京入口更新')

  update = updateReadableChoiceID(state, 19)
  state = update.state
  assert.deepEqual(update.change, { notify: false })
  assert.deepEqual(
    readableChoiceOptions(state, [{ id: 12, displayName: '北京入口' }], '名称不可用', (item) => item.displayName),
    [
      { value: '19', label: '名称不可用' },
      { value: '12', label: '北京入口' },
    ],
  )

  update = acceptLoadedReadableItem(state, { id: 19, displayName: '上海出口' })
  state = update.state
  assert.equal(update.change.notify, true)
  assert.equal(update.change.item.id, 19)

  update = updateReadableChoiceID(state, undefined)
  assert.deepEqual(update.change, { notify: true, item: undefined })
  assert.deepEqual(readableChoiceOptions(update.state, [], '名称不可用', (item) => item.displayName), [])

  state = updateReadableChoiceID(update.state, 19).state
  update = acceptLoadedReadableItem(state, { id: 19, displayName: '上海出口' })
  assert.equal(update.change.notify, true)
})

test('user choices notify once and endpoint errors retain a readable controlled value', () => {
  let update = chooseReadableItem(createReadableChoiceState(undefined), {
    id: 31,
    uri: 'udp://edge.example:51820',
  })
  let state = update.state
  assert.equal(update.change.notify, true)
  assert.equal(update.change.item.id, 31)

  update = acceptLoadedReadableItem(state, { id: 31, uri: 'udp://edge.example:51820' })
  state = update.state
  assert.deepEqual(update.change, { notify: false })

  update = keepReadableChoiceOnLoadFailure(state)
  state = update.state
  assert.deepEqual(update.change, { notify: false })
  assert.equal(state.controlledId, 31)
  assert.deepEqual(
    readableChoiceOptions(state, [], 'Name unavailable', (item) => item.uri),
    [{ value: '31', label: 'udp://edge.example:51820' }],
  )

  update = chooseReadableItem(state, undefined)
  assert.deepEqual(update.change, { notify: true, item: undefined })
})

test('selectors preserve selected readable options outside list results', async () => {
  const wireGuardSelector = await readFile(
    new URL('../components/base/wireguard-selector.tsx', import.meta.url),
    'utf8',
  )
  const endpointSelector = await readFile(
    new URL('../components/base/endpoint-selector.tsx', import.meta.url),
    'utf8',
  )

  assert.match(wireGuardSelector, /getWireGuard\(GetWireGuardRequest\.create\(\{ id: wireguardID \}\)\)/)
  assert.match(wireGuardSelector, /readableChoiceOptions\(/)
  assert.match(wireGuardSelector, /keepReadableChoiceOnLoadFailure\(choiceStateRef\.current\)/)
  assert.match(wireGuardSelector, /if \(update\.change\.notify\)/)
  assert.match(wireGuardSelector, /value=\{displayState\.controlledId !== undefined/)
  assert.doesNotMatch(wireGuardSelector, /onWireGuardChangeRef\.current\?\.\(undefined\)/)

  assert.match(endpointSelector, /getEndpoint\(GetEndpointRequest\.create\(\{ id: endpointID \}\)\)/)
  assert.match(endpointSelector, /readableChoiceOptions\(/)
  assert.match(endpointSelector, /keepReadableChoiceOnLoadFailure\(choiceStateRef\.current\)/)
  assert.match(endpointSelector, /value=\{displayState\.controlledId !== undefined/)
})

test('link form initializes the client filter from the selected item and clears stale endpoints', async () => {
  const linkForm = await readFile(
    new URL('../components/wg/wireguard-link-form.tsx', import.meta.url),
    'utf8',
  )

  assert.doesNotMatch(linkForm, /\bgetWireGuard\b|\bGetWireGuardRequest\b/)
  assert.match(linkForm, /onWireGuardChange=\{handleToWireGuardChange\}/)
  assert.match(linkForm, /setToEndpointId\(undefined\)/)
  assert.match(linkForm, /setToClientId\(wireguard\?\.clientId\?\.trim\(\) \?\? ''\)/)
})

test('WireGuard i18n checker rejects whitespace-only values', async (t) => {
  const fixtureDir = await mkdtemp(path.join(tmpdir(), 'wireguard-i18n-'))
  t.after(() => rm(fixtureDir, { recursive: true, force: true }))

  const validDisplay = {
    unnamedMember: 'Unnamed member',
    deletedMember: 'Deleted member',
    nameUnavailable: 'Name unavailable',
    technicalInfo: 'Technical information',
    displayName: 'Display name',
  }
  const validJoinWizard = {
    displayName: 'Display name',
    addressMode: 'Virtual address',
    addressAuto: 'Automatic',
    addressManual: 'Manual',
  }
  const validForm = {
    displayNameConflict: 'Display name already exists in this network',
    addressConflict: 'Address is already in use',
    networkExhausted: 'Network address pool is exhausted',
  }
  await writeFile(path.join(fixtureDir, 'zh.json'), JSON.stringify({
    wg: { display: validDisplay, joinWizard: validJoinWizard, form: validForm },
  }))
  await writeFile(path.join(fixtureDir, 'en.json'), JSON.stringify({
    wg: {
      display: { ...validDisplay, displayName: '   ' },
      joinWizard: validJoinWizard,
      form: validForm,
    },
  }))

  const result = spawnSync(
    process.execPath,
    [fileURLToPath(new URL('../scripts/check-wireguard-i18n.mjs', import.meta.url))],
    {
      cwd: new URL('../', import.meta.url),
      env: { ...process.env, WIREGUARD_I18N_DIR: fixtureDir },
      encoding: 'utf8',
    },
  )

  assert.equal(result.status, 1)
  assert.match(result.stderr, /MISSING \[en\] wg\.display\.displayName/)
})

test('WireGuard i18n checker covers member naming and address allocation keys', async () => {
  const checker = await readFile(
    new URL('../scripts/check-wireguard-i18n.mjs', import.meta.url),
    'utf8',
  )

  for (const key of [
    'wg.joinWizard.displayName',
    'wg.joinWizard.addressMode',
    'wg.joinWizard.addressAuto',
    'wg.joinWizard.addressManual',
    'wg.form.displayNameConflict',
    'wg.form.addressConflict',
    'wg.form.networkExhausted',
  ]) {
    assert.match(checker, new RegExp(`['"]${key.replaceAll('.', '\\.')}['"]`))
  }
  assert.match(checker, /wireGuardKeys\.length/)
})

test('network views use readable names in ordinary content and retain IDs only in technical details', async () => {
  const source = async (relativePath) => readFile(new URL(relativePath, import.meta.url), 'utf8')
  const [
    networkDetail,
    networkHealth,
    membersTable,
    memberRow,
    topologyHook,
    topologyNode,
    forceLayout,
    topologySidebar,
    routeEvents,
    diagnose,
    runtime,
  ] = await Promise.all([
    source('../components/wg/network-detail.tsx'),
    source('../components/wg/network-health.ts'),
    source('../components/wg/network-members-table.tsx'),
    source('../components/wg/network-member-row.tsx'),
    source('../components/wg/network/topology_hook.ts'),
    source('../components/wg/network/Node.tsx'),
    source('../components/wg/network/useForceLayout.ts'),
    source('../components/wg/network/topology_sidebar.tsx'),
    source('../components/wg/route-events-timeline.tsx'),
    source('../components/wg/diagnose-dialog.tsx'),
    source('../components/wg/wireguard-runtime-card.tsx'),
  ])

  assert.doesNotMatch(networkDetail, /wg\.networkDetail\.subtitle/)
  assert.match(networkDetail, /wg\.networkDetail\.memberSummary/)
  assert.match(networkDetail, /useNetworkHealth\(networkId, activeTab === 'overview'\)/)
  assert.match(networkDetail, /activeTab === 'overview'\s*&&\s*healthReady/)
  assert.match(networkDetail, /health\.status === 'ready'/)
  assert.match(networkDetail, /health\.status === 'loading'/)
  assert.doesNotMatch(networkDetail, /health\.isLoading/)
  assert.match(networkHealth, /networkHealthAvailability\(\{/)
  assert.match(networkHealth, /members:\s*\{[\s\S]*?status:\s*membersQuery\.status,[\s\S]*?hasData:\s*membersQuery\.data !== undefined/)
  assert.match(networkHealth, /runtimes:\s*runtimeQueries/)
  assert.match(networkHealth, /routeEvents:\s*\{[\s\S]*?status:\s*routeEventsQuery\.status,[\s\S]*?hasData:\s*routeEventsQuery\.data !== undefined/)
  assert.doesNotMatch(networkHealth, /membersFetching/)

  assert.match(membersTable, /displayName:/)
  assert.match(membersTable, /interfaceName:/)
  assert.match(membersTable, /accessPointDisplayName:/)
  assert.match(memberRow, /wireGuardLabel/)
  assert.match(memberRow, /wireGuardSecondaryText/)
  assert.match(memberRow, /accessPointDisplayName/)
  assert.doesNotMatch(memberRow, /\{row\.original\.accessPointWgId\}/)

  assert.match(topologyHook, /displayName/)
  assert.match(topologyNode, /wireGuardLabel/)
  assert.match(topologyNode, /wireGuardSecondaryText/)
  assert.match(topologyNode, /getWireGuardRuntime/)
  assert.match(topologyNode, /GetWireGuardRuntimeInfoRequest/)
  assert.match(forceLayout, /fitView\(\{\s*duration:\s*0,\s*padding:\s*0\.2,\s*minZoom:\s*0\.5,\s*maxZoom:\s*1\.2\s*\}\)/)
  assert.match(topologyNode, /peerCount/)
  assert.match(topologyNode, /totalTx/)
  assert.match(topologyNode, /totalRx/)
  assert.match(topologyNode, /lastHandshake/)
  assert.match(topologyNode, /endpoint/)
  assert.match(topologyNode, /advertisedEndpoints/)
  assert.match(topologyNode, /data\.config\?\.tags/)
  assert.match(topologyNode, /stats\.ping/)
  assert.match(topologyNode, /height:\s*150/)
  assert.doesNotMatch(topologyNode, /`Node \$\{id\}`|WG #|ID:/)
  assert.match(topologySidebar, /fromDisplayName/)
  assert.match(topologySidebar, /toDisplayName/)
  assert.match(topologySidebar, /<Collapsible/)
  assert.match(topologySidebar, /fromWireguardId/)
  assert.match(topologySidebar, /toWireguardId/)

  assert.match(routeEvents, /wireguardDisplayNames\s*\?\?\s*\{\}/)
  assert.match(routeEvents, /parseRouteChangeSummary/)
  assert.match(routeEvents, /routeMemberLabel/)
  assert.match(routeEvents, /<Collapsible/)
  assert.match(routeEvents, /rawEdgeIds/)
  assert.doesNotMatch(routeEvents, /\+ \{e\.from\}↔\{e\.to\}/)

  assert.match(diagnose, /wireguardDisplayNames/)
  assert.match(diagnose, /routeMemberDisplayLabel/)
  assert.match(diagnose, /hop\.wireguardDisplayName/)
  assert.match(diagnose, /hopMember\?\.displayName/)
  assert.match(diagnose, /<Collapsible/)
  assert.doesNotMatch(diagnose, /\{m\.interfaceName\} \(\{m\.localAddress\}\)/)

  assert.match(runtime, /runtime\?\.displayName/)
  assert.match(runtime, /peer\.displayName/)
  assert.match(runtime, /<Collapsible/)
  assert.doesNotMatch(runtime, /peer\.clientId \|\| peer\.publicKey/)
})

test('WireGuard i18n checker covers all readable network view keys', async () => {
  const checker = await readFile(
    new URL('../scripts/check-wireguard-i18n.mjs', import.meta.url),
    'utf8',
  )

  for (const key of [
    'wg.networkDetail.memberSummary',
    'wg.routeEvents.added',
    'wg.routeEvents.removed',
    'wg.routeEvents.rawEdgeIds',
  ]) {
    assert.match(checker, new RegExp(`['"]${key.replaceAll('.', '\\.') }['"]`))
  }
  assert.match(checker, /OK: \$\{wireGuardKeys\.length\}/)
})

test('global WireGuard views use readable names and isolate technical identifiers', async () => {
  const source = async (relativePath) => readFile(new URL(relativePath, import.meta.url), 'utf8')
  const [list, row, detail] = await Promise.all([
    source('../components/wg/wireguard-list.tsx'),
    source('../components/wg/wireguard-row.tsx'),
    source('../components/wg/wireguard-detail.tsx'),
  ])

  for (const field of ['displayName', 'interfaceName', 'localAddress', 'networkName', 'memberKind', 'origin']) {
    assert.match(list, new RegExp(`\\b${field}\\??:`), `WireGuard table schema must include ${field}`)
  }
  assert.doesNotMatch(list, /\bclientId:\s*string\b|\blistenPort\??:\s*number\b|\btags\??:\s*string\[\]/)
  assert.match(list, /displayName:\s*w\.displayName\s*\?\?\s*''/)
  assert.match(list, /networkName:\s*w\.networkName\s*\?\?\s*''/)
  assert.match(list, /memberKind:\s*w\.memberKind/)
  assert.match(list, /column\.columnDef\.meta[\s\S]*?\?\.label/)
  assert.match(list, /labelKey\s*\?\s*t\(labelKey\)/)
  assert.doesNotMatch(list, />\s*\{column\.id\}\s*</)

  assert.match(row, /accessorKey:\s*'displayName'/)
  assert.match(row, /wireGuardLabel\(/)
  assert.match(row, /wireGuardSecondaryText\(/)
  assert.match(row, /wireGuardLabel\(row\.original/)
  assert.match(row, /row\.original\.networkName/)
  assert.match(row, /limitWireGuardRuntime\(\s*\(\)\s*=>\s*getWireGuardRuntime\(/)
  assert.match(row, /queryFn:\s*\(\{ signal \}\)\s*=>/)
  assert.match(row, /limitWireGuardRuntime\([\s\S]*?signal,\s*\)/)
  assert.match(row, /from ['"]@\/lib\/promise-limiter['"]/)
  assert.match(row, /aria-label=\{t\('wg\.wireguardActions\.title'\)\}/)
  assert.match(row, /title=\{(?:displayName|networkName)\}/)
  for (const hiddenTechnicalColumn of ['id', 'clientId', 'listenPort', 'tags', 'useGvisorNet']) {
    assert.doesNotMatch(row, new RegExp(`accessorKey:\\s*['"]${hiddenTechnicalColumn}['"]`))
  }
  assert.doesNotMatch(row, />\s*#\{row\.original\.networkId\}\s*</)

  assert.match(detail, /const displayName = wireGuardLabel\(/)
  assert.match(detail, /wireGuardSecondaryText\(wireguard/)
  assert.match(detail, /wireguard\?\.networkName/)
  assert.match(detail, /<h1[^>]*title=\{displayName\}/)
  assert.match(detail, /wg\.wireguardDetail\.basicInfo/)
  assert.match(detail, /<Collapsible/)
  assert.match(detail, /wg\.display\.technicalInfo/)
  assert.match(detail, /wireguardId/)
  assert.match(detail, /wireguard\?\.clientId/)
  assert.match(detail, /wireguard\?\.publicKey/)
  assert.match(detail, /queryKey:\s*memberRuntimeQueryKey\(wireguardId\)/)
  assert.doesNotMatch(detail, /wireguard\?\.interfaceName\s*\|\|\s*t\('wg\.wireguardDetail\.titleFallback'\)/)

  const longName = `  ${'n'.repeat(255)}  `
  assert.equal(wireGuardLabel({ displayName: longName }, 'Unnamed member'), 'n'.repeat(255))
  assert.equal(wireGuardLabel({ displayName: '' }, 'Unnamed member'), 'Unnamed member')
})

test('Link views show endpoint member names and semantic deleted-member fallbacks', async () => {
  const linkList = await readFile(
    new URL('../components/wg/wireguard-link-list.tsx', import.meta.url),
    'utf8',
  )

  assert.match(linkList, /fromDisplayName:\s*string/)
  assert.match(linkList, /toDisplayName:\s*string/)
  assert.match(linkList, /fromMemberExists:\s*boolean/)
  assert.match(linkList, /toMemberExists:\s*boolean/)
  assert.match(linkList, /fromDisplayName:\s*l\.fromDisplayName\s*\?\?\s*''/)
  assert.match(linkList, /toDisplayName:\s*l\.toDisplayName\s*\?\?\s*''/)
  assert.match(linkList, /fromMemberExists:\s*l\.fromMemberExists/)
  assert.match(linkList, /toMemberExists:\s*l\.toMemberExists/)
  assert.match(linkList, /linkMemberDisplay\(/)
  assert.match(linkList, /wg\.link\.missingMember/)
  assert.match(linkList, /if \(!member\.navigable\)/)
  assert.match(linkList, /title=\{member\.label\}/)
  assert.match(linkList, /linkMemberDisplay\(\s*rawDisplayName,\s*memberExists,/)
  assert.match(linkList, /aria-label=\{t\('wg\.linkActions\.title'\)\}/)
  assert.match(linkList, /<DropdownMenuLabel>\{t\('wg\.linkActions\.title'\)\}<\/DropdownMenuLabel>/)
  assert.doesNotMatch(linkList, />\s*#\{row\.original\.(?:from|to)WireguardId\}\s*</)
})

test('Endpoint views use natural addresses and owner names outside technical details', async () => {
  const source = async (relativePath) => readFile(new URL(relativePath, import.meta.url), 'utf8')
  const [list, row, detail] = await Promise.all([
    source('../components/wg/endpoint-list.tsx'),
    source('../components/wg/endpoint-row.tsx'),
    source('../components/wg/endpoint-detail.tsx'),
  ])

  assert.match(list, /import \{ endpointAddress \} from ['"]@\/lib\/wg-display['"]/)
  assert.match(list, /wireguardDisplayName:\s*e\.wireguardDisplayName\s*\?\?\s*''/)
  assert.doesNotMatch(list, /uri:\s*e\.uri\s*\|\|\s*['"]-['"]|host:\s*e\.host\s*\|\|\s*['"]-['"]/)

  const accessors = [...row.matchAll(/accessorKey:\s*['"]([^'"]+)['"]/g)].map((match) => match[1])
  assert.deepEqual(accessors, ['address', 'type', 'wireguardDisplayName'])
  assert.match(row, /endpointOwnerLabel\(/)
  assert.match(row, /row\.original\.wireguardDisplayName/)
  assert.match(row, /title=\{ownerName\}/)
  assert.match(row, /aria-label=\{t\('wg\.endpointActions\.title'\)\}/)
  assert.doesNotMatch(row, />\s*#\{row\.original\.origin\.wireguardId\}\s*</)

  assert.match(detail, /const address = endpointAddress\(/)
  assert.match(detail, /const ownerName = endpointOwnerLabel\(/)
  assert.match(detail, /wg\.endpointDetail\.basicInfo/)
  assert.match(detail, /wg\.endpointDetail\.owner/)
  assert.match(detail, /<Collapsible/)
  assert.match(detail, /wg\.display\.technicalInfo/)
  assert.match(detail, /endpointId/)
  assert.match(detail, /endpoint\?\.wireguardId/)
  assert.match(detail, /endpoint\?\.clientId/)
  assert.match(detail, /endpointOwnerLabel\(\s*endpoint\?\.wireguardDisplayName,\s*t\('wg\.display\.nameUnavailable'\)/)
  assert.doesNotMatch(detail, /wg\.interfaceName\s*\|\|\s*wg\.clientId/)
})

test('WireGuard list actions are labelled and mobile toolbar can wrap', async () => {
  const list = await readFile(new URL('../components/wg/wireguard-list.tsx', import.meta.url), 'utf8')

  assert.match(list, /aria-label=\{t\('wg\.runtime\.refresh'\)\}/)
  assert.match(list, /className="flex min-w-0 flex-wrap items-center gap-2"/)
  assert.match(list, /className="flex min-w-0 flex-wrap items-center gap-3"/)
  assert.match(list, /<div className="min-w-0 space-y-1">/)
})

test('WireGuard i18n checker covers global readable view keys', async () => {
  const checker = await readFile(
    new URL('../scripts/check-wireguard-i18n.mjs', import.meta.url),
    'utf8',
  )

  for (const key of [
    'wg.wireguardList.displayName',
    'wg.wireguardList.interfaceAndAddress',
    'wg.wireguardList.network',
    'wg.wireguardDetail.basicInfo',
    'wg.endpointTable.address',
    'wg.endpointTable.owner',
    'wg.endpointDetail.basicInfo',
    'wg.endpointDetail.owner',
    'wg.link.missingMember',
    'wg.linkActions.title',
  ]) {
    assert.match(checker, new RegExp(`['"]${key.replaceAll('.', '\\.') }['"]`))
  }
})
