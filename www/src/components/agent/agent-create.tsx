import { useState } from "react"
import type { FormEvent } from "react"
import { useNavigate } from "react-router"
import { useTranslation } from "react-i18next"
import { notifySuccess } from "@/lib/notify"
import { PlusIcon } from "lucide-react"
import { Button } from "@/components/ui/button"
import {
  Dialog,
  DialogTrigger,
  DialogContent,
  DialogHeader,
  DialogTitle,
  DialogDescription,
  DialogFooter,
} from "@/components/ui/dialog"
import {
  FieldGroup,
  Field,
  FieldLabel,
  FieldError,
} from "@/components/ui/field"
import { Input } from "@/components/ui/input"
import { Spinner } from "@/components/ui/spinner"
import { RequestError } from "@/components/base/request-error"
import {
  useMutation,
  useIsMutating,
  useQueryClient,
} from "@tanstack/react-query"
import { agentCreateKey, agentCreateOptions } from "@/lib/query/agent"

export function AgentCreate({
  returnTo,
  open,
  onOpenChange,
}: {
  returnTo: string
  open: boolean
  onOpenChange: (open: boolean) => void
}) {
  const { t } = useTranslation()
  const navigate = useNavigate()
  const [name, setName] = useState("")
  const [invalid, setInvalid] = useState(false)
  const client = useQueryClient()
  const mutation = useMutation(agentCreateOptions(client))
  const pending = useIsMutating({ mutationKey: agentCreateKey }) > 0
  const error = mutation.error
  function submit(event: FormEvent) {
    event.preventDefault()
    if (client.isMutating({ mutationKey: agentCreateKey })) return
    const trimmed = name.trim()
    if (!trimmed || Array.from(trimmed).length > 255) {
      setInvalid(true)
      return
    }
    setInvalid(false)
    mutation.mutate(trimmed, {
      onSuccess: (response) => {
        const query = new URLSearchParams({
          id: response.agent!.agentId,
          tab: "connection",
          returnTo,
        })
        notifySuccess(t("edit.created", { name: response.agent!.name }))
        // 弹窗由列表的 URL 打开：先关掉，浏览器后退才不会回到打开着弹窗的地址
        onOpenChange(false)
        void navigate("/agents/detail?" + query)
      },
    })
  }
  return (
    <Dialog
      open={open}
      onOpenChange={(value) => {
        if (!client.isMutating({ mutationKey: agentCreateKey }))
          onOpenChange(value)
      }}
    >
      <DialogTrigger render={<Button />}>
        <PlusIcon data-icon="inline-start" />
        {t("agent.create.action")}
      </DialogTrigger>
      <DialogContent className="text-body" showCloseButton={!pending}>
        <DialogHeader>
          <DialogTitle className="text-section">
            {t("agent.create.action")}
          </DialogTitle>
          <DialogDescription className="text-ui">
            {t("agent.create.description")}
          </DialogDescription>
        </DialogHeader>
        <form onSubmit={submit} className="flex flex-col gap-4">
          <FieldGroup>
            <Field data-invalid={invalid}>
              <FieldLabel className="text-ui" htmlFor="node-name">
                {t("agent.columns.name")}
              </FieldLabel>
              <Input
                id="node-name"
                autoFocus
                value={name}
                onChange={(event) => {
                  setName(event.target.value)
                  setInvalid(false)
                }}
                disabled={pending}
                aria-invalid={invalid}
              />
              {invalid && (
                <FieldError className="text-ui">
                  {t("agent.create.invalidName")}
                </FieldError>
              )}
            </Field>
          </FieldGroup>
          {!!error && (
            <>
              <RequestError error={error} />
              <p className="text-ui color-muted">
                {t("agent.create.uncertain")}
              </p>
            </>
          )}
          <DialogFooter>
            <Button
              type="button"
              variant="outline"
              disabled={pending}
              onClick={() => onOpenChange(false)}
            >
              {t("common.actions.cancel")}
            </Button>
            <Button type="submit" disabled={pending}>
              {pending && <Spinner aria-label={t("common.loading")} />}
              {t("agent.create.submit")}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}
