import { useEffect, useState } from "react"
import { useTranslation } from "react-i18next"
import {
  useMutation,
  useIsMutating,
  useQuery,
  useQueryClient,
} from "@tanstack/react-query"
import { $session, isSessionCurrent } from "@/lib/api/session"
import { downloadBlob } from "@/lib/utils"
import {
  frpClientConfigOptions,
  frpClientMutationOptions,
  frpClientMutationKey,
  frpClientValidationOptions,
} from "@/lib/query/frp-client"
import {
  decodeConfigText,
  encodeConfigText,
  frpConfigTextFormat,
} from "@/lib/api/frp/config"
import {
  readFRPClientCommon,
  buildFRPClientCommonConfig,
} from "@/lib/frp-client-config"
import {
  UpdateFRPClientRequest,
  UpdateFRPClientCommonConfigRequest,
  ValidateFRPClientRawConfigRequest,
} from "@/lib/pb/api_frp"
import {
  FRPConfigMode,
  FRPConfigFormat,
  type FRPClientInfo,
} from "@/lib/pb/types_frp"
import { Button } from "@/components/ui/button"
import { Skeleton } from "@/components/ui/skeleton"
import { RequestError } from "@/components/base/request-error"
import { FRPConfigFileSection } from "./frp-config-file-section"
import { ConfigurationLayout } from "@/components/base/configuration-layout"
import { CodeBlock } from "@/components/base/code-block"
import { FRPClientCommonForm } from "./frp-client-common-form"
import { PageActions } from "@/components/base/page-layout"
import { useDraftBaseline } from "@/hooks/use-draft-baseline"
import type { DraftBaselineRules } from "@/lib/draft-baseline"

function editableText(client: FRPClientInfo) {
  if (client.configMode === FRPConfigMode.FRP_CONFIG_MODE_RAW)
    return decodeConfigText(client.rawConfig)
  const common = readFRPClientCommon(decodeConfigText(client.commonConfigJson))
  delete common.user
  return JSON.stringify(common, null, 2)
}

type ConfigurationDraft = { text: string; format: FRPConfigFormat }

const configurationRules: DraftBaselineRules<
  FRPClientInfo,
  ConfigurationDraft
> = {
  readDraft: (c) => ({ text: editableText(c), format: c.configFormat }),
  isSameSaved: (a, b) => a.version === b.version,
  isSameDraft: (a, b) => a.text === b.text && a.format === b.format,
}

export function FRPClientConfiguration({
  client,
  active,
  canMutate,
  onDirtyChange,
}: {
  client: FRPClientInfo
  active: boolean
  canMutate: boolean
  onDirtyChange(dirty: boolean): void
}) {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState<unknown>()
  const [warnings, setWarnings] = useState<string[]>([])
  const busy =
    useIsMutating({ mutationKey: frpClientMutationKey(client.frpClientId) }) > 0
  const pending = busy || saving
  const edit = useDraftBaseline({
    saved: client,
    pending,
    rules: configurationRules,
  })
  const { text, format } = edit.draft
  const mutation = useMutation(
    frpClientMutationOptions(queryClient, client.frpClientId)
  )
  const validation = useMutation(frpClientValidationOptions)
  const generated = useQuery({
    ...frpClientConfigOptions(client.frpClientId, client.version),
    enabled: active,
  })
  const raw = edit.baseline.configMode === FRPConfigMode.FRP_CONFIG_MODE_RAW
  useEffect(() => {
    onDirtyChange(edit.dirty)
  }, [edit.dirty, onDirtyChange])
  async function save() {
    if (
      pending ||
      !canMutate ||
      !edit.dirty ||
      queryClient.isMutating({
        mutationKey: frpClientMutationKey(client.frpClientId),
      })
    )
      return
    const origin = $session.get()
    setError(undefined)
    setWarnings([])
    setSaving(true)
    try {
      const base = {
        frpClientId: client.frpClientId,
        expectedVersion: edit.baseline.version,
      }
      if (raw) {
        const response = await validation.mutateAsync(
          ValidateFRPClientRawConfigRequest.create({
            rawConfig: encodeConfigText(text),
          })
        )
        if (!isSessionCurrent(origin)) return
        if (!response.result) throw Error(t("common.errors.emptyResponse"))
        setWarnings([...response.result.errors, ...response.result.warnings])
        if (response.result.blockingErrors.length)
          throw Error(response.result.blockingErrors.join("; "))
      }
      const response = await mutation.mutateAsync(
        raw
          ? {
              action: "update",
              request: UpdateFRPClientRequest.create({
                ...base,
                rawConfig: encodeConfigText(text),
                configFormat: format,
              }),
            }
          : {
              action: "common",
              request: UpdateFRPClientCommonConfigRequest.create({
                ...base,
                commonConfigJson: buildFRPClientCommonConfig(
                  text,
                  origin.user?.userName ?? ""
                ),
              }),
            }
      )
      if (!isSessionCurrent(origin)) return
      if (response.client) {
        edit.commit(response.client)
      } else if (response.version) {
        const updated = {
          ...edit.baseline,
          version: response.version,
          commonConfigJson: buildFRPClientCommonConfig(
            text,
            origin.user?.userName ?? ""
          ),
        }
        edit.commit(updated)
      }
    } catch (failure) {
      if (isSessionCurrent(origin)) setError(failure)
    } finally {
      if (isSessionCurrent(origin)) setSaving(false)
    }
  }
  function download() {
    if (!generated.data) return
    const extension = raw
      ? frpConfigTextFormat(generated.data.configFormat)
      : "json"
    downloadBlob(
      new Blob([Uint8Array.from(generated.data.config).buffer], {
        type: "text/plain;charset=utf-8",
      }),
      `frpc-${client.frpClientId}.${extension}`
    )
  }
  return (
    <div className="flex w-full min-w-0 flex-col gap-4">
      {edit.stale && (
        <p role="status" className="text-ui color-warning">
          {t("edit.savedChanged")}
        </p>
      )}
      <p className="text-ui color-muted">
        {t(raw ? "connector.rawHint" : "connector.commonHint")}
      </p>
      {raw ? (
        <FRPConfigFileSection
          text={text}
          format={format}
          manual
          pending={pending || !canMutate}
          allowModeChange={false}
          onTextChange={(next) => edit.setDraft({ ...edit.draft, text: next })}
          onFormatChange={(next) =>
            edit.setDraft({ ...edit.draft, format: next })
          }
          onManualChange={() => {}}
          notice={
            <p className="text-ui color-muted">{t("connector.formatHint")}</p>
          }
        />
      ) : (
        <FRPClientCommonForm
          text={text}
          onChange={(next) => edit.setDraft({ ...edit.draft, text: next })}
          disabled={pending || !canMutate}
          bound={!!client.frpServerId}
        />
      )}
      {edit.dirty && (
        <p role="status" className="text-ui color-warning">
          {t("edit.unsent")}
        </p>
      )}
      {!!warnings.length && (
        <div role="status" className="text-ui color-warning">
          {[...new Set(warnings)].map((message) => (
            <p key={message}>{message}</p>
          ))}
        </div>
      )}
      {!!error && <RequestError error={error} />}
      {active && (
        <PageActions>
          <Button
            variant="outline"
            disabled={pending || !edit.dirty}
            onClick={() => {
              edit.revert()
              setError(undefined)
              setWarnings([])
            }}
          >
            {t("ingress.revert")}
          </Button>
          <Button
            disabled={pending || !canMutate || !edit.dirty || edit.stale}
            onClick={() => void save()}
          >
            {t("ingress.apply")}
          </Button>
        </PageActions>
      )}
      <ConfigurationLayout
        title={t("connector.fullConfig")}
        defaultOpen={false}
        configured={!!generated.data}
        summary={
          raw
            ? FRPConfigFormat[format].replace("FRP_CONFIG_FORMAT_", "")
            : "JSON"
        }
      >
        <p className="text-ui color-muted">{t("connector.savedConfigHint")}</p>
        {!!generated.error && (
          <RequestError
            error={generated.error}
            onRetry={() => {
              void generated.refetch()
            }}
          />
        )}
        {generated.data ? (
          <>
            <CodeBlock
              value={decodeConfigText(generated.data.config)}
              displayValue={
                raw
                  ? undefined
                  : JSON.stringify(
                      JSON.parse(decodeConfigText(generated.data.config)),
                      null,
                      2
                    )
              }
              label={t("connector.fullConfig")}
              copyLabel={t("common.actions.copy")}
            />
            <Button variant="outline" className="self-start" onClick={download}>
              {t("connector.download")}
            </Button>
          </>
        ) : (
          !generated.error && <Skeleton className="h-48 w-full" />
        )}
      </ConfigurationLayout>
    </div>
  )
}
