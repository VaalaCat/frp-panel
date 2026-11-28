import assert from "node:assert/strict"
import { test } from "node:test"
import { createElement } from "react"
import { renderToStaticMarkup } from "react-dom/server"
import { initializeI18n, setLanguage } from "../../i18n"
import { agentMetricsLoad } from "../../lib/platform-overview"
import { ResourceUsageCell } from "./resource-usage"

// textOfCell 读取实际单元格的可见文本和读屏状态。
function textOfCell(props: Parameters<typeof ResourceUsageCell>[0]) {
  // 1. 将 React 输出投影为文本，不依赖类名或 DOM 层数。
  return renderToStaticMarkup(createElement(ResourceUsageCell, props))
    .replace(/<[^>]*>/g, " ")
    .replace(/\s+/g, " ")
    .trim()
}

test("three shared cells show percentages, used capacity and units", async () => {
  // 1. 使用同一份单机采样验算核数与二进制容量。
  await initializeI18n()
  await setLanguage("en")
  const value = agentMetricsLoad({
    sampledAtMs: 1n,
    cpuPercent: 72,
    logicalCpuCount: 4,
    memoryUsedBytes: 7408818586n,
    memoryTotalBytes: 16n << 30n,
    diskUsedBytes: 45n << 30n,
    diskTotalBytes: 100n << 30n,
  })
  assert.match(
    textOfCell({ metric: "cpu", value, freshness: "fresh" }),
    /72% 2\.88 \/ 4 cores/i
  )
  assert.match(
    textOfCell({ metric: "memory", value, freshness: "fresh" }),
    /43% 6\.9 \/ 16 GiB/
  )
  assert.match(
    textOfCell({ metric: "disk", value, freshness: "fresh" }),
    /45% 45 \/ 100 GiB/
  )
  // 2. 保留过期读数和真实零；未知连接不能把缓存值当作已报告值。
  assert.match(
    textOfCell({ metric: "disk", value, freshness: "stale" }),
    /45% 45 \/ 100 GiB/
  )
  assert.doesNotMatch(
    textOfCell({ metric: "disk", value, freshness: "unknown" }),
    /45/
  )
  assert.match(
    textOfCell({ metric: "cpu", value: { cpuPercent: 0 }, freshness: "fresh" }),
    /0%/
  )
  assert.doesNotMatch(
    textOfCell({ metric: "cpu", value: {}, freshness: "fresh" }),
    /0%/
  )
})
