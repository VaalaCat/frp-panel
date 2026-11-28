import { useRef, useState, useEffect, type FormEvent } from "react"
import { useMutation } from "@tanstack/react-query"
import { useTranslation } from "react-i18next"
import { $session, isSessionCurrent } from "@/lib/api/session"
import { frpServerValidationOptions } from "@/lib/query/frp-server"
import { ValidateFRPServerRawConfigRequest } from "@/lib/pb/api_frp"
import type {
  ValidateFRPServerRawConfigResponse,
  FRPConfigValidationResult,
} from "@/lib/pb/api_frp"
import {
  FRPServerInfo,
  FRPConfigMode,
  FRPConfigFormat,
} from "@/lib/pb/types_frp"
import { encodeConfigText, decodeConfigText } from "@/lib/api/frp/config"
import {
  validateFRPServerForm,
  readFRPServerForm,
  buildFRPServerFormConfig,
} from "@/lib/frp-server-config"
import type { FRPServerFormValues } from "@/lib/frp-server-config"
import { FRPServerForm } from "./frp-server-form"
import { FRPConfigFileSection } from "./frp-config-file-section"
import { ConfigurationChangeDialog } from "@/components/base/configuration-change-dialog"
import { RequestError } from "@/components/base/request-error"
import { getRequestErrorMessage } from "@/lib/api/request"
import { CodeBlock } from "@/components/base/code-block"
import { Alert, AlertTitle, AlertDescription } from "@/components/ui/alert"

type Candidate = {
  response: ValidateFRPServerRawConfigResponse
  source: FRPServerFormValues
  format: FRPConfigFormat
  manual: boolean
  revision: number
  nextValues: FRPServerFormValues
  afterText: string
  changes: { label: string; before: string; after: string }[]
  textLoss: boolean
}
export function FRPServerEditor({
  values,
  onChange,
  onSubmit,
  pending,
  creation,
  dirty,
  formId = "ingress-editor",
}: {
  values: FRPServerFormValues
  onChange: (values: FRPServerFormValues) => void
  onSubmit: (values: FRPServerFormValues) => Promise<void>
  pending: boolean
  creation: boolean
  dirty: boolean
  formId?: string
}) {
  const { t } = useTranslation()
  const validation = useMutation(frpServerValidationOptions)
  const [feedback, setFeedback] = useState<{
    raw: string
    format: number
    result: FRPConfigValidationResult
  }>()
  const [contentError, setContentError] = useState<string>()
  const [error, setError] = useState<unknown>()
  const [invalid, setInvalid] = useState<string>()
  const [candidate, setCandidate] = useState<Candidate>()
  const revision = useRef(0)
  useEffect(() => {
    revision.current++
  }, [values])
  useEffect(
    () => () => {
      revision.current++
    },
    []
  )
  const manual = values.configMode === FRPConfigMode.FRP_CONFIG_MODE_RAW
  const result =
    feedback?.raw === values.rawText && feedback.format === values.configFormat
      ? feedback.result
      : undefined
  function change(next: FRPServerFormValues) {
    revision.current++
    setFeedback(undefined)
    setError(undefined)
    setContentError(undefined)
    setInvalid(undefined)
    setCandidate(undefined)
    onChange(next)
  }
  function adopt(next: Candidate) {
    if (next.revision !== revision.current) return
    change(next.nextValues)
  }

  async function transform(nextManual: boolean, format = values.configFormat) {
    const generation = revision.current
    const origin = $session.get()
    setError(undefined)
    try {
      const original = manual
        ? values.rawText
        : decodeConfigText(buildFRPServerFormConfig(values))
      const response = await validation.mutateAsync(
        ValidateFRPServerRawConfigRequest.create({
          rawConfig: encodeConfigText(original),
          configFormat: manual
            ? values.configFormat
            : FRPConfigFormat.FRP_CONFIG_FORMAT_JSON,
          targetFormat: nextManual
            ? format
            : FRPConfigFormat.FRP_CONFIG_FORMAT_JSON,
        })
      )
      if (generation !== revision.current || !isSessionCurrent(origin)) return
      if (response.conversionError) {
        setContentError(response.conversionError)
        return
      }
      if (!nextManual && !response.serverConfigJson.length)
        throw Error(
          [
            ...(response.result?.errors ?? []),
            ...(response.result?.warnings ?? []),
          ].join("; ") || t("ingress.invalid.raw")
        )
      const converted = decodeConfigText(response.convertedRawConfig)
      if (!converted.trim()) {
        setContentError(t("ingress.invalid.raw"))
        return
      }
      const projection = readFRPServerForm(
        FRPServerInfo.create({ serverConfigJson: response.serverConfigJson })
      )
      const nextValues: FRPServerFormValues = {
        ...values,
        ...(!nextManual ? projection : {}),
        name: values.name,
        agentId: values.agentId,
        executionMode: values.executionMode,
        connectUrls: values.connectUrls,
        accessHosts: values.accessHosts,
        platformAuth: values.platformAuth,
        configJSON: nextManual
          ? values.configJSON
          : response.convertedRawConfig,
        rawText: nextManual ? converted : "",
        configMode: nextManual
          ? FRPConfigMode.FRP_CONFIG_MODE_RAW
          : FRPConfigMode.FRP_CONFIG_MODE_STRUCTURED,
        configFormat: nextManual
          ? format
          : FRPConfigFormat.FRP_CONFIG_FORMAT_JSON,
      }
      const afterText = nextManual
        ? converted
        : decodeConfigText(buildFRPServerFormConfig(nextValues))
      const changes: Candidate["changes"] = []
      if (!nextManual) {
        const before = JSON.parse(converted) as Record<string, unknown>
        const after = JSON.parse(afterText) as Record<string, unknown>
        for (const key of new Set([
          ...Object.keys(before),
          ...Object.keys(after),
        ]))
          if (JSON.stringify(before[key]) !== JSON.stringify(after[key]))
            changes.push({
              label: key,
              before: JSON.stringify(before[key]) ?? "—",
              after: JSON.stringify(after[key]) ?? "—",
            })
      }
      const textLoss = manual && original !== afterText
      const next: Candidate = {
        response,
        source: values,
        format,
        manual: nextManual,
        revision: generation,
        nextValues,
        afterText,
        changes,
        textLoss,
      }
      if (textLoss || changes.length) setCandidate(next)
      else adopt(next)
    } catch (failure) {
      if (generation === revision.current && isSessionCurrent(origin))
        setError(failure)
    }
  }
  async function submit(event: FormEvent) {
    event.preventDefault()
    if (pending || validation.isPending || (!creation && !dirty)) return
    setError(undefined)
    const issue = validateFRPServerForm(values)
    setInvalid(issue)
    if (issue) return
    const origin = $session.get()
    const generation = revision.current
    try {
      if (manual) {
        const response = await validation.mutateAsync(
          ValidateFRPServerRawConfigRequest.create({
            rawConfig: encodeConfigText(values.rawText),
            configFormat: values.configFormat,
          })
        )
        if (generation !== revision.current || !isSessionCurrent(origin)) return
        if (!response.result) throw Error("Missing validation result")
        setFeedback({
          raw: values.rawText,
          format: values.configFormat,
          result: response.result,
        })
        if (response.result.blockingErrors.length) return
      }
      if (generation === revision.current && isSessionCurrent(origin))
        await onSubmit(values)
    } catch (failure) {
      if (generation === revision.current && isSessionCurrent(origin))
        setError(failure)
    }
  }
  const configText = manual
    ? values.rawText
    : decodeConfigText(buildFRPServerFormConfig(values))
  return (
    <form
      id={formId}
      className="flex w-full min-w-0 flex-col gap-4"
      onSubmit={submit}
    >
      <FRPServerForm
        values={values}
        creation={creation}
        pending={pending}
        invalid={invalid}
        onChange={change}
      />
      <FRPConfigFileSection
        text={configText}
        format={
          manual ? values.configFormat : FRPConfigFormat.FRP_CONFIG_FORMAT_JSON
        }
        manual={manual}
        pending={pending || validation.isPending}
        error={
          invalid === "raw"
            ? t("ingress.invalid.raw")
            : contentError ||
              result?.blockingErrors.join("; ") ||
              (error ? getRequestErrorMessage(error, t) : undefined)
        }
        onTextChange={(text) => change({ ...values, rawText: text })}
        onFormatChange={(format) => {
          void transform(true, format)
        }}
        onManualChange={(next) => {
          void transform(
            next,
            manual
              ? values.configFormat
              : FRPConfigFormat.FRP_CONFIG_FORMAT_JSON
          )
        }}
        notice={
          values.executionMode === "node" && values.platformAuth ? (
            <p className="text-ui color-muted">
              {t("ingress.platformAttached")}
            </p>
          ) : undefined
        }
      />
      {result &&
        !!(result.warnings.length + result.errors.length) &&
        !result.blockingErrors.length && (
          <Alert>
            <AlertTitle className="text-section">
              {t("ingress.warnings")}
            </AlertTitle>
            <AlertDescription className="text-ui">
              {[...new Set([...result.errors, ...result.warnings])].map(
                (message, index) => (
                  <p key={index}>{message}</p>
                )
              )}
            </AlertDescription>
          </Alert>
        )}
      {!!error && <RequestError error={error} />}
      <ConfigurationChangeDialog
        open={!!candidate && candidate.source === values}
        onOpenChange={(open) => {
          if (!open) setCandidate(undefined)
        }}
        title={t("ingress.preview")}
        description={
          candidate?.textLoss ? t("configuration.textLoss") : undefined
        }
        changes={candidate?.changes ?? []}
        preview={
          candidate && (
            <>
              <CodeBlock
                value={candidate.source.rawText}
                label={t("configuration.before")}
                description={`${t(candidate.source.configMode === FRPConfigMode.FRP_CONFIG_MODE_RAW ? "configuration.manual" : "configuration.generated")} · ${FRPConfigFormat[candidate.source.configMode === FRPConfigMode.FRP_CONFIG_MODE_RAW ? candidate.source.configFormat : FRPConfigFormat.FRP_CONFIG_FORMAT_JSON].replace("FRP_CONFIG_FORMAT_", "")}`}
                copyLabel={t("common.actions.copy")}
              />
              <CodeBlock
                value={candidate.afterText}
                label={t("configuration.after")}
                description={`${t(candidate.manual ? "configuration.manual" : "configuration.generated")} · ${FRPConfigFormat[candidate.nextValues.configFormat].replace("FRP_CONFIG_FORMAT_", "")}`}
                copyLabel={t("common.actions.copy")}
              />
            </>
          )
        }
        confirmLabel={t("service.adopt")}
        pending={pending}
        onConfirm={() => {
          if (candidate) adopt(candidate)
        }}
      />
    </form>
  )
}
