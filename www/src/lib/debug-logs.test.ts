import { test } from "node:test"
import assert from "node:assert/strict"
import { createServer } from "node:http"
import { createHash } from "node:crypto"
import { once } from "node:events"
import { AgentLogStream, LogBuffer, parseAgentLogFrame } from "./debug-logs"

const record = (number: number, raw = `日志 ${number}`) => ({
  id: `00000000000000000001:${String(number).padStart(20, "0")}`,
  raw,
  package: "frp",
  timestamp: 123,
  level: "info",
})

test("log frames retain Chinese and multiline records and reject malformed data", () => {
  const original = "中文日志\n  target=127.0.0.1\r\n\t下一行"
  const frame = parseAgentLogFrame(
    JSON.stringify({
      type: "history",
      entries: [record(1, original)],
      before: record(1).id,
      hasMore: true,
    })
  )
  assert.equal(frame.entries[0].raw, original)
  assert.throws(() =>
    parseAgentLogFrame('{"type":"log","entries":[{"id":"bad","raw":123}]}')
  )
})

test("buffer deduplicates history and live IDs and refuses older pages above its bound", () => {
  const buffer = new LogBuffer()
  buffer.append([record(3), record(2)])
  buffer.append([record(2), record(4)])
  assert.deepEqual(
    buffer.entries.map((e) => e.raw),
    ["日志 2", "日志 3", "日志 4"]
  )
  assert.equal(buffer.append([record(1)], true), true)
  assert.equal(buffer.entries[0].raw, "日志 1")
  for (let i = 5; i <= 4100; i++) buffer.append([record(i)])
  assert.equal(buffer.entries.length, 4096)
  assert.equal(buffer.append([record(1)], true), false)
  assert.equal(buffer.entries.at(-1)?.raw, "日志 4100")
  const metadata = new LogBuffer()
  for (let i = 1; i <= 10; i++)
    metadata.append([{ ...record(i, ""), package: "x".repeat(1024 * 1024) }])
  assert.ok(metadata.bytes <= 8 * 1024 * 1024)
  assert.ok(metadata.entries.length < 10)
})

// A small real WS peer keeps the lifecycle test independent of browser rendering.
function textFrame(text: string) {
  const payload = Buffer.from(text),
    head =
      payload.length < 126
        ? Buffer.from([0x81, payload.length])
        : Buffer.from([0x81, 126, payload.length >> 8, payload.length & 255])
  return Buffer.concat([new Uint8Array(head), new Uint8Array(payload)])
}

test("shared log views keep WS alive, page history separately and deduplicate reconnects", async () => {
  let requests = 0,
    closed = 0
  const server = createServer()
  server.on("upgrade", (req, socket) => {
    requests++
    const accept = createHash("sha1")
      .update(
        String(req.headers["sec-websocket-key"]) +
          "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"
      )
      .digest("base64")
    socket.write(
      `HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: ${accept}\r\n\r\n`
    )
    const older =
      new URL(req.url!, "http://localhost").searchParams.get("follow") ===
      "false"
    socket.write(
      textFrame(
        JSON.stringify({
          type: "history",
          entries: older ? [record(1)] : [record(2)],
          before: older ? record(1).id : record(2).id,
          hasMore: !older,
        })
      )
    )
    if (!older)
      socket.write(
        textFrame(JSON.stringify({ type: "log", entries: [record(3)] }))
      )
    socket.on("data", (data) => {
      if ((data[0] & 15) === 8) socket.end(Buffer.from([0x88, 0]))
    })
    socket.on("end", () => socket.end())
    socket.on("close", () => closed++)
  })
  server.listen(0, "127.0.0.1")
  await once(server, "listening")
  const address = server.address()
  assert.ok(address && typeof address !== "string")
  const oldWindow = globalThis.window
  Object.defineProperty(globalThis, "window", {
    configurable: true,
    value: { location: { origin: `http://127.0.0.1:${address.port}` } },
  })
  const logs = new AgentLogStream("node-1")
  const independent = new AgentLogStream("node-1")
  const waitFor = async (predicate: () => boolean) => {
    for (let i = 0; i < 100 && !predicate(); i++)
      await new Promise((r) => setTimeout(r, 10))
    assert.ok(predicate())
  }
  try {
    const release1 = logs.retain(),
      release2 = logs.retain()
    await waitFor(() => logs.getSnapshot().entries.length === 2)
    assert.equal(requests, 1)
    logs.loadOlder()
    await waitFor(
      () =>
        logs.getSnapshot().entries.length === 3 &&
        !logs.getSnapshot().loadingHistory
    )
    assert.equal(requests, 2)
    assert.equal(logs.getSnapshot().entries[0].raw, "日志 1")
    release1()
    assert.equal(logs.getSnapshot().connection, "connected")
    logs.reconnect()
    await waitFor(
      () => requests === 3 && logs.getSnapshot().connection === "connected"
    )
    assert.equal(logs.getSnapshot().entries.length, 3)
    const releaseIndependent = independent.retain()
    await waitFor(() => independent.getSnapshot().entries.length === 2)
    assert.equal(requests, 4)
    release2()
    await waitFor(() => closed === 3)
    assert.equal(independent.getSnapshot().connection, "connected")
    releaseIndependent()
    await waitFor(() => closed === 4)
    independent.dispose()
  } finally {
    logs.dispose()
    independent.dispose()
    Object.defineProperty(globalThis, "window", {
      configurable: true,
      value: oldWindow,
    })
    server.close()
  }
})

// The peer keeps one record list (first..peer.last) and pages it the way the agent does:
// newest 200 first. Older records were rotated away, so a page that reaches `first` is truncated.
async function startPagingPeer(first: number, last: number) {
  const peer = { last, olderRequests: [] as string[] }
  const server = createServer()
  server.on("upgrade", (req, socket) => {
    const params = new URL(req.url!, "http://localhost").searchParams
    const accept = createHash("sha1")
      .update(
        String(req.headers["sec-websocket-key"]) +
          "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"
      )
      .digest("base64")
    socket.write(
      `HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: ${accept}\r\n\r\n`
    )
    const older = params.get("follow") === "false"
    const before = params.get("before")
    if (older) peer.olderRequests.push(before!)
    let end = peer.last
    if (before) end = Number(before.split(":")[1]) - 1
    const start = Math.max(first, end - 199)
    socket.write(
      textFrame(
        JSON.stringify({
          type: "history",
          entries: Array.from({ length: end - start + 1 }, (_, i) =>
            record(start + i)
          ),
          before: record(start).id,
          hasMore: start > first,
          truncated: start === first,
        })
      )
    )
    socket.on("data", (data) => {
      if ((data[0] & 15) === 8) socket.end(Buffer.from([0x88, 0]))
    })
    socket.on("end", () => socket.end())
  })
  server.listen(0, "127.0.0.1")
  await once(server, "listening")
  const address = server.address()
  assert.ok(address && typeof address !== "string")
  const oldWindow = globalThis.window
  Object.defineProperty(globalThis, "window", {
    configurable: true,
    value: { location: { origin: `http://127.0.0.1:${address.port}` } },
  })
  const logs = new AgentLogStream("node-1")
  const waitFor = async (predicate: () => boolean) => {
    for (let i = 0; i < 100 && !predicate(); i++)
      await new Promise((r) => setTimeout(r, 10))
    assert.ok(predicate())
  }
  const loadOlder = async (requests: number) => {
    logs.loadOlder()
    await waitFor(
      () =>
        peer.olderRequests.length === requests &&
        !logs.getSnapshot().loadingHistory
    )
  }
  const stop = () => {
    logs.dispose()
    Object.defineProperty(globalThis, "window", {
      configurable: true,
      value: oldWindow,
    })
    server.close()
  }
  return { peer, logs, waitFor, loadOlder, stop }
}

test("after a reconnect, loading older logs fills the gap and then continues from the old cursor", async () => {
  const { peer, logs, waitFor, loadOlder, stop } = await startPagingPeer(
    100,
    199
  )
  try {
    const release = logs.retain()
    await waitFor(() => logs.getSnapshot().entries.length === 100)
    assert.equal(logs.getSnapshot().before, record(100).id)
    assert.equal(logs.getSnapshot().hasMore, false)
    assert.equal(logs.getSnapshot().truncated, true)

    peer.last = 700
    logs.reconnect()
    await waitFor(() => logs.getSnapshot().entries.length === 300)
    assert.equal(logs.getSnapshot().before, record(501).id)
    assert.equal(logs.getSnapshot().hasMore, true)
    assert.equal(logs.getSnapshot().truncated, false)

    await loadOlder(1)
    assert.equal(logs.getSnapshot().entries.length, 500)
    assert.equal(logs.getSnapshot().before, record(301).id)
    assert.equal(logs.getSnapshot().hasMore, true)
    assert.equal(logs.getSnapshot().truncated, false)

    await loadOlder(2)
    assert.deepEqual(
      logs.getSnapshot().entries.map((entry) => entry.raw),
      Array.from({ length: 601 }, (_, i) => `日志 ${100 + i}`)
    )
    assert.equal(logs.getSnapshot().before, record(100).id)
    assert.equal(logs.getSnapshot().hasMore, false)
    assert.equal(logs.getSnapshot().truncated, true)

    logs.loadOlder()
    await new Promise((r) => setTimeout(r, 50))
    assert.deepEqual(peer.olderRequests, [record(501).id, record(301).id])
    release()
  } finally {
    stop()
  }
})

test("two reconnects before loading older logs keep the oldest gap, so paging returns to the original cursor", async () => {
  const { peer, logs, waitFor, loadOlder, stop } = await startPagingPeer(0, 399)
  try {
    const release = logs.retain()
    await waitFor(() => logs.getSnapshot().entries.length === 200)
    assert.equal(logs.getSnapshot().before, record(200).id)

    // Each reconnect misses more than one page of new lines: two gaps, neither loaded yet.
    peer.last = 700
    logs.reconnect()
    await waitFor(() => logs.getSnapshot().entries.length === 400)
    peer.last = 1000
    logs.reconnect()
    await waitFor(() => logs.getSnapshot().entries.length === 600)
    assert.equal(logs.getSnapshot().before, record(801).id)

    await loadOlder(1)
    await loadOlder(2)
    await loadOlder(3)
    // The gap closes after the page that reaches the cached 200..399; the cursor jumps back to
    // where the first disconnect left it, not to the first reconnect's page.
    assert.equal(logs.getSnapshot().before, record(200).id)
    assert.equal(logs.getSnapshot().hasMore, true)
    assert.equal(logs.getSnapshot().truncated, false)

    await loadOlder(4)
    assert.deepEqual(
      logs.getSnapshot().entries.map((entry) => entry.raw),
      Array.from({ length: 1001 }, (_, i) => `日志 ${i}`)
    )
    assert.equal(logs.getSnapshot().hasMore, false)
    assert.equal(logs.getSnapshot().truncated, true)
    assert.deepEqual(peer.olderRequests, [
      record(801).id,
      record(601).id,
      record(401).id,
      record(200).id,
    ])
    release()
  } finally {
    stop()
  }
})
