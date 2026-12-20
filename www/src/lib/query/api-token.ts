import { queryOptions, type QueryClient } from "@tanstack/react-query"
import { listAPITokens } from "../api/user"

export const apiTokenOptions = queryOptions({
  queryKey: ["apiTokens"],
  queryFn: ({ signal }) => listAPITokens({ signal }),
})

// invalidateAPITokens 刷新当前会话的令牌列表。
export function invalidateAPITokens(client: QueryClient) {
  // 1. 使列表缓存失效。
  return client.invalidateQueries({ queryKey: apiTokenOptions.queryKey })
}
