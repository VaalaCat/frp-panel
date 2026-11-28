import { useId, useState } from "react"
import { useSearchParams } from "react-router"
import { useTranslation } from "react-i18next"
import {
  useMutation,
  useIsMutating,
  useQueryClient,
} from "@tanstack/react-query"
import { $session, isSessionCurrent } from "@/lib/api/session"
import { decodeConfigText, encodeConfigJson } from "@/lib/api/frp/config"
import {
  frpClientMutationOptions,
  frpClientMutationKey,
  useFRPVisitorRows,
  type FRPClientMutation,
} from "@/lib/query/frp-client"
import type { FRPClientInfo, FRPClientVisitorInfo } from "@/lib/pb/types_frp"
import {
  CreateFRPClientVisitorRequest,
  UpdateFRPClientVisitorRequest,
} from "@/lib/pb/api_frp"
import {
  newVisitorConfig,
  visitorProtocols,
  type NewVisitorInitial,
} from "@/lib/frp-visitor"
import { FormInput } from "@/components/base/form-input"
import { SecretInput } from "@/components/base/secret-input"
import { RequestError } from "@/components/base/request-error"
import { ConfigurationChangeDialog } from "@/components/base/configuration-change-dialog"
import { ConfigurationLayout } from "@/components/base/configuration-layout"
import { ConfigurationFormatButton } from "@/components/base/configuration-format-button"
import { FRPVisitorCreateAction, FRPVisitorList } from "./frp-visitor-list"
import { Button } from "@/components/ui/button"
import { Textarea } from "@/components/ui/textarea"
import { Field, FieldLabel } from "@/components/ui/field"
import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group"
import {
  Dialog,
  DialogContent,
  DialogHeader,
  DialogTitle,
  DialogDescription,
  DialogFooter,
} from "@/components/ui/dialog"

type Editing = {
  visitor?: FRPClientVisitorInfo
  version: bigint
  // 新增时的初值（从服务详情进来）
  initial?: NewVisitorInitial
}

export function FRPClientVisitors({
  client,
  active,
  disabledReason,
  onDirtyChange,
}: {
  client: FRPClientInfo
  active: boolean
  disabledReason?: string // 列表和新增入口被禁用的原因；其他页签的未保存修改不禁用
  onDirtyChange(dirty: boolean): void
}) {
  const { t } = useTranslation()
  const [params, setParams] = useSearchParams()
  const queryClient = useQueryClient()
  const visitors = useFRPVisitorRows({ client }, active)
  const mutation = useMutation(
    frpClientMutationOptions(queryClient, client.frpClientId)
  )
  const busy =
    useIsMutating({ mutationKey: frpClientMutationKey(client.frpClientId) }) > 0
  const [editing, setEditing] = useState<Editing>()
  const [openedVisitorRequest, setOpenedVisitorRequest] = useState<
    string | null
  >(null)
  const visitorRequest =
    params.get("visitorId") ||
    (params.get("createVisitor") === "true" ? "create" : null)
  const requestedVisitor = visitors.rows.find(
    ({ visitor }) => visitor.frpClientVisitorId === params.get("visitorId")
  )?.visitor
  // 深链接只初始化一次编辑快照；重新查询和版本更新不能替换未保存草稿。
  if (!visitorRequest && openedVisitorRequest) setOpenedVisitorRequest(null)
  if (
    active &&
    !editing &&
    visitorRequest &&
    visitorRequest !== openedVisitorRequest &&
    visitors.isSuccess &&
    !visitors.isFetching &&
    (requestedVisitor || params.get("createVisitor") === "true")
  ) {
    setOpenedVisitorRequest(visitorRequest)
    setEditing({
      visitor: requestedVisitor,
      version: client.version,
      initial: {
        visitorType: params.get("visitorType"),
        serverName: params.get("serverName"),
      },
    })
  }
  async function mutate(request: FRPClientMutation) {
    if (
      queryClient.isMutating({
        mutationKey: frpClientMutationKey(client.frpClientId),
      })
    )
      throw Error(t("connector.busy"))
    return mutation.mutateAsync(request)
  }
  return (
    <section className="flex min-w-0 flex-col gap-3">
      <div className="flex items-center justify-between gap-2">
        <h2 className="text-section">{t("connector.visitors")}</h2>
        <FRPVisitorCreateAction
          scope={{ client }}
          active={active}
          disabled={!!disabledReason}
        />
      </div>
      {disabledReason && (
        <p className="text-ui color-muted">{disabledReason}</p>
      )}
      <FRPVisitorList
        scope={{ client }}
        active={active}
        disabled={!!disabledReason}
      />
      {editing && (
        <FRPClientVisitorEditor
          key={`${editing.visitor?.name ?? "new"}:${editing.version}`}
          editing={editing}
          clientId={client.frpClientId}
          disabled={busy}
          onDirtyChange={onDirtyChange}
          onClose={() => {
            setEditing(undefined)
            if (params.has("visitorId") || params.has("createVisitor"))
              setParams(
                (previous) => {
                  const next = new URLSearchParams(previous)
                  for (const key of [
                    "visitorId",
                    "createVisitor",
                    "visitorType",
                    "serverName",
                  ])
                    next.delete(key)
                  return next
                },
                { replace: true }
              )
            onDirtyChange(false)
          }}
          onSave={mutate}
        />
      )}
    </section>
  )
}

function FRPClientVisitorEditor({
  editing,
  clientId,
  disabled,
  onDirtyChange,
  onClose,
  onSave,
}: {
  editing: Editing
  clientId: string
  disabled: boolean
  onDirtyChange(dirty: boolean): void
  onClose(): void
  onSave(request: FRPClientMutation): Promise<unknown>
}) {
  const { t } = useTranslation()
  const id = useId()
  const visitor = editing.visitor
  const [initial] = useState(() =>
    visitor
      ? decodeConfigText(visitor.typedConfigJson)
      : JSON.stringify(newVisitorConfig(editing.initial), null, 2)
  )
  const [text, setText] = useState(initial)
  const [error, setError] = useState<unknown>()
  const [saving, setSaving] = useState(false)
  const [discarding, setDiscarding] = useState(false)
  const dirty = text !== initial
  const pending = disabled || saving
  function changeText(next: string) {
    setText(next)
    onDirtyChange(next !== initial)
  }
  let config: Record<string, unknown> | undefined
  try {
    const parsed: unknown = JSON.parse(text)
    if (parsed && typeof parsed === "object" && !Array.isArray(parsed))
      config = parsed as Record<string, unknown>
  } catch {
    /* 原文草稿继续保留，提交时提示格式不对。 */
  }
  function setField(key: string, value: string | number) {
    changeText(JSON.stringify({ ...config, [key]: value }, null, 2))
  }
  function field(key: string, numeric = false) {
    return (
      <FormInput
        id={`${id}-${key}`}
        key={key}
        label={key === "name" ? t("agent.columns.name") : key}
        value={String(config?.[key] ?? "")}
        type={numeric ? "number" : "text"}
        disabled={pending}
        onChange={(event) =>
          setField(
            key,
            numeric ? Number(event.target.value) : event.target.value
          )
        }
      />
    )
  }
  async function save() {
    if (pending) return
    const origin = $session.get()
    setSaving(true)
    setError(undefined)
    try {
      if (!config) throw Error(t("connector.invalidJSON"))
      const base = { frpClientId: clientId, expectedVersion: editing.version }
      await onSave(
        visitor
          ? {
              action: "visitorUpdate",
              request: UpdateFRPClientVisitorRequest.create({
                ...base,
                frpClientVisitorId: visitor.frpClientVisitorId,
                typedConfigJson: encodeConfigJson(config),
              }),
            }
          : {
              action: "visitorCreate",
              request: CreateFRPClientVisitorRequest.create({
                ...base,
                typedConfigJson: encodeConfigJson(config),
              }),
            }
      )
      if (isSessionCurrent(origin)) {
        onDirtyChange(false)
        onClose()
      }
    } catch (failure) {
      if (isSessionCurrent(origin)) setError(failure)
    } finally {
      if (isSessionCurrent(origin)) setSaving(false)
    }
  }
  return (
    <>
      <Dialog
        open
        onOpenChange={(open) => {
          if (!open && !pending) {
            if (dirty) setDiscarding(true)
            else onClose()
          }
        }}
      >
        <DialogContent
          className="text-body sm:max-w-2xl"
          showCloseButton={!pending}
        >
          <DialogHeader>
            <DialogTitle className="text-section">
              {t(visitor ? "connector.edit" : "connector.addVisitor")}
            </DialogTitle>
            <DialogDescription className="text-ui">
              {t("connector.visitorHint")}
            </DialogDescription>
          </DialogHeader>
          <div className="flex max-h-[65vh] min-w-0 flex-col gap-4 overflow-auto p-1">
            {config && (
              <>
                {field("name")}
                <Field>
                  <FieldLabel className="text-ui">
                    {t("common.protocol")}
                  </FieldLabel>
                  <ToggleGroup
                    aria-label={t("common.protocol")}
                    className="flex-wrap"
                    value={[String(config.type ?? "")]}
                    disabled={pending}
                    onValueChange={(types) => {
                      if (types[0]) setField("type", types[0])
                    }}
                  >
                    {visitorProtocols.map((type) => (
                      <ToggleGroupItem key={type} value={type}>
                        {type.toUpperCase()}
                      </ToggleGroupItem>
                    ))}
                  </ToggleGroup>
                </Field>
                <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
                  {field("serverName")}
                  {field("serverUser")}
                  <SecretInput
                    id={`${id}-secretKey`}
                    label="secretKey"
                    value={String(config.secretKey ?? "")}
                    disabled={pending}
                    onChange={(secretKey) => setField("secretKey", secretKey)}
                  />
                  {field("bindAddr")}
                  {field("bindPort", true)}
                </div>
              </>
            )}
            <ConfigurationLayout
              title={t("configuration.file")}
              summary="JSON"
              defaultOpen={!config}
              footer={
                <ConfigurationFormatButton
                  text={text}
                  format="json"
                  disabled={pending}
                  onTextChange={changeText}
                />
              }
            >
              <Textarea
                aria-label={t("connector.visitorConfig")}
                value={text}
                disabled={pending}
                spellCheck={false}
                className="min-h-64 font-mono"
                onChange={(event) => changeText(event.target.value)}
              />
            </ConfigurationLayout>
            {!!error && <RequestError error={error} />}
          </div>
          <DialogFooter>
            <Button
              variant="outline"
              disabled={pending}
              onClick={() => {
                if (dirty) setDiscarding(true)
                else onClose()
              }}
            >
              {t("common.actions.cancel")}
            </Button>
            <Button
              disabled={pending || (!!visitor && !dirty)}
              onClick={() => {
                void save()
              }}
            >
              {t(visitor ? "ingress.update" : "connector.addVisitor")}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
      <ConfigurationChangeDialog
        open={discarding}
        onOpenChange={setDiscarding}
        title={t("edit.leaveTitle")}
        description={t("edit.unsent")}
        changes={[]}
        confirmLabel={t("edit.leave")}
        pending={pending}
        onConfirm={onClose}
      />
    </>
  )
}
