import { useTranslation } from "react-i18next"
import { useMutation, useQueryClient } from "@tanstack/react-query"
import { wireguardMutationOptions } from "@/lib/query/wireguard"
import { useDeleteImpact } from "@/lib/query/delete-impact"
import type { WireGuardConfig } from "@/lib/pb/types_wg"
import { memberName } from "@/lib/wireguard-connections"
import { ConfigurationChangeDialog } from "@/components/base/configuration-change-dialog"
import { DeleteImpactDialog } from "@/components/base/delete-impact-dialog"
import { RequestError } from "@/components/base/request-error"
import { notifySuccess } from "@/lib/notify"
export function InterfaceAction({
  config,
  action,
  onClose,
  onDone,
}: {
  config: WireGuardConfig
  action: "deleteInterface" | "restartInterface" | "rotateKey"
  onClose(): void
  onDone(): void
}) {
  const { t } = useTranslation()
  const mutation = useMutation(wireguardMutationOptions(useQueryClient()))
  const impact = useDeleteImpact(
    action === "deleteInterface" ? { kind: "wgInterface", config } : undefined
  )
  if (action === "deleteInterface")
    return (
      <DeleteImpactDialog
        open
        title={t("wg.deleteInterfaceTitle", { name: memberName(config) })}
        description={t("wg.interfaceDeleteHelp")}
        impact={impact}
        pending={mutation.isPending}
        onOpenChange={(open) => {
          if (!open) onClose()
        }}
        onDelete={async () => {
          if (mutation.isPending) return
          await mutation.mutateAsync({ action, id: config.uuid })
          notifySuccess(t("edit.deleted", { name: memberName(config) }))
          onDone()
        }}
      />
    )
  return (
    <ConfigurationChangeDialog
      open
      title={t(
        action === "restartInterface" ? "wg.restartTitle" : "wg.rotateKeyTitle",
        { name: memberName(config) }
      )}
      description={t(
        action === "rotateKey" ? "wg.rotateHelp" : "wg.recreateHelp"
      )}
      changes={[
        {
          label: t("wg.nodeName"),
          before: memberName(config),
          after: memberName(config),
        },
      ]}
      pending={mutation.isPending}
      preview={mutation.error && <RequestError error={mutation.error} />}
      confirmLabel={t("wg.apply")}
      onOpenChange={(open) => {
        if (!open) onClose()
      }}
      onConfirm={() => {
        if (!mutation.isPending)
          void mutation
            .mutateAsync({ action, id: config.uuid })
            .then(onDone)
            .catch(() => {})
      }}
    />
  )
}
