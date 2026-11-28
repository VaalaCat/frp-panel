import { useQuery } from "@tanstack/react-query"
import { networkMembersOptions } from "@/lib/query/wireguard"
import { agentNameOptions } from "@/lib/query/agent"
import { useEffect, useState } from "react"
import { useTranslation } from "react-i18next"
import { WireGuardConfig } from "@/lib/pb/types_wg"
import { $session } from "@/lib/api/session"
import {
  followUdpPort,
  interfaceRecreateChanges,
  interfaceRecreateRows,
} from "@/lib/wireguard-configuration"
import type { DraftBaselineRules } from "@/lib/draft-baseline"
import { useDraftBaseline } from "@/hooks/use-draft-baseline"
import { useMountedRef } from "@/hooks/use-mounted-ref"
import { notifyFailure } from "@/lib/notify"
import { memberName } from "@/lib/wireguard-connections"
import { ConfigurationLayout } from "@/components/base/configuration-layout"
import { ConfigurationChangeDialog } from "@/components/base/configuration-change-dialog"
import { FormInput } from "@/components/base/form-input"
import { RequestError } from "@/components/base/request-error"
import { PageActions } from "@/components/base/page-layout"
import { TagPicker } from "@/components/base/tag-picker"
import { UnsavedChangesGuard } from "@/components/base/unsaved-changes-guard"
import { AgentCombobox } from "@/components/agent/agent-combobox"
import {
  Field,
  FieldLabel,
  FieldContent,
  FieldDescription,
} from "@/components/ui/field"
import { Textarea } from "@/components/ui/textarea"
import { Checkbox } from "@/components/ui/checkbox"
import { Button } from "@/components/ui/button"
import { WGSelect, InterfacePicker } from "./controls"

type InterfaceDraft = {
  config: WireGuardConfig
  dnsText: string
  routesText: string
}

const interfaceRules: DraftBaselineRules<WireGuardConfig, InterfaceDraft> = {
  readDraft: (config) => ({
    config: WireGuardConfig.clone(followUdpPort(config)),
    dnsText: config.dnsServers.join(", "),
    routesText: config.advertisedRoutes.join("\n"),
  }),
  isSameSaved: (a, b) => WireGuardConfig.equals(a, b),
  isSameDraft: (a, b) =>
    WireGuardConfig.equals(a.config, b.config) &&
    a.dnsText === b.dnsText &&
    a.routesText === b.routesText,
}

export function InterfaceEditor({
  networkId,
  networkUuid,
  saved,
  initialAgentId,
  active = true,
  guard = true,
  pending,
  onSubmit,
  onDirtyChange,
}: {
  networkId: number
  networkUuid: string
  saved?: WireGuardConfig
  initialAgentId?: string
  active?: boolean
  guard?: boolean
  pending: boolean
  onSubmit(config: WireGuardConfig): Promise<WireGuardConfig | undefined>
  onDirtyChange?: (dirty: boolean) => void
}) {
  const { t } = useTranslation()
  const [createDefaults] = useState(() =>
    WireGuardConfig.create({
      networkId,
      networkUuid,
      agentId: initialAgentId,
      memberKind: "managed",
      backendType: "embedded",
      interfaceName: "wg0",
      listenPort: 51820,
      interfaceMtu: 1420,
      advertisedRoutesMasquerade: true,
    })
  )
  const edit = useDraftBaseline({
    saved: saved ?? createDefaults,
    pending,
    rules: interfaceRules,
  })
  useEffect(() => onDirtyChange?.(edit.dirty), [edit.dirty, onDirtyChange])
  const { config: draft, dnsText, routesText } = edit.draft
  const [invalid, setInvalid] = useState("")
  const [failure, setFailure] = useState<unknown>()
  const mounted = useMountedRef()
  const [confirm, setConfirm] = useState<WireGuardConfig>()
  const [keyMode, setKeyMode] = useState(
    saved?.publicKey && !saved?.privateKey ? "supplied" : "generated"
  )
  const external = draft.memberKind === "external"
  const agent = useQuery({
    ...agentNameOptions(draft.agentId),
    enabled: !saved && !external && !!draft.agentId,
  })
  const beforeNode = useQuery({
    ...agentNameOptions(edit.baseline.agentId),
    enabled: !!confirm && !!edit.baseline.agentId,
  })
  const afterNode = useQuery({
    ...agentNameOptions(confirm?.agentId ?? ""),
    enabled: !!confirm?.agentId,
  })
  const nodeName = (agentId: string) =>
    [beforeNode.data, afterNode.data].find((node) => node?.agentId === agentId)
      ?.name ?? agentId
  const members = useQuery({
    ...networkMembersOptions(networkUuid),
    enabled: active && external && !!networkUuid,
  })
  function resetFeedback() {
    setInvalid("")
    setFailure(undefined)
  }
  const patch = (patch: Partial<WireGuardConfig>) => {
    edit.setDraft({ ...edit.draft, config: { ...draft, ...patch } })
    resetFeedback()
  }
  const accessPoints = (members.data ?? []).filter(
    (member) =>
      member.memberKind !== "external" &&
      member.id !== draft.id &&
      member.advertisedEndpoints.some(
        (endpoint) => endpoint.type === "udp" || !endpoint.type
      )
  )
  async function save(payload: WireGuardConfig) {
    setFailure(undefined)
    try {
      const updated = await onSubmit(payload)
      if (updated) {
        edit.commit(updated)
        setConfirm(undefined)
      }
    } catch (error) {
      if (mounted.current) setFailure(error)
      else notifyFailure(error, t)
    }
  }
  async function submit(event: React.SubmitEvent<HTMLFormElement>) {
    event.preventDefault()
    if (pending || edit.stale) return
    resetFeedback()
    const payload = WireGuardConfig.clone(draft)
    payload.dnsServers = lines(dnsText)
    payload.advertisedRoutes = lines(routesText)
    if (external) {
      payload.agentId = ""
      payload.interfaceName = ""
      payload.listenPort = 0
      payload.wsListenPort = 0
      payload.backendType = ""
      if (!saved && keyMode === "generated") payload.publicKey = ""
    }
    if (!external && !payload.displayName)
      payload.displayName = `${agent.data?.name ?? payload.agentId} · ${payload.interfaceName}`
    if (
      external
        ? !payload.displayName ||
          !payload.accessPointWgId ||
          (keyMode === "supplied" && !payload.publicKey)
        : !payload.agentId || !payload.interfaceName || !payload.listenPort
    ) {
      setInvalid("wg.invalidInterface")
      return
    }
    if (
      saved &&
      !external &&
      interfaceRecreateChanges(edit.baseline, payload).length
    ) {
      setConfirm(payload)
      return
    }
    await save(payload)
  }
  const lines = (value: string) =>
    value
      .split(/[\n,]+/)
      .map((line) => line.trim())
      .filter(Boolean)
  return (
    <form
      id="interface-editor"
      className="flex min-w-0 flex-col gap-4"
      onSubmit={(event) => void submit(event)}
    >
      <UnsavedChangesGuard
        dirty={edit.dirty}
        enabled={guard && !!$session.get().user}
      />
      {edit.stale && (
        <p role="status" className="text-ui color-warning">
          {t("edit.savedChanged")}
        </p>
      )}
      {invalid && (
        <p role="alert" className="text-ui wrap-anywhere color-destructive">
          {t(invalid, { defaultValue: invalid })}
        </p>
      )}
      {failure !== undefined && !confirm && <RequestError error={failure} />}
      {external && members.error && (
        <RequestError
          error={members.error}
          onRetry={() => void members.refetch()}
        />
      )}
      <ConfigurationLayout title={t("common.basicInformation")}>
        <div className="grid min-w-0 items-start gap-3 md:grid-cols-2">
          {!saved && (
            <WGSelect
              label={t("wg.type")}
              value={draft.memberKind}
              disabled={pending}
              items={["managed", "external"].map((value) => ({
                value,
                label: t(value === "managed" ? "wg.managed" : "wg.external"),
              }))}
              onChange={(memberKind) =>
                patch({
                  memberKind,
                  agentId: "",
                  accessPointWgId: 0,
                  accessPointUuid: "",
                })
              }
            />
          )}
          {external ? (
            <>
              <FormInput
                id="wg-display-name"
                label={t("wg.displayName")}
                required
                value={draft.displayName}
                disabled={pending}
                onChange={(event) => patch({ displayName: event.target.value })}
              />
              <InterfacePicker
                label={t("wg.accessPoint")}
                value={draft.accessPointWgId}
                members={accessPoints}
                disabled={pending || members.isPending}
                onChange={(accessPointWgId) =>
                  patch({
                    accessPointWgId,
                    accessPointUuid:
                      accessPoints.find(
                        (member) => member.id === accessPointWgId
                      )?.uuid ?? "",
                  })
                }
              />
            </>
          ) : (
            <>
              <AgentCombobox
                value={draft.agentId}
                disabled={pending}
                onChange={(agentId) => patch({ agentId })}
              />
              <FormInput
                id="wg-name"
                label={t("wg.interfaceName")}
                value={draft.interfaceName}
                readOnly={!!saved}
                required
                disabled={pending}
                onChange={(event) =>
                  patch({ interfaceName: event.target.value })
                }
              />
            </>
          )}
          {!external && (
            <FormInput
              id="wg-display-name"
              label={t("wg.displayName")}
              value={draft.displayName}
              disabled={pending}
              onChange={(event) => patch({ displayName: event.target.value })}
            />
          )}
          <FormInput
            id="wg-address"
            label={t("wg.localAddress")}
            value={draft.localAddress}
            readOnly={!!saved}
            description={t("wg.autoAddress")}
            disabled={pending}
            onChange={(event) => patch({ localAddress: event.target.value })}
          />
          <TagPicker
            label={t("wg.tags")}
            value={draft.tags}
            disabled={pending}
            onChange={(tags) => patch({ tags })}
          />
        </div>
      </ConfigurationLayout>
      {external ? (
        <ConfigurationLayout title={t("wg.keyMode")}>
          <WGSelect
            label={t("wg.keyMode")}
            value={keyMode}
            disabled={pending || !!saved}
            items={[
              { value: "generated", label: t("wg.generatedKey") },
              { value: "supplied", label: t("wg.suppliedKey") },
            ]}
            onChange={(value) => setKeyMode(String(value))}
          />
          {keyMode === "supplied" && (
            <FormInput
              id="wg-public-key"
              label={t("wg.publicKey")}
              required
              value={draft.publicKey}
              readOnly={!!saved}
              description={saved ? t("wg.savedPublicKey") : undefined}
              disabled={pending}
              onChange={(event) => patch({ publicKey: event.target.value })}
            />
          )}
        </ConfigurationLayout>
      ) : (
        <ConfigurationLayout title={t("wg.advanced")} defaultOpen={false}>
          <div className="grid min-w-0 items-start gap-3 md:grid-cols-2">
            <WGSelect
              label={t("wg.backend")}
              description={t("wg.backendHelp")}
              value={draft.backendType || "embedded"}
              disabled={pending}
              items={[
                { value: "embedded", label: t("wg.embedded") },
                { value: "kernel", label: t("wg.kernel") },
              ]}
              onChange={(backendType) =>
                patch({
                  backendType,
                  ...(backendType === "kernel"
                    ? { wsListenPort: 0, useGvisorNet: false }
                    : {}),
                })
              }
            />
            {draft.backendType !== "kernel" && (
              <WGSelect
                label={t("wg.networkStack")}
                description={t("wg.gvisorHelp")}
                value={draft.useGvisorNet ? "gvisor" : "tun"}
                disabled={pending}
                items={[
                  { value: "tun", label: t("wg.systemTun") },
                  { value: "gvisor", label: t("wg.gvisor") },
                ]}
                onChange={(value) =>
                  patch({ useGvisorNet: value === "gvisor" })
                }
              />
            )}
            {(["listenPort", "wsListenPort", "interfaceMtu"] as const)
              .filter(
                (field) =>
                  field !== "wsListenPort" || draft.backendType !== "kernel"
              )
              .map((field) => (
                <FormInput
                  key={field}
                  id={`wg-${field}`}
                  label={t(
                    field === "listenPort"
                      ? "wg.listenPort"
                      : field === "wsListenPort"
                        ? "wg.wsListenPort"
                        : "wg.mtu"
                  )}
                  type="number"
                  min={field === "listenPort" ? 1 : 0}
                  max={field === "interfaceMtu" ? 65535 : 65535}
                  step="1"
                  value={
                    field === "wsListenPort" && !draft.wsListenPort
                      ? ""
                      : draft[field]
                  }
                  placeholder={
                    field === "wsListenPort"
                      ? String(draft.listenPort)
                      : undefined
                  }
                  description={
                    field === "wsListenPort" ? t("wg.wsHelp") : undefined
                  }
                  disabled={pending}
                  onChange={(event) =>
                    patch({ [field]: Number(event.target.value) })
                  }
                />
              ))}
            <FormInput
              id="wg-dns"
              label={t("wg.dns")}
              description={t("wg.dnsHelp")}
              value={dnsText}
              disabled={pending}
              onChange={(event) =>
                edit.setDraft({ ...edit.draft, dnsText: event.target.value })
              }
            />
          </div>
        </ConfigurationLayout>
      )}
      <ConfigurationLayout title={t("wg.advertisedRoutes")}>
        <Field>
          <FieldLabel className="sr-only" htmlFor="wg-routes">
            {t("wg.advertisedRoutes")}
          </FieldLabel>
          <Textarea
            id="wg-routes"
            aria-describedby="wg-routes-help"
            className="h-32 text-table"
            value={routesText}
            disabled={pending}
            placeholder="192.0.2.0/24"
            onChange={(event) =>
              edit.setDraft({ ...edit.draft, routesText: event.target.value })
            }
          />
          <FieldDescription id="wg-routes-help" className="text-ui">
            {t("wg.routesHelp")}
          </FieldDescription>
        </Field>
        <Field orientation="horizontal">
          <Checkbox
            id="wg-masquerade"
            aria-describedby="wg-masquerade-help"
            checked={draft.advertisedRoutesMasquerade}
            disabled={pending}
            onCheckedChange={(advertisedRoutesMasquerade) =>
              patch({ advertisedRoutesMasquerade })
            }
          />
          <FieldContent>
            <FieldLabel htmlFor="wg-masquerade" className="text-ui">
              {t("wg.masquerade")}
            </FieldLabel>
            <FieldDescription id="wg-masquerade-help" className="text-ui">
              {t("wg.masqueradeHelp")}
            </FieldDescription>
          </FieldContent>
        </Field>
      </ConfigurationLayout>
      {saved && active && (
        <PageActions>
          <Button
            type="button"
            variant="outline"
            disabled={pending || !edit.dirty}
            onClick={() => {
              edit.revert()
              resetFeedback()
            }}
          >
            {t("worker.revert")}
          </Button>
          <Button
            type="submit"
            form="interface-editor"
            disabled={pending || !edit.dirty || edit.stale}
          >
            {t("wg.apply")}
          </Button>
        </PageActions>
      )}
      <ConfigurationChangeDialog
        open={!!confirm}
        title={t("wg.recreate", { name: memberName(edit.baseline) })}
        description={t("wg.recreateHelp")}
        pending={pending}
        confirmLabel={t("wg.apply")}
        preview={
          confirm && failure !== undefined ? (
            <RequestError error={failure} />
          ) : undefined
        }
        changes={
          confirm
            ? interfaceRecreateRows(edit.baseline, confirm, t, nodeName)
            : []
        }
        onOpenChange={(open) => {
          if (!open) {
            setConfirm(undefined)
            setFailure(undefined)
          }
        }}
        onConfirm={() => {
          if (confirm && !pending) void save(confirm)
        }}
      />
    </form>
  )
}
