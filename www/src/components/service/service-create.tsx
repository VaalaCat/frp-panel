import { useEffect, useState } from "react"
import { Link, useNavigate, useSearchParams } from "react-router"
import { useStore } from "@nanostores/react"
import { useTranslation } from "react-i18next"
import { notifySuccess } from "@/lib/notify"
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query"
import { ApiError } from "@/lib/api/request"
import { $session, isSessionCurrent } from "@/lib/api/session"
import { frpClientDetailOptions } from "@/lib/query/frp-client"
import { serviceCreateOptions, serviceCreateKey } from "@/lib/query/service"
import {
  defaultServiceDraft,
  readServiceConnection,
  serviceCreateRequest,
} from "@/lib/service-config"
import type { Worker } from "@/lib/pb/common"
import { FRPConfigFormat } from "@/lib/pb/types_frp"
import type { FRPClientInfo } from "@/lib/pb/types_frp"
import { getReturnTarget, type ReturnTarget } from "@/lib/return-path"
import { workerServiceName } from "@/lib/worker-config"
import { PlusIcon } from "lucide-react"
import { Button } from "@/components/ui/button"
import { DetailPageState } from "@/components/base/detail-page-state"
import { PageLayout } from "@/components/base/page-layout"
import { UnsavedChangesGuard } from "@/components/base/unsaved-changes-guard"
import { useWorkerServices } from "@/components/worker/worker-data"
import { ServiceEditor } from "./service-editor"
export function ServiceCreate({ worker }: { worker?: Worker } = {}) {
  const { t } = useTranslation()
  const { user } = useStore($session)
  const [params] = useSearchParams()
  const agentId = worker?.agentIds[0] ?? params.get("agentId") ?? "",
    serverId = params.get("serverId") ?? ""
  // Worker 服务必须给出节点和网关，不能放进已有连接器。
  const clientId = worker ? "" : (params.get("clientId") ?? "")
  const back = getReturnTarget(
    params.get("returnTo"),
    worker ? "/workers" : "/services"
  )
  const connectorDetail = useQuery({
    ...frpClientDetailOptions(clientId),
    enabled: !!clientId,
  })
  const content = (connector?: FRPClientInfo) => (
    <ServiceCreateContent
      key={`${user?.tenantID}:${user?.userID}:${worker?.workerId ?? ""}:${agentId}:${serverId}:${clientId}`}
      agentId={agentId}
      serverId={serverId}
      connector={connector}
      back={back}
      worker={worker}
    />
  )
  if (!clientId) return content()
  return (
    <DetailPageState
      id={clientId}
      title={t("service.new")}
      entity={t("entities.connector.name")}
      back={back}
      missingIdText={t("connector.missingId")}
      query={{
        data: connectorDetail.data?.client,
        error: connectorDetail.error,
        refetch: connectorDetail.refetch,
      }}
    >
      {content}
    </DetailPageState>
  )
}
function ServiceCreateContent({
  agentId,
  serverId,
  connector: connectorAtOpen,
  back,
  worker,
}: {
  agentId: string
  serverId: string
  connector?: FRPClientInfo
  back: ReturnTarget
  worker?: Worker
}) {
  const { t } = useTranslation()
  const client = useQueryClient()
  const navigate = useNavigate()
  // 记下打开时的连接器：期间它被改过，后端按这份的版本返回冲突，而不是悄悄覆盖。
  const [connector] = useState(connectorAtOpen)
  const [initial] = useState(() => ({
    ...defaultServiceDraft(),
    agentId: connector ? (connector.agentId ?? "") : agentId,
    serverId: connector ? (connector.frpServerId ?? "") : serverId,
    connectUrl: connector
      ? readServiceConnection(connector.commonConfigJson)
      : "",
    ...(worker && {
      configFormat: FRPConfigFormat.FRP_CONFIG_FORMAT_JSON,
      rawConfig: JSON.stringify(
        {
          proxies: [
            {
              name: workerServiceName(worker.name, "http"),
              type: "http",
              locations: ["/"],
              plugin: {
                type: "unix_domain_socket",
                unixPath:
                  "@" +
                  (worker.socket?.address ?? "").replace(/^unix-abstract:/, ""),
              },
            },
          ],
        },
        null,
        2
      ),
    }),
  }))
  const [draft, setDraft] = useState(initial)
  const [formDirty, setFormDirty] = useState(false)
  const [uncertain, setUncertain] = useState(false)
  const [createdId, setCreatedId] = useState<string>()
  const mutation = useMutation(serviceCreateOptions(client))
  // 同一个 Worker 在同一节点和网关上只能有一个入口。
  const published = useWorkerServices(worker?.workerId ?? "", !!worker)
  const existing =
    worker && draft.agentId && draft.serverId
      ? published.services.find(
          ({ client: connector }) =>
            connector?.agentId === draft.agentId &&
            connector.frpServerId === draft.serverId
        )
      : undefined
  const dirty =
    !createdId &&
    (formDirty || JSON.stringify(draft) !== JSON.stringify(initial))
  const path = `/services/detail?id=${encodeURIComponent(createdId ?? "")}&returnTo=${encodeURIComponent(back.to)}`
  useEffect(() => {
    if (createdId) void navigate(path)
  }, [createdId, path, navigate])
  return (
    <PageLayout
      title={t(worker ? "worker.publishTitle" : "service.new")}
      back={back}
      actions={
        !createdId && (
          <Button
            type="submit"
            form="service-create"
            disabled={mutation.isPending || uncertain || !!existing}
          >
            <PlusIcon data-icon="inline-start" />
            {t(worker ? "worker.publish" : "service.create")}
          </Button>
        )
      }
    >
      <UnsavedChangesGuard
        dirty={dirty}
        enabled={!createdId && !!$session.get().user}
      />
      {uncertain && (
        <p role="status" className="text-ui color-warning">
          <Link className="text-link" to={back.to}>
            {t("service.uncertain")}
          </Link>
        </p>
      )}
      {createdId ? (
        <Link className="text-link" to={path}>
          {t("service.open")}
        </Link>
      ) : (
        <ServiceEditor
          formId="service-create"
          value={draft}
          onChange={setDraft}
          disabled={mutation.isPending || uncertain}
          creation
          dirty={dirty}
          onDirtyChange={setFormDirty}
          workerId={worker?.workerId}
          agentIds={worker?.agentIds}
          defaultName={
            worker
              ? (protocol) => workerServiceName(worker.name, protocol)
              : undefined
          }
          fixedConnector={connector}
          entryNotice={
            existing && (
              <p role="status" className="text-ui color-warning">
                {t("worker.ingressExists")}{" "}
                <Link
                  className="text-link"
                  to={`/services/detail?id=${encodeURIComponent(existing.proxy.frpClientProxyId)}&clientId=${encodeURIComponent(existing.proxy.frpClientId)}&returnTo=${encodeURIComponent(back.to)}`}
                >
                  {existing.proxy.name}
                </Link>
              </p>
            )
          }
          onSubmit={async (candidate) => {
            if (
              existing ||
              client.isMutating({ mutationKey: serviceCreateKey })
            )
              return
            const origin = $session.get()
            const response = await mutation
              .mutateAsync(
                serviceCreateRequest(candidate, {
                  connector,
                  workerId: worker?.workerId,
                })
              )
              .catch((error: unknown) => {
                if (
                  isSessionCurrent(origin) &&
                  error instanceof ApiError &&
                  (error.kind === "network" || error.kind === "decode")
                )
                  setUncertain(true)
                throw error
              })
            if (isSessionCurrent(origin)) {
              setFormDirty(false)
              setCreatedId(response.proxy!.frpClientProxyId)
              notifySuccess(t("edit.created", { name: response.proxy!.name }))
            }
          }}
        />
      )}
    </PageLayout>
  )
}
