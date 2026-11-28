import type { FRPClientInfo } from "./pb/types_frp"

export type DeleteImpactMode = "free" | "blocked" | "cascade"
export type DeleteDependent = {
  kind:
    | "gateway"
    | "connector"
    | "service"
    | "visitor"
    | "worker"
    | "wgInterface"
    | "wgLink"
    | "endpoint"
  name: string
  to: string // 详情页地址
}
export type DeleteImpact = {
  mode: DeleteImpactMode
  dependents: DeleteDependent[]
  total: number
}
export type DeleteDependentGroup = {
  kind: DeleteDependent["kind"]
  items: { name: string; to: string }[]
  total: number
}

const shownDependents = 5

// 按组的顺序展开，最多保留 5 条；total 是各组 total 之和；total 为 0 时 mode 为 "free"
export function readDeleteImpact(
  mode: Exclude<DeleteImpactMode, "free">,
  groups: DeleteDependentGroup[]
): DeleteImpact {
  const total = groups.reduce((sum, group) => sum + group.total, 0)
  return {
    mode: total ? mode : "free",
    dependents: groups
      .flatMap((group) =>
        group.items.map((item) => ({ ...item, kind: group.kind }))
      )
      .slice(0, shownDependents),
    total,
  }
}

// 与 services/dao/frp_service.go 的 reclaimServiceClient 条件一致：
// 删掉这个服务后，自动创建的连接器上不再有服务和访问者
export function willReclaimConnector(
  client: FRPClientInfo,
  serviceCount: number,
  visitorCount: number
): boolean {
  return client.createdByService && serviceCount === 1 && visitorCount === 0
}
