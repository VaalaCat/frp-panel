import { useRef, useState } from "react"
import { useTranslation } from "react-i18next"
import { PlusIcon, XIcon } from "lucide-react"
import {
  validateFRPServerAccessHostRows,
  validateFRPServerAddressRows,
} from "@/lib/frp-server-config"
import type {
  FRPServerAddressRowError,
  FRPServerFormValues,
} from "@/lib/frp-server-config"
import { FRPConfigMode } from "@/lib/pb/types_frp"
import { FormInput } from "@/components/base/form-input"
import { SecretInput } from "@/components/base/secret-input"
import { AddressList } from "@/components/base/address-list"
import { ConfigurationLayout } from "@/components/base/configuration-layout"
import { FieldTooltip } from "@/components/base/field-tooltip"
import { AgentCombobox } from "@/components/agent/agent-combobox"
import {
  Field,
  FieldGroup,
  FieldLabel,
  FieldDescription,
} from "@/components/ui/field"
import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group"
import { Switch } from "@/components/ui/switch"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"

type PortKey =
  | "bindPort"
  | "kcpBindPort"
  | "quicBindPort"
  | "vhostHTTPPort"
  | "vhostHTTPSPort"
function rangeText(range: FRPServerFormValues["allowPorts"][number]) {
  return range.single === undefined
    ? `${range.start ?? ""}–${range.end ?? ""}`
    : Number.isNaN(range.single)
      ? ""
      : String(range.single)
}
function parseRange(text: string) {
  const match = text.trim().match(/^(\d+)(?:\s*[-–]\s*(\d+))?$/)
  return match
    ? match[2]
      ? { start: Number(match[1]), end: Number(match[2]) }
      : { single: Number(match[1]) }
    : { single: NaN }
}

export function FRPServerForm({
  values,
  onChange,
  pending,
  creation,
  invalid,
}: {
  values: FRPServerFormValues
  onChange: (next: FRPServerFormValues) => void
  pending: boolean
  creation: boolean
  invalid?: string
}) {
  const { t } = useTranslation()
  const ports = useRef({
    kcpBindPort: values.kcpBindPort || 7001,
    quicBindPort: values.quicBindPort || 7002,
    vhostHTTPPort: values.vhostHTTPPort || 8080,
    vhostHTTPSPort: values.vhostHTTPSPort || 8443,
  })
  const [ranges, setRanges] = useState(() => values.allowPorts.map(rangeText))
  const [specified, setSpecified] = useState(values.allowPorts.length > 0)
  const [previousRanges, setPreviousRanges] = useState(values.allowPorts)
  if (previousRanges !== values.allowPorts) {
    setPreviousRanges(values.allowPorts)
    setSpecified(values.allowPorts.length > 0)
    if (
      values.allowPorts.length &&
      JSON.stringify(values.allowPorts) !==
        JSON.stringify(ranges.map(parseRange))
    )
      setRanges(values.allowPorts.map(rangeText))
  }
  const node = values.executionMode === "node"
  const manual = values.configMode === FRPConfigMode.FRP_CONFIG_MODE_RAW
  const change = <K extends keyof FRPServerFormValues>(
    key: K,
    value: FRPServerFormValues[K]
  ) => onChange({ ...values, [key]: value })
  const count = (n: number) => t("configuration.itemCount", { count: n })
  function rowErrorTexts(
    errors: (FRPServerAddressRowError | undefined)[],
    invalidKey: "ingress.invalid.address" | "address.invalidHost"
  ) {
    const keys = {
      empty: "address.emptyRow",
      invalid: invalidKey,
      duplicate: "address.duplicateRow",
    } as const
    return errors.map((error) => error && t(keys[error]))
  }
  function togglePort(key: Exclude<PortKey, "bindPort">) {
    return (
      <Switch
        aria-label={t(`ingress.fields.${key}`)}
        checked={values[key] !== 0}
        disabled={pending}
        onCheckedChange={(enabled) => {
          if (!enabled && values[key] > 0) ports.current[key] = values[key]
          change(key, enabled ? ports.current[key] : 0)
        }}
      />
    )
  }
  function port(key: PortKey) {
    const value = values[key]
    const enabled = key === "bindPort" || value !== 0
    const error =
      enabled && (!Number.isInteger(value) || value < 1 || value > 65535)
        ? t("ingress.invalid.ports")
        : undefined
    return (
      <FormInput
        id={`ingress-${key}`}
        label={t(`ingress.fields.${key}`)}
        value={!enabled || Number.isNaN(value) ? "" : value}
        inputMode="numeric"
        disabled={pending || !enabled}
        error={error}
        action={
          key === "kcpBindPort" || key === "quicBindPort"
            ? togglePort(key)
            : undefined
        }
        description={
          key === "bindPort" ? t("ingress.help.bindPort") : undefined
        }
        onChange={(event) =>
          change(
            key,
            event.target.value.trim() === "" ? NaN : Number(event.target.value)
          )
        }
      />
    )
  }
  function text(key: "name" | "bindAddr" | "proxyBindAddr" | "subDomainHost") {
    let notice: string | undefined
    if (key === "bindAddr" && values[key] !== "0.0.0.0")
      notice = t(
        values[key] === "127.0.0.1"
          ? "ingress.listenLoopback"
          : values[key] === "::"
            ? "ingress.listenIPv6"
            : "ingress.listenSpecific"
      )
    return (
      <FormInput
        id={`ingress-${key}`}
        label={t(`ingress.fields.${key}`)}
        value={values[key]}
        disabled={pending}
        error={
          invalid === "name" && key === "name"
            ? t("ingress.invalid.name")
            : undefined
        }
        notice={notice}
        description={key !== "name" ? t(`ingress.help.${key}`) : undefined}
        className={
          key === "proxyBindAddr"
            ? "[&>[data-slot=field-label]]:sr-only"
            : undefined
        }
        onChange={(event) => change(key, event.target.value)}
      />
    )
  }
  const activeHTTP = values.vhostHTTPPort !== 0 || values.vhostHTTPSPort !== 0
  function updateRanges(next: string[]) {
    setRanges(next)
    change("allowPorts", next.length ? next.map(parseRange) : [{ single: NaN }])
  }
  return (
    <FieldGroup>
      {creation && (
        <ConfigurationLayout
          title={t("ingress.information")}
          configured={!!values.name && (!node || !!values.agentId)}
          summary={t(node ? "ingress.nodeMode" : "ingress.external")}
        >
          {text("name")}
          <Field>
            <FieldLabel className="text-ui">
              {t("ingress.executionMode")}
            </FieldLabel>
            <ToggleGroup
              value={[values.executionMode]}
              disabled={pending}
              onValueChange={(modes) => {
                const mode = modes[0]
                if (mode === "node" || mode === "external")
                  change("executionMode", mode)
              }}
            >
              <ToggleGroupItem value="node">
                {t("ingress.nodeMode")}
              </ToggleGroupItem>
              <ToggleGroupItem value="external">
                {t("ingress.external")}
              </ToggleGroupItem>
            </ToggleGroup>
          </Field>
          {node && (
            <AgentCombobox
              fieldError={
                invalid === "node" ? t("ingress.invalid.node") : undefined
              }
              value={values.agentId}
              onChange={(id) => change("agentId", id)}
              disabled={pending}
            />
          )}
        </ConfigurationLayout>
      )}
      <AddressList
        id="ingress-connect"
        label={t("ingress.clientConnection")}
        required
        description={t("ingress.help.connection")}
        value={values.connectUrls}
        schemes={["tcp", "websocket", "wss", "kcp", "quic"]}
        disabled={pending}
        onChange={(urls) => change("connectUrls", urls)}
        error={
          invalid === "address" && !values.connectUrls.length
            ? t("ingress.invalid.address")
            : undefined
        }
        errors={
          invalid === "address"
            ? rowErrorTexts(
                validateFRPServerAddressRows(values.connectUrls),
                "ingress.invalid.address"
              )
            : undefined
        }
      >
        {!manual && node && (
          <FieldGroup>
            {text("bindAddr")}
            <FieldGroup className="grid grid-cols-1 items-start gap-3 sm:grid-cols-3">
              {port("bindPort")}
              {port("kcpBindPort")}
              {port("quicBindPort")}
            </FieldGroup>
            <ConfigurationLayout
              title={t("ingress.fields.proxyBindAddr")}
              defaultOpen={false}
              configured={!!values.proxyBindAddr}
            >
              {text("proxyBindAddr")}
            </ConfigurationLayout>
          </FieldGroup>
        )}
      </AddressList>
      {!manual && (
        <ConfigurationLayout
          defaultOpen={false}
          title={t(
            node ? "ingress.serviceListeners" : "ingress.serviceParameters"
          )}
          summary={count(
            Number(values.vhostHTTPPort !== 0) +
              Number(values.vhostHTTPSPort !== 0)
          )}
          configured={activeHTTP}
          actions={
            <>
              <Field orientation="horizontal" className="w-auto">
                <FieldLabel className="text-ui">HTTP</FieldLabel>
                {togglePort("vhostHTTPPort")}
              </Field>
              <Field orientation="horizontal" className="w-auto">
                <FieldLabel className="text-ui">HTTPS</FieldLabel>
                {togglePort("vhostHTTPSPort")}
              </Field>
            </>
          }
        >
          <FieldGroup className="grid grid-cols-1 items-start gap-3 sm:grid-cols-2">
            {port("vhostHTTPPort")}
            {port("vhostHTTPSPort")}
          </FieldGroup>
          {activeHTTP && text("subDomainHost")}
        </ConfigurationLayout>
      )}
      {!manual && node && (
        <ConfigurationLayout
          title={t("address.servicePorts")}
          defaultOpen={false}
          summary={specified ? count(ranges.length) : t("ingress.unlimited")}
          configured={specified}
          actions={
            <ToggleGroup
              aria-label={t("address.servicePorts")}
              value={[specified ? "ranges" : "all"]}
              disabled={pending}
              onValueChange={(modes) => {
                if (!modes[0]) return
                const enabled = modes[0] === "ranges"
                setSpecified(enabled)
                change(
                  "allowPorts",
                  enabled
                    ? ranges.length
                      ? ranges.map(parseRange)
                      : [{ single: NaN }]
                    : []
                )
              }}
            >
              <ToggleGroupItem value="all">
                {t("ingress.unlimited")}
              </ToggleGroupItem>
              <ToggleGroupItem value="ranges">
                {t("ingress.specifiedRange")}
              </ToggleGroupItem>
            </ToggleGroup>
          }
        >
          <FieldDescription className="text-ui">
            {t("ingress.help.servicePorts")}
          </FieldDescription>
          {specified && (
            <>
              {ranges.map((range, index) => {
                const parsed = parseRange(range)
                const valid =
                  parsed.single !== undefined
                    ? Number.isInteger(parsed.single) &&
                      parsed.single > 0 &&
                      parsed.single <= 65535
                    : parsed.start! > 0 &&
                      parsed.end! >= parsed.start! &&
                      parsed.end! <= 65535
                return (
                  <Field key={index}>
                    <FieldLabel
                      className="text-ui"
                      htmlFor={`ingress-range-${index}`}
                    >
                      {t("ingress.portRange", { index: index + 1 })}
                    </FieldLabel>
                    <div className="flex items-center gap-2">
                      <FieldTooltip
                        message={
                          !valid ? t("ingress.invalid.ports") : undefined
                        }
                      >
                        <Input
                          id={`ingress-range-${index}`}
                          value={range}
                          disabled={pending}
                          onChange={(event) =>
                            updateRanges(
                              ranges.map((value, i) =>
                                i === index ? event.target.value : value
                              )
                            )
                          }
                        />
                      </FieldTooltip>
                      <Button
                        type="button"
                        variant="ghost"
                        size="icon"
                        disabled={pending}
                        aria-label={t("address.remove")}
                        onClick={() =>
                          updateRanges(ranges.filter((_, i) => i !== index))
                        }
                      >
                        <XIcon />
                      </Button>
                    </div>
                  </Field>
                )
              })}
              <Button
                type="button"
                variant="outline"
                size="sm"
                className="self-start"
                disabled={pending}
                onClick={() => updateRanges([...ranges, ""])}
              >
                <PlusIcon data-icon="inline-start" />
                {t("address.add")}
              </Button>
            </>
          )}
        </ConfigurationLayout>
      )}
      <AddressList
        errors={
          invalid === "address"
            ? rowErrorTexts(
                validateFRPServerAccessHostRows(values.accessHosts),
                "address.invalidHost"
              )
            : undefined
        }
        id="ingress-access"
        defaultOpen={false}
        label={t("address.accessHosts")}
        description={t("ingress.help.accessHosts")}
        value={values.accessHosts}
        disabled={pending}
        hostSuggestions={values.connectUrls.flatMap((url) => {
          try {
            return [{ value: new URL(url).hostname.replace(/^\[|\]$/g, "") }]
          } catch {
            return []
          }
        })}
        onChange={(hosts) => change("accessHosts", hosts)}
      />
      <ConfigurationLayout
        title={t("ingress.authentication")}
        configured={node ? values.platformAuth : !!values.authToken}
        summary={
          node && values.platformAuth ? t("configuration.enabled") : undefined
        }
        actions={
          node && (
            <Field orientation="horizontal" className="w-auto">
              <FieldLabel className="text-ui" htmlFor="ingress-platform">
                {t("ingress.platformAuth")}
              </FieldLabel>
              <Switch
                id="ingress-platform"
                checked={values.platformAuth}
                disabled={pending}
                onCheckedChange={(enabled) => change("platformAuth", enabled)}
              />
            </Field>
          )
        }
      >
        {!manual && (!node || !values.platformAuth) ? (
          <SecretInput
            id="ingress-token"
            label="Token"
            value={values.authToken}
            disabled={pending}
            onChange={(token) => change("authToken", token)}
          />
        ) : undefined}
      </ConfigurationLayout>
    </FieldGroup>
  )
}
