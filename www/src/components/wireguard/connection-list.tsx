import { DataTableId } from "@/components/base/data-table"
import { DataTableActions } from "@/components/base/data-table-actions"
import { useState } from "react"
import { useSearchParams } from "react-router"
import { useTranslation } from "react-i18next"
import { useMutation, useQueryClient } from "@tanstack/react-query"
import { PlusIcon } from "lucide-react"
import type { WireGuardConfig, WireGuardLink } from "@/lib/pb/types_wg"
import type {
  ConnectionPair,
  ConnectionDirection,
} from "@/lib/wireguard-connections"
import { memberName, connectionLatency } from "@/lib/wireguard-connections"
import { endpointURI } from "@/lib/wireguard-configuration"
import { wireguardMutationOptions } from "@/lib/query/wireguard"
import { clampListPage, listSortFields, sortListRows } from "@/lib/list-query"
import {
  readConnectionListQuery,
  writeConnectionListQuery,
} from "@/lib/wireguard-list-query"
import type {
  ConnectionSourceFilter,
  MemberKindFilter,
} from "@/lib/wireguard-list-query"
import { OverviewSection } from "@/components/base/detail-overview"
import { ExpandableTable } from "@/components/base/expandable-table"
import { ListEmpty } from "@/components/base/list-empty"
import { ListSearch } from "@/components/base/list-search"
import { ListFilterLayout } from "@/components/base/list-filter-layout"
import { EntityDescription } from "@/components/base/entity-description"
import { DataTablePagination } from "@/components/base/data-table-pagination"
import { DeleteImpactDialog } from "@/components/base/delete-impact-dialog"
import { useDeleteImpact } from "@/lib/query/delete-impact"
import { notifySuccess } from "@/lib/notify"
import { StatusBadge } from "@/components/base/status-badge"
import { Button } from "@/components/ui/button"
import {
  DropdownMenuGroup,
  DropdownMenuItem,
  DropdownMenuSeparator,
} from "@/components/ui/dropdown-menu"
import { ConnectionDetails } from "./connection-details"
import { LinkEditor } from "./link-editor"
import { WGSelect, InterfaceName, InterfacePicker } from "./controls"
type ConnectionRow = { pair: ConnectionPair; direction: ConnectionDirection }
export function ConnectionList({
  members,
  pairs,
  interfaceId,
  queryPrefix = "connection.",
}: {
  networkId: string
  members: readonly WireGuardConfig[]
  pairs: readonly ConnectionPair[]
  interfaceId?: number
  queryPrefix?: string
}) {
  const { t } = useTranslation()
  const [params, setParams] = useSearchParams()
  const query = readConnectionListQuery(params, queryPrefix)
  const update = (next: typeof query) =>
    setParams((previous) =>
      writeConnectionListQuery(previous, next, queryPrefix)
    )
  const [editing, setEditing] = useState<WireGuardLink | null>()
  const [deleting, setDeleting] = useState<ConnectionPair>()
  const mutation = useMutation(wireguardMutationOptions(useQueryClient()))
  const deleteImpact = useDeleteImpact(undefined) // 删除连接不影响其他资源
  const member = (id: number) => members.find((member) => member.id === id)
  const sourceLabel = (source: ConnectionPair["source"]) =>
    t(
      source === "manual"
        ? "wg.manual"
        : source === "external"
          ? "wg.external"
          : "wg.automatic"
    )
  const directions = (pair: ConnectionPair) =>
    interfaceId
      ? [...pair.directions].sort(
          (a, b) =>
            Number(b.localId === interfaceId) -
            Number(a.localId === interfaceId)
        )
      : pair.directions
  // 排序和列表显示同一个方向：本端是行里第一个方向的本端
  const local = (pair: ConnectionPair) =>
    memberName(member(directions(pair)[0].localId))
  const peer = (pair: ConnectionPair) =>
    memberName(member(directions(pair)[0].peerId))
  const filtered = sortListRows(
    pairs.filter(
      (pair) =>
        (!interfaceId ||
          pair.directions.some(
            (direction) => direction.localId === interfaceId
          )) &&
        (query.source === "all" || pair.source === query.source) &&
        (!query.node ||
          pair.directions.some(
            (direction) => direction.localId === query.node
          )) &&
        (query.kind === "all" ||
          pair.directions.some(
            (direction) =>
              (member(direction.localId)?.memberKind || "managed") ===
              query.kind
          )) &&
        pair.directions.some((direction) =>
          (
            memberName(member(direction.localId)) +
            " " +
            (member(direction.localId)?.localAddress ?? "")
          )
            .toLowerCase()
            .includes(query.keyword.toLowerCase())
        )
    ),
    query.sort,
    { name: local, id: (pair) => pair.id, fields: { local, peer } }
  )
  // URL 里的页码可能超出筛选后的页数
  const page = clampListPage(query.page, filtered.length, query.pageSize)
  const rows: ConnectionRow[] = filtered
    .slice((page - 1) * query.pageSize, page * query.pageSize)
    .map((pair) => ({ pair, direction: directions(pair)[0] }))
  const manual = (pair: ConnectionPair) =>
    pair.directions.find((direction) => direction.saved)?.saved
  const linkName = (pair: ConnectionPair) =>
    `${memberName(member(pair.directions[0].localId))} ↔ ${memberName(member(pair.directions[0].peerId))}`
  return (
    <OverviewSection
      title={t("wg.connections")}
      actions={
        <Button variant="outline" onClick={() => setEditing(null)}>
          <PlusIcon data-icon="inline-start" />
          {t("wg.createLink")}
        </Button>
      }
    >
      <EntityDescription entity="connection" />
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
          label={t("wg.source")}
          value={query.source}
          items={(
            [
              "all",
              "manual",
              "automatic",
              "external",
            ] as ConnectionSourceFilter[]
          ).map((value) => ({
            value,
            label: value === "all" ? t("wg.all") : sourceLabel(value),
          }))}
          onChange={(source) => update({ ...query, source })}
        />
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
        <InterfacePicker
          label={t("wg.node")}
          value={query.node}
          members={members}
          onChange={(node) => update({ ...query, node })}
        />
      </ListFilterLayout>
      <ExpandableTable
        caption={t("wg.connections")}
        rows={rows}
        getRowId={(row) => row.pair.id}
        getRowGroup={(row) =>
          directions(row.pair).map((direction) => ({
            pair: row.pair,
            direction,
          }))
        }
        sharedColumns={["source", "used", "actions"]}
        rowLabel={({ direction }) =>
          t("wg.pairDetails", {
            local: memberName(member(direction.localId)),
            peer: memberName(member(direction.peerId)),
          })
        }
        empty={
          <ListEmpty
            filtered={
              !!query.keyword ||
              query.source !== "all" ||
              query.kind !== "all" ||
              !!query.node
            }
            title={t("wg.emptyConnections")}
            description={t("wg.emptyConnectionsHint")}
            noMatchTitle={t("wg.noMatchingConnections")}
            onClearFilters={() =>
              update({
                ...query,
                page: 1,
                keyword: "",
                source: "all",
                kind: "all",
                node: 0,
              })
            }
          />
        }
        sort={query.sort}
        sortFields={listSortFields.connections}
        onSortChange={(sort) => update({ ...query, page: 1, sort })}
        columns={[
          {
            id: "local",
            header: t("wg.node"),
            className: "w-px",
            sortField: "local",
            cell: ({ direction }) => (
              <InterfaceName
                config={member(direction.localId)}
                id={direction.localId}
              />
            ),
          },
          {
            id: "peer",
            header: t("wg.peer"),
            className: "w-px",
            sortField: "peer",
            cell: ({ direction }) => (
              <InterfaceName
                config={member(direction.peerId)}
                id={direction.peerId}
              />
            ),
          },
          {
            id: "source",
            header: t("wg.source"),
            className: "w-px",
            cell: ({ pair }) => sourceLabel(pair.source),
          },
          {
            id: "used",
            header: t("wg.inUse"),
            className: "w-px",
            cell: ({ pair }) => (
              <StatusBadge tone={pair.used ? "success" : "neutral"}>
                {t(pair.used ? "wg.inUse" : "wg.unused")}
              </StatusBadge>
            ),
          },
          {
            id: "endpoint",
            header: t("entities.endpoint.name"),
            cell: ({ direction }) => (
              <div className="flex min-w-64 flex-col text-ui">
                <span className="flex gap-2">
                  <span className="w-8 shrink-0 color-muted">
                    {t("wg.configured")}
                  </span>
                  <span
                    className="max-w-80 truncate"
                    title={endpointURI(direction.saved?.toEndpoint)}
                  >
                    {direction.saved?.toEndpoint
                      ? endpointURI(direction.saved.toEndpoint)
                      : t("wg.autoEndpoint")}
                  </span>
                </span>
                <span className="flex gap-2">
                  <span className="w-8 shrink-0 color-muted">
                    {t("wg.actual")}
                  </span>
                  <span
                    className="max-w-80 truncate"
                    title={direction.observed?.runtimeEndpoint}
                  >
                    {direction.observed?.runtimeEndpoint ?? "—"}
                  </span>
                </span>
              </div>
            ),
          },
          {
            id: "transport",
            header: t("wg.transport"),
            className: "w-px",
            cell: ({ direction }) =>
              direction.observed?.activeTransport.toUpperCase() ||
              t("wg.unknown"),
          },
          {
            id: "latency",
            header: t("wg.latency"),
            className: "w-px",
            cell: ({ direction }) => connectionLatency(direction.observed),
          },
          {
            id: "up",
            header: t("wg.upBandwidth"),
            className: "w-px",
            cell: ({ direction }) => {
              const link =
                direction.planned ?? direction.observed ?? direction.saved
              return link ? `${link.upBandwidthMbps} Mbps` : "—"
            },
          },
          {
            id: "down",
            header: t("wg.downBandwidth"),
            className: "w-px",
            cell: ({ direction }) => {
              const link =
                direction.planned ?? direction.observed ?? direction.saved
              return link ? `${link.downBandwidthMbps} Mbps` : "—"
            },
          },
          {
            id: "rate",
            header: t("wg.rate"),
            className: "w-px",
            cell: ({ direction }) =>
              direction.observed
                ? `${(direction.observed.rateBps / 1e6).toFixed(2)} Mbps`
                : "—",
          },
          {
            id: "routes",
            header: t("wg.routeCount"),
            className: "w-px",
            cell: ({ direction }) => direction.planned?.routes.length ?? "—",
          },
          {
            id: "id",
            header: "ID",
            className: "w-px",
            cell: ({ direction }) =>
              direction.saved?.uuid ? (
                <DataTableId value={direction.saved.uuid} />
              ) : (
                "—"
              ),
          },
          {
            id: "actions",
            header: t("wg.actions"),
            className: "w-px",
            cell: ({ pair }) =>
              manual(pair) ? (
                <DataTableActions label={t("wg.actions")}>
                  <DropdownMenuGroup>
                    <DropdownMenuItem onClick={() => setEditing(manual(pair))}>
                      {t("wg.edit")}
                    </DropdownMenuItem>
                  </DropdownMenuGroup>
                  <DropdownMenuSeparator />
                  <DropdownMenuGroup>
                    <DropdownMenuItem
                      variant="destructive"
                      onClick={() => setDeleting(pair)}
                    >
                      {t("common.actions.delete")}
                    </DropdownMenuItem>
                  </DropdownMenuGroup>
                </DataTableActions>
              ) : (
                "—"
              ),
          },
        ]}
        renderDetails={({ pair, direction }) => (
          <ConnectionDetails
            key={direction.localId}
            pair={pair}
            localInterfaceId={direction.localId}
            members={members}
          />
        )}
      />
      <DataTablePagination
        total={BigInt(filtered.length)}
        page={page}
        pageSize={query.pageSize}
        onPageChange={(page) => update({ ...query, page })}
        onPageSizeChange={(pageSize) => update({ ...query, pageSize, page: 1 })}
      />
      {editing !== undefined && (
        <LinkEditor
          members={members}
          saved={editing ?? undefined}
          localId={interfaceId || query.node}
          onClose={() => setEditing(undefined)}
        />
      )}
      <DeleteImpactDialog
        open={!!deleting}
        title={t("wg.deleteLink", {
          name: deleting ? linkName(deleting) : "",
        })}
        description={t("wg.linkDeleteHelp")}
        changes={
          deleting
            ? deleting.directions.map((direction) => ({
                label: t("wg.node"),
                before: memberName(member(direction.localId)),
                after: "—",
              }))
            : []
        }
        impact={deleteImpact}
        pending={mutation.isPending}
        onOpenChange={(open) => {
          if (!open) setDeleting(undefined)
        }}
        // 失败由 DeleteImpactDialog 显示在弹窗内
        onDelete={async () => {
          const link = deleting && manual(deleting)
          if (!deleting || !link) return
          const name = linkName(deleting)
          await mutation.mutateAsync({ action: "deleteLink", id: link.uuid })
          setDeleting(undefined)
          notifySuccess(t("edit.deleted", { name }))
        }}
      />
    </OverviewSection>
  )
}
