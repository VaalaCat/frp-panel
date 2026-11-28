import { getReturnTarget } from "@/lib/return-path"
import { useEffect, useState } from "react"
import { Link, useLocation, useNavigate, useSearchParams } from "react-router"
import { useTranslation } from "react-i18next"
import { useStore } from "@nanostores/react"
import { $session } from "@/lib/api/session"
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query"
import { PlusIcon, RefreshCwIcon } from "lucide-react"
import { Network } from "@/lib/pb/types_wg"
import {
  networkListOptions,
  wireguardMutationOptions,
} from "@/lib/query/wireguard"
import { useDeleteImpact } from "@/lib/query/delete-impact"
import { listSortFields, readListQuery, writeListQuery } from "@/lib/list-query"
import { useClampListPage } from "@/hooks/use-clamp-list-page"
import { PageLayout } from "@/components/base/page-layout"
import { EntityDescription } from "@/components/base/entity-description"
import { DataTable, DataTableId } from "@/components/base/data-table"
import { DataTableActions } from "@/components/base/data-table-actions"
import { DataTablePagination } from "@/components/base/data-table-pagination"
import { ListEmpty } from "@/components/base/list-empty"
import { ListSearch } from "@/components/base/list-search"
import { ListFilterLayout } from "@/components/base/list-filter-layout"
import { DeleteImpactDialog } from "@/components/base/delete-impact-dialog"
import { notifySuccess } from "@/lib/notify"
import type { CreateNetworkResponse } from "@/lib/pb/api_wg"
import { Button } from "@/components/ui/button"
import {
  DropdownMenuGroup,
  DropdownMenuItem,
  DropdownMenuSeparator,
} from "@/components/ui/dropdown-menu"
import { updateOverflowTitle } from "@/lib/utils"
import { NetworkEditor } from "./network-editor"

export function NetworkDelete({
  network,
  onDeleted,
  onClose,
}: {
  network: Network
  onDeleted(): void
  onClose(): void
}) {
  const { t } = useTranslation()
  const client = useQueryClient()
  const mutation = useMutation(wireguardMutationOptions(client))
  const impact = useDeleteImpact({ kind: "wgNetwork", id: network.uuid })
  return (
    <DeleteImpactDialog
      open
      title={t("wg.deleteNetworkTitle", { name: network.name })}
      description={t("wg.networkDeleteHelp")}
      impact={impact}
      pending={mutation.isPending}
      onOpenChange={(open) => {
        if (!open) onClose()
      }}
      onDelete={async () => {
        if (mutation.isPending) return
        await mutation.mutateAsync({
          action: "deleteNetwork",
          id: network.uuid,
        })
        notifySuccess(t("edit.deleted", { name: network.name }))
        onDeleted()
      }}
    />
  )
}
export function NetworkList() {
  const { t } = useTranslation()
  const location = useLocation()
  const returnTo = encodeURIComponent(location.pathname + location.search)
  const [params, setParams] = useSearchParams()
  const query = readListQuery(params, "", listSortFields.networks)
  const list = useQuery(networkListOptions(query))
  useClampListPage({
    query,
    total: list.data?.total,
    settled: list.isSuccess && !list.isFetching,
  })
  const [deleting, setDeleting] = useState<Network>()
  const change = (next: typeof query) =>
    setParams((previous) => writeListQuery(previous, next))
  return (
    <PageLayout
      title={t("wg.title")}
      description={<EntityDescription entity="network" />}
      actions={
        <Button
          nativeButton={false}
          render={
            <Link to={`/wireguard/networks/create?returnTo=${returnTo}`} />
          }
        >
          <PlusIcon data-icon="inline-start" />
          {t("wg.create")}
        </Button>
      }
      toolbar={
        <ListFilterLayout
          actions={
            <Button
              variant="outline"
              disabled={list.isFetching}
              onClick={() => void list.refetch()}
            >
              <RefreshCwIcon data-icon="inline-start" />
              {t("wg.refresh")}
            </Button>
          }
        >
          <form
            onSubmit={(event) => {
              event.preventDefault()
              change({
                ...query,
                page: 1,
                keyword: String(
                  new FormData(event.currentTarget).get("keyword") ?? ""
                ),
              })
            }}
          >
            <ListSearch
              keyword={query.keyword}
              placeholder={t("wg.name")}
              aria-label={t("common.actions.search")}
              onClear={() => change({ ...query, page: 1, keyword: "" })}
            />
          </form>
        </ListFilterLayout>
      }
    >
      <DataTable
        caption={t("wg.networks")}
        getRowId={(network) => String(network.uuid)}
        result={
          list.error
            ? { state: "error", error: list.error, rows: list.data?.networks }
            : list.data
              ? { state: "ready", rows: list.data.networks }
              : { state: "loading" }
        }
        sort={query.sort}
        sortFields={listSortFields.networks}
        onSortChange={(sort) => change({ ...query, page: 1, sort })}
        onRetry={() => void list.refetch()}
        empty={
          <ListEmpty
            filtered={!!query.keyword}
            title={t("wg.emptyNetworks")}
            description={t("wg.emptyNetworksHint")}
            noMatchTitle={t("wg.noMatchingNetworks")}
            onClearFilters={() => change({ ...query, page: 1, keyword: "" })}
          />
        }
        columns={[
          {
            id: "name",
            header: t("wg.name"),
            className: "w-px",
            sortField: "name",
            cell: (network) => (
              <Link
                className="inline-block max-w-48 truncate align-middle text-link"
                onMouseEnter={updateOverflowTitle}
                onFocus={updateOverflowTitle}
                to={`/wireguard/networks/detail?id=${network.uuid}&returnTo=${returnTo}`}
              >
                {network.name}
              </Link>
            ),
          },
          {
            id: "cidr",
            header: t("wg.cidr"),
            className: "w-px",
            cell: (network) => network.cidr,
          },
          {
            id: "acl",
            header: t("wg.acl"),
            cell: (network) => network.acl?.acls.length ?? 0,
          },
          {
            id: "id",
            header: "ID",
            className: "w-px",
            cell: (network) => <DataTableId value={String(network.uuid)} />,
          },
          {
            id: "actions",
            header: t("wg.actions"),
            className: "w-px",
            cell: (network) => (
              <DataTableActions label={t("wg.actions")}>
                <DropdownMenuGroup>
                  <DropdownMenuItem
                    render={
                      <Link
                        to={`/wireguard/networks/detail?id=${network.uuid}&returnTo=${returnTo}`}
                      />
                    }
                  >
                    {t("wg.details")}
                  </DropdownMenuItem>
                  <DropdownMenuItem
                    render={
                      <Link
                        to={`/wireguard/networks/detail?id=${network.uuid}&tab=configuration&returnTo=${returnTo}`}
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
                    onClick={() => setDeleting(network)}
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
        total={BigInt(list.data?.total ?? 0)}
        page={query.page}
        pageSize={query.pageSize}
        disabled={list.isFetching}
        onPageChange={(page) => change({ ...query, page })}
        onPageSizeChange={(pageSize) => change({ ...query, pageSize, page: 1 })}
      />
      {deleting && (
        <NetworkDelete
          network={deleting}
          onClose={() => setDeleting(undefined)}
          onDeleted={() => setDeleting(undefined)}
        />
      )}
    </PageLayout>
  )
}
export function NetworkCreate() {
  const { user } = useStore($session)
  return <NetworkCreateContent key={`${user?.tenantID}:${user?.userID}`} />
}

function NetworkCreateContent() {
  const [params] = useSearchParams()
  const back = getReturnTarget(params.get("returnTo"), "/wireguard")
  const { t } = useTranslation()
  const navigate = useNavigate()
  const client = useQueryClient()
  const mutation = useMutation(wireguardMutationOptions(client))
  const [createdTarget, setCreatedTarget] = useState<string>()
  useEffect(() => {
    if (createdTarget) void navigate(createdTarget)
  }, [createdTarget, navigate])
  return (
    <PageLayout
      title={t("wg.createNetwork")}
      back={back}
      actions={
        <Button
          type="submit"
          form="network-editor"
          disabled={mutation.isPending}
        >
          <PlusIcon data-icon="inline-start" />
          {t("wg.create")}
        </Button>
      }
    >
      <NetworkEditor
        guard={!createdTarget}
        pending={mutation.isPending}
        onSubmit={async (network) => {
          const response = await mutation.mutateAsync({
            action: "createNetwork",
            network,
          })
          const created = (response as CreateNetworkResponse).network
          notifySuccess(
            t("edit.created", { name: created?.name ?? network.name })
          )
          setCreatedTarget(
            created?.uuid
              ? `/wireguard/networks/detail?id=${encodeURIComponent(created.uuid)}&returnTo=${encodeURIComponent(back.to)}`
              : back.to
          )
          return network
        }}
      />
    </PageLayout>
  )
}
