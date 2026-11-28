import { Link } from "react-router"
import { useTranslation } from "react-i18next"
import { entityIcons } from "@/lib/entity-icons"
import type { WireGuardConfig } from "@/lib/pb/types_wg"
import type { AgentInfo } from "@/lib/pb/types_agent"
import { memberName } from "@/lib/wireguard-connections"
import {
  getInterfaceRuntimeStatus,
  getInterfaceRuntimeSummary,
} from "@/lib/wireguard-runtime"
import {
  RuntimeGraphNode,
  RuntimeGraphField,
} from "@/components/base/runtime-graph"
import { ResourceStatusBadge } from "@/components/base/status-badge"

type InterfaceGraphProps = {
  config: WireGuardConfig
  agent: AgentInfo
  active: boolean
}

export function InterfaceGraphNode({
  config,
  agent,
  active,
  to,
}: InterfaceGraphProps & { to: string }) {
  const { t } = useTranslation()
  const summary = getInterfaceRuntimeSummary(config, agent.connection, !active)
  return (
    <RuntimeGraphNode
      icon={entityIcons.interface}
      label={t("wg.interfaces")}
      name={config.interfaceName || memberName(config)}
      to={to}
      status={getInterfaceRuntimeStatus(summary, agent.connection)}
    />
  )
}

export function InterfaceGraphDetails({
  config,
  agent,
  active,
}: InterfaceGraphProps) {
  const { t } = useTranslation()
  const summary = getInterfaceRuntimeSummary(config, agent.connection, !active)
  return (
    <div className="flex min-w-0 flex-col gap-2">
      <RuntimeGraphField label={t("wg.network")}>
        <Link
          className="text-link"
          to={`/wireguard/networks/detail?id=${encodeURIComponent(config.networkUuid)}`}
        >
          {config.networkName || t("common.unknown")}
        </Link>
      </RuntimeGraphField>
      <RuntimeGraphField label={t("wg.address")}>
        {config.localAddress || "—"}
      </RuntimeGraphField>
      <RuntimeGraphField label={t("wg.listenPort")}>
        {config.listenPort || "—"}
      </RuntimeGraphField>
      <RuntimeGraphField label={t("wg.interfaceStatus")}>
        <ResourceStatusBadge
          status={getInterfaceRuntimeStatus(summary, agent.connection)}
        />
      </RuntimeGraphField>
      <RuntimeGraphField label={t("wg.peers")}>
        {summary ? `${summary.connectedPeers} / ${summary.peerCount}` : "—"}
      </RuntimeGraphField>
    </div>
  )
}
