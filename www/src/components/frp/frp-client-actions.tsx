import { DataTableActions } from "@/components/base/data-table-actions"
import { useState } from "react"
import {
  useMutation,
  useIsMutating,
  useQueryClient,
} from "@tanstack/react-query"
import { useTranslation } from "react-i18next"
import { PlayIcon, SquareIcon } from "lucide-react"
import { $session, isSessionCurrent } from "@/lib/api/session"
import {
  frpClientMutationOptions,
  frpClientMutationKey,
} from "@/lib/query/frp-client"
import { FRPDesiredState, type FRPClientInfo } from "@/lib/pb/types_frp"
import {
  UpdateFRPClientRequest,
  DeleteFRPClientRequest,
} from "@/lib/pb/api_frp"
import { Button } from "@/components/ui/button"
import {
  DropdownMenuGroup,
  DropdownMenuItem,
  DropdownMenuSeparator,
} from "@/components/ui/dropdown-menu"
import { DangerZone } from "@/components/base/danger-zone"
import { RequestError } from "@/components/base/request-error"
import { notifyFailure, notifySuccess } from "@/lib/notify"
import { useDeleteImpact } from "@/lib/query/delete-impact"
import { ConfigurationChangeDialog } from "@/components/base/configuration-change-dialog"
import { DeleteImpactDialog } from "@/components/base/delete-impact-dialog"
import { cn } from "@/lib/utils"

export function FRPClientActions({
  client,
  disabled = false,
  disabledReason,
  compact = false,
  onDeleted,
}: {
  client: FRPClientInfo
  disabled?: boolean
  disabledReason?: string // 非紧凑模式下，删除被 disabled 禁用时的说明
  compact?: boolean
  onDeleted?(): void
}) {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const mutation = useMutation(
    frpClientMutationOptions(queryClient, client.frpClientId)
  )
  const busy =
    useIsMutating({ mutationKey: frpClientMutationKey(client.frpClientId) }) > 0
  const [confirmation, setConfirmation] = useState<"stop" | "delete">()
  const [error, setError] = useState<unknown>()
  const [submitted, setSubmitted] = useState(false)
  const impact = useDeleteImpact(
    confirmation === "delete" ? { kind: "connector", client } : undefined
  )
  async function apply(action: "start" | "stop") {
    if (
      disabled ||
      busy ||
      queryClient.isMutating({
        mutationKey: frpClientMutationKey(client.frpClientId),
      })
    )
      return
    const origin = $session.get()
    setError(undefined)
    try {
      await mutation.mutateAsync({
        action: "update",
        request: UpdateFRPClientRequest.create({
          frpClientId: client.frpClientId,
          expectedVersion: client.version,
          desiredState:
            action === "start"
              ? FRPDesiredState.FRP_DESIRED_STATE_RUNNING
              : FRPDesiredState.FRP_DESIRED_STATE_STOPPED,
        }),
      })
      if (isSessionCurrent(origin)) {
        setConfirmation(undefined)
        if (compact)
          notifySuccess(
            t(action === "start" ? "edit.enabled" : "edit.disabled", {
              name: client.name,
            })
          )
      }
    } catch (failure) {
      if (!isSessionCurrent(origin)) return
      // 列表行的启用没有确认弹窗，失败用 toast；其余失败留在页面或弹窗里
      if (compact && action === "start") notifyFailure(failure, t)
      else setError(failure)
    }
  }
  // 失败由 DeleteImpactDialog 显示在弹窗内
  async function remove() {
    if (
      queryClient.isMutating({
        mutationKey: frpClientMutationKey(client.frpClientId),
      })
    )
      return
    const origin = $session.get()
    try {
      await mutation.mutateAsync({
        action: "delete",
        request: DeleteFRPClientRequest.create({
          frpClientId: client.frpClientId,
          expectedVersion: client.version,
        }),
      })
    } catch (failure) {
      if (isSessionCurrent(origin)) throw failure
      return
    }
    if (!isSessionCurrent(origin)) return
    setConfirmation(undefined)
    setSubmitted(true)
    notifySuccess(t("edit.deleted", { name: client.name }))
    onDeleted?.()
  }
  const blocked = disabled || busy || submitted
  return (
    <div
      className={cn(
        "flex min-w-0 flex-col",
        compact ? "items-end gap-2" : "gap-4"
      )}
    >
      {compact ? (
        <DataTableActions label={t("service.actions")} disabled={blocked}>
          {client.agentId && (
            <>
              <DropdownMenuGroup>
                <DropdownMenuItem
                  disabled={blocked}
                  onClick={() => {
                    if (
                      client.desiredState ===
                      FRPDesiredState.FRP_DESIRED_STATE_STOPPED
                    ) {
                      void apply("start")
                    } else {
                      setError(undefined)
                      setConfirmation("stop")
                    }
                  }}
                >
                  {t(
                    client.desiredState ===
                      FRPDesiredState.FRP_DESIRED_STATE_STOPPED
                      ? "service.enable"
                      : "service.disable"
                  )}
                </DropdownMenuItem>
              </DropdownMenuGroup>
              <DropdownMenuSeparator />
            </>
          )}
          <DropdownMenuGroup>
            <DropdownMenuItem
              variant="destructive"
              disabled={blocked}
              onClick={() => {
                setError(undefined)
                setConfirmation("delete")
              }}
            >
              {t("common.actions.delete")}
            </DropdownMenuItem>
          </DropdownMenuGroup>
        </DataTableActions>
      ) : (
        <>
          {client.agentId && (
            <div className="flex flex-wrap items-center gap-2">
              <Button
                type="button"
                variant="outline"
                title={t("ingress.start")}
                aria-label={t("ingress.start")}
                disabled={
                  blocked ||
                  client.desiredState ===
                    FRPDesiredState.FRP_DESIRED_STATE_RUNNING
                }
                onClick={() => {
                  void apply("start")
                }}
              >
                <PlayIcon />
                {t("ingress.start")}
              </Button>
              <Button
                type="button"
                variant="outline"
                title={t("ingress.stop")}
                aria-label={t("ingress.stop")}
                disabled={
                  blocked ||
                  client.desiredState ===
                    FRPDesiredState.FRP_DESIRED_STATE_STOPPED
                }
                onClick={() => {
                  setError(undefined)
                  setConfirmation("stop")
                }}
              >
                <SquareIcon />
                {t("ingress.stop")}
              </Button>
            </div>
          )}
          {!!error && !confirmation && <RequestError error={error} />}
          <DangerZone
            description={t("connector.deleteHint")}
            actionLabel={t("connector.delete")}
            disabled={blocked}
            disabledReason={disabledReason}
            onAction={() => {
              setError(undefined)
              setConfirmation("delete")
            }}
          />
        </>
      )}
      <ConfigurationChangeDialog
        open={confirmation === "stop"}
        onOpenChange={(open) => {
          if (!open) setConfirmation(undefined)
        }}
        title={t("connector.stopTitle", { name: client.name })}
        description={t("connector.stopHint")}
        changes={[]}
        preview={!!error && <RequestError error={error} />}
        confirmLabel={t("service.disable")}
        pending={busy}
        onConfirm={() => {
          void apply("stop")
        }}
      />
      <DeleteImpactDialog
        open={confirmation === "delete"}
        onOpenChange={(open) => {
          if (!open) setConfirmation(undefined)
        }}
        title={t("connector.deleteTitle", { name: client.name })}
        description={t("connector.deleteHint")}
        impact={impact}
        pending={busy}
        disabled={disabled}
        onDelete={remove}
      />
    </div>
  )
}
