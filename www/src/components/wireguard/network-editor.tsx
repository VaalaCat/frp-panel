import { useEffect, useState } from "react"
import { useTranslation } from "react-i18next"
import { PlusIcon, Trash2Icon } from "lucide-react"
import { AclConfig, Network } from "@/lib/pb/types_wg"
import { $session } from "@/lib/api/session"
import { parseNetworkAcl } from "@/lib/wireguard-configuration"
import type { DraftBaselineRules } from "@/lib/draft-baseline"
import { useDraftBaseline } from "@/hooks/use-draft-baseline"
import { useMountedRef } from "@/hooks/use-mounted-ref"
import { notifyFailure } from "@/lib/notify"
import { ConfigurationLayout } from "@/components/base/configuration-layout"
import { ConfigurationFormatButton } from "@/components/base/configuration-format-button"
import { FormInput } from "@/components/base/form-input"
import { PageActions } from "@/components/base/page-layout"
import { RequestError } from "@/components/base/request-error"
import { TagPicker } from "@/components/base/tag-picker"
import { UnsavedChangesGuard } from "@/components/base/unsaved-changes-guard"
import { Button } from "@/components/ui/button"
import { Field, FieldLabel } from "@/components/ui/field"
import { Textarea } from "@/components/ui/textarea"
import {
  Select,
  SelectTrigger,
  SelectValue,
  SelectContent,
  SelectGroup,
  SelectItem,
} from "@/components/ui/select"

const policyLabels = {
  pinned_edge_discount: "wg.pinned_edge_discount",
  route_switch_cooldown_sec: "wg.route_switch_cooldown_sec",
  latency_bucket_ms: "wg.latency_bucket_ms",
  inverse_bandwidth_weight: "wg.inverse_bandwidth_weight",
} as const

type NetworkDraft = {
  network: Network
  aclText: string
  policy: Record<string, unknown>
}

const emptyNetwork = Network.create()

const aclJson = (acl?: AclConfig) =>
  acl ? AclConfig.toJsonString(acl, { prettySpaces: 2 }) : ""

function readNetworkDraft(network: Network): NetworkDraft {
  let policy: Record<string, unknown>
  try {
    policy = JSON.parse(network.routingPolicyOverride || "{}")
  } catch {
    policy = {}
  }
  return {
    network: Network.clone(network),
    aclText: aclJson(network.acl),
    policy,
  }
}

const networkRules: DraftBaselineRules<Network, NetworkDraft> = {
  readDraft: readNetworkDraft,
  isSameSaved: (a, b) => Network.equals(a, b),
  isSameDraft: (a, b) =>
    Network.equals(a.network, b.network) &&
    a.aclText === b.aclText &&
    JSON.stringify(a.policy) === JSON.stringify(b.policy),
}

export function NetworkEditor({
  saved,
  active = true,
  guard = true,
  pending,
  onSubmit,
  onDirtyChange,
}: {
  saved?: Network
  active?: boolean
  guard?: boolean
  pending: boolean
  onSubmit(network: Network): Promise<Network | undefined>
  onDirtyChange?: (dirty: boolean) => void
}) {
  const { t } = useTranslation()
  const edit = useDraftBaseline({
    saved: saved ?? emptyNetwork,
    pending,
    rules: networkRules,
  })
  useEffect(() => onDirtyChange?.(edit.dirty), [edit.dirty, onDirtyChange])
  const { network: draft, aclText, policy } = edit.draft
  const [raw, setRaw] = useState(false)
  const [invalid, setInvalid] = useState("")
  const [failure, setFailure] = useState<unknown>()
  const mounted = useMountedRef()
  function resetFeedback() {
    setInvalid("")
    setFailure(undefined)
  }
  function updateAcl(acl: AclConfig) {
    edit.setDraft({
      ...edit.draft,
      network: { ...draft, acl },
      aclText: aclJson(acl),
    })
  }
  async function submit(event: React.SubmitEvent<HTMLFormElement>) {
    event.preventDefault()
    if (pending || edit.stale) return
    resetFeedback()
    let network: Network
    try {
      network = {
        ...draft,
        name: draft.name.trim(),
        acl: raw ? parseNetworkAcl(aclText) : draft.acl,
        routingPolicyOverride:
          JSON.stringify(policy) ===
          JSON.stringify(readNetworkDraft(edit.baseline).policy)
            ? draft.routingPolicyOverride
            : JSON.stringify(policy),
      }
    } catch (error) {
      setInvalid(error instanceof Error ? error.message : "wg.invalidAcl")
      return
    }
    if (!network.name || !network.cidr) {
      setInvalid("wg.invalidInterface")
      return
    }
    try {
      const updated = await onSubmit(network)
      if (updated) edit.commit(updated)
    } catch (error) {
      if (mounted.current) setFailure(error)
      else notifyFailure(error, t)
    }
  }
  const actions = [
    { value: "accept", label: t("wg.accept") },
    { value: "deny", label: t("wg.deny") },
  ]
  return (
    <form
      id="network-editor"
      onSubmit={(event) => void submit(event)}
      className="flex min-w-0 flex-col gap-4"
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
      {failure !== undefined && <RequestError error={failure} />}
      <ConfigurationLayout title={t("common.basicInformation")}>
        <div className="grid items-start gap-3 md:grid-cols-2">
          <FormInput
            id="network-name"
            label={t("wg.name")}
            required
            value={draft.name}
            disabled={pending}
            onChange={(event) =>
              edit.setDraft({
                ...edit.draft,
                network: { ...draft, name: event.target.value },
              })
            }
          />
          <FormInput
            id="network-cidr"
            label={t("wg.cidr")}
            required
            value={draft.cidr}
            readOnly={!!saved}
            disabled={pending}
            placeholder="192.0.2.0/24"
            onChange={(event) =>
              edit.setDraft({
                ...edit.draft,
                network: { ...draft, cidr: event.target.value },
              })
            }
          />
        </div>
      </ConfigurationLayout>
      <ConfigurationLayout
        title={t("wg.acl")}
        actions={
          <Button
            type="button"
            variant="outline"
            disabled={pending}
            onClick={() => {
              resetFeedback()
              try {
                if (raw) {
                  // 切回表单时按解析结果重写原文，只改格式不算改动。
                  const acl = parseNetworkAcl(aclText)
                  edit.setDraft({
                    ...edit.draft,
                    network: { ...draft, acl },
                    aclText: aclJson(acl),
                  })
                }
                setRaw(!raw)
              } catch {
                setInvalid("wg.invalidAcl")
              }
            }}
          >
            {t(raw ? "wg.form" : "wg.json")}
          </Button>
        }
      >
        <p className="text-ui color-muted">{t("wg.aclHelp")}</p>
        {raw ? (
          <>
            <ConfigurationFormatButton
              text={aclText}
              format="json"
              disabled={pending}
              onTextChange={(text) =>
                edit.setDraft({ ...edit.draft, aclText: text })
              }
            />
            <Textarea
              aria-label={t("wg.acl")}
              value={aclText}
              disabled={pending}
              onChange={(event) =>
                edit.setDraft({ ...edit.draft, aclText: event.target.value })
              }
              className="h-48 text-table"
            />
          </>
        ) : (
          <>
            {(draft.acl?.acls ?? []).map((rule, index) => (
              <div
                key={index}
                className="grid min-w-0 items-start gap-3 border p-3 md:grid-cols-[8rem_1fr_1fr_auto]"
              >
                <Field>
                  <FieldLabel className="text-ui">
                    {t("wg.aclAction")}
                  </FieldLabel>
                  <Select
                    items={actions}
                    value={rule.action}
                    disabled={pending}
                    onValueChange={(action) => {
                      if (action)
                        updateAcl({
                          acls: draft.acl!.acls.map((entry, i) =>
                            i === index ? { ...entry, action } : entry
                          ),
                        })
                    }}
                  >
                    <SelectTrigger
                      aria-label={t("wg.aclAction")}
                      className="w-full"
                    >
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      <SelectGroup>
                        {actions.map((action) => (
                          <SelectItem key={action.value} value={action.value}>
                            {action.label}
                          </SelectItem>
                        ))}
                      </SelectGroup>
                    </SelectContent>
                  </Select>
                </Field>
                {(["src", "dst"] as const).map((field) => (
                  <TagPicker
                    key={field}
                    label={t(
                      field === "src" ? "wg.sourceTags" : "wg.targetTags"
                    )}
                    value={rule[field]}
                    disabled={pending}
                    onChange={(value) =>
                      updateAcl({
                        acls: draft.acl!.acls.map((entry, i) =>
                          i === index ? { ...entry, [field]: value } : entry
                        ),
                      })
                    }
                  />
                ))}
                <Button
                  type="button"
                  variant="ghost"
                  size="icon"
                  className="md:mt-6"
                  title={t("wg.deleteRule")}
                  aria-label={t("wg.deleteRule")}
                  disabled={pending}
                  onClick={() =>
                    updateAcl({
                      acls: draft.acl!.acls.filter((_, i) => i !== index),
                    })
                  }
                >
                  <Trash2Icon />
                </Button>
              </div>
            ))}
            <Button
              type="button"
              variant="outline"
              className="self-start"
              disabled={pending}
              onClick={() =>
                updateAcl({
                  acls: [
                    ...(draft.acl?.acls ?? []),
                    { action: "accept", src: [], dst: [] },
                  ],
                })
              }
            >
              <PlusIcon data-icon="inline-start" />
              {t("wg.addRule")}
            </Button>
          </>
        )}
      </ConfigurationLayout>
      <ConfigurationLayout title={t("wg.routingPolicy")} defaultOpen={false}>
        <div className="grid items-start gap-3 md:grid-cols-2">
          {Object.entries(policyLabels).map(([field, label]) => (
            <FormInput
              key={field}
              id={`policy-${field}`}
              label={t(label)}
              type="number"
              min="0"
              step={
                field.includes("discount") || field.includes("weight")
                  ? "any"
                  : "1"
              }
              disabled={pending}
              value={String(policy[field] ?? "")}
              onChange={(event) => {
                const next = { ...policy }
                if (event.target.value === "") delete next[field]
                else next[field] = Number(event.target.value)
                edit.setDraft({ ...edit.draft, policy: next })
              }}
            />
          ))}
        </div>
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
            form="network-editor"
            disabled={pending || !edit.dirty || edit.stale}
          >
            {t("wg.apply")}
          </Button>
        </PageActions>
      )}
    </form>
  )
}
