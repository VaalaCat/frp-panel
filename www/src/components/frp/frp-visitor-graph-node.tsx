import { Link, useLocation } from "react-router"
import { useTranslation } from "react-i18next"
import type {
  FRPClientInfo,
  FRPClientProxyInfo,
  FRPClientVisitorInfo,
} from "@/lib/pb/types_frp"
import { unknownStatus } from "@/lib/resource-status"
import {
  readFRPVisitorAddress,
  readFRPVisitorTargetName,
  visitorEditorPath,
} from "@/lib/frp-visitor"
import {
  RuntimeGraphAddress,
  RuntimeGraphField,
  RuntimeGraphNode,
} from "@/components/base/runtime-graph"

export function FRPVisitorGraphNode({
  visitor,
}: {
  visitor: FRPClientVisitorInfo
}) {
  const { t } = useTranslation()
  const location = useLocation()
  return (
    <RuntimeGraphNode
      label={t("runtimeGraph.visitor")}
      name={visitor.name || t("common.unknown")}
      protocol={visitor.visitorType.toUpperCase()}
      to={visitorEditorPath(
        location,
        visitor.frpClientId,
        visitor.frpClientVisitorId
      )}
      status={unknownStatus}
      runtimeHint={t("runtimeGraph.visitorRuntimeHint")}
    />
  )
}

export function FRPVisitorGraphDetails({
  visitor,
  client,
  target,
}: {
  visitor: FRPClientVisitorInfo
  client?: FRPClientInfo
  target?: FRPClientProxyInfo
}) {
  const { t } = useTranslation()
  const location = useLocation()
  return (
    <div className="flex min-w-0 flex-col gap-2">
      <RuntimeGraphField label={t("runtimeGraph.role")}>
        {t("runtimeGraph.privateAccess")}
      </RuntimeGraphField>
      <RuntimeGraphField label={t("connector.singular")}>
        {client ? (
          <Link
            className="text-link"
            to={`/frp/clients/detail?id=${encodeURIComponent(client.frpClientId)}&returnTo=${encodeURIComponent(location.pathname + location.search)}`}
          >
            {client.name}
          </Link>
        ) : (
          t("common.unknown")
        )}
      </RuntimeGraphField>
      <RuntimeGraphField label={t("runtimeGraph.visitorListener")}>
        {readFRPVisitorAddress(visitor) || t("runtimeGraph.noVisitorListener")}
      </RuntimeGraphField>
      <RuntimeGraphField label={t("runtimeGraph.privateService")}>
        {target ? (
          <Link
            className="text-link"
            to={`/services/detail?id=${encodeURIComponent(target.frpClientProxyId)}&returnTo=${encodeURIComponent(location.pathname + location.search)}`}
          >
            {target.name}
          </Link>
        ) : (
          readFRPVisitorTargetName(visitor, client) || t("common.unknown")
        )}
      </RuntimeGraphField>
      {!target && (
        <p className="text-ui color-muted">
          {t("runtimeGraph.visitorTargetHint")}
        </p>
      )}
      <p className="text-ui color-muted">
        {t("runtimeGraph.visitorRuntimeHint")}
      </p>
    </div>
  )
}

export function FRPVisitorAccessGraphNode({
  visitor,
}: {
  visitor: FRPClientVisitorInfo
}) {
  const { t } = useTranslation()
  const text = readFRPVisitorAddress(visitor)
  return (
    <RuntimeGraphNode label={t("runtimeGraph.visitorListener")}>
      {text ? (
        <RuntimeGraphAddress
          text={text}
          label={t("runtimeGraph.visitorListener")}
        />
      ) : (
        <span className="color-muted">
          {t("runtimeGraph.noVisitorListener")}
        </span>
      )}
    </RuntimeGraphNode>
  )
}
