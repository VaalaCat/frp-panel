import type { Worker } from "@/lib/pb/common"
import type { useWorkerServices } from "./worker-data"
import { FRPResourceGraph } from "@/components/frp/frp-resource-graph"
import { RequestError } from "@/components/base/request-error"
import { Skeleton } from "@/components/ui/skeleton"

export function WorkerOverview({
  worker,
  resources,
  active,
}: {
  worker: Worker
  resources: ReturnType<typeof useWorkerServices>
  active: boolean
}) {
  return (
    <div className="flex min-w-0 flex-col gap-2">
      <FRPResourceGraph
        workers={[worker]}
        services={resources.services.map(({ proxy }) => proxy)}
        current={{ kind: "worker", id: worker.workerId! }}
        active={active}
      />
      {/* 服务列表是图看不到的唯一查询；节点、连接器、报告和网关查询由图自己显示并重试。 */}
      {resources.ingresses.isPending && <Skeleton className="h-8 w-full" />}
      {!!resources.ingresses.error && (
        <RequestError
          error={resources.ingresses.error}
          onRetry={() => void resources.retry()}
        />
      )}
    </div>
  )
}
