import { createContext, useContext, useMemo, type ReactNode } from "react"
import { Tooltip } from "@base-ui/react/tooltip"
import { useStore, type Node, type NodeProps } from "@xyflow/react"
import { BaseNode } from "@/components/base/base-node"
import { pickVisibleLabelIds, type GeoMapNode } from "@/lib/geo/geo-layout"
import { GeoSource } from "@/lib/pb/common"
import { cn } from "@/lib/utils"

export type GeoNodeLabels = Record<GeoMapNode["status"], string> & {
  lan: string
  unlocated: string
  status: string
  version: string
  location: string
  interfaceName: string
  ip: string
}

export type GeoFlowNode = Node<
  {
    node: GeoMapNode
    labels: GeoNodeLabels
    highlighted: boolean
    hovered: boolean
    onTooltipChange(id: string, open: boolean): void
    onSelect?(id: string): void
  },
  "geo"
>

export const geoNodeSize = 10
const inputs = [{ id: "in", side: "left", y: geoNodeSize / 2 }] as const
const outputs = [{ id: "out", side: "right", y: geoNodeSize / 2 }] as const

const dotStyles = {
  online: "border-success bg-success",
  offline: "border-foreground bg-background",
  unknown: "border-muted-foreground/50 bg-background",
}

const GeoLabelContext = createContext({
  zoom: 1,
  visibleIds: new Set<string>(),
})

export function GeoLabelProvider({ children }: { children: ReactNode }) {
  const nodes = useStore((state) => state.nodes)
  const zoom = useStore((state) => state.transform[2])
  const labels = useMemo(
    () => ({ zoom, visibleIds: pickVisibleLabelIds(nodes, zoom) }),
    [nodes, zoom]
  )
  return (
    <GeoLabelContext.Provider value={labels}>
      {children}
    </GeoLabelContext.Provider>
  )
}

function GeoNodeLabel({
  id,
  label,
  highlighted,
}: {
  id: string
  label: string
  highlighted: boolean
}) {
  const { zoom, visibleIds } = useContext(GeoLabelContext)
  const showLabel = visibleIds.has(id)
  return (
    <span
      aria-hidden="true"
      className={cn(
        "pointer-events-none absolute top-1/2 left-1/2 max-w-22 origin-top-left truncate rounded-[2px] bg-background/75 px-0.5 text-ui font-medium whitespace-nowrap",
        !showLabel &&
          !highlighted &&
          "hidden group-hover:block group-focus-visible:block"
      )}
      style={{ transform: `scale(${1 / zoom}) translate(8px, -50%)` }}
    >
      {label}
    </span>
  )
}

export function GeoNode({
  data,
  draggable,
  dragging,
  selected,
}: NodeProps<GeoFlowNode>) {
  const { node, labels, highlighted, hovered, onTooltipChange, onSelect } = data
  const master = node.kind === "master"
  const status = master ? undefined : labels[node.status]
  const location =
    node.locationLabel ??
    (node.location?.source === GeoSource.GEOIP
      ? [node.location.city, node.location.country].filter(Boolean).join(", ")
      : node.location?.source === GeoSource.LAN
        ? labels.lan
        : labels.unlocated)

  return (
    <Tooltip.Root
      disabled={dragging}
      disableHoverablePopup
      onOpenChange={(open) => onTooltipChange(node.id, open)}
    >
      <Tooltip.Trigger
        closeOnClick={false}
        delay={80}
        render={
          <BaseNode
            kind="entity"
            draggable={draggable}
            height={geoNodeSize}
            inputs={inputs}
            outputs={outputs}
            selected={highlighted}
            related={false}
            role={onSelect ? "button" : "group"}
            label={[node.label, status, node.version, location, node.ip]
              .filter(Boolean)
              .join(" · ")}
            onSelect={() => onSelect?.(node.id)}
            className={cn(
              "group size-2.5 before:absolute before:-inset-0.5",
              master
                ? "rounded-[2px] border-primary bg-primary ring-1 ring-primary/40 ring-offset-1 ring-offset-background"
                : cn("rounded-full", dotStyles[node.status]),
              onSelect && !draggable && "cursor-pointer"
            )}
          >
            <GeoNodeLabel
              id={node.id}
              label={node.label}
              highlighted={master || highlighted || hovered || selected}
            />
          </BaseNode>
        }
      />
      <Tooltip.Portal>
        <Tooltip.Positioner sideOffset={8} className="z-50">
          <Tooltip.Popup className="pointer-events-none max-w-64 border border-border bg-popover p-2 text-xs text-popover-foreground shadow-sm">
            <div className="font-medium wrap-anywhere">{node.label}</div>
            <dl className="mt-1.5 grid grid-cols-[auto_1fr] gap-x-3 gap-y-1">
              {status && (
                <>
                  <dt className="text-muted-foreground">{labels.status}</dt>
                  <dd>{status}</dd>
                </>
              )}
              {node.version && (
                <>
                  <dt className="text-muted-foreground">{labels.version}</dt>
                  <dd>{node.version}</dd>
                </>
              )}
              {location && (
                <>
                  <dt className="text-muted-foreground">{labels.location}</dt>
                  <dd>{location}</dd>
                </>
              )}
              {node.interfaceName && (
                <>
                  <dt className="text-muted-foreground">
                    {labels.interfaceName}
                  </dt>
                  <dd className="wrap-anywhere">{node.interfaceName}</dd>
                </>
              )}
              {node.ip && (
                <>
                  <dt className="text-muted-foreground">{labels.ip}</dt>
                  <dd className="font-mono wrap-anywhere tabular-nums">
                    {node.ip}
                  </dd>
                </>
              )}
            </dl>
          </Tooltip.Popup>
        </Tooltip.Positioner>
      </Tooltip.Portal>
    </Tooltip.Root>
  )
}
