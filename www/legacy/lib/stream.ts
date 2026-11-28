import { API_PATH } from './consts'
import type { ClientType } from './pb/common'

const initialReconnectDelay = 250
const maxReconnectDelay = 2000

export const parseStreaming = async (
  controller: AbortController,
  id: string,
  clientType: ClientType,
  pkgs: string[],
  onLog: (value: string) => void,
  onError?: (status: number) => void,
  onReconnect?: () => void,
) => {
  const signal = controller.signal
  const url = streamLogURL(id, clientType, pkgs)
  let reconnectDelay = initialReconnectDelay

  while (!signal.aborted) {
    let response: Response
    try {
      response = await fetch(url, {
        method: 'GET',
        headers: {
          'Content-Type': 'application/json',
          Accept: '*./*',
        },
        signal,
      })
    } catch {
      if (signal.aborted) return
      onReconnect?.()
      if (!(await waitForReconnect(signal, reconnectDelay))) return
      reconnectDelay = nextReconnectDelay(reconnectDelay)
      continue
    }

    if (signal.aborted) {
      await response.body?.cancel(signal.reason).catch(() => undefined)
      return
    }
    if (response.status !== 200) {
      if (response.status !== 503) {
        onError?.(response.status)
        return
      }
      onReconnect?.()
      if (!(await waitForReconnect(signal, reconnectDelay))) return
      reconnectDelay = nextReconnectDelay(reconnectDelay)
      continue
    }

    onError?.(200)
    const decoder = new TextDecoder()
    let receivedBytes = new Uint8Array()
    let receivedChunk = false
    try {
      await fetchStream(response, signal, (chunk) => {
        receivedChunk = true
        receivedBytes = new Uint8Array([...receivedBytes, ...chunk])
        onLog(decodeLog(decoder.decode(receivedBytes, { stream: true })))
      })
    } catch {
      if (signal.aborted) return
    }
    if (signal.aborted) return

    if (receivedChunk) reconnectDelay = initialReconnectDelay
    onReconnect?.()
    if (!(await waitForReconnect(signal, reconnectDelay))) return
    reconnectDelay = nextReconnectDelay(reconnectDelay)
  }
}

function streamLogURL(id: string, clientType: ClientType, pkgs: string[]): string {
  const param: Record<string, string> = {
    id,
    client_type: clientType.toString(),
  }
  if (pkgs.length > 0) param.pkgs = pkgs.join(',')
  return `${API_PATH}/log?${new URLSearchParams(param).toString()}`
}

function decodeLog(chunk: string): string {
  const lines = chunk.split('\n')
  const decodedLines = lines.map((line) => {
    try {
      return Buffer.from(JSON.parse(line), 'base64').toString('utf-8')
    } catch {
      return Buffer.from(line, 'base64').toString('utf-8')
    }
  })
  return decodedLines
    .flatMap((line) => line.split('\n'))
    .map((line) => line.trim().replaceAll('\r', '').replaceAll('\n', '').replaceAll('\t', ''))
    .join('\n')
}

export async function fetchStream(
  response: Response,
  signal: AbortSignal,
  onChunk?: (chunk: Uint8Array) => void,
): Promise<boolean> {
  if (!response.body) return false

  const reader = response.body.getReader()
  const cancelReader = () => {
    void reader.cancel(signal.reason).catch(() => undefined)
  }
  if (signal.aborted) {
    await reader.cancel(signal.reason).catch(() => undefined)
    return false
  }
  signal.addEventListener('abort', cancelReader, { once: true })

  let receivedChunk = false
  try {
    while (!signal.aborted) {
      const { done, value } = await reader.read()
      if (done) return receivedChunk
      if (value.byteLength === 0) continue
      receivedChunk = true
      onChunk?.(value)
    }
    return receivedChunk
  } finally {
    signal.removeEventListener('abort', cancelReader)
    reader.releaseLock()
  }
}

function waitForReconnect(signal: AbortSignal, delay: number): Promise<boolean> {
  return new Promise((resolve) => {
    if (signal.aborted) {
      resolve(false)
      return
    }

    const onAbort = () => {
      clearTimeout(timeout)
      resolve(false)
    }
    const timeout = setTimeout(() => {
      signal.removeEventListener('abort', onAbort)
      resolve(true)
    }, delay)
    signal.addEventListener('abort', onAbort, { once: true })
  })
}

function nextReconnectDelay(current: number): number {
  return Math.min(current * 2, maxReconnectDelay)
}
