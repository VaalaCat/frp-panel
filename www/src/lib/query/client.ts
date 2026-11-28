import { QueryClient } from "@tanstack/react-query"
import { $session } from "../api/session"
import { isNotFoundError } from "../api/request"

export function createQueryClient() {
  return new QueryClient({
    defaultOptions: {
      queries: {
        retry: false,
        refetchOnWindowFocus: false,
        networkMode: "always",
      },
      // 离线直接返回请求错误，不排队等待网络恢复后重放写操作。
      mutations: { retry: false, gcTime: 0, networkMode: "always" },
    },
  })
}

// 详情页每 5 秒刷新；资源不存在后停止。
export function detailRefetchInterval(query: {
  state: { error: unknown }
}): number | false {
  return isNotFoundError(query.state.error) ? false : 5000
}

export function bindQuerySession(client: QueryClient) {
  const identity = () => {
    const user = $session.get().user
    return user ? `${user.tenantID}:${user.userID}` : undefined
  }
  let previousIdentity = identity()
  return $session.listen(() => {
    const nextIdentity = identity()
    if (nextIdentity === previousIdentity) return
    previousIdentity = nextIdentity
    // 会话恢复会发布身份；保留它本身，其余读取立即取消并移除。
    client.removeQueries({
      predicate: (query) => query.queryKey[0] !== "session",
    })
    client.getMutationCache().clear()
  })
}
