// 在 Vite 开发页面中先打开终端和日志 tab，再运行：
// agent-browser --session <session> eval --stdin < scripts/check-debug-navigation.js
// 检查只切换页面，保留已有会话。
;(async () => {
  const moduleURL = performance
    .getEntriesByType("resource")
    .find(
      (entry) => new URL(entry.name).pathname === "/src/lib/debug-workspace.ts"
    )?.name
  const { debugWorkspace } = await import(
    moduleURL ?? "/src/lib/debug-workspace.ts"
  )
  const tabs = Object.entries(debugWorkspace.$tabs.get())
  const layout = debugWorkspace.$layout.get()
  const titles = [...document.querySelectorAll('[role="tab"]')].map(
    (tab) => tab.textContent
  )
  const assert = (condition, message) => {
    if (!condition) throw new Error(message)
  }
  assert(
    tabs.some(([, tab]) => tab.terminal) && tabs.some(([, tab]) => tab.logs),
    "Open a terminal tab and a log tab before running this check"
  )
  const connected = tabs.filter(
    ([, tab]) =>
      (tab.terminal ?? tab.logs).getSnapshot().connection === "connected"
  )
  assert(
    connected.some(([, tab]) => tab.terminal) &&
      connected.some(([, tab]) => tab.logs),
    "Wait for a terminal and a log tab to connect before running this check"
  )
  for (const path of ["/agents", "/debug"]) {
    let link = document.querySelector(`a[href="${path}"]`)
    if (!link) {
      const trigger = [
        ...document.querySelectorAll('[data-slot="sidebar-trigger"]'),
      ].find((button) => button.getClientRects().length)
      trigger?.click()
      await new Promise((resolve) => setTimeout(resolve, 200))
      link = document.querySelector(`a[href="${path}"]`)
    }
    assert(link, "Navigation link unavailable: " + path)
    link.click()
    await new Promise((resolve) => setTimeout(resolve, 350))
    assert(location.pathname === path, "Navigation failed: " + path)
    assert(debugWorkspace.$layout.get() === layout, "Layout was recreated")
    for (const [id, tab] of tabs)
      assert(debugWorkspace.$tabs.get()[id] === tab, "Tab was recreated: " + id)
    for (const [, tab] of connected)
      assert(
        (tab.terminal ?? tab.logs).getSnapshot().connection === "connected",
        "Navigation disconnected " + tab.kind
      )
  }
  assert(
    JSON.stringify(titles) ===
      JSON.stringify(
        [...document.querySelectorAll('[role="tab"]')].map(
          (tab) => tab.textContent
        )
      ),
    "Restored tab titles differ"
  )
  return { tabs: tabs.length, connected: connected.length, layout: "preserved" }
})()
