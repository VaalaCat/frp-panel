import { useTranslation } from "react-i18next"
import type { ServiceDraft } from "@/lib/service-config"
import type { FRPServerInfo } from "@/lib/pb/types_frp"
import { AgentCombobox } from "@/components/agent/agent-combobox"
import { FRPServerCombobox } from "@/components/frp/frp-server-combobox"
import { GatewayConnectAddressField } from "@/components/frp/frp-client-gateway-field"
import { FieldGroup, FieldDescription } from "@/components/ui/field"

export function ServicePlacement({
  value,
  onChange,
  disabled,
  section,
  server,
  fieldError,
  agentIds,
  connectorName,
  external,
}: {
  value: ServiceDraft
  onChange: (value: ServiceDraft) => void
  disabled: boolean
  section: "entry" | "target" | "connection"
  fieldError?: string
  server?: FRPServerInfo
  agentIds?: string[]
  // 在固定连接器下创建：节点、网关和隧道地址都由连接器决定，选择器禁用；
  // 说明只在网关选择器下写一次，指明是哪个连接器。
  connectorName?: string
  // 已有服务所在的连接器没有登记网关：隧道地址是连接器自己的配置，选择器不可改。
  external?: boolean
}) {
  const { t } = useTranslation()
  if (section === "target")
    return (
      <AgentCombobox
        fieldError={fieldError}
        value={value.agentId}
        onChange={(agentId) => onChange({ ...value, agentId })}
        disabled={disabled}
        agentIds={agentIds}
      />
    )
  if (section === "entry") {
    const picker = (
      <FRPServerCombobox
        label={t("service.entryGateway")}
        fieldError={fieldError}
        value={value.serverId}
        onChange={(serverId) =>
          onChange({ ...value, serverId, connectUrl: "" })
        }
        disabled={disabled}
      />
    )
    return connectorName === undefined ? (
      picker
    ) : (
      <FieldGroup className="gap-1.5">
        {picker}
        <FieldDescription className="text-ui">
          {t("service.placementFromConnector", { name: connectorName })}
        </FieldDescription>
      </FieldGroup>
    )
  }
  return (
    <FieldGroup className="gap-1.5">
      <GatewayConnectAddressField
        server={server}
        value={value.connectUrl}
        onChange={(connectUrl) => onChange({ ...value, connectUrl })}
        disabled={disabled}
        fieldError={fieldError}
      />
      <FieldDescription className="text-ui">
        {t("service.tunnelHint")}
      </FieldDescription>
      {external && (
        <FieldDescription className="text-ui">
          {t("service.externalPlacementHint")}
        </FieldDescription>
      )}
    </FieldGroup>
  )
}
