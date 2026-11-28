import { useTranslation } from "react-i18next"
import type { FRPServerInfo } from "@/lib/pb/types_frp"
import { FRPResourceGraph } from "./frp-resource-graph"

export function GatewayRuntimeGraph({
  server,
  active,
}: {
  server: FRPServerInfo
  active: boolean
}) {
  const { t } = useTranslation()
  return (
    <div className="flex min-w-0 flex-col gap-2">
      {/* 网关范围的服务由图自己查询并画出前 6 个；加载、失败和分页覆盖提示也由图显示。 */}
      <FRPResourceGraph
        gateways={[server]}
        current={{ kind: "gateway", id: server.frpServerId }}
        active={active}
      />
      <p className="text-ui color-muted">{t("runtimeGraph.gatewayScope")}</p>
    </div>
  )
}
