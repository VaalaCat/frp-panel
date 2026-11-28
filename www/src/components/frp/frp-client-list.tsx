import { useEffect, useMemo } from "react"
import type { FormEvent } from "react"
import { Link, useSearchParams, useLocation } from "react-router"
import { useTranslation } from "react-i18next"
import { updateOverflowTitle } from "@/lib/utils"
import { EntityDescription } from "@/components/base/entity-description"
import { RefreshCwIcon } from "lucide-react"
import { useQuery, useQueryClient } from "@tanstack/react-query"
import { frpClientListOptions } from "@/lib/query/frp-client"
import { useFRPRuntime } from "@/lib/query/frp-runtime"
import { agentNameOptions } from "@/lib/query/agent"
import { frpServerDetailOptions } from "@/lib/query/frp-server"
import { usePageVisible } from "@/lib/query/visibility"
import type { AgentInfo } from "@/lib/pb/types_agent"
import type { FRPClientInfo } from "@/lib/pb/types_frp"
import { FRPConfigMode } from "@/lib/pb/types_frp"
import { readListQuery, writeListQuery, listSortFields } from "@/lib/list-query"
import { useClampListPage } from "@/hooks/use-clamp-list-page"
import { DataTable, DataTableId } from "@/components/base/data-table"
import type { DataTableColumn } from "@/components/base/data-table"
import { DataTablePagination } from "@/components/base/data-table-pagination"
import { ListEmpty } from "@/components/base/list-empty"
import { ListSearch } from "@/components/base/list-search"
import { ListFilterLayout } from "@/components/base/list-filter-layout"
import { AgentCombobox } from "@/components/agent/agent-combobox"
import { FRPTunnel } from "./frp-tunnel"
import { FRPRuntime } from "./frp-runtime"
import { FRPClientActions } from "./frp-client-actions"
import { readServiceConnection } from "@/lib/service-config"
import {
  Tooltip,
  TooltipTrigger,
  TooltipContent,
} from "@/components/ui/tooltip"
import { Button } from "@/components/ui/button"

export function FRPClientList({
  agent,
  active = true,
  queryPrefix = "",
}: {
  agent?: AgentInfo
  active?: boolean
  queryPrefix?: string
} = {}) {
  const { t } = useTranslation()
  const location = useLocation()
  const returnTo = location.pathname + location.search
  const [params, setParams] = useSearchParams()
  const query = useMemo(
    () => readListQuery(params, queryPrefix, listSortFields.connectors),
    [params, queryPrefix]
  )
  const { page, pageSize, keyword } = query
  const agentIds = agent
    ? [agent.agentId]
    : params.getAll(queryPrefix + "agentId")
  const queryClient = useQueryClient()
  const visible = usePageVisible()
  const options = frpClientListOptions(query, agentIds)
  const clients = useQuery({ ...options, enabled: active && visible })
  const pending = clients.isPending || clients.isFetching
  const rows = clients.data?.clients ?? []
  const refresh = () => {
    void queryClient.invalidateQueries({ queryKey: ["frp"] })
  }
  useEffect(() => {
    if (!active || !visible)
      void queryClient.cancelQueries({ queryKey: options.queryKey })
  }, [active, visible, queryClient, options.queryKey])
  useClampListPage({
    query,
    prefix: queryPrefix,
    total: clients.data?.total,
    settled: active && clients.isSuccess && !clients.isFetching,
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
  const columns: DataTableColumn<FRPClientInfo>[] = [
    {
      id: "name",
      header: t("agent.columns.name"),
      className: "w-px",
      sortField: "name",
      cell: (client) => (
        <Link
          className="block max-w-56 truncate text-link"
          onMouseEnter={updateOverflowTitle}
          onFocus={updateOverflowTitle}
          to={`/frp/clients/detail?id=${encodeURIComponent(client.frpClientId)}&returnTo=${encodeURIComponent(returnTo)}`}
        >
          {client.name}
        </Link>
      ),
    },
    ...(!agent
      ? [
          {
            id: "node",
            header: t("ingress.node"),
            sortField: "node",
            cell: (client: FRPClientInfo) => (
              <FRPClientNode
                client={client}
                returnTo={returnTo}
                active={active && visible}
              />
            ),
          },
        ]
      : []),
    {
      id: "gateway",
      header: t("service.ingress"),
      sortField: "gateway",
      cell: (client) => (
        <FRPClientGateway
          serverId={client.frpServerId ?? ""}
          raw={client.configMode === FRPConfigMode.FRP_CONFIG_MODE_RAW}
          returnTo={returnTo}
          active={active && visible}
        />
      ),
    },
    {
      id: "tunnel",
      header: t("address.tunnelProtocol"),
      cell: (client) => (
        <FRPTunnel url={readServiceConnection(client.commonConfigJson)} />
      ),
    },
    {
      id: "services",
      header: t("connector.serviceCount"),
      cell: (client) =>
        client.configMode === FRPConfigMode.FRP_CONFIG_MODE_RAW ? (
          <Tooltip>
            <TooltipTrigger
              render={<span tabIndex={0} className="color-muted" />}
            >
              —
            </TooltipTrigger>
            <TooltipContent className="text-ui">
              {t("connector.rawServicesHint")}
            </TooltipContent>
          </Tooltip>
        ) : (
          <Link
            className="text-link"
            to={`/services?clientId=${encodeURIComponent(client.frpClientId)}&returnTo=${encodeURIComponent(returnTo)}`}
          >
            {String(clients.data?.serviceCounts[client.frpClientId] ?? 0n)}
          </Link>
        ),
    },
    {
      id: "runtime",
      header: t("agent.instances.runtime"),
      cell: (client) => (
        <FRPClientRuntime
          client={client}
          active={active && visible && !pending}
        />
      ),
    },
    {
      id: "id",
      header: "ID",
      className: "w-px",
      cell: (client) => <DataTableId value={client.frpClientId} />,
    },
    {
      id: "actions",
      header: t("service.actions"),
      cell: (client) => (
        <FRPClientActions
          client={client}
          compact
          disabled={!active || !visible || pending || !!clients.error}
        />
      ),
    },
  ]
  return (
    <section
      className="flex min-w-0 flex-col gap-4"
      aria-label={t("connector.title")}
    >
      {agent && <EntityDescription entity="connector" />}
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
            aria-label={t("connector.search")}
            placeholder={t("connector.search")}
          />
        </form>
        {!agent && (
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
                ids.forEach((id) => next.append(queryPrefix + "agentId", id))
                return next
              })
            }
          />
        )}
      </ListFilterLayout>
      <DataTable
        caption={t("connector.title")}
        columns={columns}
        result={
          pending
            ? { state: "loading", rows: clients.data?.clients }
            : clients.isError
              ? {
                  state: "error",
                  error: clients.error,
                  rows: clients.data?.clients,
                }
              : { state: "ready", rows }
        }
        getRowId={(client) => client.frpClientId}
        sort={query.sort}
        sortFields={listSortFields.connectors}
        onSortChange={(sort) =>
          setParams((previous) =>
            writeListQuery(previous, { ...query, page: 1, sort }, queryPrefix)
          )
        }
        onRetry={refresh}
        empty={
          <ListEmpty
            filtered={!!keyword || (!agent && agentIds.length > 0)}
            title={t("connector.empty")}
            description={t("connector.emptyHint")}
            noMatchTitle={t("connector.noMatches")}
            onClearFilters={() =>
              setParams((previous) => {
                const next = writeListQuery(
                  previous,
                  { ...query, page: 1, keyword: "" },
                  queryPrefix
                )
                if (!agent) next.delete(queryPrefix + "agentId")
                return next
              })
            }
          />
        }
      />
      {clients.data && (
        <DataTablePagination
          total={clients.data.total}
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

function FRPClientNode({
  client,
  returnTo,
  active,
}: {
  client: FRPClientInfo
  returnTo: string
  active: boolean
}) {
  const { t } = useTranslation()
  const node = useQuery({
    ...agentNameOptions(client.agentId ?? ""),
    enabled: active && !!client.agentId,
  })
  return client.agentId ? (
    <Link
      className="text-link"
      to={`/agents/detail?id=${encodeURIComponent(client.agentId)}&returnTo=${encodeURIComponent(returnTo)}`}
    >
      {node.data?.name ?? client.agentId}
    </Link>
  ) : (
    <span>{t("connector.external")}</span>
  )
}

function FRPClientGateway({
  serverId,
  raw,
  returnTo,
  active,
}: {
  serverId: string
  raw: boolean
  returnTo: string
  active: boolean
}) {
  const { t } = useTranslation()
  const gateway = useQuery({
    ...frpServerDetailOptions(serverId),
    enabled: active && !!serverId,
  })
  return serverId ? (
    <Link
      className="text-link"
      to={`/frp/servers/detail?id=${encodeURIComponent(serverId)}&returnTo=${encodeURIComponent(returnTo)}`}
    >
      {gateway.data?.server?.name ?? serverId}
    </Link>
  ) : (
    <span>{t(raw ? "connector.rawTarget" : "common.notProvided")}</span>
  )
}

function FRPClientRuntime({
  client,
  active,
}: {
  client: FRPClientInfo
  active: boolean
}) {
  const { t } = useTranslation()
  const runtime = useFRPRuntime(client, active)
  if (!client.agentId) return <span>{t("connector.external")}</span>
  return <FRPRuntime runtime={runtime} />
}
