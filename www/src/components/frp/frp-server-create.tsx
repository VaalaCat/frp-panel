import { useEffect, useState } from "react"
import { Link, useNavigate, useSearchParams } from "react-router"
import { useStore } from "@nanostores/react"
import { useTranslation } from "react-i18next"
import { notifySuccess } from "@/lib/notify"
import { useMutation, useQueryClient } from "@tanstack/react-query"
import { $session, isSessionCurrent } from "@/lib/api/session"
import {
  readFRPServerForm,
  buildFRPServerCreateRequest,
} from "@/lib/frp-server-config"
import {
  frpServerCreateOptions,
  frpServerCreateKey,
} from "@/lib/query/frp-server"
import { getReturnTarget, type ReturnTarget } from "@/lib/return-path"
import { PlusIcon } from "lucide-react"
import { Button } from "@/components/ui/button"
import { PageLayout } from "@/components/base/page-layout"
import { UnsavedChangesGuard } from "@/components/base/unsaved-changes-guard"
import { FRPServerEditor } from "./frp-server-editor"

export function FRPServerCreate() {
  const { user } = useStore($session)
  const [params] = useSearchParams()
  const agentId = params.get("agentId") ?? ""
  return (
    <FRPServerCreateContent
      key={`${user?.tenantID}:${user?.userID}:${agentId}`}
      agentId={agentId}
      back={getReturnTarget(params.get("returnTo"), "/frp/servers")}
    />
  )
}
function FRPServerCreateContent({
  agentId,
  back,
}: {
  agentId: string
  back: ReturnTarget
}) {
  const { t } = useTranslation()
  const client = useQueryClient()
  const navigate = useNavigate()
  const [initial] = useState(() => ({ ...readFRPServerForm(), agentId }))
  const [values, setValues] = useState(initial)
  const [createdId, setCreatedId] = useState<string>()
  const mutation = useMutation(frpServerCreateOptions(client))
  const dirty = !createdId && JSON.stringify(values) !== JSON.stringify(initial)
  const detailPath = `/frp/servers/detail?id=${encodeURIComponent(createdId ?? "")}&returnTo=${encodeURIComponent(back.to)}`
  useEffect(() => {
    if (createdId) void navigate(detailPath)
  }, [createdId, detailPath, navigate])
  return (
    <PageLayout
      title={t("ingress.new")}
      back={back}
      actions={
        !createdId && (
          <Button
            type="submit"
            form="ingress-create"
            disabled={mutation.isPending}
          >
            <PlusIcon data-icon="inline-start" />
            {t("ingress.create")}
          </Button>
        )
      }
    >
      <UnsavedChangesGuard
        dirty={dirty}
        enabled={!createdId && !!$session.get().user}
      />
      {createdId ? (
        <Link className="text-link" to={detailPath}>
          {t("ingress.open")}
        </Link>
      ) : (
        <FRPServerEditor
          formId="ingress-create"
          values={values}
          onChange={setValues}
          pending={mutation.isPending}
          creation
          dirty={dirty}
          onSubmit={async (candidate) => {
            if (client.isMutating({ mutationKey: frpServerCreateKey })) return
            const origin = $session.get()
            const response = await mutation.mutateAsync(
              buildFRPServerCreateRequest(candidate)
            )
            if (isSessionCurrent(origin)) {
              setCreatedId(response.server!.frpServerId)
              notifySuccess(t("edit.created", { name: response.server!.name }))
            }
          }}
        />
      )}
    </PageLayout>
  )
}
