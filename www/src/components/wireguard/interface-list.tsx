import { useState } from "react"
import { Link, useLocation, useSearchParams } from "react-router"
import { useTranslation } from "react-i18next"
import { useQuery } from "@tanstack/react-query"
import type { WireGuardConfig } from "@/lib/pb/types_wg"
import {
  networkAgentsOptions,
  networkMembersOptions,
} from "@/lib/query/wireguard"
import { memberName, memberURL } from "@/lib/wireguard-connections"
import { clampListPage, listSortFields, sortListRows } from "@/lib/list-query"
import {
  readInterfaceListQuery,
  writeInterfaceListQuery,
} from "@/lib/wireguard-list-query"
import type { MemberKindFilter } from "@/lib/wireguard-list-query"
import {
  getInterfaceRuntimeStatus,
  getInterfaceRuntimeSummary,
} from "@/lib/wireguard-runtime"
import { getAgentConnectionStatus } from "@/lib/agent-connection"
import { DataTable, DataTableId } from "@/components/base/data-table"
import { DataTableActions } from "@/components/base/data-table-actions"
import { DataTablePagination } from "@/components/base/data-table-pagination"
import { ListEmpty } from "@/components/base/list-empty"
import { ListSearch } from "@/components/base/list-search"
import { ListFilterLayout } from "@/components/base/list-filter-layout"
import { EntityDescription } from "@/components/base/entity-description"
import { ResourceStatusBadge } from "@/components/base/status-badge"
import { TagList } from "@/components/base/tag-list"
import {
  DropdownMenuGroup,
  DropdownMenuItem,
  DropdownMenuSeparator,
} from "@/components/ui/dropdown-menu"
import { updateOverflowTitle } from "@/lib/utils"
import { WGSelect } from "./controls"
import { InterfaceAction } from "./interface-action"
export function InterfaceList({
  networkId,
  agentId,
  active = true,
  queryPrefix = "interface.",
}: {
  networkId?: string
  agentId?: string
  active?: boolean
  queryPrefix?: string
}) {
  const { t } = useTranslation()
  const location = useLocation()
  const returnTo = encodeURIComponent(location.pathname + location.search)
  const detailURL = (id: string) => memberURL(id) + `&returnTo=${returnTo}`
  const [params, setParams] = useSearchParams()
  const query = readInterfaceListQuery(params, queryPrefix)
  const update = (next: typeof query) =>
    setParams((previous) =>
      writeInterfaceListQuery(previous, next, queryPrefix)
    )
  const [deleting, setDeleting] = useState<WireGuardConfig>()
  const interfaces = useQuery({
    ...networkMembersOptions(networkId, agentId),
    enabled: active && (!!networkId || !!agentId),
    refetchInterval: 5000,
  })
  const agents = useQuery({
    ...networkAgentsOptions(),
    enabled: active,
    refetchInterval: 5000,
  })
  const members = interfaces.data ?? []
  const error = interfaces.error || agents.error
  const node = (id: string) =>
    agents.data?.find((agent) => agent.agentId === id)
  const currentRuntime = (config: WireGuardConfig) =>
    getInterfaceRuntimeSummary(
      config,
      node(config.agentId)?.connection,
      !!error
    )
  const interfaceLabel = (config: WireGuardConfig) => {
    const name = config.interfaceName || memberName(config)
    return config.agentId && config.memberKind !== "external"
      ? `${node(config.agentId)?.name || config.agentId}@${name}`
      : name
  }
  const scoped = sortListRows(
    members.filter(
      (member) =>
        (!agentId || member.agentId === agentId) &&
        (query.kind === "all" ||
          (member.memberKind || "managed") === query.kind) &&
        (
          interfaceLabel(member) +
          " " +
          memberName(member) +
          " " +
          member.localAddress
        )
          .toLowerCase()
          .includes(query.keyword.toLowerCase())
    ),
    query.sort,
    {
      name: interfaceLabel,
      id: (config) => config.uuid,
      fields: { name: interfaceLabel },
    }
  )
  // URL 里的页码可能超出筛选后的页数
  const page = clampListPage(query.page, scoped.length, query.pageSize)
  const rows = scoped.slice((page - 1) * query.pageSize, page * query.pageSize)
  return (
    <div className="flex min-w-0 flex-col gap-4">
      <EntityDescription entity="interface" />
      <ListFilterLayout>
        <form
          onSubmit={(event) => {
            event.preventDefault()
            update({
              ...query,
              keyword: String(
                new FormData(event.currentTarget).get("keyword") ?? ""
              ).trim(),
            })
          }}
        >
          <ListSearch
            keyword={query.keyword}
            aria-label={t("wg.search")}
            placeholder={t("wg.search")}
            onClear={() => update({ ...query, keyword: "" })}
          />
        </form>
        <WGSelect
          label={t("wg.type")}
          value={query.kind}
          items={(["all", "managed", "external"] as MemberKindFilter[]).map(
            (value) => ({
              value,
              label: t(
                value === "all"
                  ? "wg.all"
                  : value === "managed"
                    ? "wg.managed"
                    : "wg.external"
              ),
            })
          )}
          onChange={(kind) => update({ ...query, kind })}
        />
      </ListFilterLayout>
      <DataTable
        caption={t("wg.interfaces")}
        getRowId={(config) => String(config.uuid)}
        result={
          error
            ? { state: "error", error, rows: members.length ? rows : undefined }
            : interfaces.isPending && !members.length
              ? { state: "loading" }
              : { state: "ready", rows }
        }
        empty={
          <ListEmpty
            filtered={!!query.keyword || query.kind !== "all"}
            title={t("wg.emptyInterfaces")}
            description={t("wg.emptyInterfacesHint")}
            noMatchTitle={t("wg.noMatchingInterfaces")}
            onClearFilters={() =>
              update({ ...query, page: 1, keyword: "", kind: "all" })
            }
          />
        }
        sort={query.sort}
        sortFields={listSortFields.interfaces}
        onSortChange={(sort) => update({ ...query, page: 1, sort })}
        onRetry={() => {
          void interfaces.refetch()
          void agents.refetch()
        }}
        columns={[
          {
            id: "name",
            header: t("wg.interfaceName"),
            className: "w-px",
            sortField: "name",
            cell: (config) => (
              <Link
                className="inline-block max-w-48 truncate align-middle text-link"
                onMouseEnter={updateOverflowTitle}
                onFocus={updateOverflowTitle}
                to={detailURL(config.uuid)}
              >
                {interfaceLabel(config)}
              </Link>
            ),
          },
          {
            id: "type",
            header: t("wg.type"),
            className: "w-px",
            cell: (config) =>
              t(
                config.memberKind === "external" ? "wg.external" : "wg.managed"
              ),
          },
          {
            id: "address",
            header: t("wg.address"),
            className: "w-px",
            cell: (config) => config.localAddress || "—",
          },
          {
            id: "nodeStatus",
            header: t("wg.nodeStatus"),
            className: "w-px",
            cell: (config) =>
              config.memberKind === "external" ? (
                "—"
              ) : (
                <ResourceStatusBadge
                  status={getAgentConnectionStatus(node(config.agentId))}
                />
              ),
          },
          {
            id: "status",
            header: t("wg.interfaceStatus"),
            className: "w-px",
            cell: (config) => {
              const summary = currentRuntime(config)
              return (
                <ResourceStatusBadge
                  status={getInterfaceRuntimeStatus(
                    summary,
                    node(config.agentId)?.connection
                  )}
                  details={
                    summary && (
                      <p>
                        {t("wg.runtimeReportedAt", {
                          time: new Date(
                            Number(summary.reportedAtMs)
                          ).toLocaleString(),
                        })}
                      </p>
                    )
                  }
                />
              )
            },
          },
          {
            id: "peers",
            header: t("wg.peers"),
            className: "w-px",
            cell: (config) => {
              const summary = currentRuntime(config)
              return summary
                ? `${summary.connectedPeers} / ${summary.peerCount}`
                : "—"
            },
          },
          {
            id: "tags",
            header: t("wg.tags"),
            cell: (config) => <TagList tags={config.tags} />,
          },
          {
            id: "id",
            header: "ID",
            className: "w-px",
            cell: (config) => <DataTableId value={String(config.uuid)} />,
          },
          {
            id: "actions",
            header: t("wg.actions"),
            className: "w-px",
            cell: (config) => (
              <DataTableActions label={t("wg.actions")}>
                <DropdownMenuGroup>
                  <DropdownMenuItem
                    render={<Link to={detailURL(config.uuid)} />}
                  >
                    {t("wg.details")}
                  </DropdownMenuItem>
                  <DropdownMenuItem
                    render={
                      <Link
                        to={detailURL(config.uuid) + "&tab=configuration"}
                      />
                    }
                  >
                    {t("wg.edit")}
                  </DropdownMenuItem>
                </DropdownMenuGroup>
                <DropdownMenuSeparator />
                <DropdownMenuGroup>
                  <DropdownMenuItem
                    variant="destructive"
                    onClick={() => setDeleting(config)}
                  >
                    {t("common.actions.delete")}
                  </DropdownMenuItem>
                </DropdownMenuGroup>
              </DataTableActions>
            ),
          },
        ]}
      />
      <DataTablePagination
        total={BigInt(scoped.length)}
        page={page}
        pageSize={query.pageSize}
        onPageChange={(page) => update({ ...query, page })}
        onPageSizeChange={(pageSize) => update({ ...query, pageSize, page: 1 })}
      />
      {deleting && (
        <InterfaceAction
          config={deleting}
          action="deleteInterface"
          onClose={() => setDeleting(undefined)}
          onDone={() => setDeleting(undefined)}
        />
      )}
    </div>
  )
}
