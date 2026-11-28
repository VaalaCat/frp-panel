import { useQuery } from "@tanstack/react-query"
import { useTranslation } from "react-i18next"
import { routeEventsOptions } from "@/lib/query/wireguard"
import { OverviewSection } from "@/components/base/detail-overview"
import { ExpandableTable } from "@/components/base/expandable-table"
import { RequestError } from "@/components/base/request-error"
import { CodeBlock } from "@/components/base/code-block"
import { Skeleton } from "@/components/ui/skeleton"

export function RouteEvents({ networkId }: { networkId: string }) {
  const { t } = useTranslation()
  const query = useQuery(routeEventsOptions(networkId))
  return (
    <OverviewSection title={t("wg.events")}>
      {query.error && (
        <RequestError
          error={query.error}
          onRetry={() => void query.refetch()}
        />
      )}
      {query.isPending ? (
        <Skeleton className="h-32 w-full" />
      ) : (
        <ExpandableTable
          caption={t("wg.events")}
          rows={query.data?.events ?? []}
          getRowId={(event) => String(event.id)}
          rowLabel={(event) =>
            new Date(Number(event.createdAtUnix) * 1000).toLocaleString()
          }
          empty={t("wg.noEvents")}
          columns={[
            {
              id: "time",
              header: t("wg.eventTime"),
              className: "w-px",
              cell: (event) =>
                new Date(Number(event.createdAtUnix) * 1000).toLocaleString(),
            },
            {
              id: "changes",
              header: t("wg.eventChanges"),
              cell: (event) => {
                try {
                  const summary = JSON.parse(event.changeSummaryJson ?? "")
                  return ["added", "removed"].map((kind) => (
                    <div key={kind} className="flex flex-col gap-1">
                      {Array.isArray(summary[kind]) &&
                        summary[kind].map(
                          (
                            edge: { from: number; to: number },
                            index: number
                          ) => (
                            <span key={index}>
                              {t(
                                kind === "added"
                                  ? "wg.eventAdded"
                                  : "wg.eventRemoved"
                              )}{" "}
                              ·{" "}
                              {query.data?.wireguardDisplayNames[edge.from] ||
                                edge.from}{" "}
                              →{" "}
                              {query.data?.wireguardDisplayNames[edge.to] ||
                                edge.to}
                            </span>
                          )
                        )}
                    </div>
                  ))
                } catch {
                  return t("wg.rawRuntime")
                }
              },
            },
            {
              id: "id",
              header: "ID",
              className: "w-px",
              cell: (event) => event.id,
            },
          ]}
          renderDetails={(event) => (
            <CodeBlock
              label={t("wg.events")}
              copyLabel={t("common.actions.copyLabel", {
                label: t("wg.events"),
              })}
              value={JSON.stringify(
                {
                  planHash: event.planHash,
                  changeSummaryJson: event.changeSummaryJson,
                },
                null,
                2
              )}
            />
          )}
        />
      )}
    </OverviewSection>
  )
}
