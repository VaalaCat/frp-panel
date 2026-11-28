import { useId, useState, type FormEvent } from "react"
import { Link, useLocation, useNavigate, useSearchParams } from "react-router"
import { useTranslation } from "react-i18next"
import {
  useIsMutating,
  useMutation,
  useQuery,
  useQueryClient,
} from "@tanstack/react-query"
import { PlusIcon, RefreshCwIcon } from "lucide-react"
import {
  frpClientAllOptions,
  frpClientMutationKey,
  frpClientMutationOptions,
  useFRPVisitorRows,
  type FRPClientVisitorRow,
  type FRPVisitorScope,
} from "@/lib/query/frp-client"
import { useDeleteImpact } from "@/lib/query/delete-impact"
import { usePageVisible } from "@/lib/query/visibility"
import {
  clampListPage,
  listSortFields,
  readListQuery,
  sortListRows,
  writeListQuery,
  type ListQuery,
} from "@/lib/list-query"
import { $session, isSessionCurrent } from "@/lib/api/session"
import { DeleteFRPClientVisitorRequest } from "@/lib/pb/api_frp"
import {
  FRPConfigMode,
  type FRPClientInfo,
  type FRPClientVisitorInfo,
} from "@/lib/pb/types_frp"
import {
  filterFRPVisitorRows,
  readFRPVisitorAddress,
  readFRPVisitorConfig,
  visitorEditorPath,
} from "@/lib/frp-visitor"
import { notifySuccess } from "@/lib/notify"
import { updateOverflowTitle } from "@/lib/utils"
import {
  DataTable,
  DataTableId,
  type DataTableColumn,
  type DataTableResult,
} from "@/components/base/data-table"
import { DataTableActions } from "@/components/base/data-table-actions"
import { DataTablePagination } from "@/components/base/data-table-pagination"
import { DeleteImpactDialog } from "@/components/base/delete-impact-dialog"
import { ListEmpty } from "@/components/base/list-empty"
import { ListSearch } from "@/components/base/list-search"
import { ListFilterLayout } from "@/components/base/list-filter-layout"
import { EntityCombobox } from "@/components/base/entity-combobox"
import { EntityDescription } from "@/components/base/entity-description"
import { AddressLinks } from "@/components/base/address-links"
import { RequestError } from "@/components/base/request-error"
import { Button } from "@/components/ui/button"
import {
  DropdownMenuGroup,
  DropdownMenuItem,
  DropdownMenuSeparator,
} from "@/components/ui/dropdown-menu"
import { Field, FieldLabel } from "@/components/ui/field"
import {
  Select,
  SelectTrigger,
  SelectValue,
  SelectContent,
  SelectGroup,
  SelectItem,
} from "@/components/ui/select"
import {
  Dialog,
  DialogContent,
  DialogHeader,
  DialogTitle,
  DialogDescription,
  DialogFooter,
} from "@/components/ui/dialog"

const queryPrefix = "visitor."

// 原文配置的连接器没有结构化的访问者，不能在这里选
function structuredConnectorOptions(clients: readonly FRPClientInfo[]) {
  return clients
    .filter((client) => client.configMode !== FRPConfigMode.FRP_CONFIG_MODE_RAW)
    .map((client) => ({ id: client.frpClientId, label: client.name }))
}

// 节点详情（scope.agentId）和连接器详情（scope.client）共用的访问者列表。
// 编辑始终在连接器详情页的访问者编辑器里：列表只生成 visitorEditorPath
export function FRPVisitorList({
  scope,
  active,
  disabled = false,
}: {
  scope: FRPVisitorScope
  active: boolean
  disabled?: boolean
}) {
  const { t } = useTranslation()
  const filterId = useId()
  const location = useLocation()
  const navigate = useNavigate()
  const [params, setParams] = useSearchParams()
  const fixedClient = "client" in scope
  const query = readListQuery(params, queryPrefix, listSortFields.visitors)
  const { pageSize, keyword } = query
  const connectorId = fixedClient
    ? ""
    : (params.get(queryPrefix + "clientId") ?? "")
  const protocol = params.get(queryPrefix + "protocol") ?? ""
  const [connectorKeyword, setConnectorKeyword] = useState("")
  const visitors = useFRPVisitorRows(scope, active)
  const pending = visitors.isPending || visitors.isFetching
  // 确认弹窗和删除请求属于整个列表，不属于某一行：连接器版本变化时行会回到骨架屏，
  // 行里的弹窗和进行中的请求会跟着卸载，版本冲突的失败就看不到了。
  // 打开时记下访问者、所属连接器和当时的版本，之后以这份快照提交
  const [deleting, setDeleting] = useState<{
    visitor: FRPClientVisitorInfo
    clientId: string
    version: bigint
  }>()
  const queryClient = useQueryClient()
  const deleteKey = frpClientMutationKey(deleting?.clientId ?? "")
  const deleteMutation = useMutation(
    frpClientMutationOptions(queryClient, deleting?.clientId ?? "")
  )
  const deleteBusy = useIsMutating({ mutationKey: deleteKey }) > 0
  const impact = useDeleteImpact(undefined) // 删除访问者不影响其他资源
  const rows = sortListRows(
    filterFRPVisitorRows(visitors.rows, {
      keyword,
      protocol,
      clientId: connectorId,
    }),
    query.sort,
    {
      name: ({ visitor }) => visitor.name,
      id: ({ visitor }) => visitor.frpClientVisitorId,
      fields: {
        name: ({ visitor }) => visitor.name,
        protocol: ({ visitor }) => visitor.visitorType,
        connector: ({ client }) => client.name,
      },
    }
  )
  // 前端分页：URL 里的页码可能超出筛选后的页数，显示最后一页
  const page = clampListPage(query.page, rows.length, pageSize)
  const pageRows = rows.slice((page - 1) * pageSize, page * pageSize)
  const total = BigInt(rows.length)
  const returnTo = location.pathname + location.search
  const update = (next: ListQuery) =>
    setParams((previous) => writeListQuery(previous, next, queryPrefix))
  function search(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    const nextKeyword = String(
      new FormData(event.currentTarget).get("keyword") ?? ""
    ).trim()
    update({ ...query, page: 1, keyword: nextKeyword })
    if (query.page === 1 && nextKeyword === keyword) visitors.refetch()
  }
  function filter(key: "clientId" | "protocol", value: string) {
    setParams((previous) => {
      const next = writeListQuery(previous, { ...query, page: 1 }, queryPrefix)
      if (value) next.set(queryPrefix + key, value)
      else next.delete(queryPrefix + key)
      return next
    })
  }
  // 在连接器详情页只是给当前地址加参数：替换历史记录，关闭编辑器时再删掉参数，返回键不会多停一步
  const editorPath = ({ client, visitor }: FRPClientVisitorRow) =>
    visitorEditorPath(location, client.frpClientId, visitor.frpClientVisitorId)
  const columns: DataTableColumn<FRPClientVisitorRow>[] = [
    {
      id: "name",
      header: t("service.name"),
      className: "w-px",
      sortField: "name",
      // 列表不可操作时（连接器刷新失败）名称也不能打开编辑器：编辑器只看地址里的参数。
      cell: (row) =>
        disabled ? (
          <span
            className="block max-w-56 truncate"
            onMouseEnter={updateOverflowTitle}
          >
            {row.visitor.name}
          </span>
        ) : (
          <Link
            className="block max-w-56 truncate text-link"
            onMouseEnter={updateOverflowTitle}
            onFocus={updateOverflowTitle}
            replace={fixedClient}
            to={editorPath(row)}
          >
            {row.visitor.name}
          </Link>
        ),
    },
    {
      id: "protocol",
      header: t("agent.visitors.protocol"),
      sortField: "protocol",
      cell: ({ visitor }) => visitor.visitorType.toUpperCase(),
    },
    ...(fixedClient
      ? []
      : [
          {
            id: "connector",
            header: t("agent.visitors.connector"),
            sortField: "connector",
            cell: ({ client }: FRPClientVisitorRow) => (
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
        ]),
    {
      id: "listener",
      header: t("agent.visitors.listener"),
      cell: ({ visitor }) => {
        const address = readFRPVisitorAddress(visitor)
        return address ? <AddressLinks addresses={[{ text: address }]} /> : "—"
      },
    },
    {
      id: "target",
      header: t("agent.visitors.target"),
      cell: ({ visitor }) => {
        const config = readFRPVisitorConfig(visitor)
        return config.serverName
          ? [config.serverUser, config.serverName].filter(Boolean).join("/")
          : "—"
      },
    },
    {
      id: "id",
      header: "ID",
      className: "w-px",
      cell: ({ visitor }) => <DataTableId value={visitor.frpClientVisitorId} />,
    },
    {
      id: "actions",
      header: t("service.actions"),
      cell: (row) => (
        <DataTableActions label={t("service.actions")}>
          <DropdownMenuGroup>
            <DropdownMenuItem
              disabled={disabled}
              onClick={() =>
                void navigate(editorPath(row), { replace: fixedClient })
              }
            >
              {t("connector.edit")}
            </DropdownMenuItem>
          </DropdownMenuGroup>
          <DropdownMenuSeparator />
          <DropdownMenuGroup>
            <DropdownMenuItem
              variant="destructive"
              disabled={disabled}
              onClick={() =>
                setDeleting({
                  visitor: row.visitor,
                  clientId: row.client.frpClientId,
                  version: row.client.version,
                })
              }
            >
              {t("common.actions.delete")}
            </DropdownMenuItem>
          </DropdownMenuGroup>
        </DataTableActions>
      ),
    },
  ]
  // 失败由 DeleteImpactDialog 显示在弹窗内，弹窗不关闭
  async function remove() {
    if (!deleting) return
    const { visitor, clientId, version } = deleting
    if (disabled || queryClient.isMutating({ mutationKey: deleteKey }))
      throw Error(t("connector.busy"))
    const origin = $session.get()
    await deleteMutation.mutateAsync({
      action: "visitorDelete",
      request: DeleteFRPClientVisitorRequest.create({
        frpClientId: clientId,
        frpClientVisitorId: visitor.frpClientVisitorId,
        expectedVersion: version,
      }),
    })
    if (!isSessionCurrent(origin)) return
    setDeleting(undefined)
    notifySuccess(t("edit.deleted", { name: visitor.name }))
  }
  const connectorOptions = structuredConnectorOptions(visitors.clients)
  const result: DataTableResult<FRPClientVisitorRow> = visitors.error
    ? {
        state: "error",
        error: visitors.error,
        rows: visitors.rows.length ? pageRows : undefined,
      }
    : visitors.isPending
      ? { state: "loading" }
      : { state: visitors.isFetching ? "loading" : "ready", rows: pageRows }
  return (
    <div className="flex min-w-0 flex-col gap-4">
      <EntityDescription entity="visitor" />
      {visitors.clients.some(
        (client) => client.configMode === FRPConfigMode.FRP_CONFIG_MODE_RAW
      ) && <p className="text-ui color-muted">{t("agent.visitors.rawHint")}</p>}
      <form onSubmit={search} className="min-w-0">
        <ListFilterLayout
          actions={
            <Button
              type="button"
              variant="outline"
              disabled={pending}
              focusableWhenDisabled
              onClick={visitors.refetch}
            >
              <RefreshCwIcon data-icon="inline-start" />
              {t("common.actions.refreshList")}
            </Button>
          }
        >
          <ListSearch
            keyword={keyword}
            aria-label={t("agent.visitors.search")}
            placeholder={t("agent.visitors.search")}
            searchDisabled={pending}
          />
          {!fixedClient && (
            <EntityCombobox
              value={connectorId}
              onChange={(value) => filter("clientId", value)}
              label={t("agent.visitors.connector")}
              placeholder={t("agent.visitors.allConnectors")}
              options={connectorOptions.filter((client) =>
                client.label
                  .toLocaleLowerCase()
                  .includes(connectorKeyword.toLocaleLowerCase())
              )}
              selectedOptions={connectorOptions.filter(
                (client) => client.id === connectorId
              )}
              loading={pending}
              error={visitors.error}
              hasMore={false}
              onMore={() => undefined}
              onRetry={visitors.refetch}
              onSearch={setConnectorKeyword}
              onOpenChange={() => undefined}
            />
          )}
          <Field>
            <FieldLabel className="text-ui" htmlFor={`${filterId}-protocol`}>
              {t("agent.visitors.protocol")}
            </FieldLabel>
            <Select
              value={protocol || "all"}
              items={{
                all: t("agent.visitors.allProtocols"),
                stcp: "STCP",
                sudp: "SUDP",
                xtcp: "XTCP",
              }}
              onValueChange={(value) => {
                if (value) filter("protocol", value === "all" ? "" : value)
              }}
            >
              <SelectTrigger
                id={`${filterId}-protocol`}
                aria-label={t("agent.visitors.protocol")}
              >
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectGroup>
                  {["all", "stcp", "sudp", "xtcp"].map((value) => (
                    <SelectItem key={value} value={value}>
                      {value === "all"
                        ? t("agent.visitors.allProtocols")
                        : value.toUpperCase()}
                    </SelectItem>
                  ))}
                </SelectGroup>
              </SelectContent>
            </Select>
          </Field>
        </ListFilterLayout>
      </form>
      <DataTable
        caption={t("connector.visitors")}
        columns={columns}
        getRowId={({ visitor }) => visitor.frpClientVisitorId}
        result={result}
        sort={query.sort}
        sortFields={listSortFields.visitors}
        onSortChange={(sort) => update({ ...query, page: 1, sort })}
        onRetry={visitors.refetch}
        empty={
          <ListEmpty
            filtered={!!keyword || !!connectorId || !!protocol}
            title={t("agent.visitors.empty")}
            description={t(
              fixedClient
                ? "agent.visitors.createHintConnector"
                : "agent.visitors.createHint"
            )}
            noMatchTitle={t("agent.visitors.noMatches")}
            onClearFilters={() =>
              setParams((previous) => {
                const next = writeListQuery(
                  previous,
                  { ...query, page: 1, keyword: "" },
                  queryPrefix
                )
                next.delete(queryPrefix + "clientId")
                next.delete(queryPrefix + "protocol")
                return next
              })
            }
          />
        }
      />
      <DataTablePagination
        page={page}
        pageSize={pageSize}
        total={total}
        disabled={pending}
        onPageChange={(next) => update({ ...query, page: next })}
        onPageSizeChange={(next) =>
          update({ ...query, page: 1, pageSize: next })
        }
      />
      <DeleteImpactDialog
        open={!!deleting}
        onOpenChange={(open) => {
          if (!open) setDeleting(undefined)
        }}
        title={t("connector.deleteVisitorTitle", {
          name: deleting?.visitor.name ?? "",
        })}
        description={t("connector.deleteVisitorHint")}
        impact={impact}
        pending={deleteBusy}
        disabled={disabled}
        onDelete={remove}
      />
    </div>
  )
}

// 连接器范围：直接进入这个连接器的访问者编辑器；节点范围：先选节点上的连接器，再进入它的编辑器
export function FRPVisitorCreateAction({
  scope,
  active,
  disabled = false,
}: {
  scope: FRPVisitorScope
  active: boolean
  disabled?: boolean
}) {
  return "client" in scope ? (
    <ConnectorVisitorCreateAction
      client={scope.client}
      active={active}
      disabled={disabled}
    />
  ) : (
    <NodeVisitorCreateAction
      scope={scope}
      active={active}
      disabled={disabled}
    />
  )
}

function ConnectorVisitorCreateAction({
  client,
  active,
  disabled,
}: {
  client: FRPClientInfo
  active: boolean
  disabled: boolean
}) {
  const { t } = useTranslation()
  const location = useLocation()
  const navigate = useNavigate()
  const visitors = useFRPVisitorRows({ client }, active)
  const busy =
    useIsMutating({ mutationKey: frpClientMutationKey(client.frpClientId) }) > 0
  return (
    <Button
      disabled={disabled || busy || !visitors.isSuccess}
      onClick={() =>
        void navigate(visitorEditorPath(location, client.frpClientId), {
          replace: true,
        })
      }
    >
      <PlusIcon data-icon="inline-start" />
      {t("connector.addVisitor")}
    </Button>
  )
}

function NodeVisitorCreateAction({
  scope,
  active,
  disabled,
}: {
  scope: { agentId: string }
  active: boolean
  disabled: boolean
}) {
  const { t } = useTranslation()
  const location = useLocation()
  const navigate = useNavigate()
  const [open, setOpen] = useState(false)
  const [connectorId, setConnectorId] = useState("")
  const [keyword, setKeyword] = useState("")
  const visible = usePageVisible()
  // 连接器选项来自节点的连接器列表，不依赖访问者请求：某个连接器的访问者请求失败时仍能新增
  const clients = useQuery({
    ...frpClientAllOptions(scope.agentId),
    enabled: open && active && visible,
  })
  const connectorOptions = structuredConnectorOptions(
    clients.data?.clients ?? []
  )
  const selectedConnector = connectorOptions.find(
    (client) => client.id === connectorId
  )
  const pending = clients.isPending || clients.isFetching
  return (
    <>
      <Button
        disabled={disabled}
        onClick={() => {
          setConnectorId("")
          setOpen(true)
        }}
      >
        <PlusIcon data-icon="inline-start" />
        {t("connector.addVisitor")}
      </Button>
      <Dialog open={open} onOpenChange={setOpen}>
        <DialogContent className="text-body">
          <DialogHeader>
            <DialogTitle className="text-section">
              {t("connector.addVisitor")}
            </DialogTitle>
            <DialogDescription className="text-ui">
              {t("agent.visitors.createHint")}
            </DialogDescription>
          </DialogHeader>
          <EntityCombobox
            value={connectorId}
            onChange={setConnectorId}
            label={t("agent.visitors.connector")}
            placeholder={t("agent.visitors.chooseConnector")}
            options={connectorOptions.filter((client) =>
              client.label
                .toLocaleLowerCase()
                .includes(keyword.toLocaleLowerCase())
            )}
            selectedOptions={selectedConnector ? [selectedConnector] : []}
            loading={pending}
            error={clients.error}
            hasMore={false}
            onMore={() => undefined}
            onRetry={() => {
              void clients.refetch()
            }}
            onSearch={setKeyword}
            onOpenChange={() => undefined}
          />
          {!!clients.error && (
            <RequestError
              error={clients.error}
              onRetry={() => {
                void clients.refetch()
              }}
            />
          )}
          {clients.isSuccess && !pending && connectorOptions.length === 0 && (
            <p className="text-ui color-muted">
              {t("agent.visitors.noConnectors")}
            </p>
          )}
          <DialogFooter>
            <Button variant="outline" onClick={() => setOpen(false)}>
              {t("common.actions.cancel")}
            </Button>
            <Button
              disabled={!selectedConnector || pending || !!clients.error}
              onClick={() => {
                if (!selectedConnector) return
                setOpen(false)
                void navigate(visitorEditorPath(location, selectedConnector.id))
              }}
            >
              {t("agent.visitors.configure")}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </>
  )
}
