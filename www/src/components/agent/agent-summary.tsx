import { useTranslation } from "react-i18next"
import { ResourceStatusBadge } from "@/components/base/status-badge"
import { CopyButton } from "@/components/base/copy-button"
import {
  OverviewLayout,
  OverviewSection,
  ResourceDetails,
} from "@/components/base/detail-overview"
import {
  InformationFields,
  InformationField,
} from "@/components/base/basic-information"
import { AgentDesiredState } from "@/lib/pb/types_agent"
import {
  formatAgentLastSeen,
  getAgentConnectionStatus,
} from "@/lib/agent-connection"
import { desiredStateKey } from "@/lib/resource-status"
import type { AgentInfo } from "@/lib/pb/types_agent"
import type { GetAgentStatusResponse } from "@/lib/pb/api_agent"
import { formatTimestamp, formatNumber } from "@/i18n"
import type { Locale } from "@/i18n"

export function AgentSummary({
  agent,
  probe,
}: {
  agent: AgentInfo
  probe?: GetAgentStatusResponse
}) {
  const { t, i18n } = useTranslation()
  const language = i18n.resolvedLanguage as Locale
  const online = agent.connection?.online
  const validProbe =
    online && probe?.connection?.sessionId === agent.connection?.sessionId
      ? probe
      : undefined
  return (
    <>
      <OverviewLayout
        balanced
        aside={
          <OverviewSection title={t("agent.detail.environment")}>
            <InformationFields>
              <InformationField label={t("agent.detail.platform")}>
                {validProbe?.version?.platform || t("common.notReported")}
              </InformationField>
              <InformationField label={t("agent.columns.desiredState")}>
                {t(desiredStateKey(agent.desiredState))}
              </InformationField>
            </InformationFields>
            {agent.desiredState === AgentDesiredState.STOPPED && (
              <p className="text-ui color-muted">
                {t("agent.detail.stoppedHint")}
              </p>
            )}
          </OverviewSection>
        }
      >
        <OverviewSection title={t("agent.detail.controlConnection")}>
          <InformationFields>
            <InformationField label={t("agent.columns.connection")}>
              <ResourceStatusBadge status={getAgentConnectionStatus(agent)} />
            </InformationField>
            <InformationField label={t("agent.detail.latency")}>
              {validProbe
                ? `${formatNumber(validProbe.latencyMs, language)} ms`
                : t("common.notReported")}
            </InformationField>
            <InformationField label={t("agent.detail.address")}>
              {validProbe?.remoteAddress || t("common.notReported")}
            </InformationField>
            <InformationField label={t("agent.detail.connectedAt")}>
              {formatTimestamp(validProbe?.connectedAtMs ?? 0n, language) ??
                t("common.notReported")}
            </InformationField>
            <InformationField label={t("agent.columns.lastSeen")}>
              {formatAgentLastSeen(agent, language, t)}
            </InformationField>
          </InformationFields>
        </OverviewSection>
      </OverviewLayout>
    </>
  )
}

export function AgentResourceDetails({ agent }: { agent: AgentInfo }) {
  const { t, i18n } = useTranslation()
  const language = i18n.resolvedLanguage as Locale
  return (
    <ResourceDetails>
      <InformationFields>
        <InformationField label={t("agent.detail.id")}>
          <div className="flex min-w-0 items-center gap-2">
            <span className="min-w-0 wrap-anywhere">{agent.agentId}</span>
            <CopyButton
              value={agent.agentId}
              label={t("common.actions.copyLabel", {
                label: t("agent.detail.id"),
              })}
            />
          </div>
        </InformationField>
        <InformationField label={t("common.targetConfigVersion")}>
          {formatNumber(agent.version, language)}
        </InformationField>
      </InformationFields>
    </ResourceDetails>
  )
}
