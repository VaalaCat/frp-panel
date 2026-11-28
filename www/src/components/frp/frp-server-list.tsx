import { DataTableActions } from "@/components/base/data-table-actions"
import { useEffect, useId, useMemo, useState } from "react"
import type { FormEvent } from "react"
import { Link, useSearchParams } from "react-router"
import { useTranslation } from "react-i18next"
import { updateOverflowTitle } from "@/lib/utils"
import { EntityDescription } from "@/components/base/entity-description"
import {
  useQuery,
  useQueryClient,
  useMutation,
  useIsMutating,
} from "@tanstack/react-query"
import { RefreshCwIcon } from "lucide-react"
import {
  frpServerListOptions,
  frpServerMutationOptions,
  frpServerMutationKey,
} from "@/lib/query/frp-server"
import { useFRPRuntime } from "@/lib/query/frp-runtime"
import { usePageVisible } from "@/lib/query/visibility"
import { readListQuery, writeListQuery, listSortFields } from "@/lib/list-query"
import { useClampListPage } from "@/hooks/use-clamp-list-page"
import type { AgentInfo } from "@/lib/pb/types_agent"
import type { FRPServerInfo } from "@/lib/pb/types_frp"
import { FRPDesiredState } from "@/lib/pb/types_frp"
import { DataTable, DataTableId } from "@/components/base/data-table"
import type { DataTableColumn } from "@/components/base/data-table"
import { DataTablePagination } from "@/components/base/data-table-pagination"
import { ListEmpty } from "@/components/base/list-empty"
import { ListSearch } from "@/components/base/list-search"
import { ListFilterLayout } from "@/components/base/list-filter-layout"
import { Field, FieldLabel } from "@/components/ui/field"
import { notifyFailure, notifySuccess } from "@/lib/notify"
import { AgentCombobox } from "@/components/agent/agent-combobox"
import { agentNameOptions } from "@/lib/query/agent"
import {
  UpdateFRPServerRequest,
  DeleteFRPServerRequest,
} from "@/lib/pb/api_frp"
import { FRPTunnel } from "./frp-tunnel"
import { FRPServerDeleteDialog } from "./frp-server-delete"
import { FRPServerStopDialog } from "./frp-server-stop-dialog"
import {
  DropdownMenuGroup,
  DropdownMenuItem,
  DropdownMenuSeparator,
} from "@/components/ui/dropdown-menu"
import {
  Select,
  SelectTrigger,
  SelectValue,
  SelectContent,
  SelectGroup,
  SelectItem,
} from "@/components/ui/select"
import { Button } from "@/components/ui/button"
import { FRPRuntime } from "./frp-runtime"

export function FRPServerRuntime({
  server,
  active,
}: {
  server: FRPServerInfo
  active: boolean
}) {
  const { t } = useTranslation()
  const runtime = useFRPRuntime(server, active)
  if (!server.agentId) return <span>{t("ingress.externalManaged")}</span>
  return <FRPRuntime runtime={runtime} />
}
export function FRPServerList({
  agent,
  active,
  returnTo,
  hideNodeColumn = false,
  queryPrefix = "",
}: {
  hideNodeColumn?: boolean
  queryPrefix?: string
  agent?: AgentInfo
  active: boolean
  returnTo: string
}) {
  const { t } = useTranslation()
  const filterId = useId()
  const [params, setParams] = useSearchParams()
  const query = useMemo(
    () => readListQuery(params, queryPrefix, listSortFields.gateways),
    [params, queryPrefix]
  )
  const { page, pageSize, keyword } = query
  const mode = params.get(queryPrefix + "mode") ?? ""
  const agentIds = agent
    ? [agent.agentId]
    : params.getAll(queryPrefix + "agentId")
  const external =
    mode === "external" ? true : mode === "node" ? false : undefined
  const client = useQueryClient()
  const visible = usePageVisible()
  const options = frpServerListOptions(query, agentIds, external)
  const servers = useQuery({ ...options, enabled: active && visible })
  const [refreshEpoch, setRefreshEpoch] = useState(0)
  const pending = servers.isPending || servers.isFetching
  const rows = servers.data?.servers ?? []
  const refresh = () => {
    setRefreshEpoch((epoch) => epoch + 1)
    void client.invalidateQueries({ queryKey: ["frpServers"] })
  }
  useEffect(() => {
    if (!active || !visible)
      void client.cancelQueries({ queryKey: options.queryKey, exact: true })
  }, [active, visible, client, options.queryKey])
  useClampListPage({
    query,
    prefix: queryPrefix,
    total: servers.data?.total,
    settled: active && servers.isSuccess && !servers.isFetching,
  })
  function search(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    const next = String(
      new FormData(event.currentTarget).get("keyword") ?? ""
    ).trim()
    setParams((previous) =>
      writeListQuery(
        previous,
        { ...query, page: 1, keyword: next },
        queryPrefix
      )
    )
    if (page === 1 && next === keyword) refresh()
  }
  const columns: DataTableColumn<FRPServerInfo>[] = [
    {
      id: "name",
      header: t("agent.columns.name"),
      className: "w-px",
      sortField: "name",
      cell: (server) => (
        <Link
          className="block max-w-56 truncate text-link"
          onMouseEnter={updateOverflowTitle}
          onFocus={updateOverflowTitle}
          to={`/frp/servers/detail?id=${encodeURIComponent(server.frpServerId)}&returnTo=${encodeURIComponent(returnTo)}`}
        >
          {server.name}
        </Link>
      ),
    },
    ...(!hideNodeColumn
      ? [
          {
            id: "node",
            header: t("service.node"),
            sortField: "node",
            cell: (server: FRPServerInfo) => <FRPServerNode server={server} />,
          },
        ]
      : []),
    {
      id: "tunnel",
      header: t("address.tunnelProtocol"),
      cell: (server) => <FRPTunnel url={server.connectUrls[0] ?? ""} />,
    },
    {
      id: "services",
      header: t("service.title"),
      cell: (server) => (
        <Link
          className="text-link"
          to={`/services?serverId=${encodeURIComponent(server.frpServerId)}&returnTo=${encodeURIComponent(returnTo)}`}
        >
          {String(servers.data?.serviceCounts[server.frpServerId] ?? 0n)}
        </Link>
      ),
    },
    {
      id: "runtime",
      header: t("service.status"),
      cell: (server) => (
        <FRPServerRuntime
          server={server}
          active={active && visible && !pending}
        />
      ),
    },
    {
      id: "id",
      header: "ID",
      className: "w-px",
      cell: (server) => <DataTableId value={server.frpServerId} />,
    },
    {
      id: "actions",
      header: t("service.actions"),
      cell: (server) => (
        <FRPServerActions server={server} refreshEpoch={refreshEpoch} />
      ),
    },
  ]
  return (
    <section
      className="flex min-w-0 flex-col gap-4"
      aria-label={t("ingress.title")}
    >
      {agent && <EntityDescription entity="gateway" />}
      <ListFilterLayout
        actions={
          <Button
            variant="outline"
            disabled={pending}
            focusableWhenDisabled
            onClick={refresh}
          >
            <RefreshCwIcon data-icon="inline-start" />
            {t(agent ? "common.actions.refreshList" : "common.actions.refresh")}
          </Button>
        }
      >
        <form onSubmit={search}>
          <ListSearch
            keyword={keyword}
            aria-label={t("ingress.search")}
            placeholder={t("ingress.search")}
          />
        </form>
        {!agent && (
          <>
            <AgentCombobox
              multiple
              value={agentIds}
              onChange={(ids) =>
                setParams((previous) => {
                  const next = writeListQuery(
                    previous,
                    { ...query, page: 1 },
                    queryPrefix
                  )
                  next.delete(queryPrefix + "agentId")
                  for (const id of ids) next.append(queryPrefix + "agentId", id)
                  return next
                })
              }
            />
            <Field>
              <FieldLabel className="text-ui" htmlFor={`${filterId}-mode`}>
                {t("ingress.executionMode")}
              </FieldLabel>
              <Select
                value={mode || "all"}
                items={{
                  all: t("ingress.allModes"),
                  node: t("ingress.nodeMode"),
                  external: t("ingress.external"),
                }}
                onValueChange={(value) => {
                  if (value)
                    setParams((previous) => {
                      const next = writeListQuery(
                        previous,
                        { ...query, page: 1 },
                        queryPrefix
                      )
                      if (value === "all") next.delete(queryPrefix + "mode")
                      else next.set(queryPrefix + "mode", value)
                      return next
                    })
                }}
              >
                <SelectTrigger
                  id={`${filterId}-mode`}
                  aria-label={t("ingress.executionMode")}
                >
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectGroup>
                    {["all", "node", "external"].map((value) => (
                      <SelectItem key={value} value={value}>
                        {t(
                          value === "all"
                            ? "ingress.allModes"
                            : value === "node"
                              ? "ingress.nodeMode"
                              : "ingress.external"
                        )}
                      </SelectItem>
                    ))}
                  </SelectGroup>
                </SelectContent>
              </Select>
            </Field>
          </>
        )}
      </ListFilterLayout>
      <DataTable
        caption={t("ingress.title")}
        columns={columns}
        result={
          pending
            ? { state: "loading", rows: servers.data?.servers }
            : servers.isError
              ? {
                  state: "error",
                  error: servers.error,
                  rows: servers.data?.servers,
                }
              : { state: "ready", rows }
        }
        getRowId={(server) => server.frpServerId}
        sort={query.sort}
        sortFields={listSortFields.gateways}
        onSortChange={(sort) =>
          setParams((previous) =>
            writeListQuery(previous, { ...query, page: 1, sort }, queryPrefix)
          )
        }
        onRetry={refresh}
        empty={
          <ListEmpty
            filtered={!!keyword || !!mode || (!agent && agentIds.length > 0)}
            title={t("ingress.empty")}
            description={
              <div className="flex flex-col items-center gap-3">
                <span>{t("ingress.emptyHint")}</span>
                {!agent && (
                  <Link className="text-link" to="/agents?dialog=create">
                    {t("agent.create.action")}
                  </Link>
                )}
              </div>
            }
            noMatchTitle={t("ingress.noMatches")}
            onClearFilters={() =>
              setParams((previous) => {
                const next = writeListQuery(
                  previous,
                  { ...query, page: 1, keyword: "" },
                  queryPrefix
                )
                next.delete(queryPrefix + "mode")
                if (!agent) next.delete(queryPrefix + "agentId")
                return next
              })
            }
          />
        }
      />
      {servers.data && (
        <DataTablePagination
          total={servers.data.total}
          page={page}
          pageSize={pageSize}
          disabled={pending}
          onPageChange={(next) =>
            setParams((previous) =>
              writeListQuery(previous, { ...query, page: next }, queryPrefix)
            )
          }
          onPageSizeChange={(next) =>
            setParams((previous) =>
              writeListQuery(
                previous,
                { ...query, page: 1, pageSize: next },
                queryPrefix
              )
            )
          }
        />
      )}
    </section>
  )
}

function FRPServerNode({ server }: { server: FRPServerInfo }) {
  const { t } = useTranslation()
  const node = useQuery({
    ...agentNameOptions(server.agentId ?? ""),
    enabled: !!server.agentId,
  })
  return server.agentId ? (
    <Link
      className="text-link"
      to={`/agents/detail?id=${encodeURIComponent(server.agentId)}`}
    >
      {node.data?.name ?? server.agentId}
    </Link>
  ) : (
    <span>{t("ingress.external")}</span>
  )
}
function FRPServerActions({
  server,
  refreshEpoch,
}: {
  server: FRPServerInfo
  refreshEpoch: number
}) {
  const { t } = useTranslation(),
    client = useQueryClient()
  const mutation = useMutation(
    frpServerMutationOptions(client, server.frpServerId)
  )
  const pending =
    useIsMutating({ mutationKey: frpServerMutationKey(server.frpServerId) }) > 0
  const [confirmation, setConfirmation] = useState<{
    action: "stop" | "delete"
    version: bigint
  }>()
  const [error, setError] = useState<unknown>()
  const [readEpoch, setReadEpoch] = useState(refreshEpoch)
  if (readEpoch !== refreshEpoch) {
    setReadEpoch(refreshEpoch)
    setError(undefined)
  }
  async function act(action: "stop" | "start", version = server.version) {
    if (
      client.isMutating({
        mutationKey: frpServerMutationKey(server.frpServerId),
      })
    )
      return
    setError(undefined)
    try {
      await mutation.mutateAsync({
        action: "update",
        request: UpdateFRPServerRequest.create({
          frpServerId: server.frpServerId,
          expectedVersion: version,
          desiredState:
            action === "start"
              ? FRPDesiredState.FRP_DESIRED_STATE_RUNNING
              : FRPDesiredState.FRP_DESIRED_STATE_STOPPED,
        }),
      })
      setConfirmation(undefined)
      notifySuccess(
        t(action === "start" ? "edit.enabled" : "edit.disabled", {
          name: server.name,
        })
      )
    } catch (failure) {
      // 启用没有确认弹窗，失败只能用 toast；停用的失败留在弹窗里
      if (action === "start") notifyFailure(failure, t)
      else setError(failure)
    }
  }
  // 失败由 DeleteImpactDialog 显示在弹窗内
  async function remove(version = server.version) {
    if (
      client.isMutating({
        mutationKey: frpServerMutationKey(server.frpServerId),
      })
    )
      return
    await mutation.mutateAsync({
      action: "delete",
      request: DeleteFRPServerRequest.create({
        frpServerId: server.frpServerId,
        expectedVersion: version,
      }),
    })
    setConfirmation(undefined)
    notifySuccess(t("edit.deleted", { name: server.name }))
  }
  function open(action: "stop" | "delete") {
    setError(undefined)
    setConfirmation({ action, version: server.version })
  }
  return (
    <>
      <DataTableActions label={t("service.actions")}>
        {server.agentId && (
          <>
            <DropdownMenuGroup>
              <DropdownMenuItem
                disabled={pending}
                onClick={() => {
                  if (
                    server.desiredState ===
                    FRPDesiredState.FRP_DESIRED_STATE_STOPPED
                  )
                    void act("start")
                  else open("stop")
                }}
              >
                {t(
                  server.desiredState ===
                    FRPDesiredState.FRP_DESIRED_STATE_STOPPED
                    ? "service.enable"
                    : "service.disable"
                )}
              </DropdownMenuItem>
            </DropdownMenuGroup>
            <DropdownMenuSeparator />
          </>
        )}
        <DropdownMenuGroup>
          <DropdownMenuItem
            variant="destructive"
            disabled={pending}
            onClick={() => open("delete")}
          >
            {t("common.actions.delete")}
          </DropdownMenuItem>
        </DropdownMenuGroup>
      </DataTableActions>
      <FRPServerStopDialog
        server={server}
        open={confirmation?.action === "stop"}
        error={error}
        pending={pending}
        onOpenChange={(value) => {
          if (!value) setConfirmation(undefined)
        }}
        onConfirm={() => {
          if (confirmation) void act("stop", confirmation.version)
        }}
      />
      <FRPServerDeleteDialog
        server={server}
        open={confirmation?.action === "delete"}
        pending={pending}
        onDelete={() => remove(confirmation?.version)}
        onOpenChange={(value) => {
          if (!value) setConfirmation(undefined)
        }}
      />
    </>
  )
}
