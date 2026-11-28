import { useId, type ReactNode } from "react"
import { Link } from "react-router"
import { useTranslation } from "react-i18next"
import { ArrowDownIcon } from "lucide-react"
import type { FRPServerInfo } from "@/lib/pb/types_frp"
import type { AddressValue } from "@/lib/address"
import type { ProxyFormPatch, ServiceProtocol } from "@/lib/service-config"
import {
  servicePrivateProtocols,
  servicePublicProtocols,
  serviceTargetScheme,
} from "@/lib/service-config"
import { listenerFieldLabels } from "@/lib/service-form-draft"
import type {
  evaluateServiceFormDraft,
  changeServiceFormDraft,
} from "@/lib/service-form-draft"
import { serviceAddressSuggestions } from "@/lib/service-url"
import { servicePluginTypes } from "@/lib/service-plugin"
import { ServicePluginFields } from "./service-plugin-fields"
import { AddressInput } from "@/components/base/address-input"
import { ConfigurationLayout } from "@/components/base/configuration-layout"
import { FormInput } from "@/components/base/form-input"
import { SecretInput } from "@/components/base/secret-input"
import { FieldTooltip } from "@/components/base/field-tooltip"
import {
  Field,
  FieldGroup,
  FieldLabel,
  FieldDescription,
} from "@/components/ui/field"
import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group"
import { Switch } from "@/components/ui/switch"
import {
  InputGroup,
  InputGroupInput,
  InputGroupAddon,
  InputGroupText,
} from "@/components/ui/input-group"

const httpAuthFields = [
  { field: "httpUser", label: "service.httpUser" },
  { field: "httpPassword", label: "service.httpPassword" },
] as const

export function ServiceForm({
  view,
  publicURL,
  server,
  access,
  entryPlacement,
  targetPlacement,
  connectionPlacement,
  onChange,
  disabled,
  creation,
  advanced,
  targetLocked = false,
  protocols,
  visitorTo,
}: {
  view: ReturnType<typeof evaluateServiceFormDraft>
  publicURL: string
  server?: FRPServerInfo
  access: ReactNode
  entryPlacement: ReactNode
  targetPlacement: ReactNode
  connectionPlacement: ReactNode
  onChange: (
    field: Parameters<typeof changeServiceFormDraft>[1],
    value: string | ProxyFormPatch,
    segment?: keyof AddressValue
  ) => void
  disabled: boolean
  creation: boolean
  advanced: boolean
  targetLocked?: boolean
  // 协议开关列出的协议；Worker 只有 TCP 和 HTTP。
  protocols: readonly ServiceProtocol[]
  // 「添加访问者」的地址；没有就不显示链接。
  visitorTo?: string
}) {
  const { t } = useTranslation()
  const descriptionId = useId()
  const protocolGroupId = useId()
  const { fields, entry, bandwidthInvalid, accessMode } = view
  const addressMode = accessMode === "address"
  const http = view.protocol === "http"
  const web = http || view.protocol === "https"
  // UDP 目标（UDP、SUDP）不支持插件。
  const udpTarget = serviceTargetScheme(view.protocol) === "udp"
  const protocolGroups = [
    {
      group: "public",
      label: t("service.publicProtocols"),
      items: servicePublicProtocols.filter((type) => protocols.includes(type)),
    },
    {
      group: "private",
      label: t("service.privateProtocols"),
      items: servicePrivateProtocols.filter((type) => protocols.includes(type)),
    },
  ] as const
  const listenerMessage = view.listenerError
    ? t(view.listenerError.code, {
        field: view.listenerError.field
          ? t(listenerFieldLabels[view.listenerError.field])
          : undefined,
        value: view.listenerError.value,
        suffix: view.listenerError.suffix,
        protocols: view.listenerError.protocols,
      })
    : undefined
  function change(patch: ProxyFormPatch) {
    onChange("other", patch)
  }
  const suggestions = serviceAddressSuggestions(
    server,
    fields,
    view.generated?.host ?? "",
    publicURL
  ).map((option) => ({
    ...option,
    description: option.description
      ? t(option.description as "service.suggestions.entry")
      : undefined,
  }))
  const arrow = (
    <div
      className="flex justify-center text-muted-foreground"
      aria-hidden="true"
    >
      <ArrowDownIcon className="size-5" />
    </div>
  )
  return (
    <FieldGroup>
      {creation && !advanced && (
        <FormInput
          id="service-name"
          label={t("service.name")}
          value={String(fields.name ?? "")}
          required
          disabled={disabled}
          onChange={(event) => change({ name: event.target.value })}
        />
      )}
      {!advanced && (
        <Field>
          <FieldLabel className="text-ui">{t("common.protocol")}</FieldLabel>
          <div className="flex flex-wrap gap-x-6 gap-y-2">
            {protocolGroups.map(
              ({ group, label, items }) =>
                items.length > 0 && (
                  <div
                    key={group}
                    data-protocol-group={group}
                    className="flex flex-col gap-1"
                  >
                    <span
                      id={`${protocolGroupId}-${group}`}
                      className="text-ui color-muted"
                    >
                      {label}
                    </span>
                    <ToggleGroup
                      aria-labelledby={`${protocolGroupId}-${group}`}
                      value={[view.protocol]}
                      disabled={disabled}
                      onValueChange={(values) => {
                        const next = items.find((type) => type === values[0])
                        if (next && next !== view.protocol)
                          onChange("protocol", next)
                      }}
                    >
                      {items.map((type) => (
                        <ToggleGroupItem key={type} value={type}>
                          {type.toUpperCase()}
                        </ToggleGroupItem>
                      ))}
                    </ToggleGroup>
                  </div>
                )
            )}
          </div>
        </Field>
      )}
      {accessMode === "address" ? (
        access
      ) : accessMode === "tcpmux" ? (
        <ConfigurationLayout title={t("service.publicAccess")}>
          <FieldDescription className="text-ui">
            {t("service.tcpmuxAccessHint")}
          </FieldDescription>
        </ConfigurationLayout>
      ) : (
        <ConfigurationLayout title={t("service.accessMode")}>
          <Field>
            <FieldDescription className="text-ui">
              {t("service.privateAccessHint")}
            </FieldDescription>
            {visitorTo && (
              <Link className="w-fit text-ui text-link" to={visitorTo}>
                {t("connector.addVisitor")}
              </Link>
            )}
          </Field>
          {!advanced && (
            <SecretInput
              id="service-secret-key"
              label={t("service.secretKey")}
              description={t("service.secretKeyHint")}
              value={String(fields.secretKey ?? "")}
              disabled={disabled}
              // 清空写 ""，不写 null：null 表示换协议清掉了该字段，换回来会恢复已保存的密钥。
              onChange={(secretKey) => change({ secretKey })}
            />
          )}
        </ConfigurationLayout>
      )}
      {arrow}
      <ConfigurationLayout title={t("ingress.title")}>
        {entryPlacement}
        {!advanced && addressMode && web && (
          <Field>
            <FieldLabel className="text-ui">
              {t("address.domainMode")}
            </FieldLabel>
            <ToggleGroup
              aria-label={t("address.domainMode")}
              value={[view.domainMode]}
              disabled={disabled}
              onValueChange={(values) => {
                if (values[0] === "custom" || values[0] === "subdomain")
                  onChange("domainMode", values[0])
              }}
            >
              <ToggleGroupItem value="custom">
                {t("address.customDomain")}
              </ToggleGroupItem>
              <FieldTooltip
                message={
                  !entry.subDomainHost
                    ? t("address.subdomainUnavailable")
                    : undefined
                }
                severity="notice"
              >
                <ToggleGroupItem
                  value="subdomain"
                  disabled={!entry.subDomainHost}
                >
                  {t("address.subdomain")}
                </ToggleGroupItem>
              </FieldTooltip>
            </ToggleGroup>
          </Field>
        )}
        {!advanced && addressMode && (
          <AddressInput
            id={web ? "service-route" : "service-listener"}
            label={t(web ? "address.routes" : "address.listener")}
            aria-describedby={`${descriptionId}-listener`}
            value={view.listenerText}
            controlledValue={view.controlledListener}
            onChange={(text, segment) => onChange("listener", text, segment)}
            schemes={[view.protocol]}
            hostSuggestions={
              web
                ? view.domainMode === "subdomain"
                  ? [{ value: view.original.subdomain || "www" }]
                  : suggestions
                : []
            }
            pathSuggestions={
              http
                ? Array.isArray(fields.locations)
                  ? fields.locations.map((value) => ({ value: String(value) }))
                  : [{ value: "/" }]
                : []
            }
            error={listenerMessage}
            hostSuffix={
              web && view.domainMode === "subdomain"
                ? entry.subDomainHost
                : undefined
            }
            readOnlyParts={
              !web
                ? ["host"]
                : server?.agentId ||
                    (view.protocol === "https"
                      ? entry.httpsPort
                      : entry.httpPort)
                  ? ["port"]
                  : []
            }
            showPath={http}
            disabled={disabled}
          />
        )}
        {!advanced && addressMode && (
          <FieldDescription
            className="text-ui"
            id={`${descriptionId}-listener`}
          >
            {t("service.listenerHint")}
          </FieldDescription>
        )}
        {connectionPlacement}
      </ConfigurationLayout>
      {arrow}
      <ConfigurationLayout title={t("service.target")}>
        {targetPlacement}
        {!targetLocked && !advanced && (
          <AddressInput
            id="service-target"
            label={t("service.targetURL")}
            aria-describedby={`${descriptionId}-target`}
            value={view.targetText}
            onChange={(text) => onChange("target", text)}
            schemes={[serviceTargetScheme(view.protocol)]}
            error={view.targetError ? t(view.targetError) : undefined}
            disabled={disabled || !!fields.plugin}
          />
        )}
        {!targetLocked && !advanced && (
          <FieldDescription className="text-ui" id={`${descriptionId}-target`}>
            {t(
              fields.plugin
                ? "servicePlugin.targetHint"
                : "service.targetURLHint"
            )}
          </FieldDescription>
        )}
      </ConfigurationLayout>
      {!targetLocked && !advanced && (
        <ConfigurationLayout
          title={t("servicePlugin.title")}
          configured={!!fields.plugin}
          actions={
            <Switch
              id="service-plugin-enabled"
              aria-label={t("servicePlugin.enabled")}
              checked={!!fields.plugin}
              disabled={disabled || (udpTarget && !fields.plugin)}
              onCheckedChange={(enabled) =>
                onChange("pluginType", enabled ? servicePluginTypes[0] : "")
              }
            />
          }
        >
          {fields.plugin ? (
            <ServicePluginFields
              value={fields.plugin}
              protocol={serviceTargetScheme(view.protocol)}
              errors={view.pluginErrors}
              disabled={disabled}
              onTypeChange={(type) => onChange("pluginType", type)}
              onChange={(plugin) => change({ plugin })}
            />
          ) : udpTarget ? (
            <FieldDescription className="text-ui">
              {t("servicePlugin.errors.udp")}
            </FieldDescription>
          ) : null}
        </ConfigurationLayout>
      )}
      {!advanced && view.protocol === "https" && (
        <p className="text-ui color-muted">{t("service.nativeTLS")}</p>
      )}
      {!advanced && (
        <ConfigurationLayout
          title={t("service.otherSettings")}
          defaultOpen={false}
          configured={
            !!(fields.transport as Record<string, unknown> | undefined)
              ?.useCompression ||
            !!(fields.transport as Record<string, unknown> | undefined)
              ?.useEncryption ||
            !!(fields.transport as Record<string, unknown> | undefined)
              ?.bandwidthLimit ||
            (http && !!(fields.httpUser || fields.httpPassword))
          }
          summary={t("configuration.itemCount", {
            count:
              ["useCompression", "useEncryption", "bandwidthLimit"].filter(
                (key) =>
                  (fields.transport as Record<string, unknown> | undefined)?.[
                    key
                  ]
              ).length +
              Number(http && !!(fields.httpUser || fields.httpPassword)),
          })}
        >
          {http && (
            <ConfigurationLayout
              title={t("service.httpAuth")}
              configured={!!(fields.httpUser || fields.httpPassword)}
              defaultOpen={false}
            >
              <FieldDescription className="text-ui">
                {t("service.httpAuthHint")}
              </FieldDescription>
              {httpAuthFields.map(({ field, label }) => (
                <FormInput
                  key={field}
                  id={`service-${field}`}
                  label={t(label)}
                  value={String(fields[field] ?? "")}
                  type={field === "httpPassword" ? "password" : "text"}
                  disabled={disabled}
                  onChange={(event) =>
                    change({ [field]: event.target.value || null })
                  }
                />
              ))}
            </ConfigurationLayout>
          )}
          {["useCompression", "useEncryption"].map((key) => (
            <Field key={key} orientation="horizontal">
              <FieldLabel className="text-ui" htmlFor={`service-${key}`}>
                {t(
                  key === "useCompression"
                    ? "service.compression"
                    : "service.encryption"
                )}
              </FieldLabel>
              <Switch
                id={`service-${key}`}
                checked={
                  !!(fields.transport as Record<string, unknown> | undefined)?.[
                    key
                  ]
                }
                disabled={disabled}
                onCheckedChange={(checked) =>
                  change({
                    transport: {
                      ...(fields.transport as
                        Record<string, unknown> | undefined),
                      [key]: checked,
                    },
                  })
                }
              />
            </Field>
          ))}
          <Field>
            <FieldLabel className="text-ui" htmlFor="service-bandwidth">
              {t("service.bandwidth")}
            </FieldLabel>
            <FieldTooltip
              message={
                bandwidthInvalid ? t("address.errors.invalid") : undefined
              }
            >
              <InputGroup aria-invalid={bandwidthInvalid || undefined}>
                <InputGroupInput
                  id="service-bandwidth"
                  value={String(
                    (fields.transport as Record<string, unknown> | undefined)
                      ?.bandwidthLimit ?? ""
                  ).replace(/[KM]B$/i, "")}
                  inputMode="decimal"
                  disabled={disabled}
                  onChange={(event) =>
                    change({
                      transport: {
                        ...(fields.transport as
                          Record<string, unknown> | undefined),
                        bandwidthLimit: event.target.value
                          ? `${event.target.value}${
                              String(
                                (
                                  fields.transport as
                                    Record<string, unknown> | undefined
                                )?.bandwidthLimit ?? ""
                              )
                                .toUpperCase()
                                .endsWith("KB")
                                ? "KB"
                                : "MB"
                            }`
                          : "",
                      },
                    })
                  }
                />
                <InputGroupAddon align="inline-end">
                  <InputGroupText>
                    {String(
                      (fields.transport as Record<string, unknown> | undefined)
                        ?.bandwidthLimit ?? ""
                    )
                      .toUpperCase()
                      .endsWith("KB")
                      ? "KB/s"
                      : "MB/s"}
                  </InputGroupText>
                </InputGroupAddon>
              </InputGroup>
            </FieldTooltip>
          </Field>
        </ConfigurationLayout>
      )}
    </FieldGroup>
  )
}
