import assert from 'node:assert/strict'
import { readFile } from 'node:fs/promises'
import test from 'node:test'

import ts from 'typescript'

const streamSource = (await readFile(new URL('./stream.ts', import.meta.url), 'utf8')).replace(
  "import { API_PATH } from './consts'",
  "const API_PATH = '/api/v1'",
)
const transpiled = ts.transpileModule(streamSource, {
  compilerOptions: {
    module: ts.ModuleKind.ES2020,
    target: ts.ScriptTarget.ES2020,
  },
  fileName: 'stream.ts',
  reportDiagnostics: true,
})
const errors = (transpiled.diagnostics ?? []).filter(
  (diagnostic) => diagnostic.category === ts.DiagnosticCategory.Error,
)
assert.deepEqual(errors, [], 'stream.ts must transpile without TypeScript errors')
const streamModuleURL = `data:text/javascript;base64,${Buffer.from(transpiled.outputText).toString('base64')}`
const { parseStreaming } = await import(streamModuleURL)

const emptyResponse = () =>
  new Response(
    new ReadableStream({
      start(controller) {
        controller.close()
      },
    }),
    { status: 200 },
  )

const logResponse = (value) =>
  new Response(
    new ReadableStream({
      start(controller) {
        const encoded = Buffer.from(value).toString('base64')
        controller.enqueue(new TextEncoder().encode(`${JSON.stringify(encoded)}\r\n`))
        controller.close()
      },
    }),
    { status: 200 },
  )

const pendingResponse = (onCancel = () => undefined) =>
  new Response(
    new ReadableStream({
      cancel: onCancel,
    }),
    { status: 200 },
  )

const waitFor = async (predicate, message) => {
  const deadline = Date.now() + 1500
  while (!predicate()) {
    if (Date.now() >= deadline) {
      assert.fail(`timed out waiting for ${message}`)
    }
    await new Promise((resolve) => setTimeout(resolve, 5))
  }
}

test('200 body EOF reconnects with a second fetch', async (t) => {
  const originalFetch = globalThis.fetch
  t.after(() => {
    globalThis.fetch = originalFetch
  })

  const controller = new AbortController()
  let fetchCalls = 0
  globalThis.fetch = async () => {
    fetchCalls += 1
    if (fetchCalls === 1) return emptyResponse()
    controller.abort('test complete')
    return emptyResponse()
  }

  await parseStreaming(controller, 'client-a', 1, [], () => undefined)

  assert.equal(fetchCalls, 2)
})

test('503 retries and reads logs from the next response', async (t) => {
  const originalFetch = globalThis.fetch
  t.after(() => {
    globalThis.fetch = originalFetch
  })

  const controller = new AbortController()
  const logs = []
  let fetchCalls = 0
  globalThis.fetch = async () => {
    fetchCalls += 1
    if (fetchCalls === 1) return new Response(null, { status: 503 })
    if (fetchCalls === 2) return logResponse('reconnected log')
    return pendingResponse()
  }

  const streaming = parseStreaming(controller, 'client-a', 1, [], (value) => {
    logs.push(value)
    if (value.includes('reconnected log')) controller.abort('test complete')
  })
  await streaming

  assert.equal(fetchCalls, 2)
  assert.ok(logs.some((value) => value.includes('reconnected log')))
})

test('a real log chunk resets backoff before a reader network error', async (t) => {
  const originalFetch = globalThis.fetch
  const originalSetTimeout = globalThis.setTimeout
  t.after(() => {
    globalThis.fetch = originalFetch
    globalThis.setTimeout = originalSetTimeout
  })

  const retryDelays = []
  globalThis.setTimeout = (callback, delay = 0, ...args) => {
    retryDelays.push(delay)
    return originalSetTimeout(callback, 0, ...args)
  }

  const controller = new AbortController()
  let fetchCalls = 0
  globalThis.fetch = async () => {
    fetchCalls += 1
    if (fetchCalls === 1) return new Response(null, { status: 503 })
    if (fetchCalls === 2) {
      let chunkSent = false
      return new Response(
        new ReadableStream({
          pull(streamController) {
            if (!chunkSent) {
              chunkSent = true
              streamController.enqueue(new TextEncoder().encode('"bG9n"\r\n'))
              return new Promise((resolve) => originalSetTimeout(resolve, 5))
            }
            streamController.error(new Error('reader network failure'))
          },
        }),
        { status: 200 },
      )
    }
    controller.abort('test complete')
    return emptyResponse()
  }

  await parseStreaming(controller, 'client-a', 1, [], () => undefined)

  assert.equal(fetchCalls, 3)
  assert.deepEqual(retryDelays, [250, 250])
})

test('403 reports the terminal status and fetches only once', async (t) => {
  const originalFetch = globalThis.fetch
  t.after(() => {
    globalThis.fetch = originalFetch
  })

  const statuses = []
  let fetchCalls = 0
  globalThis.fetch = async () => {
    fetchCalls += 1
    return new Response(null, { status: 403 })
  }

  await parseStreaming(new AbortController(), 'client-a', 1, [], () => undefined, (status) => {
    statuses.push(status)
  })

  assert.deepEqual(statuses, [403])
  assert.equal(fetchCalls, 1)
})

test('abort cancels a pending reader and settles the lifecycle', async (t) => {
  const originalFetch = globalThis.fetch
  t.after(() => {
    globalThis.fetch = originalFetch
  })

  const controller = new AbortController()
  let fetchCalls = 0
  let readerCanceled = false
  globalThis.fetch = async () => {
    fetchCalls += 1
    return pendingResponse(() => {
      readerCanceled = true
    })
  }

  const streaming = parseStreaming(controller, 'client-a', 1, [], () => undefined)
  await waitFor(() => fetchCalls === 1, 'initial fetch')
  controller.abort('stop reader')
  await streaming

  assert.equal(readerCanceled, true)
  assert.equal(fetchCalls, 1)
})

test('abort interrupts 503 backoff without another fetch', async (t) => {
  const originalFetch = globalThis.fetch
  t.after(() => {
    globalThis.fetch = originalFetch
  })

  const controller = new AbortController()
  let fetchCalls = 0
  let reconnects = 0
  globalThis.fetch = async () => {
    fetchCalls += 1
    return new Response(null, { status: 503 })
  }

  const streaming = parseStreaming(
    controller,
    'client-a',
    1,
    [],
    () => undefined,
    undefined,
    () => {
      reconnects += 1
      controller.abort('stop backoff')
    },
  )
  await streaming

  assert.equal(reconnects, 1)
  assert.equal(fetchCalls, 1)
})

test('one lifecycle never overlaps fetch attempts', async (t) => {
  const originalFetch = globalThis.fetch
  t.after(() => {
    globalThis.fetch = originalFetch
  })

  const controller = new AbortController()
  let activeFetches = 0
  let maxActiveFetches = 0
  let fetchCalls = 0
  let releaseFirstFetch
  const firstFetch = new Promise((resolve) => {
    releaseFirstFetch = resolve
  })
  globalThis.fetch = async () => {
    fetchCalls += 1
    activeFetches += 1
    maxActiveFetches = Math.max(maxActiveFetches, activeFetches)
    if (fetchCalls === 1) await firstFetch
    activeFetches -= 1
    if (fetchCalls === 1) return emptyResponse()
    controller.abort('test complete')
    return emptyResponse()
  }

  const streaming = parseStreaming(controller, 'client-a', 1, [], () => undefined)
  await waitFor(() => fetchCalls === 1, 'first fetch')
  await new Promise((resolve) => setTimeout(resolve, 25))
  assert.equal(fetchCalls, 1)
  releaseFirstFetch()
  await streaming

  assert.equal(fetchCalls, 2)
  assert.equal(maxActiveFetches, 1)
})
