import { useQuery } from "@tanstack/react-query"
import { useTranslation } from "react-i18next"
import { entityIcons } from "@/lib/entity-icons"
import type { Worker } from "@/lib/pb/common"
import type { AgentInfo } from "@/lib/pb/types_agent"
import { useGraphAgent } from "@/lib/query/agent"
import { workerRuntimeOptions } from "@/lib/query/worker"
import { usePageVisible } from "@/lib/query/visibility"
import { getWorkerRuntimeStatus } from "@/lib/worker-runtime"
import {
  RuntimeGraphNode,
  RuntimeGraphField,
} from "@/components/base/runtime-graph"
import { RequestError } from "@/components/base/request-error"
import { ResourceStatusBadge } from "@/components/base/status-badge"

type WorkerGraphProps = {
  worker: Worker
  // 没有部署节点的 Worker 没有运行状态可查。
  agentId?: string
  known?: AgentInfo
  active: boolean
}

function useWorkerGraphRuntime({
  worker,
  agentId,
  known,
  active,
}: WorkerGraphProps) {
  const visible = usePageVisible()
  // 与节点框共用同一个节点查询，不多发请求。
  const { agent, fresh } = useGraphAgent(agentId, active, known)
  const report = useQuery({
    ...workerRuntimeOptions(worker.workerId!, agentId ?? ""),
    enabled: active && visible && !!agent?.connection?.online,
  })
  return {
    report,
    status: agentId
      ? getWorkerRuntimeStatus(
          report.data,
          worker.version,
          report.isError || !fresh,
          agent?.connection
        )
      : undefined,
  }
}

export function WorkerGraphNode(
  props: WorkerGraphProps & { to?: string; selected?: boolean }
) {
  const { report, status } = useWorkerGraphRuntime(props)
  return (
    <RuntimeGraphNode
      icon={entityIcons.worker}
      label="Worker"
      name={props.worker.name}
      selected={props.selected}
      to={props.to}
      status={status}
      runtimeHint={report.error?.message}
    />
  )
}

export function WorkerGraphDetails(props: WorkerGraphProps) {
  const { t } = useTranslation()
  const { report, status } = useWorkerGraphRuntime(props)
  return (
    <div className="flex min-w-0 flex-col gap-2">
      <RuntimeGraphField label={t("worker.version")}>
        v{String(props.worker.version)}
      </RuntimeGraphField>
      <RuntimeGraphField label={t("common.appliedConfigVersion")}>
        {String(report.data?.runtime?.appliedVersion ?? "—")}
      </RuntimeGraphField>
      <RuntimeGraphField label={t("worker.entry")}>
        {props.worker.codeEntry}
      </RuntimeGraphField>
      {status && (
        <RuntimeGraphField label={t("worker.statusColumn")}>
          <ResourceStatusBadge status={status} />
        </RuntimeGraphField>
      )}
      {!!report.error && <RequestError error={report.error} />}
    </div>
  )
}
