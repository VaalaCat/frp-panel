import { lazy, Suspense, useState, type ReactNode } from "react"
import type { RuntimeFlowNode, RuntimeFlowEdge } from "./runtime-flow"
import { Skeleton } from "@/components/ui/skeleton"
import { Link } from "react-router"
import { cn, updateOverflowTitle } from "@/lib/utils"
import {
  statusLines,
  type ResourceStatus,
  type StatusTone,
} from "@/lib/resource-status"
import { Trans, useTranslation } from "react-i18next"
import { ArrowRightIcon, type LucideIcon } from "lucide-react"
import { Button } from "@/components/ui/button"
import { Badge } from "@/components/ui/badge"
import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group"
import {
  Select,
  SelectTrigger,
  SelectValue,
  SelectContent,
  SelectItem,
} from "@/components/ui/select"
import { OverviewSection } from "./detail-overview"
import { CopyButton } from "./copy-button"
import {
  layoutRuntimeGraph,
  runtimeGraphRailLanes,
  RUNTIME_ENTITY_WIDTH,
  type RuntimeGraphView,
} from "@/lib/runtime-graph-layout"
import {
  Tooltip,
  TooltipTrigger,
  TooltipContent,
} from "@/components/ui/tooltip"

const RuntimeFlow = lazy(() => import("./runtime-flow"))

export type RuntimeGraphPath = {
  id: string
  entityLabel: string
  name: string
  protocol: string
  nodes: RuntimeFlowNode[]
  edges: RuntimeFlowEdge[]
}

export function RuntimeGraph({
  nodes,
  edges,
  paths = [],
  currentId,
  defaultView = "relations",
  arrangement = "linear",
}: {
  nodes: RuntimeFlowNode[]
  edges: RuntimeFlowEdge[]
  paths?: RuntimeGraphPath[]
  currentId: string
  defaultView?: RuntimeGraphView
  arrangement?: "linear" | "deployment"
}) {
  const { t } = useTranslation()
  const [viewChoice, setViewChoice] = useState<RuntimeGraphView>(defaultView)
  const [pathChoice, setPathChoice] = useState(currentId)
  const [selection, setSelection] = useState(currentId)
  const path =
    paths.find((candidate) => candidate.id === pathChoice) ?? paths[0]
  const view = viewChoice === "flow" && path ? "flow" : "relations"
  const resources = view === "flow" ? path!.nodes : nodes
  // 两视图共用窄屏轨道预算，切换视图时实体宽度和纵向轴保持一致。
  const railCount = runtimeGraphRailLanes(
    edges,
    layoutRuntimeGraph(nodes, RUNTIME_ENTITY_WIDTH, "relations", true).nodes
  ).count
  const selected =
    resources.find((node) => node.id === selection) ??
    resources.find((node) => node.id === currentId) ??
    resources[0]
  const selectPath = (id: string) => {
    setPathChoice(id)
    setSelection(id)
    setViewChoice("flow")
  }
  const relatedPaths = paths.filter((candidate) =>
    candidate.nodes.some((node) => node.id === selected?.id)
  )
  const pathLabel = (candidate: RuntimeGraphPath) =>
    `${t("runtimeGraph.entityLabel", { type: candidate.entityLabel })}${candidate.name} · ${candidate.protocol}`
  return (
    <div className="runtime-graph min-w-0" data-view={view}>
      <OverviewSection
        title={t("runtimeGraph.title")}
        actions={
          <ToggleGroup
            value={[view]}
            onValueChange={(value) => {
              if (value[0] === "relations" || value[0] === "flow")
                setViewChoice(value[0])
            }}
            variant="outline"
            spacing={0}
            aria-label={t("runtimeGraph.view")}
          >
            <ToggleGroupItem value="relations" className="text-ui">
              {t("runtimeGraph.relations")}
            </ToggleGroupItem>
            <ToggleGroupItem
              value="flow"
              disabled={!paths.length}
              className="text-ui"
            >
              {t("runtimeGraph.path")}
            </ToggleGroupItem>
          </ToggleGroup>
        }
      >
        <div
          className="flex min-w-0 flex-wrap items-center gap-x-4 gap-y-2 text-ui color-muted"
          data-slot="runtime-graph-legend"
        >
          <span className="inline-flex items-center gap-1.5">
            <span className="h-3 w-3.5 border bg-muted" aria-hidden="true" />
            {t("runtimeGraph.containment")}
          </span>
          {view === "relations" ? (
            <span className="inline-flex items-center gap-1.5">
              <span
                className="w-6 border-t border-dashed border-muted-foreground"
                aria-hidden="true"
              />
              {t("runtimeGraph.association")}
            </span>
          ) : (
            <span className="inline-flex items-center gap-1.5">
              <ArrowRightIcon className="size-4" aria-hidden="true" />
              {t("runtimeGraph.direction")}
            </span>
          )}
          {view === "flow" &&
            path?.edges.some((edge) => edge.kind === "configured") && (
              <span className="inline-flex items-center gap-1.5">
                <span
                  className="w-6 border-t border-dashed border-muted-foreground"
                  aria-hidden="true"
                />
                {t("runtimeGraph.negotiates")}
              </span>
            )}
          {view === "flow" && paths.length > 1 && (
            <div className="ml-auto min-w-0">
              <Select
                value={path!.id}
                items={paths.map((candidate) => ({
                  value: candidate.id,
                  label: pathLabel(candidate),
                }))}
                onValueChange={(id) => {
                  if (id) selectPath(id)
                }}
              >
                <SelectTrigger
                  className="w-40 text-table"
                  aria-label={t("runtimeGraph.chooseResource")}
                >
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  {paths.map((candidate) => (
                    <SelectItem key={candidate.id} value={candidate.id}>
                      {pathLabel(candidate)}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>
          )}
        </div>
        <div className="runtime-graph-workbench">
          <div
            role="group"
            aria-label={t(
              view === "flow" ? "runtimeGraph.path" : "runtimeGraph.relations"
            )}
            className="min-w-0 bg-muted/30"
          >
            <Suspense fallback={<Skeleton className="h-24 w-full" />}>
              <RuntimeFlow
                nodes={resources}
                edges={view === "flow" ? path!.edges : edges}
                view={view}
                arrangement={arrangement}
                selectedId={selected?.id}
                railCount={railCount}
                onSelect={setSelection}
              />
            </Suspense>
          </div>
          {selected && (
            <aside
              className="runtime-graph-inspector min-w-0"
              aria-label={t("runtimeGraph.selected")}
              aria-live="polite"
            >
              <div className="mb-2 flex items-center justify-between gap-2 text-ui color-muted">
                <span>{t("runtimeGraph.selected")}</span>
                {selected.current && (
                  <Badge variant="outline" className="text-ui">
                    {t("runtimeGraph.current")}
                  </Badge>
                )}
              </div>
              <div className="mb-3 min-w-0">{selected.content}</div>
              {selected.details}
              {view === "relations" && relatedPaths.length > 0 && (
                <div className="mt-3 flex flex-col gap-2 border-t pt-3">
                  {relatedPaths.map((candidate) => (
                    <Button
                      key={candidate.id}
                      variant="outline"
                      className="justify-between"
                      onClick={() => selectPath(candidate.id)}
                    >
                      <span
                        className="min-w-0 truncate"
                        onMouseEnter={updateOverflowTitle}
                        onFocus={updateOverflowTitle}
                      >
                        {pathLabel(candidate)}
                      </span>
                      <span className="shrink-0">
                        {t("runtimeGraph.openPath")}
                      </span>
                    </Button>
                  ))}
                </div>
              )}
            </aside>
          )}
        </div>
        <p className="text-ui color-muted">
          {t(
            view === "flow"
              ? "runtimeGraph.pathNote"
              : "runtimeGraph.associationNote"
          )}
        </p>
      </OverviewSection>
    </div>
  )
}

export function RuntimeGraphDot({
  tone,
  confirmed,
  description,
}: {
  tone: StatusTone
  /** false：状态未确认，状态点只画边框。 */
  confirmed: boolean
  description: string
}) {
  return (
    <Tooltip>
      <TooltipTrigger
        render={
          <span
            tabIndex={0}
            aria-label={description}
            data-status-tone={tone}
            data-status-confirmed={confirmed}
            className="flex size-5 shrink-0 cursor-help items-center justify-center focus-visible:outline-2 focus-visible:outline-offset-2"
          />
        }
      >
        <span
          aria-hidden="true"
          className={cn(
            "size-1.5 rounded-full border border-current",
            confirmed && "bg-current"
          )}
        />
      </TooltipTrigger>
      <TooltipContent className="text-ui">{description}</TooltipContent>
    </Tooltip>
  )
}

export function RuntimeGraphHost({
  icon: Icon,
  name,
  to,
  selected,
  status,
}: {
  icon?: LucideIcon
  name: string
  to?: string
  selected?: boolean
  status?: ReactNode
}) {
  const { t } = useTranslation()
  return (
    <div
      data-graph-host
      className="flex h-[34px] min-w-0 items-center gap-1 bg-primary px-3 text-table text-primary-foreground"
    >
      {Icon && <Icon aria-hidden="true" className="size-4 shrink-0" />}
      {to && (
        <span className="shrink-0 text-ui opacity-75">
          {t("runtimeGraph.entityLabel", { type: t("runtimeGraph.node") })}
        </span>
      )}
      {to && !selected ? (
        <Link
          className="min-w-0 truncate text-link"
          to={to}
          onMouseEnter={updateOverflowTitle}
          onFocus={updateOverflowTitle}
        >
          {name}
        </Link>
      ) : (
        <span
          className="min-w-0 flex-1 truncate"
          onMouseEnter={updateOverflowTitle}
          onFocus={updateOverflowTitle}
          aria-current={selected ? "page" : undefined}
        >
          {name}
        </span>
      )}
      <span className="ml-auto flex shrink-0 items-center gap-1.5">
        {status}
      </span>
    </div>
  )
}

export function RuntimeGraphNode({
  icon: Icon,
  label,
  name,
  protocol,
  indicator,
  to,
  selected,
  status,
  runtimeHint,
  wrapName = false,
  children,
}: {
  icon?: LucideIcon
  label: string
  name?: string
  protocol?: string
  indicator?: ReactNode
  to?: string
  selected?: boolean
  /** 不画状态点的节点不传。 */
  status?: ResourceStatus
  runtimeHint?: string
  wrapName?: boolean
  children?: ReactNode
}) {
  const { t } = useTranslation()
  const runtimeDot = status && {
    tone: status.tone,
    confirmed: status.confirmed,
    description: [...statusLines(status, t), runtimeHint]
      .filter(Boolean)
      .join(" · "),
  }
  return (
    <div
      className="min-w-0 text-table"
      data-current={selected || undefined}
      data-graph-node
    >
      <div
        className={`flex min-w-0 items-center gap-1 px-2 ${name ? (wrapName ? "min-h-9 py-2" : "h-9") : "min-h-6 pt-2"}`}
        data-graph-row
      >
        {Icon && (
          <Icon aria-hidden="true" className="size-4 shrink-0 color-muted" />
        )}
        <span className="shrink-0 text-ui color-muted">
          {name ? t("runtimeGraph.entityLabel", { type: label }) : label}
        </span>
        {name &&
          (to && !selected ? (
            <Link
              className="min-w-0 truncate text-link"
              to={to}
              onMouseEnter={updateOverflowTitle}
              onFocus={updateOverflowTitle}
            >
              {name}
            </Link>
          ) : (
            <span
              className={cn(
                "min-w-0 flex-1",
                wrapName ? "wrap-anywhere" : "truncate"
              )}
              onMouseEnter={updateOverflowTitle}
              onFocus={updateOverflowTitle}
              aria-current={selected ? "page" : undefined}
            >
              {name}
            </span>
          ))}
        {(indicator || protocol || runtimeDot) && (
          <span className="ml-auto flex shrink-0 items-center gap-1">
            {indicator}
            {protocol && (
              <Badge
                variant="outline"
                className="text-ui"
                aria-label={`${t("common.protocol")}: ${protocol}`}
              >
                {protocol}
              </Badge>
            )}
            {runtimeDot && <RuntimeGraphDot {...runtimeDot} />}
          </span>
        )}
      </div>
      {children && (
        <div className="flex min-w-0 flex-col gap-1 px-2 pt-1 pb-2">
          {children}
        </div>
      )}
    </div>
  )
}

export function RuntimeGraphField({
  label,
  children,
}: {
  label: string
  children: ReactNode
}) {
  return (
    <dl className="grid min-w-0 grid-cols-[6rem_minmax(0,1fr)] items-baseline gap-x-2 gap-y-1 text-table">
      <dt className="text-ui color-muted">{label}</dt>
      <dd className="min-w-0 wrap-anywhere">{children}</dd>
    </dl>
  )
}

export function RuntimeGraphAddress({
  text,
  url,
  label,
}: {
  text: string
  url?: string
  label: string
}) {
  const { t } = useTranslation()
  return (
    <div className="flex min-w-0 items-center gap-2">
      {url ? (
        <a
          className="min-w-0 flex-1 wrap-anywhere text-link"
          href={url}
          target="_blank"
          rel="noreferrer"
        >
          {text}
        </a>
      ) : (
        <span className="min-w-0 flex-1 wrap-anywhere">{text}</span>
      )}
      <CopyButton
        value={text}
        label={t("common.actions.copyLabel", { label })}
      />
    </div>
  )
}

export function RuntimeGraphCoverage({
  shown,
  total,
  label,
  to,
}: {
  shown: number
  total: bigint
  label?: string
  to?: string
}) {
  const { t } = useTranslation()
  return BigInt(shown) < total ? (
    <p className="text-ui color-muted" data-graph-coverage>
      {label && `${label} · `}
      {to ? (
        <Trans
          i18nKey="runtimeGraph.coverageLink"
          values={{ shown, total: total.toString() }}
          components={{ all: <Link className="text-link" to={to} /> }}
        />
      ) : (
        t("runtimeGraph.coverage", { shown, total: total.toString() })
      )}
    </p>
  ) : null
}
