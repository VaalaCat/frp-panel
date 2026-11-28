import { DataTableActions } from "@/components/base/data-table-actions"
import { Link } from "react-router"
import { useTranslation } from "react-i18next"
import { DataTable } from "@/components/base/data-table"
import { ResourceStatusBadge } from "@/components/base/status-badge"
import { getAgentConnectionStatus } from "@/lib/agent-connection"
import {
  DropdownMenuGroup,
  DropdownMenuItem,
} from "@/components/ui/dropdown-menu"
import type { useWorkerDeployments } from "./worker-data"
export function WorkerDeployments({
  deployments,
  returnTo,
  pending,
  onRedeploy,
  onInstall,
}: {
  deployments: ReturnType<typeof useWorkerDeployments>
  returnTo: string
  pending: boolean
  onRedeploy: (id: string) => void
  onInstall: (id: string) => void
}) {
  const { t } = useTranslation()
  return (
    <DataTable
      caption={t("worker.deployments")}
      getRowId={(node) => node.id}
      result={{ state: "ready", rows: deployments }}
      empty={t("worker.noNodes")}
      columns={[
        {
          id: "node",
          header: t("service.node"),
          className: "w-px",
          cell: (node) => (
            <Link
              className="block max-w-56 truncate text-link"
              to={`/agents/detail?id=${encodeURIComponent(node.id)}&returnTo=${encodeURIComponent(returnTo)}`}
            >
              {node.agent?.name ?? node.id}
            </Link>
          ),
        },
        {
          id: "connection",
          header: t("worker.connectionColumn"),
          cell: (node) => (
            <ResourceStatusBadge
              status={getAgentConnectionStatus(
                node.agentError ? undefined : node.agent
              )}
            />
          ),
        },
        {
          id: "status",
          header: t("worker.statusColumn"),
          cell: (node) => <ResourceStatusBadge status={node.status} />,
        },
        {
          id: "applied",
          header: t("common.appliedConfigVersion"),
          cell: (node) => String(node.report?.runtime?.appliedVersion ?? "—"),
        },
        {
          id: "actions",
          header: t("worker.actionsColumn"),
          className: "w-px",
          cell: (node) => (
            <DataTableActions
              label={t("worker.actions", { name: node.agent?.name ?? node.id })}
            >
              <DropdownMenuGroup>
                {(["terminal", "logs"] as const).map((kind) => (
                  <DropdownMenuItem
                    key={kind}
                    disabled={
                      !!node.agentError || !node.agent?.connection?.online
                    }
                    title={
                      node.agent?.connection?.online
                        ? undefined
                        : t("worker.offlineAction")
                    }
                    render={
                      <Link
                        to={`/debug?agentId=${encodeURIComponent(node.id)}&type=${kind}`}
                      />
                    }
                  >
                    {t(
                      kind === "terminal"
                        ? "debug.terminal.title"
                        : "debug.logs.title"
                    )}
                  </DropdownMenuItem>
                ))}
                <DropdownMenuItem
                  disabled={
                    pending ||
                    !!node.agentError ||
                    !node.agent?.connection?.online
                  }
                  title={
                    !node.agent?.connection?.online
                      ? t("worker.offlineAction")
                      : undefined
                  }
                  onClick={() => onRedeploy(node.id)}
                >
                  {t("worker.redeploy")}
                </DropdownMenuItem>
                <DropdownMenuItem
                  disabled={
                    pending ||
                    !!node.agentError ||
                    !node.agent?.connection?.online
                  }
                  title={
                    !node.agent?.connection?.online
                      ? t("worker.offlineAction")
                      : undefined
                  }
                  onClick={() => onInstall(node.id)}
                >
                  {t("worker.install")}
                </DropdownMenuItem>
              </DropdownMenuGroup>
            </DataTableActions>
          ),
        },
      ]}
    />
  )
}
