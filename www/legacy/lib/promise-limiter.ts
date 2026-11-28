type QueuedTask = {
  start: () => void
  signal?: AbortSignal
  onAbort: () => void
}

const abortError = (): DOMException => new DOMException('The operation was aborted', 'AbortError')

export const createPromiseLimiter = (maxConcurrency: number) => {
  const concurrency = Number.isFinite(maxConcurrency) && maxConcurrency > 0
    ? Math.max(1, Math.floor(maxConcurrency))
    : 1
  let active = 0
  const queue: QueuedTask[] = []

  const detachAbort = (entry: QueuedTask) => {
    entry.signal?.removeEventListener('abort', entry.onAbort)
  }

  const startNext = () => {
    while (active < concurrency && queue.length > 0) {
      const entry = queue.shift()!
      detachAbort(entry)
      active += 1
      entry.start()
    }
  }

  return <T>(task: () => Promise<T>, signal?: AbortSignal): Promise<T> =>
    new Promise<T>((resolve, reject) => {
      if (signal?.aborted) {
        reject(abortError())
        return
      }

      let entry: QueuedTask
      const onAbort = () => {
        const index = queue.indexOf(entry)
        if (index < 0) return
        queue.splice(index, 1)
        detachAbort(entry)
        reject(abortError())
        startNext()
      }
      entry = {
        signal,
        onAbort,
        start: () => {
          Promise.resolve()
            .then(task)
            .then(resolve, reject)
            .finally(() => {
              active -= 1
              startNext()
            })
        },
      }
      signal?.addEventListener('abort', onAbort, { once: true })
      queue.push(entry)
      startNext()
    })
}
