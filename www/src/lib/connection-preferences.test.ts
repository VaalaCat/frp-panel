import assert from "node:assert/strict"
import { test } from "node:test"

test("browser connection overrides persist and blank values follow platform settings", async () => {
  const stored = new Map<string, string>([
    [
      "frp-panel.connection-preferences",
      JSON.stringify({
        apiUrl: "https://panel.example.com",
        rpcUrl: "grpc://panel.example.com:9001",
        useServerGithubProxy: false,
        githubProxyUrl: "https://downloads.example.com",
        token: "must-not-be-persisted",
      }),
    ],
  ])
  const previousWindow = globalThis.window
  Object.assign(globalThis, {
    window: {
      localStorage: {
        getItem: (key: string) => stored.get(key),
        setItem: (key: string, value: string) => stored.set(key, value),
      },
    },
  })
  try {
    const {
      $connectionPreferences,
      defaultConnectionPreferences,
      setConnectionPreferences,
      resolveConnectionPreferences,
    } = await import("./connection-preferences")
    assert.deepEqual(Object.keys($connectionPreferences.get()).sort(), [
      "apiUrl",
      "githubProxyUrl",
      "rpcUrl",
      "useServerGithubProxy",
    ])
    const platform = {
      agentApiUrl: "https://server.example.com",
      agentRpcUrl: "wss://server.example.com/wsgrpc",
      githubProxyUrl: "https://server-proxy.example.com",
    }
    assert.deepEqual(resolveConnectionPreferences(platform), {
      apiUrl: "https://panel.example.com",
      rpcUrl: "grpc://panel.example.com:9001",
      githubProxyUrl: "https://downloads.example.com",
    })
    setConnectionPreferences({
      ...defaultConnectionPreferences,
      apiUrl: " https://new.example.com ",
      rpcUrl: "wss://new.example.com/wsgrpc",
    })
    assert.deepEqual(
      JSON.parse(stored.get("frp-panel.connection-preferences")!),
      $connectionPreferences.get()
    )
    assert.equal($connectionPreferences.get().apiUrl, "https://new.example.com")
    assert.equal(
      resolveConnectionPreferences(platform).githubProxyUrl,
      platform.githubProxyUrl
    )
    const saved = $connectionPreferences.get()
    assert.throws(() =>
      setConnectionPreferences({ ...saved, rpcUrl: "https://new.example.com" })
    )
    assert.throws(() =>
      setConnectionPreferences({
        ...saved,
        apiUrl: "https://user:password@new.example.com",
      })
    )
    assert.throws(() =>
      setConnectionPreferences({
        ...saved,
        githubProxyUrl: "javascript:alert(1)",
      })
    )
    assert.equal($connectionPreferences.get(), saved)
    setConnectionPreferences(defaultConnectionPreferences)
    assert.deepEqual(resolveConnectionPreferences(platform), {
      apiUrl: platform.agentApiUrl,
      rpcUrl: platform.agentRpcUrl,
      githubProxyUrl: platform.githubProxyUrl,
    })
    setConnectionPreferences({
      ...defaultConnectionPreferences,
      useServerGithubProxy: false,
    })
    assert.equal(resolveConnectionPreferences(platform).githubProxyUrl, "")
    window.localStorage.setItem = () => {
      throw Error("storage unavailable")
    }
    const beforeFailure = $connectionPreferences.get()
    assert.throws(() => setConnectionPreferences(defaultConnectionPreferences))
    assert.equal($connectionPreferences.get(), beforeFailure)
  } finally {
    Object.assign(globalThis, { window: previousWindow })
  }
})
