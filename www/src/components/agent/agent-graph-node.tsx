import { useLocation } from "react-router"
import { useTranslation } from "react-i18next"
import { entityIcons } from "@/lib/entity-icons"
import type { AgentInfo } from "@/lib/pb/types_agent"
import { getAgentConnectionStatus } from "@/lib/agent-connection"
import { desiredStateKey, statusLines } from "@/lib/resource-status"
import { useGraphAgent } from "@/lib/query/agent"
import {
  RuntimeGraphHost,
  RuntimeGraphDot,
  RuntimeGraphField,
} from "@/components/base/runtime-graph"
import { RequestError } from "@/components/base/request-error"
import { ResourceStatusBadge } from "@/components/base/status-badge"

export function AgentGraphName({
  agentId,
  active,
  known,
}: {
  agentId?: string
  active: boolean
  known?: AgentInfo
}) {
  const { t } = useTranslation()
  const { agent } = useGraphAgent(agentId, active, known)
  return agent?.name || t(agentId ? "common.unknown" : "runtimeGraph.external")
}

export function AgentGraphHost({
  agentId,
  active,
  known,
  unknown,
  selected,
}: {
  agentId?: string
  active: boolean
  known?: AgentInfo
  unknown?: boolean
  selected?: boolean
}) {
  const { t } = useTranslation()
  const location = useLocation()
  const { agent, error, fresh } = useGraphAgent(agentId, active, known)
  const status = getAgentConnectionStatus(fresh ? agent : undefined)
  const description = [
    ...statusLines(status, t),
    !fresh && t("agent.runtime.lastKnown"),
    error?.message,
  ]
    .filter(Boolean)
    .join(" · ")
  return (
    <RuntimeGraphHost
      icon={agentId ? entityIcons.node : undefined}
      name={
        agent?.name ||
        t(agentId || unknown ? "common.unknown" : "runtimeGraph.external")
      }
      to={
        agentId
          ? `/agents/detail?id=${encodeURIComponent(agentId)}&returnTo=${encodeURIComponent(location.pathname + location.search)}`
          : undefined
      }
      selected={selected}
      status={
        agentId ? (
          <>
            <RuntimeGraphDot
              tone={status.tone}
              confirmed={status.confirmed}
              description={description}
            />
            <span className="text-ui" data-status-tone={status.tone}>
              {t(status.labelKey)}
            </span>
          </>
        ) : (
          <span className="text-ui">
            {t(
              unknown ? "runtimeGraph.unresolved" : "runtimeGraph.independent"
            )}
          </span>
        )
      }
    />
  )
}

export function AgentGraphDetails({
  agentId,
  active,
  known,
  unknown,
}: {
  agentId?: string
  active: boolean
  known?: AgentInfo
  unknown?: boolean
}) {
  const { t } = useTranslation()
  const { agent, error, fresh } = useGraphAgent(agentId, active, known)
  return (
    <div className="flex min-w-0 flex-col gap-2">
      <RuntimeGraphField label={t("runtimeGraph.node")}>
        {unknown ? (
          t("common.unknown")
        ) : (
          <AgentGraphName agentId={agentId} active={active} known={known} />
        )}
      </RuntimeGraphField>
      {agent && (
        <>
          <RuntimeGraphField label={t("agent.columns.desiredState")}>
            {t(desiredStateKey(agent.desiredState))}
          </RuntimeGraphField>
          <RuntimeGraphField label={t("runtimeGraph.controlConnection")}>
            <ResourceStatusBadge
              status={getAgentConnectionStatus(fresh ? agent : undefined)}
            />
          </RuntimeGraphField>
        </>
      )}
      {!!error && <RequestError error={error} />}
    </div>
  )
}
