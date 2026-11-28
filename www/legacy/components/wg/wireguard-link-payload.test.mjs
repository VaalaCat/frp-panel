import assert from 'node:assert/strict'
import { readFile } from 'node:fs/promises'
import test from 'node:test'

import ts from 'typescript'

const source = await readFile(new URL('./wireguard-link-payload.ts', import.meta.url), 'utf8')
const transpiled = ts.transpileModule(source, {
  compilerOptions: {
    module: ts.ModuleKind.ES2020,
    target: ts.ScriptTarget.ES2020,
  },
  fileName: 'wireguard-link-payload.ts',
  reportDiagnostics: true,
})
const errors = (transpiled.diagnostics ?? []).filter(
  (diagnostic) => diagnostic.category === ts.DiagnosticCategory.Error,
)
assert.deepEqual(errors, [], 'wireguard-link-payload.ts must transpile without TypeScript errors')
const moduleURL = `data:text/javascript;base64,${Buffer.from(transpiled.outputText).toString('base64')}`
const { buildWireGuardLinkPayload } = await import(moduleURL)

const base = {
  fromWireguardId: 1,
  toWireguardId: 2,
  upBandwidthMbps: 100,
  downBandwidthMbps: 80,
  latencyMs: 20,
  active: true,
}

test('ACTIVE payload preserves the selected endpoint', () => {
  const payload = buildWireGuardLinkPayload({ ...base, dialMode: 2, toEndpointId: 9 })

  assert.equal(payload.dialMode, 2)
  assert.deepEqual(payload.toEndpoint, { id: 9 })
})

test('AUTO payload explicitly clears a stale endpoint', () => {
  const payload = buildWireGuardLinkPayload({ ...base, dialMode: 1, toEndpointId: 9 })

  assert.equal(payload.dialMode, 1)
  assert.deepEqual(payload.toEndpoint, { id: 0 })
})

test('PASSIVE payload never retains an endpoint', () => {
  const payload = buildWireGuardLinkPayload({ ...base, dialMode: 3, toEndpointId: 9 })

  assert.equal(payload.dialMode, 3)
  assert.deepEqual(payload.toEndpoint, { id: 0 })
})
