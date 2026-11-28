import { useLocation } from "react-router"
import { useTranslation } from "react-i18next"
import { desiredStateKey } from "@/lib/resource-status"
import type { FRPClientInfo, FRPServerInfo } from "@/lib/pb/types_frp"
import { useFRPRuntime } from "@/lib/query/frp-runtime"
import { readFRPClientTunnelTarget } from "@/lib/frp-client-config"
import { entityIcons } from "@/lib/entity-icons"
import {
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from "@/components/ui/tooltip"
import { readServiceEntry } from "@/lib/service-url"
import {
  RuntimeGraphNode,
  RuntimeGraphField,
} from "@/components/base/runtime-graph"
import { AgentGraphName } from "@/components/agent/agent-graph-node"
import { RequestError } from "@/components/base/request-error"

function FRPGraphNode({
  instance,
  active,
  selected,
}: {
  instance: FRPClientInfo | FRPServerInfo
  active: boolean
  selected?: boolean
}) {
  const { t } = useTranslation()
  const location = useLocation()
  const client = "frpClientId" in instance
  const id = client ? instance.frpClientId : instance.frpServerId
  const runtime = useFRPRuntime(instance, active)
  return (
    <RuntimeGraphNode
      icon={client ? entityIcons.connector : entityIcons.gateway}
      label={t(client ? "connector.singular" : "service.ingress")}
      name={instance.name || t("common.unknown")}
      selected={selected}
      to={`/frp/${client ? "clients" : "servers"}/detail?id=${encodeURIComponent(id)}&returnTo=${encodeURIComponent(location.pathname + location.search)}`}
      status={runtime.status}
      runtimeHint={[
        ...runtime.diagnostics.filter(
          (message) => !runtime.status.failures.includes(message)
        ),
        runtime.runtimeError?.message,
        runtime.agentError?.message,
        !instance.agentId &&
          t(
            client
              ? "connector.externalRuntimeHint"
              : "ingress.externalRuntimeHint"
          ),
      ]
        .filter(Boolean)
        .join(" · ")}
      indicator={
        client &&
        !instance.frpServerId &&
        !readFRPClientTunnelTarget(instance) ? (
          <Tooltip>
            <TooltipTrigger
              render={<span />}
              tabIndex={0}
              aria-label={t("connector.externalConfig")}
              className="flex size-5 shrink-0 cursor-help items-center justify-center text-ui color-muted focus-visible:outline-2 focus-visible:outline-offset-2"
            >
              <entityIcons.configuration
                className="size-3.5"
                aria-hidden="true"
              />
            </TooltipTrigger>
            <TooltipContent className="text-ui">
              {t("connector.externalConfigHint")}
            </TooltipContent>
          </Tooltip>
        ) : undefined
      }
    />
  )
}

export function FRPClientGraphNode({
  client,
  active,
  selected,
}: {
  client: FRPClientInfo
  active: boolean
  selected?: boolean
}) {
  return <FRPGraphNode instance={client} active={active} selected={selected} />
}
export function FRPServerGraphNode({
  server,
  active,
  selected,
}: {
  server: FRPServerInfo
  active: boolean
  selected?: boolean
}) {
  return <FRPGraphNode instance={server} active={active} selected={selected} />
}

export function ConnectorTargetGraphNode({
  client,
}: {
  client: FRPClientInfo
}) {
  const { t } = useTranslation()
  return (
    <RuntimeGraphNode label={t("runtimeGraph.tunnelTarget")}>
      <span className="wrap-anywhere">
        {readFRPClientTunnelTarget(client) || t("connector.rawTarget")}
      </span>
    </RuntimeGraphNode>
  )
}

export function FRPGraphDetails({
  instance,
  gateway,
  active,
}: {
  instance: FRPClientInfo | FRPServerInfo
  gateway?: FRPServerInfo
  active: boolean
}) {
  const { t } = useTranslation()
  const client = "frpClientId" in instance
  const runtime = useFRPRuntime(instance, active)
  const entry = client ? undefined : readServiceEntry(instance)
  return (
    <div className="flex min-w-0 flex-col gap-2">
      <RuntimeGraphField label={t("runtimeGraph.node")}>
        <AgentGraphName agentId={instance.agentId} active={active} />
      </RuntimeGraphField>
      <RuntimeGraphField label={t("agent.columns.desiredState")}>
        {t(desiredStateKey(instance.desiredState))}
      </RuntimeGraphField>
      {client ? (
        <>
          <RuntimeGraphField label={t("service.ingress")}>
            {gateway?.name || t("common.notProvided")}
          </RuntimeGraphField>
          <RuntimeGraphField label={t("runtimeGraph.tunnelTarget")}>
            {readFRPClientTunnelTarget(instance) || t("connector.rawTarget")}
          </RuntimeGraphField>
        </>
      ) : (
        <>
          <RuntimeGraphField label={t("runtimeGraph.tunnelTarget")}>
            {instance.connectUrls.map((url) => (
              <div key={url} className="wrap-anywhere">
                {url}
              </div>
            ))}
          </RuntimeGraphField>
          <RuntimeGraphField
            label={t("runtimeGraph.serviceListener")}
          >{`HTTP ${entry?.httpPort || t("common.notProvided")} · HTTPS ${entry?.httpsPort || t("common.notProvided")}`}</RuntimeGraphField>
        </>
      )}
      {runtime.diagnostics.length > 0 && (
        <p className="text-ui wrap-anywhere color-destructive">
          {runtime.display.freshness !== "fresh" &&
            `${t("agent.runtime.lastKnown")} · `}
          {runtime.diagnostics.join(" · ")}
        </p>
      )}
      {!!runtime.runtimeError && <RequestError error={runtime.runtimeError} />}
      {!!runtime.agentError && <RequestError error={runtime.agentError} />}
    </div>
  )
}
