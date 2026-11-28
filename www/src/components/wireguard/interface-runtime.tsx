import type { ReactNode } from "react"
import { useTranslation } from "react-i18next"
import { useQuery } from "@tanstack/react-query"
import { Link } from "react-router"
import {
  WGDeviceRuntimeInfo,
  type WGPeerRuntimeInfo,
  type WireGuardConfig,
  type WireGuardPeerConfig,
} from "@/lib/pb/types_wg"
import {
  interfaceDetailOptions,
  useInterfaceRuntime,
} from "@/lib/query/wireguard"
import { agentNameOptions } from "@/lib/query/agent"
import { useNetworkData } from "./network-data"
import { redactRuntime } from "@/lib/wireguard-configuration"
import {
  normalizeWGKey,
  memberName,
  memberURL,
} from "@/lib/wireguard-connections"
import { OverviewSection } from "@/components/base/detail-overview"
import {
  InformationField,
  InformationFields,
} from "@/components/base/basic-information"
import { RuntimeGraphField } from "@/components/base/runtime-graph"
import { ExpandableTable } from "@/components/base/expandable-table"
import { DataTableId } from "@/components/base/data-table"
import { CodeBlock } from "@/components/base/code-block"
import { RequestError } from "@/components/base/request-error"
import { ResourceStatusBadge } from "@/components/base/status-badge"
import { Skeleton } from "@/components/ui/skeleton"
import {
  Collapsible,
  CollapsibleTrigger,
  CollapsibleContent,
} from "@/components/ui/collapsible"
import { Button } from "@/components/ui/button"
import { RefreshCwIcon } from "lucide-react"
import {
  getInterfaceRuntimeStatus,
  runtimeBytes,
  runtimeHandshake,
} from "@/lib/wireguard-runtime"
import { InterfaceName } from "./controls"
import { AllowedIPs } from "./allowed-ips"
export function RuntimePeerFields({
  peer,
  config,
  externalObservation = false,
  body = false,
}: {
  externalObservation?: boolean
  body?: boolean
  peer?: WGPeerRuntimeInfo
  config?: WireGuardConfig | WireGuardPeerConfig
}) {
  const { t } = useTranslation()
  if (!peer) return <p className="text-ui color-muted">{t("wg.noRuntime")}</p>
  const fields: [string, ReactNode][] = [
    [
      t(externalObservation ? "wg.externalTx" : "wg.tx"),
      <span title={`${peer.txBytes} B`}>{runtimeBytes(peer.txBytes)}</span>,
    ],
    [
      t(externalObservation ? "wg.externalRx" : "wg.rx"),
      <span title={`${peer.rxBytes} B`}>{runtimeBytes(peer.rxBytes)}</span>,
    ],
    [
      t("wg.handshake"),
      peer.lastHandshakeTimeSec ? runtimeHandshake(peer) : t("wg.noHandshake"),
    ],
    [t("wg.actual"), peer.endpoint || "—"],
    [t("wg.transport"), peer.activeTransport.toUpperCase() || t("wg.unknown")],
    [t("wg.keepalive"), peer.persistentKeepaliveInterval],
    [t("wg.publicKey"), peer.publicKey],
    [
      t("wg.presharedKey"),
      t(peer.presharedKey ? "wg.keyPresent" : "wg.keyAbsent"),
    ],
    ["Agent ID", peer.agentId ? <DataTableId value={peer.agentId} /> : "—"],
    [
      t("wg.allowedIps"),
      <AllowedIPs routes={peer.allowedIps} config={config} />,
    ],
  ]
  const extra = (
    <CodeBlock
      label={t("wg.extra")}
      copyLabel={t("common.actions.copyLabel", { label: t("wg.extra") })}
      value={JSON.stringify(peer.extra, null, 2)}
    />
  )
  if (body)
    return (
      <div className="flex min-w-0 flex-col gap-4">
        <InformationFields>
          {fields.map(([label, value]) => (
            <InformationField key={label} label={label}>
              {value}
            </InformationField>
          ))}
        </InformationFields>
        {extra}
      </div>
    )
  return (
    <div className="flex min-w-0 flex-col gap-2">
      {fields.map(([label, value]) => (
        <RuntimeGraphField key={label} label={label}>
          {value}
        </RuntimeGraphField>
      ))}
      {extra}
    </div>
  )
}
export function InterfaceRuntime({
  config,
  members: providedMembers,
}: {
  config: WireGuardConfig
  members?: readonly WireGuardConfig[]
}) {
  const { t } = useTranslation()
  const {
    runtime: query,
    connection,
    agentError,
    refetchAgent,
    nodeOffline,
  } = useInterfaceRuntime(config, true)
  const info = query.data
  const external = config.memberKind === "external"
  const data = useNetworkData(
    !providedMembers && !external && info?.peers.length
      ? config.networkUuid
      : "",
    false
  )
  const accessPoint = useQuery({
    ...interfaceDetailOptions(config.accessPointUuid),
    enabled: external && !providedMembers && config.accessPointWgId > 0,
  })
  const accessPointAgent = useQuery({
    ...agentNameOptions(accessPoint.data?.agentId ?? ""),
    enabled: external && !providedMembers && !!accessPoint.data?.agentId,
  })
  const members = providedMembers ?? data.displayMembers
  if (nodeOffline)
    return (
      <OverviewSection title={t("wg.runtime")}>
        <ResourceStatusBadge
          status={getInterfaceRuntimeStatus(undefined, connection)}
        />
        <p className="text-ui color-muted">{t("wg.runtimeAfterOnline")}</p>
      </OverviewSection>
    )
  if (!info) {
    if (agentError)
      return <RequestError error={agentError} onRetry={refetchAgent} />
    if (query.error)
      return (
        <RequestError
          error={query.error}
          onRetry={() => void query.refetch()}
        />
      )
    return <Skeleton className="h-32 w-full" />
  }
  const refresh = (
    <Button
      variant="outline"
      disabled={query.isFetching}
      onClick={() => void query.refetch()}
    >
      <RefreshCwIcon data-icon="inline-start" />
      {t("wg.refreshRuntime")}
    </Button>
  )
  if (external)
    return (
      <OverviewSection title={t("wg.externalObservation")} actions={refresh}>
        {query.error && (
          <RequestError
            error={query.error}
            onRetry={() => void query.refetch()}
          />
        )}
        {accessPoint.error && (
          <RequestError
            error={accessPoint.error}
            onRetry={() => void accessPoint.refetch()}
          />
        )}
        <InformationFields>
          <InformationField label={t("wg.accessPoint")}>
            <InterfaceName
              config={
                members.find(
                  (member) => member.id === config.accessPointWgId
                ) ??
                (accessPoint.data && accessPointAgent.data
                  ? {
                      ...accessPoint.data,
                      displayName: accessPointAgent.data.name,
                    }
                  : accessPoint.data)
              }
              id={config.accessPointWgId}
            />
          </InformationField>
          <InformationField label={t("wg.address")}>
            {config.localAddress}
          </InformationField>
        </InformationFields>
        {info.peers.length ? (
          info.peers.map((peer) => (
            <RuntimePeerFields
              key={peer.publicKey}
              peer={peer}
              config={config}
              externalObservation
              body
            />
          ))
        ) : (
          <p className="text-ui color-muted">{t("wg.noRuntime")}</p>
        )}
      </OverviewSection>
    )
  const peerConfig = (peer: WGPeerRuntimeInfo) =>
    Object.entries(info.peerConfigMap).find(
      ([key]) => normalizeWGKey(key) === normalizeWGKey(peer.publicKey)
    )?.[1]
  const peerMember = (peer: WGPeerRuntimeInfo) =>
    members.find((member) => member.id === peerConfig(peer)?.id) ||
    members.find(
      (member) =>
        member.publicKey &&
        normalizeWGKey(member.publicKey) === normalizeWGKey(peer.publicKey)
    )
  const deviceFields: [string, ReactNode][] = [
    [t("wg.nodeName"), memberName(config) || info.displayName],
    [t("wg.interfaceName"), info.interfaceName],
    [t("wg.address"), info.virtualIp],
    [t("wg.listenPort"), info.listenPort],
    [t("wg.protocol"), info.protocolVersion],
    [t("wg.errno"), info.errno],
    [
      t("wg.relay"),
      info.relayCapable === undefined
        ? t("wg.unknown")
        : String(info.relayCapable),
    ],
    [t("wg.relayReason"), info.relayIncapableReason || "—"],
    ["Agent ID", info.agentId ? <DataTableId value={info.agentId} /> : "—"],
    [t("wg.privateKey"), t(info.privateKey ? "wg.keyPresent" : "wg.keyAbsent")],
  ]
  return (
    <div className="flex min-w-0 flex-col gap-4">
      {data.error && (
        <RequestError error={data.error} onRetry={() => void data.refresh()} />
      )}
      {agentError && <RequestError error={agentError} onRetry={refetchAgent} />}
      {query.error && (
        <RequestError
          error={query.error}
          onRetry={() => void query.refetch()}
        />
      )}
      <OverviewSection title={t("wg.device")} actions={refresh}>
        <InformationFields>
          {deviceFields.map(([label, value]) => (
            <InformationField key={label} label={label}>
              {value}
            </InformationField>
          ))}
        </InformationFields>
      </OverviewSection>
      <OverviewSection title={t("wg.peerRuntime")}>
        <ExpandableTable
          caption={t("wg.peerRuntime")}
          rows={info.peers}
          getRowId={(peer) => peer.publicKey}
          rowLabel={(peer) =>
            peerMember(peer)
              ? memberName(peerMember(peer))
              : peer.displayName || peer.agentId || peer.publicKey
          }
          empty={t("wg.empty")}
          columns={[
            {
              id: "name",
              header: t("wg.nodeName"),
              className: "w-px",
              cell: (peer) => {
                const member = peerMember(peer)
                return member ? (
                  <Link className="text-link" to={memberURL(member.uuid)}>
                    {memberName(member)}
                  </Link>
                ) : (
                  peer.displayName || peer.agentId || "—"
                )
              },
            },
            {
              id: "address",
              header: t("wg.address"),
              className: "w-px",
              cell: (peer) =>
                peerMember(peer)?.localAddress ||
                peerConfig(peer)?.virtualIp ||
                "—",
            },
            {
              id: "endpoint",
              header: t("wg.actual"),
              cell: (peer) => peer.endpoint || "—",
            },
            {
              id: "transport",
              header: t("wg.transport"),
              className: "w-px",
              cell: (peer) =>
                peer.activeTransport.toUpperCase() || t("wg.unknown"),
            },
            {
              id: "tx",
              header: t("wg.tx"),
              className: "w-px",
              cell: (peer) => (
                <span title={`${peer.txBytes} B`}>
                  {runtimeBytes(peer.txBytes)}
                </span>
              ),
            },
            {
              id: "rx",
              header: t("wg.rx"),
              className: "w-px",
              cell: (peer) => (
                <span title={`${peer.rxBytes} B`}>
                  {runtimeBytes(peer.rxBytes)}
                </span>
              ),
            },
            {
              id: "handshake",
              header: t("wg.handshake"),
              className: "w-px",
              cell: (peer) => runtimeHandshake(peer),
            },
          ]}
          renderDetails={(peer) => (
            <RuntimePeerFields
              peer={peer}
              config={peerMember(peer) ?? peerConfig(peer)}
            />
          )}
        />
      </OverviewSection>
      {!Object.keys(info.transportStats).length && (
        <OverviewSection title={t("wg.transportStats")}>
          <p className="text-ui color-muted">{t("wg.noTransportStats")}</p>
        </OverviewSection>
      )}
      {Object.entries(info.transportStats).map(([transport, stats]) => (
        <OverviewSection
          key={transport}
          title={`${transport.toUpperCase()} · ${t("wg.transportStats")}`}
        >
          <InformationFields>
            {Object.entries(stats).map(([field, value]) => (
              <InformationField
                key={field}
                label={t(
                  `wg.transportFields.${field}` as "wg.transportFields.txPackets"
                )}
              >
                <span title={String(value)}>
                  {field.endsWith("Bytes")
                    ? runtimeBytes(BigInt(value))
                    : String(value)}
                </span>
              </InformationField>
            ))}
          </InformationFields>
        </OverviewSection>
      ))}
      <Collapsible>
        <CollapsibleTrigger render={<Button variant="outline" />}>
          {t("wg.rawRuntime")}
        </CollapsibleTrigger>
        <CollapsibleContent className="mt-3">
          <CodeBlock
            label={t("wg.rawRuntime")}
            copyLabel={t("common.actions.copyLabel", {
              label: t("wg.runtime"),
            })}
            value={WGDeviceRuntimeInfo.toJsonString(redactRuntime(info), {
              prettySpaces: 2,
            })}
          />
        </CollapsibleContent>
      </Collapsible>
    </div>
  )
}
