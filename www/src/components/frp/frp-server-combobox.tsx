import { useState } from "react"
import { useInfiniteQuery, useQueries } from "@tanstack/react-query"
import { Link, useLocation } from "react-router"
import { useTranslation } from "react-i18next"
import { EntityCombobox } from "@/components/base/entity-combobox"
import type { EntitySelection } from "@/components/base/entity-combobox"
import { listFRPServers } from "@/lib/api/frp/server"
import { ListFRPServersRequest } from "@/lib/pb/api_frp"
import { agentNameOptions } from "@/lib/query/agent"
import { frpServerDetailOptions } from "@/lib/query/frp-server"

export function FRPServerCombobox(
  props: EntitySelection & {
    label?: string
    disabled?: boolean
    fieldError?: string
  }
) {
  const { t } = useTranslation()
  const location = useLocation()
  const [keyword, setKeyword] = useState("")
  const [open, setOpen] = useState(false)
  const selected = props.multiple
    ? props.value
    : props.value
      ? [props.value]
      : []
  const search = useInfiniteQuery({
    queryKey: ["frpServers", "combobox", keyword],
    initialPageParam: 1,
    queryFn: ({ pageParam, signal }) =>
      listFRPServers(
        ListFRPServersRequest.create({
          keyword,
          page: pageParam,
          pageSize: 20,
        }),
        { signal }
      ),
    getNextPageParam: (last, _pages, page) =>
      BigInt(page * 20) < last.total ? page + 1 : undefined,
    enabled: open && !props.disabled,
    gcTime: 0,
  })
  const listed = search.data?.pages.flatMap((page) => page.servers) ?? []
  const records = useQueries({
    queries: selected.map((id) => ({
      ...frpServerDetailOptions(id),
      enabled: !listed.some((server) => server.frpServerId === id),
    })),
  })
  const nodeIds = [
    ...new Set(
      [
        ...listed,
        ...records.flatMap((record) =>
          record.data?.server ? [record.data.server] : []
        ),
      ].flatMap((server) => (server.agentId ? [server.agentId] : []))
    ),
  ]
  const nodes = useQueries({
    queries: nodeIds.map((id) => agentNameOptions(id)),
  })
  const nodeNames = new Map(
    nodes.flatMap((record) =>
      record.data ? [[record.data.agentId, record.data.name]] : []
    )
  )
  const options = listed.map((server) => ({
    id: server.frpServerId,
    label: server.name,
    description: server.agentId
      ? (nodeNames.get(server.agentId) ?? server.agentId)
      : t("ingress.external"),
  }))
  const selectedOptions = records.flatMap((record) =>
    record.data?.server
      ? [
          {
            id: record.data.server.frpServerId,
            label: record.data.server.name,
            description: record.data.server.agentId
              ? (nodeNames.get(record.data.server.agentId) ??
                record.data.server.agentId)
              : t("ingress.external"),
          },
        ]
      : []
  )
  return (
    <EntityCombobox
      {...props}
      label={props.label ?? t("service.ingress")}
      placeholder={t(
        props.multiple ? "service.allIngresses" : "service.ingress"
      )}
      options={options}
      selectedOptions={selectedOptions}
      emptyText={t("ingress.empty")}
      emptyAction={
        <Link
          className="text-link"
          to={`/frp/servers/create?returnTo=${encodeURIComponent(location.pathname + location.search)}`}
        >
          {t("ingress.new")}
        </Link>
      }
      selectedDescription={
        !props.multiple
          ? [...options, ...selectedOptions].find(
              (option) => option.id === props.value
            )?.description
          : undefined
      }
      loading={search.isFetching}
      error={
        search.error ||
        records.find((record) => record.error)?.error ||
        nodes.find((record) => record.error)?.error
      }
      hasMore={!!search.hasNextPage}
      onMore={() => {
        void search.fetchNextPage()
      }}
      onRetry={() => {
        void search.refetch()
        for (const record of [...records, ...nodes])
          if (record.error) void record.refetch()
      }}
      onSearch={setKeyword}
      onOpenChange={setOpen}
    />
  )
}
