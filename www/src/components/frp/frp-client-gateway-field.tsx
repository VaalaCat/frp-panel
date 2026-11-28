import { useState } from "react"
import { useQuery } from "@tanstack/react-query"
import { Link, useLocation } from "react-router"
import { useTranslation } from "react-i18next"
import { frpServerDetailOptions } from "@/lib/query/frp-server"
import type { FRPServerInfo } from "@/lib/pb/types_frp"
import { FRPServerCombobox } from "./frp-server-combobox"
import { EntityCombobox } from "@/components/base/entity-combobox"
import { FieldDescription } from "@/components/ui/field"
import { RequestError } from "@/components/base/request-error"

// 选择连接器或服务通过哪条隧道地址接入网关。网关查询和失败提示归调用方，
// 说明文字也由调用方接在下面。
export function GatewayConnectAddressField({
  server,
  value,
  onChange,
  disabled,
  fieldError,
  loading,
}: {
  server?: FRPServerInfo
  // 空串表示网关的第一条地址。
  value: string
  onChange(url: string): void
  disabled: boolean
  fieldError?: string
  loading?: boolean
}) {
  const { t } = useTranslation()
  const location = useLocation()
  const [keyword, setKeyword] = useState("")
  const urls = server?.connectUrls ?? []
  const selected = value || urls[0] || ""
  const unconfigured = !!server && !urls.length
  return (
    <div className="flex min-w-0 flex-col gap-1.5">
      <EntityCombobox
        label={t("address.connection")}
        placeholder={t("address.unconfigured")}
        value={selected}
        onChange={onChange}
        disabled={disabled || !urls.length}
        options={urls
          .filter((url) => url.toLowerCase().includes(keyword.toLowerCase()))
          .map((url) => ({
            id: url,
            label: url,
            description: url === urls[0] ? t("address.default") : undefined,
          }))}
        selectedOptions={
          selected
            ? [
                {
                  id: selected,
                  label: selected,
                  description: t("address.current"),
                },
              ]
            : []
        }
        fieldError={fieldError}
        loading={!!loading}
        error={undefined}
        hasMore={false}
        onMore={() => {}}
        onRetry={() => {}}
        onSearch={setKeyword}
        onOpenChange={() => {}}
      />
      {unconfigured && (
        <p
          role="alert"
          className="text-ui wrap-anywhere color-destructive"
          data-gateway-connect-empty
        >
          {t("address.noGatewayConnectUrl")}{" "}
          <Link
            className="text-link"
            to={`/frp/servers/detail?id=${encodeURIComponent(server.frpServerId)}&tab=configuration&returnTo=${encodeURIComponent(location.pathname + location.search)}`}
          >
            {t("address.configureGateway")}
          </Link>
        </p>
      )}
    </div>
  )
}

export function FRPClientGatewayField({
  serverId,
  connectUrl,
  onChange,
  disabled,
  error,
}: {
  serverId: string
  connectUrl: string
  onChange(serverId: string, connectUrl: string): void
  disabled: boolean
  error?: string
}) {
  const { t } = useTranslation()
  const server = useQuery({
    ...frpServerDetailOptions(serverId),
    enabled: !!serverId,
  })
  return (
    <div className="flex min-w-0 flex-col gap-3">
      <FRPServerCombobox
        value={serverId}
        disabled={disabled}
        fieldError={error}
        onChange={(id) => onChange(id, "")}
      />
      {!!server.error && (
        <RequestError
          error={server.error}
          onRetry={() => {
            void server.refetch()
          }}
        />
      )}
      {serverId && (
        <GatewayConnectAddressField
          server={server.data?.server}
          value={connectUrl}
          onChange={(url) => onChange(serverId, url)}
          disabled={disabled}
          loading={server.isFetching}
        />
      )}
      <FieldDescription className="text-ui">
        {t("connector.gatewayHint")}
      </FieldDescription>
    </div>
  )
}
