import assert from 'node:assert/strict'
import { readFile } from 'node:fs/promises'
import test from 'node:test'

import ts from 'typescript'

const source = await readFile(new URL('./member-status.ts', import.meta.url), 'utf8')
const transpiled = ts.transpileModule(source, {
  compilerOptions: {
    module: ts.ModuleKind.ES2020,
    target: ts.ScriptTarget.ES2020,
  },
  fileName: 'member-status.ts',
  reportDiagnostics: true,
})
const errors = (transpiled.diagnostics ?? []).filter(
  (diagnostic) => diagnostic.category === ts.DiagnosticCategory.Error,
)
assert.deepEqual(errors, [], 'member-status.ts must transpile without TypeScript errors')

const moduleURL = `data:text/javascript;base64,${Buffer.from(transpiled.outputText).toString('base64')}`
const { networkHealthAvailability } = await import(moduleURL)

const state = (status, hasData = false) => ({ status, hasData })

test('network health stays loading while the member query is pending', () => {
  assert.equal(
    networkHealthAvailability({
      enabled: true,
      members: state('pending'),
      runtimes: [],
      routeEvents: state('pending'),
    }),
    'loading',
  )
})

test('network health waits for every enabled runtime and route-events query', () => {
  assert.equal(
    networkHealthAvailability({
      enabled: true,
      members: state('success'),
      runtimes: [state('success'), state('pending')],
      routeEvents: state('success'),
    }),
    'loading',
  )
  assert.equal(
    networkHealthAvailability({
      enabled: true,
      members: state('success'),
      runtimes: [state('success')],
      routeEvents: state('pending'),
    }),
    'loading',
  )
})

test('network health is unavailable when member or route-event ground truth fails', () => {
  assert.equal(
    networkHealthAvailability({
      enabled: true,
      members: state('error'),
      runtimes: [],
      routeEvents: state('success'),
    }),
    'unavailable',
  )
  assert.equal(
    networkHealthAvailability({
      enabled: true,
      members: state('success'),
      runtimes: [],
      routeEvents: state('error'),
    }),
    'unavailable',
  )
})

test('network health preserves cached member data after a background refetch error', () => {
  assert.equal(
    networkHealthAvailability({
      enabled: true,
      members: state('error', true),
      runtimes: [state('success')],
      routeEvents: state('success', true),
    }),
    'ready',
  )
})

test('network health preserves cached route events after a background refetch error', () => {
  assert.equal(
    networkHealthAvailability({
      enabled: true,
      members: state('success', true),
      runtimes: [],
      routeEvents: state('error', true),
    }),
    'ready',
  )
})

test('network health treats only first-load ground-truth errors as unavailable', () => {
  assert.equal(
    networkHealthAvailability({
      enabled: true,
      members: state('error', false),
      runtimes: [],
      routeEvents: state('success', true),
    }),
    'unavailable',
  )
  assert.equal(
    networkHealthAvailability({
      enabled: true,
      members: state('success', true),
      runtimes: [],
      routeEvents: state('error', false),
    }),
    'unavailable',
  )
})

test('network health becomes ready after all relevant queries settle', () => {
  assert.equal(
    networkHealthAvailability({
      enabled: true,
      members: state('success'),
      runtimes: [state('success'), state('error')],
      routeEvents: state('success'),
    }),
    'ready',
  )
})

test('network health handles disabled and empty-member boundaries', () => {
  assert.equal(
    networkHealthAvailability({
      enabled: false,
      members: state('pending'),
      runtimes: [],
      routeEvents: state('pending'),
    }),
    'unavailable',
  )
  assert.equal(
    networkHealthAvailability({
      enabled: true,
      members: state('success'),
      runtimes: [],
      routeEvents: state('success'),
    }),
    'ready',
  )
})
