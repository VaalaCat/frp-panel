import { useEffect, useState, type FormEvent } from "react"
import { Link, useNavigate, useSearchParams } from "react-router"
import { useStore } from "@nanostores/react"
import { useMutation, useQueryClient } from "@tanstack/react-query"
import { useTranslation } from "react-i18next"
import { notifySuccess } from "@/lib/notify"
import { $session, isSessionCurrent } from "@/lib/api/session"
import { ValidateFRPClientRawConfigRequest } from "@/lib/pb/api_frp"
import { FRPConfigMode, FRPConfigFormat } from "@/lib/pb/types_frp"
import { encodeConfigText } from "@/lib/api/frp/config"
import {
  readFRPClientDraft,
  validateFRPClientDraft,
  buildFRPClientCreateRequest,
} from "@/lib/frp-client-config"
import {
  frpClientCreateOptions,
  frpClientCreateKey,
  frpClientValidationOptions,
} from "@/lib/query/frp-client"
import { getReturnTarget, type ReturnTarget } from "@/lib/return-path"
import { PageLayout } from "@/components/base/page-layout"
import { FormInput } from "@/components/base/form-input"
import { RequestError } from "@/components/base/request-error"
import { FRPConfigFileSection } from "./frp-config-file-section"
import { UnsavedChangesGuard } from "@/components/base/unsaved-changes-guard"
import { AgentCombobox } from "@/components/agent/agent-combobox"
import { FRPClientGatewayField } from "./frp-client-gateway-field"
import { FRPClientCommonForm } from "./frp-client-common-form"
import { PlusIcon } from "lucide-react"
import { Button } from "@/components/ui/button"

export function FRPClientCreate() {
  const { user } = useStore($session)
  const [params] = useSearchParams()
  const agentId = params.get("agentId") ?? ""
  const serverId = params.get("serverId") ?? ""
  return (
    <FRPClientCreateContent
      key={`${user?.tenantID}:${user?.userID}:${agentId}:${serverId}`}
      agentId={agentId}
      serverId={serverId}
      back={getReturnTarget(params.get("returnTo"), "/frp/clients")}
    />
  )
}
function FRPClientCreateContent({
  agentId,
  serverId,
  back,
}: {
  agentId: string
  serverId: string
  back: ReturnTarget
}) {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const navigate = useNavigate()
  const [initial] = useState(() => ({
    ...readFRPClientDraft(),
    agentId,
    serverId,
  }))
  const [draft, setDraft] = useState(initial)
  const [invalid, setInvalid] = useState<string>()
  const [error, setError] = useState<unknown>()
  const [warnings, setWarnings] = useState<string[]>([])
  const [createdId, setCreatedId] = useState<string>()
  const mutation = useMutation(frpClientCreateOptions(queryClient))
  const validation = useMutation(frpClientValidationOptions)
  const pending = mutation.isPending || validation.isPending
  const dirty = !createdId && JSON.stringify(draft) !== JSON.stringify(initial)
  const raw = draft.configMode === FRPConfigMode.FRP_CONFIG_MODE_RAW
  const path = `/frp/clients/detail?id=${encodeURIComponent(createdId ?? "")}&returnTo=${encodeURIComponent(back.to)}`
  useEffect(() => {
    if (createdId) void navigate(path)
  }, [createdId, path, navigate])
  async function submit(event: FormEvent) {
    event.preventDefault()
    if (pending || queryClient.isMutating({ mutationKey: frpClientCreateKey }))
      return
    const issue = validateFRPClientDraft(draft)
    setInvalid(issue)
    setError(undefined)
    if (issue) return
    const origin = $session.get()
    try {
      if (raw) {
        const response = await validation.mutateAsync(
          ValidateFRPClientRawConfigRequest.create({
            rawConfig: encodeConfigText(draft.rawText),
          })
        )
        if (!isSessionCurrent(origin)) return
        if (!response.result) throw Error(t("common.errors.emptyResponse"))
        setWarnings([...response.result.errors, ...response.result.warnings])
        if (response.result.blockingErrors.length)
          throw Error(response.result.blockingErrors.join("; "))
      }
      const response = await mutation.mutateAsync(
        buildFRPClientCreateRequest(draft, origin.user?.userName ?? "")
      )
      if (isSessionCurrent(origin)) {
        setCreatedId(response.client!.frpClientId)
        notifySuccess(t("edit.created", { name: response.client!.name }))
      }
    } catch (failure) {
      if (isSessionCurrent(origin)) setError(failure)
    }
  }
  return (
    <PageLayout
      title={t("connector.new")}
      back={back}
      actions={
        !createdId && (
          <Button type="submit" form="connector-create" disabled={pending}>
            <PlusIcon data-icon="inline-start" />
            {t("connector.create")}
          </Button>
        )
      }
    >
      <UnsavedChangesGuard
        dirty={dirty}
        enabled={!createdId && !!$session.get().user}
      />
      {createdId ? (
        <Link className="text-link" to={path}>
          {t("connector.open")}
        </Link>
      ) : (
        <form
          id="connector-create"
          className="flex w-full min-w-0 flex-col gap-4"
          onSubmit={submit}
        >
          <FormInput
            id="connector-create-name"
            label={t("agent.columns.name")}
            value={draft.name}
            disabled={pending}
            error={invalid === "name" ? t("ingress.invalid.name") : undefined}
            required
            onChange={(event) =>
              setDraft({ ...draft, name: event.target.value })
            }
          />
          <AgentCombobox
            value={draft.agentId}
            disabled={pending}
            fieldError={
              invalid === "node" ? t("ingress.invalid.node") : undefined
            }
            onChange={(id) => setDraft({ ...draft, agentId: id })}
          />
          {!raw && (
            <>
              <FRPClientGatewayField
                serverId={draft.serverId}
                connectUrl={draft.connectUrl}
                disabled={pending}
                error={
                  invalid === "gateway"
                    ? t("connector.invalidGateway")
                    : undefined
                }
                onChange={(id, url) =>
                  setDraft({ ...draft, serverId: id, connectUrl: url })
                }
              />
              <FRPClientCommonForm
                text={draft.commonText}
                onChange={(text) => setDraft({ ...draft, commonText: text })}
                disabled={pending}
                bound
              />
            </>
          )}
          <FRPConfigFileSection
            text={raw ? draft.rawText : draft.commonText}
            format={
              raw ? draft.configFormat : FRPConfigFormat.FRP_CONFIG_FORMAT_JSON
            }
            manual={raw}
            pending={pending}
            error={
              invalid === "raw"
                ? t("connector.invalidRaw")
                : invalid === "common"
                  ? t("connector.invalidCommon")
                  : undefined
            }
            onTextChange={(text) => setDraft({ ...draft, rawText: text })}
            onFormatChange={(format) =>
              setDraft({ ...draft, configFormat: format })
            }
            onManualChange={(manual) => {
              setError(undefined)
              setWarnings([])
              setDraft({
                ...draft,
                configMode: manual
                  ? FRPConfigMode.FRP_CONFIG_MODE_RAW
                  : FRPConfigMode.FRP_CONFIG_MODE_STRUCTURED,
              })
            }}
            notice={
              <div className="text-ui color-muted">
                <p>{t(raw ? "connector.rawHint" : "connector.createHint")}</p>
                {raw && <p>{t("connector.formatHint")}</p>}
              </div>
            }
          />
          {!!warnings.length && (
            <div role="status" className="text-ui color-warning">
              {[...new Set(warnings)].map((message) => (
                <p key={message}>{message}</p>
              ))}
            </div>
          )}
          {!!error && <RequestError error={error} />}
        </form>
      )}
    </PageLayout>
  )
}
