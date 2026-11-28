import { useTranslation } from "react-i18next"
import type { WireGuardConfig } from "@/lib/pb/types_wg"
import type { ConnectionPair } from "@/lib/wireguard-connections"
import {
  findRuntimePeer,
  connectionLatency,
  memberName,
} from "@/lib/wireguard-connections"
import { endpointURI } from "@/lib/wireguard-configuration"
import { useInterfaceRuntime } from "@/lib/query/wireguard"
import { RequestError } from "@/components/base/request-error"
import { RuntimeGraphField } from "@/components/base/runtime-graph"
import { Tabs, TabsList, TabsTrigger, TabsContent } from "@/components/ui/tabs"
import { InterfaceName } from "./controls"
import { RuntimePeerFields } from "./interface-runtime"
export function ConnectionDetails({
  pair,
  localInterfaceId,
  members,
}: {
  pair: ConnectionPair
  localInterfaceId: number
  members: readonly WireGuardConfig[]
}) {
  const { t } = useTranslation()
  return (
    <Tabs defaultValue={String(localInterfaceId)} className="gap-3">
      <TabsList aria-label={t("wg.from")}>
        {pair.directions.map((direction) => (
          <TabsTrigger
            key={direction.localId}
            value={String(direction.localId)}
          >
            {memberName(
              members.find((member) => member.id === direction.localId)
            )}
          </TabsTrigger>
        ))}
      </TabsList>
      {pair.directions.map((direction) => (
        <TabsContent key={direction.localId} value={String(direction.localId)}>
          <ConnectionDirectionDetails
            pair={pair}
            localId={direction.localId}
            members={members}
          />
        </TabsContent>
      ))}
    </Tabs>
  )
}
function ConnectionDirectionDetails({
  pair,
  localId,
  members,
}: {
  pair: ConnectionPair
  localId: number
  members: readonly WireGuardConfig[]
}) {
  const { t } = useTranslation()
  const direction = pair.directions.find(
    (direction) => direction.localId === localId
  )!
  const local = members.find((member) => member.id === localId)
  const peer = members.find((member) => member.id === direction.peerId)
  const { runtime, agentError, refetchAgent, nodeOffline } =
    useInterfaceRuntime(local, !!local && local.memberKind !== "external")
  const link = direction.planned ?? direction.observed ?? direction.saved
  return (
    <div className="flex min-w-0 flex-col gap-3">
      <div className="flex min-w-0 flex-col gap-2">
        <RuntimeGraphField label={t("wg.from")}>
          <InterfaceName config={local} id={localId} />
        </RuntimeGraphField>
        <RuntimeGraphField label={t("wg.to")}>
          <InterfaceName config={peer} id={direction.peerId} />
        </RuntimeGraphField>
        <RuntimeGraphField label={t("wg.configured")}>
          {direction.saved?.toEndpoint
            ? endpointURI(direction.saved.toEndpoint)
            : t("wg.autoEndpoint")}
        </RuntimeGraphField>
        <RuntimeGraphField label={t("wg.actual")}>
          {direction.observed?.runtimeEndpoint ?? "—"}
        </RuntimeGraphField>
        <RuntimeGraphField label={t("wg.transport")}>
          {direction.observed?.activeTransport.toUpperCase() || t("wg.unknown")}
        </RuntimeGraphField>
        <RuntimeGraphField label={t("wg.latency")}>
          {connectionLatency(direction.observed)}
        </RuntimeGraphField>
        <RuntimeGraphField label={t("wg.upBandwidth")}>
          {link ? `${link.upBandwidthMbps} Mbps` : "—"}
        </RuntimeGraphField>
        <RuntimeGraphField label={t("wg.downBandwidth")}>
          {link ? `${link.downBandwidthMbps} Mbps` : "—"}
        </RuntimeGraphField>
        <RuntimeGraphField label={t("wg.rate")}>
          {direction.observed
            ? `${(direction.observed.rateBps / 1e6).toFixed(2)} Mbps`
            : "—"}
        </RuntimeGraphField>
        <RuntimeGraphField label="ID">
          {direction.saved?.uuid || "—"}
        </RuntimeGraphField>
      </div>
      {agentError && <RequestError error={agentError} onRetry={refetchAgent} />}
      {!nodeOffline && runtime.error && (
        <RequestError
          error={runtime.error}
          onRetry={() => void runtime.refetch()}
        />
      )}
      <RuntimePeerFields
        peer={findRuntimePeer(nodeOffline ? undefined : runtime.data, peer)}
        config={peer}
      />
    </div>
  )
}
