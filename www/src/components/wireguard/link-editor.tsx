import { useRef, useState } from "react"
import { useTranslation } from "react-i18next"
import { useMutation, useQueryClient } from "@tanstack/react-query"
import {
  WireGuardLink,
  WireGuardLinkDialMode,
  type WireGuardConfig,
} from "@/lib/pb/types_wg"
import { buildLinkPayload, endpointURI } from "@/lib/wireguard-configuration"
import { wireguardMutationOptions } from "@/lib/query/wireguard"
import { notifyFailure } from "@/lib/notify"
import { useMountedRef } from "@/hooks/use-mounted-ref"
import { FormInput } from "@/components/base/form-input"
import { RequestError } from "@/components/base/request-error"
import {
  Dialog,
  DialogContent,
  DialogHeader,
  DialogTitle,
  DialogFooter,
} from "@/components/ui/dialog"
import { Button } from "@/components/ui/button"
import { WGSelect, InterfacePicker } from "./controls"
export function LinkEditor({
  members,
  saved,
  localId,
  onClose,
}: {
  members: readonly WireGuardConfig[]
  saved?: WireGuardLink
  localId?: number // 创建时预选的本地节点；不是托管接口时不预选
  onClose(): void
}) {
  const { t } = useTranslation()
  const managed = members.filter((member) => member.memberKind !== "external")
  const [draft, setDraft] = useState(() =>
    WireGuardLink.clone(
      saved ??
        WireGuardLink.create({
          dialMode: WireGuardLinkDialMode.AUTO,
          upBandwidthMbps: 100,
          downBandwidthMbps: 100,
          fromWireguardId: managed.find((member) => member.id === localId)?.id,
        })
    )
  )
  const [submitted, setSubmitted] = useState(false)
  const [invalid, setInvalid] = useState("")
  const [failure, setFailure] = useState<unknown>()
  const form = useRef<HTMLFormElement>(null)
  const mounted = useMountedRef()
  const mutation = useMutation(wireguardMutationOptions(useQueryClient()))
  const from = managed.find((member) => member.id === draft.fromWireguardId)
  const to = managed.find((member) => member.id === draft.toWireguardId)
  const endpoints = (to?.advertisedEndpoints ?? []).filter(
    (endpoint) =>
      endpoint.type !== "ws" ||
      (from?.backendType !== "kernel" && to?.backendType !== "kernel")
  )
  const endpointMissing =
    draft.dialMode === WireGuardLinkDialMode.ACTIVE &&
    !endpoints.some((endpoint) => endpoint.id === draft.toEndpoint?.id)
  // 点过「应用」后，缺少的必填项显示在字段上，补上后随即消失
  const missing = {
    from: submitted && !from ? t("wg.selectFrom") : undefined,
    to: submitted && !to ? t("wg.selectTo") : undefined,
    endpoint:
      submitted && to && endpointMissing ? t("wg.selectEndpoint") : undefined,
  }
  async function submit(event: React.SubmitEvent<HTMLFormElement>) {
    event.preventDefault()
    if (mutation.isPending) return
    setInvalid("")
    setFailure(undefined)
    setSubmitted(true)
    if (!from || !to || endpointMissing) {
      // 等字段错误渲染出来再把焦点移到第一个缺少的字段
      requestAnimationFrame(() =>
        form.current?.querySelector<HTMLElement>("[aria-invalid=true]")?.focus()
      )
      return
    }
    let link: WireGuardLink
    try {
      link = buildLinkPayload(draft, from, to)
    } catch (error) {
      setInvalid(error instanceof Error ? error.message : "wg.invalidLink")
      return
    }
    try {
      await mutation.mutateAsync({
        action: saved ? "updateLink" : "createLink",
        link,
      })
      onClose()
    } catch (error) {
      if (mounted.current) setFailure(error)
      else notifyFailure(error, t)
    }
  }
  return (
    <Dialog
      open
      onOpenChange={(open) => {
        if (!open && !mutation.isPending) onClose()
      }}
    >
      <DialogContent className="max-h-[90dvh] overflow-auto">
        <form
          ref={form}
          className="flex min-w-0 flex-col gap-4"
          onSubmit={(event) => void submit(event)}
        >
          <DialogHeader>
            <DialogTitle>
              {t(saved ? "wg.editLink" : "wg.createLink")}
            </DialogTitle>
          </DialogHeader>
          <div className="grid items-start gap-3 sm:grid-cols-2">
            <InterfacePicker
              label={t("wg.from")}
              members={managed}
              value={draft.fromWireguardId}
              error={missing.from}
              disabled={!!saved || mutation.isPending}
              onChange={(fromWireguardId) =>
                setDraft({ ...draft, fromWireguardId, toEndpoint: undefined })
              }
            />
            <InterfacePicker
              label={t("wg.to")}
              members={managed.filter(
                (member) => member.id !== draft.fromWireguardId
              )}
              value={draft.toWireguardId}
              error={missing.to}
              disabled={!!saved || mutation.isPending}
              onChange={(toWireguardId) =>
                setDraft({ ...draft, toWireguardId, toEndpoint: undefined })
              }
            />
          </div>
          <WGSelect
            label={t("wg.dialMode")}
            value={draft.dialMode}
            disabled={mutation.isPending}
            items={[
              { value: WireGuardLinkDialMode.AUTO, label: t("wg.auto") },
              { value: WireGuardLinkDialMode.ACTIVE, label: t("wg.active") },
              { value: WireGuardLinkDialMode.PASSIVE, label: t("wg.passive") },
            ]}
            onChange={(dialMode) =>
              setDraft({ ...draft, dialMode, toEndpoint: undefined })
            }
          />
          {draft.dialMode === WireGuardLinkDialMode.ACTIVE && (
            <WGSelect
              label={t("entities.endpoint.name")}
              value={draft.toEndpoint?.id ?? 0}
              error={missing.endpoint}
              disabled={mutation.isPending}
              items={[
                { value: 0, label: t("wg.selectEndpoint") },
                ...endpoints.map((endpoint) => ({
                  value: endpoint.id,
                  label: endpointURI(endpoint),
                })),
              ]}
              onChange={(id) =>
                setDraft({
                  ...draft,
                  toEndpoint: endpoints.find((endpoint) => endpoint.id === id),
                })
              }
            />
          )}
          <div className="grid items-start gap-3 sm:grid-cols-2">
            {(["upBandwidthMbps", "downBandwidthMbps"] as const).map(
              (field) => (
                <FormInput
                  key={field}
                  id={`link-${field}`}
                  label={t(
                    field === "upBandwidthMbps"
                      ? "wg.upBandwidth"
                      : "wg.downBandwidth"
                  )}
                  type="number"
                  min="1"
                  max="4294967295"
                  step="1"
                  value={draft[field]}
                  disabled={mutation.isPending}
                  onChange={(event) =>
                    setDraft({ ...draft, [field]: Number(event.target.value) })
                  }
                />
              )
            )}
          </div>
          {invalid && (
            <p role="alert" className="text-ui wrap-anywhere color-destructive">
              {t(invalid, { defaultValue: invalid })}
            </p>
          )}
          {failure !== undefined && <RequestError error={failure} />}
          <DialogFooter>
            <Button
              type="button"
              variant="outline"
              disabled={mutation.isPending}
              onClick={onClose}
            >
              {t("wg.cancel")}
            </Button>
            <Button type="submit" disabled={mutation.isPending}>
              {t("wg.apply")}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}
