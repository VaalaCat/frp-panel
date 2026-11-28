import { useTranslation } from "react-i18next"
import { entityIcons } from "@/lib/entity-icons"
import type {
  FRPClientInfo,
  FRPClientProxyInfo,
  FRPServerInfo,
} from "@/lib/pb/types_frp"
import type { ServiceRuntimeDisplay } from "@/lib/service-runtime"
import { getServiceAccessPoints } from "@/lib/service-runtime"
import { useServiceGraphRuntime } from "@/lib/query/service-graph"
import { decodeConfigJson } from "@/lib/api/frp/config"
import {
  readServiceAddressDraft,
  readServiceEntry,
  readServiceURLs,
} from "@/lib/service-url"
import {
  RuntimeGraphNode,
  RuntimeGraphField,
  RuntimeGraphAddress,
} from "@/components/base/runtime-graph"
import { WorkerTarget } from "@/components/worker/worker-target"
import { RequestError } from "@/components/base/request-error"

type ServiceGraphProps = {
  proxy: FRPClientProxyInfo
  client?: FRPClientInfo
  active: boolean
  display?: ServiceRuntimeDisplay
}

export function ServiceGraphNode({
  proxy,
  client,
  active,
  display: provided,
  selected,
  to,
}: ServiceGraphProps & { selected?: boolean; to?: string }) {
  const { t } = useTranslation()
  const { status, runtimeError, agentError } = useServiceGraphRuntime(
    proxy,
    client,
    active,
    provided
  )
  const hint = [runtimeError?.message, agentError?.message]
    .filter(Boolean)
    .join(" · ")
  return (
    <RuntimeGraphNode
      icon={entityIcons.service}
      label={t("runtimeGraph.service")}
      name={proxy.name || t("common.unknown")}
      protocol={proxy.proxyType.toUpperCase()}
      selected={selected}
      to={to}
      status={status}
      runtimeHint={hint}
    />
  )
}

export function ServiceAccessGraphNode({
  proxy,
  client,
  server,
  active,
  display,
  accessPoints: provided,
}: ServiceGraphProps & {
  server?: FRPServerInfo
  accessPoints?: ReturnType<typeof getServiceAccessPoints>
}) {
  const { t } = useTranslation()
  const runtime = useServiceGraphRuntime(proxy, client, active, display)
  const points =
    provided ??
    getServiceAccessPoints(proxy, server, runtime.display?.proxyStatus)
  return (
    <RuntimeGraphNode label={t("service.publicAccess")}>
      {points.length ? (
        points.map((point) => (
          <RuntimeGraphAddress
            key={point.text}
            {...point}
            label={t("service.publicAccess")}
          />
        ))
      ) : (
        <span className="color-muted">{t("service.noAccessAddress")}</span>
      )}
    </RuntimeGraphNode>
  )
}

function readGraphService(proxy: FRPClientProxyInfo, server?: FRPServerInfo) {
  let config: Record<string, unknown> = { type: proxy.proxyType }
  try {
    config = decodeConfigJson(proxy.typedConfigJson) as Record<string, unknown>
  } catch {
    /* 原文没有投影时仍显示资源与未知地址。 */
  }
  return {
    config,
    draft: readServiceAddressDraft(config, server),
    entry: readServiceEntry(server),
    urls: readServiceURLs(config, server, proxy.publicUrl),
  }
}

export function ServiceTargetGraphNode({
  proxy,
  server,
}: {
  proxy: FRPClientProxyInfo
  server?: FRPServerInfo
}) {
  const { t } = useTranslation()
  const { urls } = readGraphService(proxy, server)
  return (
    <RuntimeGraphNode label={t("service.target")}>
      {proxy.workerId ? (
        <WorkerTarget id={proxy.workerId} />
      ) : urls.targetURL ? (
        <RuntimeGraphAddress
          text={urls.targetURL}
          label={t("service.target")}
        />
      ) : (
        <span className="color-muted">{t("service.advancedTarget")}</span>
      )}
    </RuntimeGraphNode>
  )
}

export function ServiceGraphDetails({
  proxy,
  client,
  server,
  active,
  display,
}: ServiceGraphProps & { server?: FRPServerInfo }) {
  const { t } = useTranslation()
  const { config, draft, entry, urls } = readGraphService(proxy, server)
  const runtime = useServiceGraphRuntime(proxy, client, active, display)
  const listenerKnown =
    ["tcp", "udp", "http", "https"].includes(String(config.type)) &&
    !!draft.listenerPort
  return (
    <div className="flex min-w-0 flex-col gap-2">
      <RuntimeGraphField label={t("connector.singular")}>
        {client?.name || t("common.unknown")}
      </RuntimeGraphField>
      <RuntimeGraphField label={t("service.ingress")}>
        {server?.name || t("common.notProvided")}
      </RuntimeGraphField>
      <RuntimeGraphField label={t("runtimeGraph.serviceListener")}>
        {listenerKnown
          ? `${draft.listenerProtocol.toUpperCase()} ${entry.bindHost}:${draft.listenerPort}`
          : t("common.notProvided")}
      </RuntimeGraphField>
      {["http", "https"].includes(draft.listenerProtocol) && draft.domain && (
        <RuntimeGraphField label={t("runtimeGraph.routeMatch")}>
          {draft.domainMode === "subdomain" && entry.subDomainHost
            ? `${draft.domain}.${entry.subDomainHost}`
            : draft.domain}
          {draft.listenerProtocol === "http" && (draft.routePath || "/")}
        </RuntimeGraphField>
      )}
      <RuntimeGraphField label={t("service.target")}>
        {proxy.workerId ? (
          <WorkerTarget id={proxy.workerId} />
        ) : urls.targetURL ? (
          <RuntimeGraphAddress
            text={urls.targetURL}
            label={t("service.target")}
          />
        ) : (
          t("service.advancedTarget")
        )}
      </RuntimeGraphField>
      {runtime.display?.proxyStatus?.err && (
        <p className="text-ui wrap-anywhere color-destructive">
          {runtime.display.proxyStatus.err}
        </p>
      )}
      {runtime.display?.applyError && (
        <p className="text-ui wrap-anywhere color-destructive">
          {runtime.display.applyError}
        </p>
      )}
      {!!runtime.runtimeError && <RequestError error={runtime.runtimeError} />}
      {!!runtime.agentError && <RequestError error={runtime.agentError} />}
    </div>
  )
}
