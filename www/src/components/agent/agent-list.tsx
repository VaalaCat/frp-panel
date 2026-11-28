import { DataTableActions } from "@/components/base/data-table-actions"
import { useMemo, useState } from "react"
import type { FormEvent } from "react"
import { Link, useSearchParams } from "react-router"
import { getReturnTarget } from "@/lib/return-path"
import { useTranslation } from "react-i18next"
import { updateOverflowTitle } from "@/lib/utils"
import {
  PlayIcon,
  PlusIcon,
  RefreshCwIcon,
  SquareIcon,
  UploadIcon,
} from "lucide-react"
import { entityIcons } from "@/lib/entity-icons"
import { Button } from "@/components/ui/button"
import { ResourceStatusBadge } from "@/components/base/status-badge"
import {
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from "@/components/ui/tooltip"
import { PageLayout } from "@/components/base/page-layout"
import { EntityDescription } from "@/components/base/entity-description"
import { DataTable, DataTableId } from "@/components/base/data-table"
import type { DataTableColumn } from "@/components/base/data-table"
import { DataTablePagination } from "@/components/base/data-table-pagination"
import { ListEmpty } from "@/components/base/list-empty"
import { ListSearch } from "@/components/base/list-search"
import { ListFilterLayout } from "@/components/base/list-filter-layout"
import { notifyFailure, notifySuccess } from "@/lib/notify"
import {
  DropdownMenuGroup,
  DropdownMenuItem,
  DropdownMenuSeparator,
} from "@/components/ui/dropdown-menu"
import {
  useIsMutating,
  useMutation,
  useQuery,
  useQueryClient,
} from "@tanstack/react-query"
import {
  agentListOptions,
  agentMutationKey,
  agentUpgradeMutationKey,
  agentMutationOptions,
} from "@/lib/query/agent"
import { AgentDesiredState } from "@/lib/pb/types_agent"
import type { AgentInfo } from "@/lib/pb/types_agent"
import { listSortFields, readListQuery, writeListQuery } from "@/lib/list-query"
import { useClampListPage } from "@/hooks/use-clamp-list-page"
import { getAgentMetricsFreshness } from "@/lib/agent-metrics"
import { agentMetricsLoad } from "@/lib/platform-overview"
import { usePageVisible } from "@/lib/query/visibility"
import type { ListQuery } from "@/lib/list-query"
import {
  formatAgentLastSeen,
  getAgentConnectionStatus,
} from "@/lib/agent-connection"
import { desiredStateKey } from "@/lib/resource-status"
import type { Locale } from "@/i18n"
import { AgentCreate } from "./agent-create"
import { AgentUpgradeDialog } from "./agent-upgrade-dialog"
import { AgentJoinDialog } from "./agent-join-dialog"
import { AgentDeleteDialog } from "./agent-delete"
import { AgentStopDialog } from "./agent-stop-dialog"
import { ResourceMetricLabel, ResourceUsageCell } from "./resource-usage"

// AgentList 按服务端排序展示当前页的节点、连接和资源读数。
export function AgentList() {
  const { t, i18n } = useTranslation()
  const language = i18n.resolvedLanguage as Locale
  const [params, setParams] = useSearchParams()
  // 创建、加入弹窗由 URL 打开（概览引导、实体选择器的空状态会链到这里）
  const dialog = params.get("dialog")
  const creationOpen = dialog === "create"
  const joinOpen = dialog === "join"
  const [upgradeOpen, setUpgradeOpen] = useState(false)
  const upgrading = useIsMutating({ mutationKey: agentUpgradeMutationKey }) > 0
  // 详情页返回时不能再次打开弹窗，也不带上进入创建弹窗时的来源页
  const returnParams = new URLSearchParams(params)
  returnParams.delete("dialog")
  returnParams.delete("returnTo")
  const returnTo = "/agents" + (returnParams.size ? "?" + returnParams : "")
  // 从别的页面的节点选择器进入创建时带着来源页，新节点的详情返回那里
  const createReturnTo = getReturnTarget(params.get("returnTo"), returnTo).to
  const query = useMemo(
    () => readListQuery(params, "", listSortFields.agents),
    [params]
  )
  const { page, pageSize, keyword } = query
  // 1. 页面可见时每 30 秒刷新同一页，并随每次请求更新样本年龄。
  const visible = usePageVisible()
  const agents = useQuery({
    ...agentListOptions(query),
    enabled: visible,
    refetchInterval: visible ? 30_000 : false,
  })
  const nowMs = Math.max(agents.dataUpdatedAt, agents.errorUpdatedAt)
  const pending = agents.isPending || agents.isFetching
  // 有关键字时升级弹窗仍列出全部节点，所以只在确实没有节点时禁用
  const noNodes = agents.data?.total === 0n && !keyword
  useClampListPage({
    query,
    total: agents.data?.total,
    settled: agents.isSuccess && !agents.isFetching,
  })
  const displayResult = pending
    ? { state: "loading" as const, rows: agents.data?.agents }
    : agents.isError
      ? {
          state: "error" as const,
          error: agents.error,
          rows: agents.data?.agents,
        }
      : { state: "ready" as const, rows: agents.data!.agents }

  function setDialog(name: "create" | "join", open: boolean) {
    setParams(
      (previous) => {
        const next = new URLSearchParams(previous)
        if (open) next.set("dialog", name)
        else {
          next.delete("dialog")
          next.delete("returnTo")
        }
        return next
      },
      { replace: true }
    )
  }
  function updateQuery(change: Partial<ListQuery>) {
    setParams((previous) => writeListQuery(previous, { ...query, ...change }))
  }
  function search(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    const submittedKeyword = String(
      new FormData(event.currentTarget).get("keyword") ?? ""
    ).trim()
    updateQuery({ page: 1, keyword: submittedKeyword })
    if (page === 1 && submittedKeyword === keyword) void agents.refetch()
  }
  const refresh = () => {
    void agents.refetch()
  }
  // 2. 资源列随节点同行显示，排序入口仍由服务端支持的字段提供。
  const columns: DataTableColumn<AgentInfo>[] = [
    {
      id: "name",
      header: t("agent.columns.name"),
      className: "w-px",
      sortField: "name",
      cell: (agent) => (
        <Link
          className="block max-w-56 truncate text-link"
          onMouseEnter={updateOverflowTitle}
          onFocus={updateOverflowTitle}
          to={
            "/agents/detail?" +
            new URLSearchParams({ id: agent.agentId, returnTo })
          }
        >
          {agent.name || t("common.notProvided")}
        </Link>
      ),
    },
    {
      id: "connection",
      header: t("agent.columns.connection"),
      cell: (agent) => (
        <ResourceStatusBadge status={getAgentConnectionStatus(agent)} />
      ),
    },
    ...(["cpu", "memory", "disk"] as const).map((metric) => ({
      id: metric,
      header: <ResourceMetricLabel metric={metric} />,
      cell: (agent: AgentInfo) => (
        <ResourceUsageCell
          metric={metric}
          value={agentMetricsLoad(agent.latestMetrics?.metrics)}
          freshness={getAgentMetricsFreshness(
            agent,
            agent.latestMetrics,
            nowMs
          )}
        />
      ),
    })),
    {
      id: "version",
      header: t("agent.detail.version"),
      cell: (agent) => agent.connection?.programVersion || "—",
    },
    {
      id: "desiredState",
      header: t("agent.columns.desiredState"),
      cell: (agent) => t(desiredStateKey(agent.desiredState)),
    },
    {
      id: "lastSeen",
      header: t("agent.columns.lastSeen"),
      sortField: "last_seen",
      cell: (agent) => formatAgentLastSeen(agent, language, t),
    },
    {
      id: "id",
      header: "ID",
      className: "w-px",
      cell: (agent) => <DataTableId value={agent.agentId} />,
    },
    {
      id: "actions",
      header: t("agent.actions"),
      className: "w-px text-right",
      cell: (agent) => (
        <AgentActions agent={agent} canMutate={agents.isSuccess && !pending} />
      ),
    },
  ]
  return (
    <PageLayout
      title={t("agent.title")}
      description={<EntityDescription entity="node" />}
      actions={
        <>
          <Tooltip disabled={!noNodes}>
            <TooltipTrigger
              render={
                <Button
                  variant="outline"
                  disabled={upgrading || noNodes}
                  focusableWhenDisabled
                  className="aria-disabled:opacity-50"
                  aria-description={
                    noNodes ? t("agent.empty.title") : undefined
                  }
                  onClick={() => setUpgradeOpen(true)}
                />
              }
            >
              <UploadIcon data-icon="inline-start" />
              {t("agentUpgrade.bulkAction")}
            </TooltipTrigger>
            <TooltipContent className="text-ui">
              {t("agent.empty.title")}
            </TooltipContent>
          </Tooltip>
          <Button variant="outline" onClick={() => setDialog("join", true)}>
            <PlusIcon data-icon="inline-start" />
            {t("agentAccess.join")}
          </Button>
          <AgentCreate
            returnTo={createReturnTo}
            open={creationOpen}
            onOpenChange={(open) => setDialog("create", open)}
          />
        </>
      }
      toolbar={
        <ListFilterLayout
          actions={
            <Button
              variant="outline"
              disabled={pending}
              focusableWhenDisabled
              onClick={refresh}
            >
              <RefreshCwIcon data-icon="inline-start" />
              {t("common.actions.refresh")}
            </Button>
          }
        >
          <form onSubmit={search}>
            <ListSearch
              keyword={keyword}
              placeholder={t("agent.searchPlaceholder")}
              aria-label={t("agent.searchPlaceholder")}
              onClear={() => updateQuery({ page: 1, keyword: "" })}
            />
          </form>
        </ListFilterLayout>
      }
      footer={
        agents.data && (
          <DataTablePagination
            total={agents.data.total}
            page={page}
            pageSize={pageSize}
            disabled={pending}
            onPageChange={(nextPage) => updateQuery({ page: nextPage })}
            onPageSizeChange={(size) =>
              updateQuery({ page: 1, pageSize: size })
            }
          />
        )
      }
    >
      <AgentJoinDialog
        open={joinOpen}
        onOpenChange={(open) => setDialog("join", open)}
      />
      <AgentUpgradeDialog
        agents={[]}
        allowSelection
        open={upgradeOpen}
        onOpenChange={setUpgradeOpen}
      />
      <DataTable
        columns={columns}
        caption={t("agent.title")}
        result={displayResult}
        sort={query.sort}
        sortFields={listSortFields.agents}
        onSortChange={(sort) => updateQuery({ page: 1, sort })}
        getRowId={(agent) => agent.agentId}
        onRetry={refresh}
        empty={
          <ListEmpty
            filtered={!!keyword}
            title={t("agent.empty.title")}
            description={t("agent.empty.description")}
            noMatchTitle={t("agent.noMatches.title")}
            onClearFilters={() => updateQuery({ page: 1, keyword: "" })}
          />
        }
      />
    </PageLayout>
  )
}

function AgentActions({
  agent,
  canMutate,
}: {
  agent: AgentInfo
  canMutate: boolean
}) {
  const { t } = useTranslation()
  const client = useQueryClient()
  const mutation = useMutation(agentMutationOptions(client, agent.agentId))
  const [upgradeOpen, setUpgradeOpen] = useState(false)
  const upgrading = useIsMutating({ mutationKey: agentUpgradeMutationKey }) > 0
  const pending =
    useIsMutating({ mutationKey: agentMutationKey(agent.agentId) }) > 0 ||
    upgrading
  const [confirmation, setConfirmation] = useState<{ version: bigint }>()
  const [deleting, setDeleting] = useState(false)
  const [error, setError] = useState<unknown>()
  const toggle =
    agent.desiredState === AgentDesiredState.STOPPED ? "start" : "stop"
  function blocked() {
    return (
      !canMutate ||
      client.isMutating({ mutationKey: agentUpgradeMutationKey }) ||
      client.isMutating({ mutationKey: agentMutationKey(agent.agentId) })
    )
  }
  // 启用直接生效，失败用 toast；停止先确认，失败留在弹窗里
  async function change(action: "start" | "stop", version: bigint) {
    if (blocked()) return
    setError(undefined)
    try {
      await mutation.mutateAsync({ action, expectedVersion: version })
      setConfirmation(undefined)
      notifySuccess(
        t(action === "start" ? "edit.enabled" : "edit.disabled", {
          name: agent.name,
        })
      )
    } catch (failure) {
      if (action === "start") notifyFailure(failure, t)
      else setError(failure)
    }
  }
  // 失败由 DeleteImpactDialog 显示在弹窗内
  async function remove() {
    if (blocked()) return
    await mutation.mutateAsync({
      action: "delete",
      expectedVersion: agent.version,
    })
    setDeleting(false)
    notifySuccess(t("edit.deleted", { name: agent.name }))
  }
  return (
    <>
      <DataTableActions label={t("agent.actionMenu", { name: agent.name })}>
        <DropdownMenuGroup>
          <DropdownMenuItem
            disabled={pending || !canMutate}
            onClick={() => {
              if (toggle === "start") void change("start", agent.version)
              else {
                setError(undefined)
                setConfirmation({ version: agent.version })
              }
            }}
          >
            {toggle === "start" ? <PlayIcon /> : <SquareIcon />}
            {t(
              toggle === "start"
                ? "agent.settings.start"
                : "agent.settings.stop"
            )}
          </DropdownMenuItem>
          <DropdownMenuItem
            disabled={
              pending ||
              !canMutate ||
              !agent.connection?.online ||
              !agent.connection.sessionId
            }
            onClick={() => setUpgradeOpen(true)}
          >
            <UploadIcon />
            {t("agentUpgrade.action")}
          </DropdownMenuItem>
        </DropdownMenuGroup>
        <DropdownMenuSeparator />
        <DropdownMenuGroup>
          {(["logs", "terminal"] as const).map((kind) => (
            <DropdownMenuItem
              key={kind}
              render={
                <Link
                  to={`/debug?agentId=${encodeURIComponent(agent.agentId)}&type=${kind}`}
                />
              }
            >
              {kind === "logs" ? <entityIcons.logs /> : <entityIcons.terminal />}
              {t(kind === "logs" ? "debug.logs.title" : "debug.terminal.title")}
            </DropdownMenuItem>
          ))}
        </DropdownMenuGroup>
        <DropdownMenuSeparator />
        <DropdownMenuGroup>
          <DropdownMenuItem
            variant="destructive"
            disabled={pending || !canMutate}
            onClick={() => setDeleting(true)}
          >
            {t("common.actions.delete")}
          </DropdownMenuItem>
        </DropdownMenuGroup>
      </DataTableActions>
      <AgentUpgradeDialog
        agents={[agent]}
        open={upgradeOpen}
        onOpenChange={setUpgradeOpen}
      />
      <AgentStopDialog
        agent={agent}
        open={!!confirmation}
        error={error}
        pending={pending}
        blocked={!canMutate}
        onOpenChange={(open) => {
          if (!open) setConfirmation(undefined)
        }}
        onConfirm={() => {
          if (confirmation) void change("stop", confirmation.version)
        }}
      />
      <AgentDeleteDialog
        agent={agent}
        open={deleting}
        pending={pending}
        disabled={!canMutate}
        onDelete={remove}
        onOpenChange={setDeleting}
      />
    </>
  )
}
