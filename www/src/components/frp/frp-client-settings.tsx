import { useEffect, useState } from "react"
import { useNavigate } from "react-router"
import {
  useMutation,
  useIsMutating,
  useQuery,
  useQueryClient,
} from "@tanstack/react-query"
import { useTranslation } from "react-i18next"
import { $session, isSessionCurrent } from "@/lib/api/session"
import {
  frpClientMutationOptions,
  frpClientMutationKey,
} from "@/lib/query/frp-client"
import { agentNameOptions } from "@/lib/query/agent"
import { frpServerDetailOptions } from "@/lib/query/frp-server"
import { readServiceConnection } from "@/lib/service-config"
import { FRPConfigMode, type FRPClientInfo } from "@/lib/pb/types_frp"
import { UpdateFRPClientRequest } from "@/lib/pb/api_frp"
import { AgentCombobox } from "@/components/agent/agent-combobox"
import { FormInput } from "@/components/base/form-input"
import { RequestError } from "@/components/base/request-error"
import { ConfigurationChangeDialog } from "@/components/base/configuration-change-dialog"
import { Button } from "@/components/ui/button"
import { FRPClientGatewayField } from "./frp-client-gateway-field"
import { FRPClientActions } from "./frp-client-actions"
import { PageActions } from "@/components/base/page-layout"
import { useDraftBaseline } from "@/hooks/use-draft-baseline"
import type { DraftBaselineRules } from "@/lib/draft-baseline"
import type { ReturnTarget } from "@/lib/return-path"

function readSettings(client: FRPClientInfo) {
  return {
    name: client.name,
    agentId: client.agentId ?? "",
    serverId: client.frpServerId ?? "",
    connectUrl: readServiceConnection(client.commonConfigJson),
  }
}

type SettingsDraft = ReturnType<typeof readSettings>

const settingsRules: DraftBaselineRules<FRPClientInfo, SettingsDraft> = {
  readDraft: readSettings,
  isSameSaved: (a, b) => a.version === b.version,
  isSameDraft: (a, b) =>
    JSON.stringify({ ...a, name: a.name.trim() }) ===
    JSON.stringify({ ...b, name: b.name.trim() }),
}
export function FRPClientSettings({
  client,
  active,
  back,
  canMutate,
  blockedReason,
  onDirtyChange,
}: {
  client: FRPClientInfo
  active: boolean
  back: ReturnTarget
  canMutate: boolean
  blockedReason?: string // canMutate 为 false 的原因，显示在危险操作的说明下
  onDirtyChange(dirty: boolean): void
}) {
  const { t } = useTranslation()
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const [confirmation, setConfirmation] = useState(false)
  const [error, setError] = useState<unknown>()
  const busy =
    useIsMutating({ mutationKey: frpClientMutationKey(client.frpClientId) }) > 0
  const mutation = useMutation(
    frpClientMutationOptions(queryClient, client.frpClientId)
  )
  const edit = useDraftBaseline({
    saved: client,
    pending: busy,
    rules: settingsRules,
  })
  const draft = edit.draft
  const initial = readSettings(edit.baseline)
  useEffect(() => {
    onDirtyChange(edit.dirty)
  }, [edit.dirty, onDirtyChange])
  const nodeChanged = draft.agentId !== initial.agentId
  const gatewayChanged =
    draft.serverId !== initial.serverId ||
    draft.connectUrl !== initial.connectUrl
  const disabled = busy || !canMutate
  const structured =
    client.configMode === FRPConfigMode.FRP_CONFIG_MODE_STRUCTURED
  const beforeNode = useQuery({
    ...agentNameOptions(initial.agentId),
    enabled: !!initial.agentId,
  })
  const afterNode = useQuery({
    ...agentNameOptions(draft.agentId),
    enabled: !!draft.agentId,
  })
  const beforeGateway = useQuery({
    ...frpServerDetailOptions(initial.serverId),
    enabled: !!initial.serverId,
  })
  const afterGateway = useQuery({
    ...frpServerDetailOptions(draft.serverId),
    enabled: !!draft.serverId,
  })
  async function save() {
    if (
      disabled ||
      !edit.dirty ||
      queryClient.isMutating({
        mutationKey: frpClientMutationKey(client.frpClientId),
      })
    )
      return
    const origin = $session.get()
    setError(undefined)
    try {
      const request = UpdateFRPClientRequest.create({
        frpClientId: client.frpClientId,
        expectedVersion: edit.baseline.version,
        ...(draft.name.trim() !== initial.name
          ? { name: draft.name.trim() }
          : {}),
        ...(nodeChanged ? { agentId: draft.agentId } : {}),
        ...(gatewayChanged
          ? {
              frpServerId: draft.serverId,
              serverConnectUrl: draft.connectUrl || undefined,
            }
          : {}),
      })
      const response = await mutation.mutateAsync({ action: "update", request })
      if (!isSessionCurrent(origin)) return
      if (!("client" in response) || !response.client)
        throw Error(t("common.errors.emptyResponse"))
      edit.commit(response.client)
      setConfirmation(false)
    } catch (failure) {
      if (isSessionCurrent(origin)) setError(failure)
    }
  }
  const valid =
    !!draft.name.trim() &&
    Array.from(draft.name.trim()).length <= 255 &&
    (!nodeChanged || !!draft.agentId) &&
    (!gatewayChanged || !!draft.serverId)
  return (
    <div className="flex w-full min-w-0 flex-col gap-4">
      {edit.stale && (
        <p role="status" className="text-ui color-warning">
          {t("edit.savedChanged")}
        </p>
      )}
      <form
        id="connector-settings"
        className="flex min-w-0 flex-col gap-4"
        onSubmit={(event) => {
          event.preventDefault()
          if (disabled || !valid) return
          setError(undefined)
          if (nodeChanged || gatewayChanged) setConfirmation(true)
          else void save()
        }}
      >
        <FormInput
          id="connector-settings-name"
          label={t("agent.columns.name")}
          value={draft.name}
          disabled={disabled}
          required
          onChange={(event) =>
            edit.setDraft({ ...draft, name: event.target.value })
          }
        />
        <AgentCombobox
          value={draft.agentId}
          onChange={(agentId) => edit.setDraft({ ...draft, agentId })}
          disabled={disabled}
          fieldError={
            nodeChanged && !draft.agentId
              ? t("ingress.invalid.node")
              : undefined
          }
        />
        {structured && (
          <FRPClientGatewayField
            serverId={draft.serverId}
            connectUrl={draft.connectUrl}
            onChange={(serverId, connectUrl) =>
              edit.setDraft({ ...draft, serverId, connectUrl })
            }
            disabled={disabled}
          />
        )}
        {edit.dirty && (
          <p role="status" className="text-ui color-warning">
            {t("edit.unsent")}
          </p>
        )}
        {active && (
          <PageActions>
            <Button
              type="button"
              variant="outline"
              disabled={busy || !edit.dirty}
              onClick={() => {
                edit.revert()
                setError(undefined)
              }}
            >
              {t("ingress.revert")}
            </Button>
            <Button
              type="submit"
              form="connector-settings"
              disabled={disabled || !edit.dirty || !valid || edit.stale}
            >
              {t("ingress.apply")}
            </Button>
          </PageActions>
        )}
      </form>
      {!!error && !confirmation && <RequestError error={error} />}
      <FRPClientActions
        client={client}
        disabled={disabled || edit.dirty}
        disabledReason={edit.dirty ? t("ingress.dirtyActions") : blockedReason}
        onDeleted={() => {
          void navigate(back.to)
        }}
      />
      <ConfigurationChangeDialog
        open={confirmation}
        onOpenChange={setConfirmation}
        title={t("connector.changePlacement", { name: client.name })}
        description={t(
          nodeChanged ? "connector.rebindHint" : "connector.reconnectHint"
        )}
        changes={[
          ...(nodeChanged
            ? [
                {
                  label: t("ingress.node"),
                  before: beforeNode.data?.name ?? initial.agentId,
                  after: afterNode.data?.name ?? draft.agentId,
                },
              ]
            : []),
          ...(draft.serverId !== initial.serverId
            ? [
                {
                  label: t("service.ingress"),
                  before: beforeGateway.data?.server?.name ?? initial.serverId,
                  after: afterGateway.data?.server?.name ?? draft.serverId,
                },
              ]
            : []),
          ...(gatewayChanged
            ? [
                {
                  label: t("address.connection"),
                  before: initial.connectUrl,
                  after:
                    draft.connectUrl ||
                    afterGateway.data?.server?.connectUrls[0],
                },
              ]
            : []),
        ]}
        preview={!!error && <RequestError error={error} />}
        confirmLabel={t("ingress.confirm")}
        pending={busy}
        blocked={!canMutate}
        onConfirm={() => {
          void save()
        }}
      />
    </div>
  )
}
