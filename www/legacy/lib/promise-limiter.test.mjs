import assert from 'node:assert/strict'
import { readFile } from 'node:fs/promises'
import test from 'node:test'

import ts from 'typescript'

const source = await readFile(new URL('./promise-limiter.ts', import.meta.url), 'utf8')
const transpiled = ts.transpileModule(source, {
  compilerOptions: { module: ts.ModuleKind.ES2020, target: ts.ScriptTarget.ES2020 },
  fileName: 'promise-limiter.ts',
  reportDiagnostics: true,
})
const errors = (transpiled.diagnostics ?? []).filter(
  (diagnostic) => diagnostic.category === ts.DiagnosticCategory.Error,
)
assert.deepEqual(errors, [], 'promise-limiter.ts must transpile without TypeScript errors')
const moduleURL = `data:text/javascript;base64,${Buffer.from(transpiled.outputText).toString('base64')}`
const { createPromiseLimiter } = await import(moduleURL)

const nextTurn = () => new Promise((resolve) => setImmediate(resolve))

test('createPromiseLimiter never exceeds the configured concurrency', async () => {
  const limit = createPromiseLimiter(4)
  let active = 0
  let maximum = 0
  const releases = []
  const tasks = Array.from({ length: 9 }, (_, index) => limit(async () => {
    active += 1
    maximum = Math.max(maximum, active)
    await new Promise((resolve) => releases.push(resolve))
    active -= 1
    return index
  }))

  await nextTurn()
  assert.equal(active, 4)
  while (releases.length) {
    releases.shift()()
    await nextTurn()
  }
  assert.deepEqual(await Promise.all(tasks), [0, 1, 2, 3, 4, 5, 6, 7, 8])
  assert.equal(maximum, 4)
})

test('createPromiseLimiter releases a rejected task slot', async () => {
  const limit = createPromiseLimiter(1)
  let rejectFirst
  const first = limit(() => new Promise((_, reject) => { rejectFirst = reject }))
  const second = limit(async () => 'continued')

  await nextTurn()
  rejectFirst(new Error('failed'))
  await assert.rejects(first, /failed/)
  assert.equal(await second, 'continued')
})

test('createPromiseLimiter removes an aborted queued task without executing it', async () => {
  const limit = createPromiseLimiter(1)
  let releaseRunning
  let queuedExecuted = false
  const running = limit(() => new Promise((resolve) => { releaseRunning = resolve }))
  const controller = new AbortController()
  const queued = limit(async () => { queuedExecuted = true }, controller.signal)

  controller.abort()
  await assert.rejects(queued, (error) => error?.name === 'AbortError')
  releaseRunning()
  await running
  assert.equal(queuedExecuted, false)
})

test('createPromiseLimiter rejects an already-aborted task without executing it', async () => {
  const limit = createPromiseLimiter(1)
  const controller = new AbortController()
  controller.abort()
  let executed = false

  await assert.rejects(
    limit(async () => { executed = true }, controller.signal),
    (error) => error?.name === 'AbortError',
  )
  assert.equal(executed, false)
})

test('createPromiseLimiter continues with new work after a queued abort', async () => {
  const limit = createPromiseLimiter(1)
  let releaseRunning
  const running = limit(() => new Promise((resolve) => { releaseRunning = resolve }))
  const controller = new AbortController()
  const aborted = limit(async () => 'stale', controller.signal)
  controller.abort()
  await assert.rejects(aborted, (error) => error?.name === 'AbortError')
  const fresh = limit(async () => 'fresh')

  releaseRunning()
  await running
  assert.equal(await fresh, 'fresh')
})

test('createPromiseLimiter clamps zero and one to serial execution', async () => {
  for (const concurrency of [0, 1]) {
    const limit = createPromiseLimiter(concurrency)
    let active = 0
    let maximum = 0
    await Promise.all(Array.from({ length: 3 }, () => limit(async () => {
      active += 1
      maximum = Math.max(maximum, active)
      await nextTurn()
      active -= 1
    })))
    assert.equal(maximum, 1)
  }
})
