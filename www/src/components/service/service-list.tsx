import { DataTableActions } from "@/components/base/data-table-actions"
import { useId, useState } from "react"
import type { FormEvent } from "react"
import { Link, useSearchParams, useLocation } from "react-router"
import { useTranslation } from "react-i18next"
import { updateOverflowTitle } from "@/lib/utils"
import {
  useQuery,
  useMutation,
  useQueryClient,
  useIsMutating,
} from "@tanstack/react-query"
import { ArrowRightIcon, PlusIcon, RefreshCwIcon, XIcon } from "lucide-react"
import {
  serviceListOptions,
  serviceParentOptions,
  serviceMutationOptions,
  serviceMutationKey,
} from "@/lib/query/service"
import { agentDetailOptions } from "@/lib/query/agent"
import { frpClientReportOptions } from "@/lib/query/frp"
import { frpClientDetailOptions } from "@/lib/query/frp-client"
import { serviceIngressOptions } from "@/lib/query/service"
import { usePageVisible } from "@/lib/query/visibility"
import {
  readServiceListQuery,
  writeServiceListQuery,
} from "@/lib/service-query"
import { listSortFields } from "@/lib/list-query"
import { useClampListPage } from "@/hooks/use-clamp-list-page"
import { getReturnTarget, parseLocalPath } from "@/lib/return-path"
import { $session, isSessionCurrent } from "@/lib/api/session"
import {
  getServiceAccessPoints,
  getServiceRuntimeDisplay,
  getServiceRuntimeStatus,
} from "@/lib/service-runtime"
import { decodeConfigText } from "@/lib/api/frp/config"
import {
  ListFRPClientProxiesRequest,
  UpdateFRPClientProxyRequest,
  DeleteFRPClientProxyRequest,
} from "@/lib/pb/api_frp"
import type { FRPClientProxyInfo } from "@/lib/pb/types_frp"
import { PageLayout } from "@/components/base/page-layout"
import { EntityDescription } from "@/components/base/entity-description"
import { DataTable, DataTableId } from "@/components/base/data-table"
import type { DataTableColumn } from "@/components/base/data-table"
import { DataTablePagination } from "@/components/base/data-table-pagination"
import { ListEmpty } from "@/components/base/list-empty"
import { ListSearch } from "@/components/base/list-search"
import { ListFilterLayout } from "@/components/base/list-filter-layout"
import { AddressLinks } from "@/components/base/address-links"
import { FRPTunnel } from "@/components/frp/frp-tunnel"
import {
  readServiceAddressDraft,
  readServiceURLs,
  readServiceEntry,
} from "@/lib/service-url"
import {
  isPrivateServiceProtocol,
  readServiceConnection,
  serviceAccessMode,
  serviceProtocols,
  workerServiceProtocols,
} from "@/lib/service-config"
import type { ServiceProtocol } from "@/lib/service-config"
import { formatAddress } from "@/lib/address"
import {
  Tooltip,
  TooltipTrigger,
  TooltipContent,
} from "@/components/ui/tooltip"
import { RequestError } from "@/components/base/request-error"
import { ResourceStatusBadge } from "@/components/base/status-badge"
import { notifyFailure, notifySuccess } from "@/lib/notify"
import { AgentCombobox } from "@/components/agent/agent-combobox"
import { FRPServerCombobox } from "@/components/frp/frp-server-combobox"
import { Field, FieldLabel } from "@/components/ui/field"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import {
  Select,
  SelectTrigger,
  SelectValue,
  SelectContent,
  SelectGroup,
  SelectItem,
} from "@/components/ui/select"
import {
  DropdownMenuGroup,
  DropdownMenuItem,
  DropdownMenuSeparator,
} from "@/components/ui/dropdown-menu"
import { isConnectorReclaimed, notifyServiceDeleted } from "./service-delete"
import { ServiceDeleteDialog } from "./service-delete-dialog"
import { ServiceStopDialog } from "./service-stop-dialog"
import { WorkerTarget } from "@/components/worker/worker-target"
export function ServiceList({
  agentId: fixedAgentId,
  serverId: fixedServerId,
  clientId: fixedClientId,
  workerId: fixedWorkerId,
  showConnector = false,
  active = true,
  embedded = false,
  queryPrefix = "",
  onConnectorReclaimed,
}: {
  agentId?: string
  serverId?: string
  clientId?: string
  // 固定了 Worker，只列出发布到这个 Worker 的服务，省略目标列
  workerId?: string
  showConnector?: boolean
  active?: boolean
  embedded?: boolean
  queryPrefix?: string
  // 行菜单删除服务并回收了所属连接器时，在删除提示之后调用
  onConnectorReclaimed?(): void
} = {}) {
  const { t } = useTranslation()
  const filterId = useId()
  const [params, setParams] = useSearchParams()
  const location = useLocation()
  const filters = readServiceListQuery(params, queryPrefix)
  const { page, pageSize, keyword, clientId, sort } = filters
  // Worker 的服务只有 TCP / HTTP，URL 里其他协议不显示在筛选里，也不参与查询
  const protocols: readonly ServiceProtocol[] = fixedWorkerId
    ? workerServiceProtocols
    : serviceProtocols
  const protocol = protocols.some((type) => type === filters.protocol)
    ? filters.protocol
    : ""
  // 固定了连接器就固定了它所属的节点和网关，不再按节点、网关筛选
  const agentIds = fixedClientId ? [] : filters.agentIds
  const serverIds = fixedClientId ? [] : filters.serverIds
  const agentId = fixedAgentId || (agentIds.length === 1 ? agentIds[0] : "")
  const serverId = fixedServerId || (serverIds.length === 1 ? serverIds[0] : "")
  const visible = usePageVisible()
  const queryClient = useQueryClient()
  const services = useQuery({
    ...serviceListOptions(
      ListFRPClientProxiesRequest.create({
        page,
        pageSize,
        keyword,
        proxyType: protocol,
        agentIds: fixedAgentId ? [fixedAgentId] : agentIds,
        frpServerIds: fixedServerId ? [fixedServerId] : serverIds,
        frpClientId: fixedClientId || clientId,
        workerId: fixedWorkerId,
        serviceOnly: true,
        sort,
      })
    ),
    enabled: visible && active,
    staleTime: 0,
    refetchOnMount: "always",
  })
  const pending = services.isPending || services.isFetching
  const returnTo = location.pathname + location.search
  // returnTo 无效或指向本页时不显示来源，避免「服务 › 服务」和指向自己的返回链接。
  const source = params.has("returnTo")
    ? getReturnTarget(params.get("returnTo"), "/services")
    : undefined
  const back =
    source && parseLocalPath(source.to).pathname !== location.pathname
      ? source
      : undefined
  useClampListPage({
    query: filters,
    prefix: queryPrefix,
    total: services.data?.total,
    settled: active && services.isSuccess && !services.isFetching,
  })
  const refresh = () => {
    void queryClient.invalidateQueries({ queryKey: ["services"] })
    void queryClient.invalidateQueries({ queryKey: ["frp"] })
  }
  function search(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    const data = new FormData(event.currentTarget)
    const next = {
      ...filters,
      keyword: String(data.get("keyword") ?? "").trim(),
      agentId,
      serverId,
    }
    setParams((previous) => writeServiceListQuery(previous, next, queryPrefix))
    if (
      next.keyword === keyword &&
      next.agentId === agentId &&
      next.serverId === serverId
    )
      refresh()
  }
  const columns: DataTableColumn<FRPClientProxyInfo>[] = [
    {
      id: "name",
      header: t("service.name"),
      sortField: "name",
      cell: (proxy) => (
        <Link
          className="block max-w-56 truncate text-link"
          onMouseEnter={updateOverflowTitle}
          onFocus={updateOverflowTitle}
          to={`/services/detail?id=${encodeURIComponent(proxy.frpClientProxyId)}&returnTo=${encodeURIComponent(returnTo)}`}
        >
          {proxy.name}
        </Link>
      ),
    },
    {
      id: "status",
      header: t("service.status"),
      cell: (proxy) => (
        <ServiceRow proxy={proxy} active={active && visible} field="status" />
      ),
    },
    ...(!fixedAgentId && !fixedClientId
      ? [
          {
            id: "node",
            header: t("service.node"),
            sortField: "node",
            cell: (proxy: FRPClientProxyInfo) => (
              <ServiceRow
                proxy={proxy}
                active={active && visible}
                field="node"
              />
            ),
          },
        ]
      : []),
    ...(showConnector
      ? [
          {
            id: "connector",
            header: t("entities.connector.name"),
            cell: (proxy: FRPClientProxyInfo) => (
              <ServiceRow
                proxy={proxy}
                active={active && visible}
                field="connector"
              />
            ),
          },
        ]
      : []),
    ...(
      [
        ["access", "service.publicAccess", undefined],
        ["gateway", "service.ingress", "gateway"],
        ["target", "service.target", undefined],
      ] as const
    )
      .filter(([field]) => !(fixedWorkerId && field === "target"))
      .map(([field, title, sortField]) => ({
        id: field,
        header: (
          <span className="inline-flex items-center gap-1">
            {t(title)}
            {field !== "target" && (
              <ArrowRightIcon aria-hidden="true" className="size-3" />
            )}
          </span>
        ),
        sortField,
        cell: (proxy: FRPClientProxyInfo) => (
          <ServiceRow proxy={proxy} active={active && visible} field={field} />
        ),
      })),
    {
      id: "id",
      header: "ID",
      className: "w-px",
      cell: (proxy) => <DataTableId value={proxy.frpClientProxyId} />,
    },
    {
      id: "actions",
      header: t("service.actions"),
      cell: (proxy) => (
        <ServiceRow
          proxy={proxy}
          active={active && visible}
          field="actions"
          onConnectorReclaimed={onConnectorReclaimed}
        />
      ),
    },
  ]
  const create = (
    <Button
      nativeButton={false}
      render={
        <Link
          to={`/services/create?agentId=${encodeURIComponent(agentId)}&serverId=${encodeURIComponent(serverId)}&returnTo=${encodeURIComponent(returnTo)}`}
        />
      }
    >
      <PlusIcon data-icon="inline-start" />
      {t("service.create")}
    </Button>
  )
  const content = (
    <>
      <form onSubmit={search} className="min-w-0">
        <ListFilterLayout
          actions={
            <Button
              type="button"
              variant="outline"
              disabled={pending}
              focusableWhenDisabled
              onClick={refresh}
            >
              <RefreshCwIcon data-icon="inline-start" />
              {t(
                embedded
                  ? "common.actions.refreshList"
                  : "common.actions.refresh"
              )}
            </Button>
          }
        >
          <ListSearch
            keyword={keyword}
            aria-label={t("service.searchPlaceholder")}
            placeholder={t("service.searchPlaceholder")}
            searchDisabled={pending}
          />
          {!fixedAgentId && !fixedClientId && (
            <AgentCombobox
              multiple
              value={agentIds}
              onChange={(agentIds) =>
                setParams((previous) =>
                  writeServiceListQuery(
                    previous,
                    {
                      ...readServiceListQuery(previous, queryPrefix),
                      agentIds,
                    },
                    queryPrefix
                  )
                )
              }
            />
          )}
          {!fixedServerId && !fixedClientId && (
            <FRPServerCombobox
              multiple
              value={serverIds}
              onChange={(serverIds) =>
                setParams((previous) =>
                  writeServiceListQuery(
                    previous,
                    {
                      ...readServiceListQuery(previous, queryPrefix),
                      serverIds,
                    },
                    queryPrefix
                  )
                )
              }
            />
          )}
          <Field>
            <FieldLabel className="text-ui" htmlFor={`${filterId}-protocol`}>
              {t("common.protocol")}
            </FieldLabel>
            <Select
              value={protocol || "all"}
              items={{
                all: t("service.allProtocols"),
                ...Object.fromEntries(
                  protocols.map((type) => [type, type.toUpperCase()])
                ),
              }}
              onValueChange={(value) => {
                if (value)
                  setParams((previous) =>
                    writeServiceListQuery(
                      previous,
                      {
                        ...readServiceListQuery(previous, queryPrefix),
                        protocol:
                          value === "all" ? "" : (value as typeof protocol),
                      },
                      queryPrefix
                    )
                  )
              }}
            >
              <SelectTrigger
                id={`${filterId}-protocol`}
                aria-label={t("common.protocol")}
              >
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectGroup>
                  {["all", ...protocols].map((value) => (
                    <SelectItem key={value} value={value}>
                      {value === "all"
                        ? t("service.allProtocols")
                        : value.toUpperCase()}
                    </SelectItem>
                  ))}
                </SelectGroup>
              </SelectContent>
            </Select>
          </Field>
          {!fixedClientId && clientId && (
            <ConnectorFilter
              clientId={clientId}
              active={active && visible}
              onClear={() =>
                setParams((previous) =>
                  writeServiceListQuery(
                    previous,
                    {
                      ...readServiceListQuery(previous, queryPrefix),
                      clientId: "",
                    },
                    queryPrefix
                  )
                )
              }
            />
          )}
        </ListFilterLayout>
      </form>
      <DataTable
        caption={t("service.title")}
        columns={columns}
        getRowId={(proxy) => proxy.frpClientProxyId}
        result={
          pending
            ? { state: "loading", rows: services.data?.proxies }
            : services.error
              ? {
                  state: "error",
                  error: services.error,
                  rows: services.data?.proxies,
                }
              : { state: "ready", rows: services.data?.proxies ?? [] }
        }
        empty={
          <ListEmpty
            filtered={
              !!keyword ||
              !!protocol ||
              (!fixedAgentId && agentIds.length > 0) ||
              (!fixedServerId && serverIds.length > 0) ||
              (!fixedClientId && !!clientId)
            }
            title={t(fixedWorkerId ? "worker.unpublished" : "service.empty")}
            description={
              fixedWorkerId ? (
                t("worker.unpublishedHint")
              ) : (
                <div className="flex flex-col items-center gap-3">
                  <span>{t("service.emptyHint")}</span>
                  {!fixedClientId && (
                    <span className="flex flex-wrap justify-center gap-3">
                      {!fixedServerId && (
                        <Link
                          className="text-link"
                          to={`/frp/servers/create?returnTo=${encodeURIComponent(returnTo)}`}
                        >
                          {t("ingress.new")}
                        </Link>
                      )}
                      {!fixedAgentId && (
                        <Link className="text-link" to="/agents?dialog=create">
                          {t("agent.create.action")}
                        </Link>
                      )}
                    </span>
                  )}
                </div>
              )
            }
            action={embedded ? undefined : create}
            noMatchTitle={t("service.noMatches")}
            onClearFilters={() =>
              setParams((previous) =>
                writeServiceListQuery(
                  previous,
                  {
                    ...readServiceListQuery(previous, queryPrefix),
                    keyword: "",
                    protocol: "",
                    agentIds: [],
                    serverIds: [],
                    clientId: "",
                  },
                  queryPrefix
                )
              )
            }
          />
        }
        sort={sort}
        sortFields={listSortFields.services}
        onSortChange={(next) =>
          setParams((previous) =>
            writeServiceListQuery(
              previous,
              {
                ...readServiceListQuery(previous, queryPrefix),
                page: 1,
                sort: next,
              },
              queryPrefix
            )
          )
        }
        onRetry={refresh}
      />
      <DataTablePagination
        page={page}
        pageSize={pageSize}
        total={services.data?.total ?? 0n}
        disabled={pending}
        onPageChange={(next) =>
          setParams((previous) =>
            writeServiceListQuery(
              previous,
              {
                ...readServiceListQuery(previous, queryPrefix),
                page: next,
              },
              queryPrefix
            )
          )
        }
        onPageSizeChange={(next) =>
          setParams((previous) =>
            writeServiceListQuery(
              previous,
              {
                ...readServiceListQuery(previous, queryPrefix),
                page: 1,
                pageSize: next,
              },
              queryPrefix
            )
          )
        }
      />
    </>
  )
  return embedded ? (
    <section
      className="flex min-w-0 flex-col gap-4"
      aria-label={t("service.title")}
    >
      <EntityDescription entity="service" />
      {content}
    </section>
  ) : (
    <PageLayout
      title={t("service.title")}
      back={back}
      description={<EntityDescription entity="service" />}
      actions={create}
    >
      {content}
    </PageLayout>
  )
}
function ConnectorFilter({
  clientId,
  active,
  onClear,
}: {
  clientId: string
  active: boolean
  onClear(): void
}) {
  const { t } = useTranslation()
  const connector = useQuery({
    ...frpClientDetailOptions(clientId),
    enabled: active,
  })
  const name = connector.data?.client?.name ?? clientId
  return (
    <div data-filter="connector" className="flex h-8 items-center gap-1">
      <Badge variant="outline" className="min-w-0 shrink">
        <span
          className="truncate"
          onMouseEnter={updateOverflowTitle}
          onFocus={updateOverflowTitle}
        >
          {t("service.connectorFilter", { name })}
        </span>
      </Badge>
      <Button
        type="button"
        variant="ghost"
        size="icon-xs"
        aria-label={t("service.clearConnectorFilter")}
        onClick={onClear}
      >
        <XIcon />
      </Button>
    </div>
  )
}
function ServiceRow({
  proxy,
  active,
  field,
  onConnectorReclaimed,
}: {
  proxy: FRPClientProxyInfo
  active: boolean
  field:
    | "node"
    | "connector"
    | "gateway"
    | "target"
    | "access"
    | "status"
    | "actions"
  onConnectorReclaimed?(): void
}) {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const location = useLocation()
  const parent = useQuery({
    ...serviceParentOptions(proxy.frpClientId),
    enabled: active,
  })
  const client = parent.data?.client
  const node = useQuery({
    ...agentDetailOptions(client?.agentId ?? ""),
    enabled: active && !!client?.agentId,
  })
  const entry = useQuery({
    ...serviceIngressOptions(client?.frpServerId ?? ""),
    enabled: active && !!client?.frpServerId,
  })
  const runtime = useQuery(
    frpClientReportOptions(
      client?.agentId ?? "",
      proxy.frpClientId,
      node,
      active && (field === "status" || field === "access")
    )
  )
  const mutation = useMutation(
    serviceMutationOptions(queryClient, proxy.frpClientProxyId)
  )
  const pending =
    useIsMutating({ mutationKey: serviceMutationKey(proxy.frpClientProxyId) }) >
    0
  const [deleting, setDeleting] = useState(false)
  const [disabling, setDisabling] = useState(false)
  const [disableError, setDisableError] = useState<unknown>()
  const display = client
    ? getServiceRuntimeDisplay(
        proxy,
        client,
        runtime.data,
        node.data?.agent,
        !!runtime.error || !!parent.error || !!node.error
      )
    : undefined
  if (field === "status" && parent.error)
    return (
      <RequestError
        error={parent.error}
        onRetry={() => {
          void parent.refetch()
        }}
      />
    )
  if (field === "status")
    return display ? (
      <ResourceStatusBadge status={getServiceRuntimeStatus(display)} />
    ) : (
      <span>{t("common.loading")}</span>
    )
  // 连接器查询失败时，错误只在状态单元格显示一次，其他单元格显示未知。
  if (field === "node") {
    if (parent.error) return <span>{t("common.unknown")}</span>
    if (node.error)
      return (
        <RequestError
          error={node.error}
          onRetry={() => {
            void node.refetch()
          }}
        />
      )
    if (parent.isPending || (client?.agentId && node.isPending))
      return <span>{t("common.loading")}</span>
    return client?.agentId ? (
      <Link
        className="block max-w-56 truncate text-link"
        onMouseEnter={updateOverflowTitle}
        onFocus={updateOverflowTitle}
        to={`/agents/detail?id=${encodeURIComponent(client.agentId)}&returnTo=${encodeURIComponent(location.pathname + location.search)}`}
      >
        {node.data?.agent?.name ?? client.agentId}
      </Link>
    ) : (
      <span>{t("connector.external")}</span>
    )
  }
  if (field === "connector")
    return (
      <Link
        className="block max-w-56 truncate text-link"
        onMouseEnter={updateOverflowTitle}
        onFocus={updateOverflowTitle}
        to={`/frp/clients/detail?id=${encodeURIComponent(proxy.frpClientId)}&returnTo=${encodeURIComponent(location.pathname + location.search)}`}
      >
        {client?.name ?? proxy.frpClientId}
      </Link>
    )
  let config: Record<string, unknown> = { type: proxy.proxyType }
  try {
    config = JSON.parse(decodeConfigText(proxy.typedConfigJson))
  } catch {
    /* 模板原文没有完整投影。 */
  }
  if (field === "target") {
    if (proxy.workerId) return <WorkerTarget id={proxy.workerId} />
    const url = readServiceURLs(
      config,
      entry.data?.server,
      proxy.publicUrl
    ).targetURL
    return url ? (
      <AddressLinks addresses={[{ text: url }]} />
    ) : (
      t("service.advancedTarget")
    )
  }
  if (field === "gateway") {
    // 所属连接器还没取到时不知道网关，不生成指向空 ID 的链接。
    if (!client)
      return (
        <span>{t(parent.error ? "common.unknown" : "common.loading")}</span>
      )
    // 没有登记网关的连接器（外部连接器）没有网关可跳转，连接目标由连接器配置管理。
    if (!client.frpServerId)
      return (
        <span className="inline-flex items-center gap-2">
          <span>{t("connector.externalConfig")}</span>
          <FRPTunnel url={readServiceConnection(client.commonConfigJson)} />
        </span>
      )
    // 私有服务和 TCPMUX 在网关上没有监听端口，只显示网关和隧道。
    const listening = serviceAccessMode(proxy.proxyType) === "address"
    const draft = readServiceAddressDraft(config, entry.data?.server)
    const web = ["http", "https"].includes(proxy.proxyType)
    const entryConfig = readServiceEntry(entry.data?.server)
    const host = web
      ? draft.domainMode === "subdomain"
        ? `${draft.domain}.${entryConfig.subDomainHost}`
        : draft.domain
      : entryConfig.bindHost
    const address = formatAddress({
      scheme: proxy.proxyType,
      host,
      port: draft.listenerPort,
      path: proxy.proxyType === "http" ? draft.routePath : "",
    })
    return (
      <span className="inline-flex items-center gap-2">
        <Link
          className="max-w-36 truncate text-link"
          onMouseEnter={updateOverflowTitle}
          onFocus={updateOverflowTitle}
          to={`/frp/servers/detail?id=${encodeURIComponent(client.frpServerId)}&returnTo=${encodeURIComponent(location.pathname + location.search)}`}
        >
          {entry.data?.server?.name ?? client.frpServerId}
        </Link>
        {listening && (
          <AddressLinks addresses={[{ text: address }]}>
            <Tooltip>
              <TooltipTrigger render={<span tabIndex={0} />}>
                {draft.listenerPort || "—"}
              </TooltipTrigger>
              <TooltipContent className="text-ui" side="left">
                {address}
              </TooltipContent>
            </Tooltip>
          </AddressLinks>
        )}
        <FRPTunnel url={readServiceConnection(client.commonConfigJson)} />
      </span>
    )
  }

  if (field === "access")
    return isPrivateServiceProtocol(proxy.proxyType) ? (
      <span>
        {t("service.privateAccess", {
          protocol: proxy.proxyType.toUpperCase(),
        })}
      </span>
    ) : (
      <AddressLinks
        addresses={getServiceAccessPoints(
          proxy,
          entry.data?.server,
          display?.proxyStatus
        )}
      />
    )
  // 启用直接生效；停用在确认弹窗里提交，失败显示在弹窗内
  async function toggle(action: "stop" | "enable") {
    if (
      !client ||
      queryClient.isMutating({
        mutationKey: serviceMutationKey(proxy.frpClientProxyId),
      })
    )
      return
    setDisableError(undefined)
    try {
      await mutation.mutateAsync({
        action: "update",
        request: UpdateFRPClientProxyRequest.create({
          frpClientId: client.frpClientId,
          frpClientProxyId: proxy.frpClientProxyId,
          expectedVersion: client.version,
          stopped: action === "stop",
        }),
      })
      setDisabling(false)
      notifySuccess(
        t(action === "stop" ? "edit.disabled" : "edit.enabled", {
          name: proxy.name,
        })
      )
    } catch (failure) {
      if (action === "stop") setDisableError(failure)
      else notifyFailure(failure, t)
    }
  }
  // 失败由 DeleteImpactDialog 显示在弹窗内
  async function remove() {
    if (
      !client ||
      queryClient.isMutating({
        mutationKey: serviceMutationKey(proxy.frpClientProxyId),
      })
    )
      return
    const origin = $session.get()
    const result = await mutation.mutateAsync({
      action: "delete",
      request: DeleteFRPClientProxyRequest.create({
        frpClientId: client.frpClientId,
        frpClientProxyId: proxy.frpClientProxyId,
        expectedVersion: client.version,
      }),
    })
    if (!isSessionCurrent(origin)) return
    setDeleting(false)
    notifyServiceDeleted(t, result, {
      name: proxy.name,
      connector: client.name,
    })
    if (isConnectorReclaimed(result)) onConnectorReclaimed?.()
  }
  return (
    <>
      <DataTableActions label={t("service.actions")}>
        <DropdownMenuGroup>
          <DropdownMenuItem
            disabled={pending || !client}
            onClick={() => {
              if (proxy.stopped) void toggle("enable")
              else {
                setDisableError(undefined)
                setDisabling(true)
              }
            }}
          >
            {t(proxy.stopped ? "service.enable" : "service.disable")}
          </DropdownMenuItem>
        </DropdownMenuGroup>
        <DropdownMenuSeparator />
        <DropdownMenuGroup>
          <DropdownMenuItem
            variant="destructive"
            disabled={pending || !client}
            onClick={() => setDeleting(true)}
          >
            {t("common.actions.delete")}
          </DropdownMenuItem>
        </DropdownMenuGroup>
      </DataTableActions>
      <ServiceStopDialog
        name={proxy.name}
        open={disabling}
        onOpenChange={setDisabling}
        error={disableError}
        pending={pending}
        onConfirm={() => {
          void toggle("stop")
        }}
      />
      {client && (
        <ServiceDeleteDialog
          open={deleting}
          onOpenChange={setDeleting}
          name={proxy.name}
          client={client}
          pending={pending}
          onDelete={remove}
        />
      )}
    </>
  )
}
