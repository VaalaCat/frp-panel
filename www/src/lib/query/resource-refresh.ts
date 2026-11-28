import type { QueryClient } from "@tanstack/react-query"

// 详情页「刷新」：节点、网关、连接器、服务和 Worker 详情的关系图和内嵌列表横跨这些领域。
// 只有页面上正在用的查询会重新请求，其余只标记过期。
export const resourceQueryRoots = [
  "agents",
  "frp",
  "frpServers",
  "services",
  "workers",
  "wireguard",
] as const

export function refreshResourceQueries(client: QueryClient) {
  return Promise.all(
    resourceQueryRoots.map((root) =>
      client.invalidateQueries({ queryKey: [root] })
    )
  ).then(() => undefined)
}
