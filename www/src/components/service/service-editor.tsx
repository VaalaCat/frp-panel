import { useEffect, useRef, useState } from "react"
import type { FormEvent, ReactNode } from "react"
import { useLocation } from "react-router"
import { useMutation, useQuery } from "@tanstack/react-query"
import { useTranslation } from "react-i18next"
import {
  serviceValidationOptions,
  servicePreviewOptions,
  serviceConfigPreviewOptions,
} from "@/lib/query/service"
import type { ServiceDraft } from "@/lib/service-config"
import {
  servicePlacementMissing,
  validateServiceConnection,
} from "@/lib/service-config"
import type { FRPClientInfo } from "@/lib/pb/types_frp"
import {
  ValidateFRPClientProxyRawConfigRequest,
  PreviewFRPClientProxyConfigRequest,
} from "@/lib/pb/api_frp"
import type {
  ValidateFRPClientProxyRawConfigResponse,
  PreviewFRPClientProxyConfigResponse,
} from "@/lib/pb/api_frp"
import { FRPConfigFormat } from "@/lib/pb/types_frp"
import {
  encodeConfigText,
  encodeConfigJson,
  decodeConfigText,
} from "@/lib/api/frp/config"
import { $session, isSessionCurrent } from "@/lib/api/session"
import { WorkerTarget } from "@/components/worker/worker-target"
import { ServiceForm } from "./service-form"
import { ServicePlacement } from "./service-placement"
import { FieldGroup } from "@/components/ui/field"
import { Alert, AlertTitle, AlertDescription } from "@/components/ui/alert"
import { FRPConfigFileSection } from "@/components/frp/frp-config-file-section"
import { ConfigurationChangeDialog } from "@/components/base/configuration-change-dialog"
import { CodeBlock } from "@/components/base/code-block"
import { RequestError } from "@/components/base/request-error"
import { getRequestErrorMessage } from "@/lib/api/request"
import { serviceIngressOptions } from "@/lib/query/service"
import { ServiceAccess } from "./service-access"
import { ConfigurationLayout } from "@/components/base/configuration-layout"
import {
  validateServiceListener,
  serviceAddressSuggestions,
} from "@/lib/service-url"
import type { AddressValue } from "@/lib/address"
import {
  serviceAccessMode,
  serviceProtocols,
  workerServiceProtocols,
} from "@/lib/service-config"
import { visitorEditorPath } from "@/lib/frp-visitor"
import type { ProxyFormPatch, ServiceProtocol } from "@/lib/service-config"
import {
  readServiceFormDraft,
  changeServiceFormDraft,
  changeServiceFormProtocol,
  evaluateServiceFormDraft,
  listenerFieldLabels,
  publicUrlSchemes,
  publicUrlIssue,
  submittedPublicUrl,
} from "@/lib/service-form-draft"
import type { ServiceFormDraft } from "@/lib/service-form-draft"

export function ServiceEditor({
  value,
  onChange,
  disabled,
  onSubmit,
  creation,
  dirty,
  formId = "service-editor",
  onDirtyChange,
  workerId,
  agentIds,
  defaultName,
  entryNotice,
  visitorConnectorId,
  fixedConnector,
}: {
  value: ServiceDraft
  onChange: (value: ServiceDraft) => void
  disabled: boolean
  onSubmit: (
    value: ServiceDraft,
    checked: ValidateFRPClientProxyRawConfigResponse
  ) => Promise<void>
  creation: boolean
  dirty: boolean
  formId?: string
  workerId?: string
  agentIds?: string[]
  // 名称还没改过时，默认名跟着所选协议（Worker 发布用）。
  defaultName?: (protocol: ServiceProtocol) => string
  entryNotice?: ReactNode
  // 服务已存在时，「访问方式」里的「添加访问者」链到这个连接器。
  visitorConnectorId?: string
  // 只在创建时用：节点、网关、隧道地址都由这个连接器决定。
  fixedConnector?: FRPClientInfo
  onDirtyChange?: (dirty: boolean) => void
}) {
  const { t } = useTranslation()
  const location = useLocation()
  const protocols: readonly ServiceProtocol[] = workerId
    ? workerServiceProtocols
    : serviceProtocols
  const supportsProtocol = (type: string) =>
    (protocols as readonly string[]).includes(type)
  const validation = useMutation(serviceValidationOptions)
  const preview = useMutation(servicePreviewOptions)
  const inspect = validation.mutateAsync
  const [mode, setMode] = useState<"form" | "raw">("form")
  const [formDraft, setFormDraft] = useState<ServiceFormDraft>()
  const [initialPublicURL] = useState(value.publicUrl)
  const [accessOverride, setAccessOverride] = useState(!!value.publicUrl)
  const [initialPlacement] = useState(() => ({
    agentId: value.agentId,
    serverId: value.serverId,
    connectUrl: value.connectUrl,
  }))
  const server = useQuery({
    ...serviceIngressOptions(value.serverId),
    enabled: !!value.serverId,
  })
  const revision = useRef(0)
  const [view, setView] = useState<{
    raw: string
    format: FRPConfigFormat
    response: ValidateFRPClientProxyRawConfigResponse
  }>()
  const [candidate, setCandidate] = useState<{
    source: ServiceDraft
    before: Pick<ServiceDraft, "rawConfig" | "configFormat">
    response: PreviewFRPClientProxyConfigResponse
    mode?: "raw" | "form"
    revision: number
  }>()
  const [submitted, setSubmitted] = useState(false)
  const [conversionRequested, setConversionRequested] = useState(false)
  const [contentError, setContentError] = useState<string>()
  const [error, setError] = useState<unknown>()
  const [configurationError, setConfigurationError] = useState<unknown>()
  const currentView =
    view?.raw === value.rawConfig && view.format === value.configFormat
      ? view.response
      : undefined
  // 表单和手动模式各有一个当前来源；服务端解析快照不覆盖正在编辑的表单。
  const proxyJSON = currentView?.proxyConfigJson.length
    ? decodeConfigText(currentView.proxyConfigJson)
    : undefined
  const activeForm =
    mode === "form"
      ? (formDraft ?? (proxyJSON ? readServiceFormDraft(proxyJSON) : undefined))
      : proxyJSON
        ? readServiceFormDraft(proxyJSON)
        : undefined
  if (mode === "form" && !formDraft && activeForm) setFormDraft(activeForm)
  const formView = activeForm
    ? evaluateServiceFormDraft(
        activeForm,
        server.data?.server,
        protocols,
        !!workerId
      )
    : undefined
  const patch = mode === "form" ? (formView?.patch ?? {}) : {}
  const hasPatch = Object.keys(patch).length > 0
  const formDirty = mode === "form" && !!formView?.dirty
  const generated = useQuery({
    ...serviceConfigPreviewOptions(
      PreviewFRPClientProxyConfigRequest.create({
        rawConfig: encodeConfigText(value.rawConfig),
        configFormat: value.configFormat,
        targetFormat: value.configFormat,
        formPatchJson: hasPatch ? encodeConfigJson(patch) : undefined,
      })
    ),
    enabled: mode === "form" && hasPatch,
  })
  // 配置文件、转换和提交消费同一份当前文件，不把旧原文当作当前草稿。
  const currentFile =
    mode === "form" && formDirty && !formView?.valid
      ? undefined
      : hasPatch
        ? generated.data && {
            rawConfig: decodeConfigText(generated.data.rawConfig),
            configFormat: generated.data.configFormat,
          }
        : { rawConfig: value.rawConfig, configFormat: value.configFormat }
  const protocol =
    mode === "form"
      ? (formView?.protocol ?? "")
      : (currentView?.proxyType ?? "")
  const accessIssue =
    accessOverride && serviceAccessMode(protocol) === "address"
      ? publicUrlIssue(protocol, value.publicUrl)
      : undefined
  const accessValid = !accessIssue
  const formIssue = formView?.listenerError
    ? t(formView.listenerError.code, {
        field: formView.listenerError.field
          ? t(listenerFieldLabels[formView.listenerError.field])
          : undefined,
        value: formView.listenerError.value,
        suffix: formView.listenerError.suffix,
        protocols: formView.listenerError.protocols,
      })
    : formView?.targetError
      ? t(formView.targetError)
      : Object.values(formView?.pluginErrors ?? {})[0]
        ? t(Object.values(formView!.pluginErrors)[0]!)
        : formView?.bandwidthInvalid
          ? t("address.errors.invalid")
          : undefined
  useEffect(() => {
    onDirtyChange?.(formDirty || accessOverride !== !!initialPublicURL)
  }, [formDirty, accessOverride, initialPublicURL, onDirtyChange])
  const result = currentView?.result
  const listenerError = validateServiceListener(protocol, server.data?.server)
  const protocolIssue =
    currentView?.proxyType && !supportsProtocol(currentView.proxyType)
      ? t("address.errors.unsupportedProtocol", {
          protocols: protocols.join(", ").toUpperCase(),
        })
      : undefined
  // 创建时没有固定连接器就没有原位置，节点、网关和隧道地址都要选；
  // 连接器保存的隧道地址不拿去和网关当前的地址列表比。
  const originalPlacement =
    creation && !fixedConnector ? undefined : initialPlacement
  const connectionError = validateServiceConnection(
    value,
    server.data?.server,
    originalPlacement
  )
  const placementMissing =
    submitted && servicePlacementMissing(value, originalPlacement)
  const locked = disabled || preview.isPending
  const placementLocked = (!!workerId && !creation) || !!fixedConnector
  useEffect(() => {
    revision.current++
  }, [value])
  useEffect(
    () => () => {
      revision.current++
    },
    []
  )
  useEffect(() => {
    const origin = $session.get()
    let canceled = false
    const timer = setTimeout(() => {
      void inspect(
        ValidateFRPClientProxyRawConfigRequest.create({
          rawConfig: encodeConfigText(value.rawConfig),
          configFormat: value.configFormat,
        })
      )
        .then((response) => {
          if (!canceled && isSessionCurrent(origin))
            setView({
              raw: value.rawConfig,
              format: value.configFormat,
              response,
            })
        })
        .catch((failure) => {
          if (!canceled && isSessionCurrent(origin))
            setConfigurationError(failure)
        })
    }, 250)
    return () => {
      canceled = true
      clearTimeout(timer)
    }
  }, [value.rawConfig, value.configFormat, inspect])
  function change(next: ServiceDraft) {
    revision.current++
    setError(undefined)
    setConfigurationError(undefined)
    setContentError(undefined)
    setCandidate(undefined)
    onChange(next)
  }
  function adopt(next: NonNullable<typeof candidate>) {
    if (next.revision !== revision.current) return
    change({
      ...next.source,
      rawConfig: decodeConfigText(next.response.rawConfig),
      configFormat: next.response.configFormat,
    })
    const config = next.response.proxyConfigJson.length
      ? JSON.parse(decodeConfigText(next.response.proxyConfigJson))
      : ({} as Record<string, unknown>)
    setView({
      raw: decodeConfigText(next.response.rawConfig),
      format: next.response.configFormat,
      response: {
        result: next.response.result,
        proxyConfigJson: next.response.proxyConfigJson,
        name: String(config.name ?? ""),
        proxyType: String(config.type ?? ""),
      },
    })
    setFormDraft(
      next.mode === "raw"
        ? undefined
        : readServiceFormDraft(JSON.stringify(config))
    )
    if (next.mode) setMode(next.mode)
    setCandidate(undefined)
  }
  async function transform(
    format = value.configFormat,
    nextMode?: "raw" | "form"
  ) {
    if (mode === "form" && formDirty && !formView?.valid) {
      setConversionRequested(true)
      return
    }
    if (!currentFile) return
    const generation = revision.current
    const origin = $session.get()
    setError(undefined)
    setConfigurationError(undefined)
    try {
      const response = await preview.mutateAsync(
        PreviewFRPClientProxyConfigRequest.create({
          rawConfig: encodeConfigText(currentFile.rawConfig),
          configFormat: currentFile.configFormat,
          targetFormat: format,
        })
      )
      if (generation !== revision.current || !isSessionCurrent(origin)) return
      if (
        (nextMode !== "raw" && response.result?.blockingErrors.length) ||
        (nextMode === "form" && !response.proxyConfigJson.length)
      ) {
        setContentError(
          response.result?.blockingErrors.join("; ") || t("ingress.invalid.raw")
        )
        return
      }
      const next = {
        source: value,
        before: currentFile,
        response,
        mode: nextMode,
        revision: generation,
      }
      if (
        decodeConfigText(response.rawConfig) !== currentFile.rawConfig ||
        response.configFormat !== currentFile.configFormat
      )
        setCandidate(next)
      else adopt(next)
    } catch (failure) {
      if (generation === revision.current && isSessionCurrent(origin))
        setConfigurationError(failure)
    }
  }
  function selectMode(manual: boolean) {
    if (mode === "form" && formDirty && !formView?.valid) {
      setConversionRequested(true)
      return
    }
    if (manual && !hasPatch) {
      setFormDraft(undefined)
      setMode("raw")
    } else void transform(value.configFormat, manual ? "raw" : "form")
  }
  async function submit(event: FormEvent) {
    event.preventDefault()
    setSubmitted(true)
    if (
      locked ||
      validation.isPending ||
      (!creation && !dirty && !hasPatch) ||
      (mode === "form" && !formView?.valid) ||
      !accessValid ||
      !!listenerError ||
      (mode === "raw" && !!protocolIssue) ||
      !!connectionError ||
      servicePlacementMissing(value, originalPlacement) ||
      (!!value.serverId && !server.data)
    )
      return
    const origin = $session.get()
    const generation = revision.current
    setError(undefined)
    setConfigurationError(undefined)
    let submitted: ServiceDraft
    let checked: ValidateFRPClientProxyRawConfigResponse
    try {
      // 用户点击应用时可仍在生成文件；等待同一个请求，不丢弃这次操作。
      const response =
        !currentFile && hasPatch
          ? (
              await generated.refetch({
                cancelRefetch: false,
                throwOnError: true,
              })
            ).data
          : undefined
      if (generation !== revision.current || !isSessionCurrent(origin)) return
      const file =
        currentFile ??
        (response && {
          rawConfig: decodeConfigText(response.rawConfig),
          configFormat: response.configFormat,
        })
      if (!file) return
      submitted = {
        ...value,
        ...file,
        connectUrl:
          value.connectUrl || server.data?.server?.connectUrls[0] || "",
      }
      checked = await inspect(
        ValidateFRPClientProxyRawConfigRequest.create({
          rawConfig: encodeConfigText(submitted.rawConfig),
          configFormat: submitted.configFormat,
        })
      )
      if (generation !== revision.current || !isSessionCurrent(origin)) return
      // 以校验过的最终文件的协议为准：原文模式改成私有或 TCPMUX 时也不带公网地址。
      submitted = {
        ...submitted,
        publicUrl: submittedPublicUrl(checked.proxyType, submitted.publicUrl),
      }
      if (!hasPatch)
        setView({
          raw: value.rawConfig,
          format: value.configFormat,
          response: checked,
        })
      if (!checked.result) return
      if (checked.result.blockingErrors.length) {
        setContentError(checked.result.blockingErrors.join("; "))
        return
      }
      if (!supportsProtocol(checked.proxyType)) {
        setContentError(
          t("address.errors.unsupportedProtocol", {
            protocols: protocols.join(", ").toUpperCase(),
          })
        )
        return
      }
      if (validateServiceListener(checked.proxyType, server.data?.server))
        return
    } catch (failure) {
      if (generation === revision.current && isSessionCurrent(origin))
        setConfigurationError(failure)
      return
    }
    try {
      await onSubmit(submitted, checked)
    } catch (failure) {
      if (generation === revision.current && isSessionCurrent(origin))
        setError(failure)
    }
  }
  function editForm(
    field: Parameters<typeof changeServiceFormDraft>[1],
    next: string | ProxyFormPatch,
    segment?: keyof AddressValue
  ) {
    if (!activeForm || mode !== "form") return
    revision.current++
    setFormDraft(
      field === "protocol"
        ? changeServiceFormProtocol(
            activeForm,
            String(next) as ServiceProtocol,
            server.data?.server,
            defaultName
          )
        : changeServiceFormDraft(
            activeForm,
            field,
            next,
            server.data?.server,
            segment
          )
    )
    setCandidate(undefined)
    setContentError(undefined)
    setConfigurationError(undefined)
    setError(undefined)
  }
  // 新访问者以这个服务的协议和名称作为初值，密钥仍在本页显示后手动填。
  const visitorTo = visitorConnectorId
    ? visitorEditorPath(location, visitorConnectorId, undefined, {
        visitorType: protocol,
        serverName: String(formView?.fields.name ?? ""),
      })
    : undefined
  const access = (
    <ServiceAccess
      value={value.publicUrl}
      generated={formView?.generated}
      override={accessOverride}
      onOverrideChange={(enabled, publicUrl) => {
        setAccessOverride(enabled)
        change({ ...value, publicUrl })
      }}
      onChange={(publicUrl) => change({ ...value, publicUrl })}
      error={accessIssue ? t(accessIssue) : undefined}
      suggestions={
        formView
          ? serviceAddressSuggestions(
              server.data?.server,
              formView.fields,
              formView.generated?.host ?? "",
              value.publicUrl
            ).map((option) => ({
              ...option,
              description: option.description
                ? t(option.description as "service.suggestions.entry")
                : undefined,
            }))
          : []
      }
      schemes={publicUrlSchemes(protocol)}
      disabled={locked}
    />
  )
  const entryPlacement = (
    <FieldGroup className="gap-1.5">
      <ServicePlacement
        section="entry"
        fieldError={
          listenerError
            ? t(listenerError)
            : placementMissing && !value.serverId
              ? t("service.ingress")
              : undefined
        }
        value={value}
        onChange={change}
        disabled={locked || placementLocked}
        server={server.data?.server}
        connectorName={fixedConnector?.name}
      />
      {entryNotice}
    </FieldGroup>
  )
  const connectionPlacement = (
    <ServicePlacement
      section="connection"
      fieldError={
        connectionError === "unavailable"
          ? t("service.connectionErrors.unavailable")
          : undefined
      }
      value={value}
      onChange={change}
      disabled={locked || placementLocked}
      server={server.data?.server}
      // 已有服务没有登记网关：连接器用自己的配置，隧道地址不能在这里改。
      external={!creation && !value.serverId}
    />
  )
  const targetPlacement = (
    <FieldGroup>
      {(!workerId || creation) && (
        <ServicePlacement
          section="target"
          fieldError={
            placementMissing && !value.agentId
              ? t("ingress.invalid.node")
              : undefined
          }
          value={value}
          onChange={change}
          disabled={locked || placementLocked}
          agentIds={agentIds}
        />
      )}
      {workerId && <WorkerTarget id={workerId} />}
    </FieldGroup>
  )
  return (
    <form
      onSubmit={(event) => {
        void submit(event)
      }}
      id={formId}
      className="flex w-full min-w-0 flex-col gap-4"
    >
      {!!server.error && (
        <RequestError
          error={server.error}
          onRetry={() => {
            void server.refetch()
          }}
        />
      )}
      {formView ? (
        <ServiceForm
          view={formView}
          onChange={editForm}
          access={access}
          publicURL={value.publicUrl}
          server={server.data?.server}
          entryPlacement={entryPlacement}
          connectionPlacement={connectionPlacement}
          targetLocked={!!workerId}
          protocols={protocols}
          visitorTo={visitorTo}
          targetPlacement={targetPlacement}
          disabled={
            locked ||
            (mode === "raw" && !currentView) ||
            (!!value.serverId && !server.data)
          }
          creation={creation}
          advanced={mode === "raw"}
        />
      ) : (
        <FieldGroup>
          {access}
          <ConfigurationLayout title={t("ingress.title")}>
            {entryPlacement}
          </ConfigurationLayout>
          <ConfigurationLayout title={t("service.target")}>
            {connectionPlacement}
            {targetPlacement}
          </ConfigurationLayout>
        </FieldGroup>
      )}
      <FRPConfigFileSection
        text={currentFile?.rawConfig ?? ""}
        format={currentFile?.configFormat ?? value.configFormat}
        manual={mode === "raw"}
        pending={locked || (hasPatch && generated.isPending)}
        error={
          (mode === "form" && conversionRequested && formDirty
            ? formIssue
            : undefined) ||
          contentError ||
          (mode === "raw" ? protocolIssue : undefined) ||
          (mode === "raw" ? result?.blockingErrors.join("; ") : undefined) ||
          (configurationError
            ? getRequestErrorMessage(configurationError, t)
            : undefined) ||
          (hasPatch && generated.error
            ? getRequestErrorMessage(generated.error, t)
            : undefined)
        }
        onTextChange={(text) => change({ ...value, rawConfig: text })}
        onFormatChange={(format) => {
          void transform(format)
        }}
        onManualChange={selectMode}
      />
      {result &&
        !hasPatch &&
        !result.blockingErrors.length &&
        result.warnings.length > 0 && (
          <Alert
            variant={result.blockingErrors.length ? "destructive" : "default"}
          >
            <AlertTitle className="text-section">
              {t(
                result.blockingErrors.length
                  ? "ingress.blocked"
                  : "ingress.warnings"
              )}
            </AlertTitle>
            <AlertDescription className="text-ui wrap-anywhere">
              {[...new Set([...result.blockingErrors, ...result.warnings])].map(
                (message, i) => (
                  <p key={i}>{message}</p>
                )
              )}
            </AlertDescription>
          </Alert>
        )}
      {!!(error || configurationError) && (
        <RequestError error={error || configurationError} />
      )}
      {hasPatch && !!generated.error && (
        <RequestError
          error={generated.error}
          onRetry={() => {
            void generated.refetch()
          }}
        />
      )}
      {/* 当前表单修改已包含在转换前文件中，转换只改变格式或编辑方式。 */}
      <ConfigurationChangeDialog
        open={!!candidate && candidate.source === value}
        onOpenChange={(open) => {
          if (!open) setCandidate(undefined)
        }}
        title={t("service.preview")}
        description={t("configuration.textLoss")}
        changes={[]}
        preview={
          candidate && (
            <>
              <CodeBlock
                value={candidate.before.rawConfig}
                label={t("configuration.before")}
                description={`${t(mode === "raw" ? "configuration.manual" : "configuration.generated")} · ${FRPConfigFormat[candidate.before.configFormat].replace("FRP_CONFIG_FORMAT_", "")}`}
                copyLabel={t("common.actions.copy")}
              />
              <CodeBlock
                value={decodeConfigText(candidate.response.rawConfig)}
                label={t("configuration.after")}
                description={`${t((candidate.mode ?? mode) === "raw" ? "configuration.manual" : "configuration.generated")} · ${FRPConfigFormat[candidate.response.configFormat].replace("FRP_CONFIG_FORMAT_", "")}`}
                copyLabel={t("common.actions.copy")}
              />
            </>
          )
        }
        confirmLabel={t("service.adopt")}
        pending={locked}
        onConfirm={() => {
          if (candidate) adopt(candidate)
        }}
      />
    </form>
  )
}
