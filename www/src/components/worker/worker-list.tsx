import { DataTableActions } from "@/components/base/data-table-actions"
import { useState } from "react"
import { Link, useLocation, useSearchParams } from "react-router"
import { useTranslation } from "react-i18next"
import {
  useIsMutating,
  useMutation,
  useQuery,
  useQueryClient,
} from "@tanstack/react-query"
import { RefreshCwIcon } from "lucide-react"
import { entityIcons } from "@/lib/entity-icons"
import {
  workerAgentListOptions,
  workerListOptions,
  workerMutationKey,
  workerMutationOptions,
} from "@/lib/query/worker"
import type { Worker } from "@/lib/pb/common"
import { RemoveWorkerRequest } from "@/lib/pb/api_worker"
import { usePageVisible } from "@/lib/query/visibility"
import {
  clampListPage,
  listSortFields,
  readListQuery,
  sortListRows,
  writeListQuery,
} from "@/lib/list-query"
import { useClampListPage } from "@/hooks/use-clamp-list-page"
import { updateOverflowTitle } from "@/lib/utils"
import { DataTable, DataTableId } from "@/components/base/data-table"
import { DataTablePagination } from "@/components/base/data-table-pagination"
import { ListEmpty } from "@/components/base/list-empty"
import { ListSearch } from "@/components/base/list-search"
import { ListFilterLayout } from "@/components/base/list-filter-layout"
import { EntityDescription } from "@/components/base/entity-description"
import { Button } from "@/components/ui/button"
import {
  DropdownMenuGroup,
  DropdownMenuItem,
  DropdownMenuSeparator,
} from "@/components/ui/dropdown-menu"
import { notifySuccess } from "@/lib/notify"
import { WorkerDeleteDialog } from "./worker-delete"
import { WorkerResourceIndicators } from "./worker-resources"
import { useWorkerDeployments, useWorkerServices } from "./worker-data"
import { readServiceEntry } from "@/lib/service-url"
import {
  getServiceAccessPoints,
  getServiceRuntimeStatus,
} from "@/lib/service-runtime"
import { ResourceStatusBadge } from "@/components/base/status-badge"
import { getRequestErrorMessage } from "@/lib/api/request"
import { RuntimeGraphField } from "@/components/base/runtime-graph"

export function WorkerDeploymentIndicators({
  worker,
  active,
}: {
  worker: Worker
  active: boolean
}) {
  const { t } = useTranslation()
  const nodes = useWorkerDeployments(worker, active)
  return (
    <WorkerResourceIndicators
      title={t("worker.deployments")}
      emptyLabel={t("worker.noNodes")}
      icon={<entityIcons.node />}
      entries={nodes.map((node) => ({
        id: node.id,
        status: node.status,
        description: (
          <>
            <span>
              {t("worker.nodeLabel", { name: node.agent?.name ?? node.id })}
            </span>
            <ResourceStatusBadge status={node.status} />
            <span className="text-ui color-muted">
              {t("worker.appliedTarget", {
                applied: String(node.report?.runtime?.appliedVersion ?? "—"),
                target: String(worker.version),
              })}
            </span>
          </>
        ),
      }))}
    />
  )
}
function WorkerIngressIndicators({
  worker,
  active,
}: {
  worker: Worker
  active: boolean
}) {
  const { t } = useTranslation()
  const [open, setOpen] = useState(false)
  const services = useWorkerServices(worker.workerId!, active && open)
  const summary = useQuery({
    ...workerListIngress(worker.workerId!),
    enabled: active,
  })
  return (
    <WorkerResourceIndicators
      title={t("worker.ingresses")}
      icon={<entityIcons.service />}
      emptyLabel={
        summary.isError
          ? t("common.errors.title")
          : summary.isPending
            ? t("common.loading")
            : t("worker.unpublished")
      }
      onOpenChange={setOpen}
      entries={(summary.data?.proxies ?? []).map((proxy) => {
        const resource = services.services.find(
          (entry) => entry.proxy.frpClientProxyId === proxy.frpClientProxyId
        )
        const status = getServiceRuntimeStatus(resource?.display)
        return {
          id: proxy.frpClientProxyId,
          status,
          description: (
            <div className="flex min-w-0 flex-col gap-2">
              <RuntimeGraphField label={t("service.title")}>
                {proxy.name}
              </RuntimeGraphField>
              <RuntimeGraphField label={t("service.status")}>
                {resource?.display ? (
                  <ResourceStatusBadge status={status} inline />
                ) : (
                  <span className="text-ui color-muted">
                    {t(services.loading ? "common.loading" : "common.unknown")}
                  </span>
                )}
                {services.error && (
                  <p className="text-ui wrap-anywhere color-destructive">
                    {getRequestErrorMessage(services.error, t)}
                  </p>
                )}
              </RuntimeGraphField>
              <RuntimeGraphField label={t("ingress.title")}>
                {resource?.server?.name ?? t("common.unknown")}
              </RuntimeGraphField>
              <RuntimeGraphField label={t("agent.title")}>
                {resource?.agent?.name ?? t("common.unknown")}
              </RuntimeGraphField>
              <RuntimeGraphField label={t("connector.title")}>
                {resource?.client?.name ?? t("common.unknown")}
              </RuntimeGraphField>
              <RuntimeGraphField label={t("service.publicURL")}>
                {getServiceAccessPoints(
                  proxy,
                  resource?.server,
                  resource?.display?.proxyStatus
                )
                  .map((p) => p.text)
                  .join(", ") || t("common.unknown")}
              </RuntimeGraphField>
              {resource?.server && (
                <RuntimeGraphField label={t("ingress.fields.vhostHTTPPort")}>
                  {readServiceEntry(resource.server).httpPort ?? "—"}
                </RuntimeGraphField>
              )}
            </div>
          ),
        }
      })}
    />
  )
}
import { workerIngressOptions as workerListIngress } from "@/lib/query/worker"

function WorkerActions({ worker, href }: { worker: Worker; href: string }) {
  const { t } = useTranslation()
  const client = useQueryClient()
  const mutation = useMutation(workerMutationOptions(client, worker.workerId!))
  const mutationKey = workerMutationKey(worker.workerId!)
  const pending = useIsMutating({ mutationKey }) > 0
  const [deleting, setDeleting] = useState(false)
  // 失败由 DeleteImpactDialog 显示在弹窗内
  async function remove() {
    if (client.isMutating({ mutationKey })) return
    await mutation.mutateAsync({
      action: "delete",
      request: RemoveWorkerRequest.create({
        workerId: worker.workerId,
        expectedVersion: worker.version,
      }),
    })
    setDeleting(false)
    notifySuccess(t("edit.deleted", { name: worker.name }))
  }
  return (
    <>
      <DataTableActions label={t("worker.actions", { name: worker.name })}>
        <DropdownMenuGroup>
          <DropdownMenuItem render={<Link to={href} />}>
            {t("worker.details")}
          </DropdownMenuItem>
        </DropdownMenuGroup>
        <DropdownMenuSeparator />
        <DropdownMenuGroup>
          <DropdownMenuItem
            variant="destructive"
            disabled={pending}
            onClick={() => setDeleting(true)}
          >
            {t("common.actions.delete")}
          </DropdownMenuItem>
        </DropdownMenuGroup>
      </DataTableActions>
      <WorkerDeleteDialog
        worker={worker}
        open={deleting}
        pending={pending}
        onDelete={remove}
        onOpenChange={setDeleting}
      />
    </>
  )
}

export function WorkerList({
  agentId,
  active = true,
  queryPrefix = "",
}: {
  agentId?: string
  active?: boolean
  queryPrefix?: string
}) {
  const { t } = useTranslation()
  const location = useLocation()
  const [params, setParams] = useSearchParams()
  const query = readListQuery(params, queryPrefix, listSortFields.workers)
  const visible = usePageVisible() && active
  const list = useQuery({
    ...workerListOptions(query),
    enabled: visible && !agentId,
  })
  const scoped = useQuery({
    ...workerAgentListOptions(agentId ?? ""),
    enabled: visible && !!agentId,
  })
  const allRows = scoped.data
    ? sortListRows(
        scoped.data.filter((worker) =>
          (worker.name + " " + worker.workerId)
            .toLowerCase()
            .includes(query.keyword.toLowerCase())
        ),
        query.sort,
        {
          name: (worker) => worker.name ?? "",
          id: (worker) => worker.workerId!,
          fields: {
            name: (worker) => worker.name ?? "",
            version: (worker) => worker.version,
          },
        }
      )
    : undefined
  // 节点详情里的列表在前端分页，页码超出时显示最后一页；独立列表由服务端分页，超出时改 URL
  const page = agentId
    ? clampListPage(query.page, allRows?.length ?? 0, query.pageSize)
    : query.page
  useClampListPage({
    query,
    prefix: queryPrefix,
    total: list.data?.total,
    settled: !agentId && visible && list.isSuccess && !list.isFetching,
  })
  const rows = agentId
    ? allRows?.slice((page - 1) * query.pageSize, page * query.pageSize)
    : list.data?.workers
  const total = BigInt(
    agentId ? (allRows?.length ?? 0) : (list.data?.total ?? 0)
  )
  const state = agentId ? scoped : list
  const returnTo = location.pathname + location.search
  const href = (worker: Worker) =>
    `/workers/detail?id=${encodeURIComponent(worker.workerId!)}&returnTo=${encodeURIComponent(returnTo)}`
  const update = (next: typeof query) =>
    setParams((previous) => writeListQuery(previous, next, queryPrefix))
  return (
    <div className="flex min-w-0 flex-col gap-4">
      {agentId && <EntityDescription entity="worker" />}
      <ListFilterLayout
        actions={
          <Button
            variant="outline"
            disabled={state.isFetching}
            onClick={() => void state.refetch()}
          >
            <RefreshCwIcon data-icon="inline-start" />
            {t(
              agentId ? "common.actions.refreshList" : "common.actions.refresh"
            )}
          </Button>
        }
      >
        <form
          onSubmit={(event) => {
            event.preventDefault()
            const keyword = String(
              new FormData(event.currentTarget).get("keyword") ?? ""
            ).trim()
            update({ ...query, keyword, page: 1 })
          }}
        >
          <ListSearch
            keyword={query.keyword}
            aria-label={t("worker.search")}
            placeholder={t("worker.search")}
            searchDisabled={state.isFetching}
            onClear={() => update({ ...query, keyword: "", page: 1 })}
          />
        </form>
      </ListFilterLayout>
      <DataTable
        caption={t("worker.title")}
        getRowId={(worker: Worker) => worker.workerId!}
        result={
          state.error
            ? { state: "error", error: state.error, rows }
            : rows
              ? { state: "ready", rows }
              : { state: "loading" }
        }
        sort={query.sort}
        sortFields={listSortFields.workers}
        onSortChange={(sort) => update({ ...query, page: 1, sort })}
        onRetry={() => void state.refetch()}
        empty={
          <ListEmpty
            filtered={!!query.keyword}
            title={t("worker.empty")}
            description={t("worker.emptyHint")}
            noMatchTitle={t("worker.noResults")}
            onClearFilters={() => update({ ...query, keyword: "", page: 1 })}
          />
        }
        columns={[
          {
            id: "name",
            header: t("worker.name"),
            className: "w-px",
            sortField: "name",
            cell: (worker) => (
              <Link
                className="block max-w-56 truncate text-link"
                onMouseEnter={updateOverflowTitle}
                onFocus={updateOverflowTitle}
                to={href(worker)}
              >
                {worker.name}
              </Link>
            ),
          },
          {
            id: "nodes",
            header: t("worker.deployments"),
            cell: (worker) => (
              <WorkerDeploymentIndicators worker={worker} active={visible} />
            ),
          },
          {
            id: "ingresses",
            header: t("worker.ingresses"),
            cell: (worker) => (
              <WorkerIngressIndicators worker={worker} active={visible} />
            ),
          },
          {
            id: "version",
            header: t("worker.version"),
            sortField: "version",
            cell: (worker) => String(worker.version),
          },
          {
            id: "entry",
            header: t("worker.entry"),
            cell: (worker) => worker.codeEntry,
          },
          {
            id: "id",
            header: "ID",
            className: "w-px",
            cell: (worker) => <DataTableId value={worker.workerId!} />,
          },
          {
            id: "actions",
            header: t("worker.actionsColumn"),
            className: "w-px",
            cell: (worker) => (
              <WorkerActions worker={worker} href={href(worker)} />
            ),
          },
        ]}
      />
      <DataTablePagination
        total={total}
        page={page}
        pageSize={query.pageSize}
        disabled={state.isFetching}
        onPageChange={(page) => update({ ...query, page })}
        onPageSizeChange={(pageSize) => update({ ...query, pageSize, page: 1 })}
      />
    </div>
  )
}
