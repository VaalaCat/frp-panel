import { memo } from "react"
import { Link, useLocation } from "react-router"
import { useTranslation } from "react-i18next"
import { entityIcons } from "@/lib/entity-icons"
import type { Node, Edge, NodeProps } from "@xyflow/react"
import type { WireGuardConfig } from "@/lib/pb/types_wg"
import type { ConnectionPair } from "@/lib/wireguard-connections"
import { memberName, memberURL } from "@/lib/wireguard-connections"
import { BaseNode } from "@/components/base/base-node"
import { updateOverflowTitle } from "@/lib/utils"
import { Button } from "@/components/ui/button"
export type GraphNode = Node<{
  config: WireGuardConfig
  host: boolean
  // 只有一个接口的节点画成一行「节点名 · 接口名 虚拟 IP」，config 是这个接口。
  single?: boolean
  // 点击选中的 id：一般是图节点自己；单接口行是那个接口。
  selectionId: string
  selected: boolean
  related: boolean
  height: number
  pathSteps?: number[]
  memberCount?: number
  expanded?: boolean
  onSelect(id: string): void
  onExpand?(id: string): void
}>
export type GraphEdge = Edge<{
  pair: ConnectionPair
  path: boolean
  selected: boolean
  dimmed: boolean
}>
const keepHeight = () => {}
export const MemberNode = memo(
  function MemberNode({ id, data }: NodeProps<GraphNode>) {
    const { t } = useTranslation()
    const config = data.config
    const location = useLocation()
    const returnTo = encodeURIComponent(location.pathname + location.search)
    const agentPath = `/agents/detail?id=${encodeURIComponent(config.agentId)}&returnTo=${returnTo}`
    const interfacePath = memberURL(config.uuid) + `&returnTo=${returnTo}`
    return (
      <div className="relative">
        {!!data.pathSteps?.length && (
          <div className="pointer-events-none absolute top-px right-full mr-1 flex gap-1">
            {data.pathSteps.map((step) => (
              <span
                key={step}
                className="flex size-6 items-center justify-center bg-foreground text-ui text-background"
              >
                {step}
              </span>
            ))}
          </div>
        )}
        <BaseNode
          draggable
          kind={data.host ? "host" : "entity"}
          height={data.height}
          inputs={[{ id: "in", side: "left", y: 36 }]}
          outputs={[{ id: "out", side: "right", y: 36 }]}
          selected={data.selected}
          related={data.related}
          external={config.memberKind === "external"}
          label={
            data.host || config.memberKind === "external"
              ? memberName(config)
              : `${memberName(config)} · ${config.interfaceName}`
          }
          onContentHeightChange={keepHeight}
          onSelect={() => data.onSelect(data.selectionId)}
        >
          {data.single ? (
            <div className="flex h-9 min-w-0 items-center gap-1 px-2 text-ui">
              <Link
                className="nodrag nopan min-w-0 truncate text-link"
                to={agentPath}
                onMouseEnter={updateOverflowTitle}
                onFocus={updateOverflowTitle}
                onClick={(event) => event.stopPropagation()}
              >
                {memberName(config)}
              </Link>
              <span className="shrink-0 color-muted">·</span>
              {/* 行放不下时先截断节点名，接口名和 IP 保持原宽。 */}
              <Link
                className="nodrag nopan shrink-0 text-link"
                to={interfacePath}
                onClick={(event) => event.stopPropagation()}
              >
                {config.interfaceName}
              </Link>
              <span className="shrink-0 color-muted">
                {config.localAddress}
              </span>
            </div>
          ) : data.host ? (
            <>
              <div
                data-graph-host
                className="flex h-9 min-w-0 items-center gap-1 bg-primary px-2 text-primary-foreground"
              >
                <span className="shrink-0 text-ui">{t("wg.node")}：</span>
                <Link
                  className="nodrag nopan min-w-0 truncate text-ui text-link"
                  to={agentPath}
                  onMouseEnter={updateOverflowTitle}
                  onFocus={updateOverflowTitle}
                  onClick={(event) => event.stopPropagation()}
                >
                  {memberName(config)}
                </Link>
              </div>
              {data.memberCount && data.memberCount > 1 && (
                <div className="flex h-9 items-center justify-between gap-1 px-2 text-ui">
                  <span>
                    {data.memberCount} · {t("wg.interfaces")}
                  </span>
                  <Button
                    className="nodrag nopan"
                    size="sm"
                    variant="ghost"
                    onClick={(event) => {
                      event.stopPropagation()
                      data.onExpand?.(id)
                    }}
                  >
                    {t(
                      data.expanded
                        ? "common.actions.collapse"
                        : "common.actions.expand"
                    )}
                  </Button>
                </div>
              )}
            </>
          ) : (
            <div className="flex h-9 min-w-0 items-center gap-1 px-2">
              <entityIcons.interface
                aria-hidden="true"
                className="size-4 shrink-0 color-muted"
              />
              <span className="shrink-0 text-ui color-muted">
                {t(
                  config.memberKind === "external"
                    ? "wg.external"
                    : "wg.interfaces"
                )}
                ：
              </span>
              <Link
                className="nodrag nopan min-w-0 truncate text-ui text-link"
                to={interfacePath}
                onClick={(event) => event.stopPropagation()}
                onMouseEnter={updateOverflowTitle}
                onFocus={updateOverflowTitle}
              >
                {config.memberKind === "external"
                  ? memberName(config)
                  : config.interfaceName}
              </Link>
              <span className="shrink-0 text-ui color-muted">
                {config.localAddress}
              </span>
            </div>
          )}
        </BaseNode>
      </div>
    )
  },
  (before, after) => before.id === after.id && before.data === after.data
)
