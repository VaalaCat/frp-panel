import { queryOptions, mutationOptions } from "@tanstack/react-query"
import type { QueryClient } from "@tanstack/react-query"
import * as api from "../api/worker"
import {
  ListWorkersRequest,
  GetWorkerRequest,
  GetWorkerRuntimeRequest,
} from "../pb/api_worker"
import type {
  CreateWorkerRequest,
  UpdateWorkerRequest,
  RemoveWorkerRequest,
  RedeployWorkerRequest,
} from "../pb/api_worker"
import { installAgentWorkerd } from "../api/agent"
import type { InstallAgentWorkerdRequest } from "../pb/api_agent"
import { ListWorkerIngressesRequest } from "../pb/api_frp"
import type { Worker } from "../pb/common"
import type { ListQuery } from "../list-query"
import { ApiError } from "../api/request"

function missingWorker() {
  return new ApiError("Missing Worker", {
    kind: "decode",
    localMessage: { key: "common.errors.emptyResponse" },
  })
}
export function workerListOptions(query: ListQuery) {
  return queryOptions({
    queryKey: ["workers", "list", query],
    queryFn: ({ signal }) =>
      api.listWorkers(ListWorkersRequest.create(query), { signal }),
    gcTime: 0,
  })
}
export function workerAgentListOptions(agentId: string) {
  return queryOptions({
    queryKey: ["workers", "agent", agentId],
    gcTime: 0,
    queryFn: async ({ signal }) => {
      const workers: Worker[] = []
      for (let page = 1; ; page++) {
        const response = await api.listWorkers(
          ListWorkersRequest.create({ page, pageSize: 100 }),
          { signal }
        )
        workers.push(...response.workers)
        if (
          !response.workers.length ||
          workers.length >= (response.total ?? workers.length)
        )
          break
      }
      return workers.filter((worker) => worker.agentIds.includes(agentId))
    },
  })
}
export function workerDetailOptions(workerId: string) {
  return queryOptions({
    queryKey: ["workers", workerId, "detail"],
    gcTime: 0,
    staleTime: 5000,
    queryFn: async ({ signal }) => {
      const response = await api.getWorker(
        GetWorkerRequest.create({ workerId }),
        { signal }
      )
      if (!response.worker?.workerId) throw missingWorker()
      return response.worker
    },
  })
}
export function workerIngressOptions(workerId: string) {
  return queryOptions({
    queryKey: ["workers", workerId, "ingresses"],
    gcTime: 0,
    staleTime: 5000,
    queryFn: ({ signal }) =>
      api.listWorkerIngresses(ListWorkerIngressesRequest.create({ workerId }), {
        signal,
      }),
  })
}
export function workerRuntimeOptions(workerId: string, agentId: string) {
  return queryOptions({
    queryKey: ["workers", workerId, "runtime", agentId],
    gcTime: 0,
    refetchInterval: 5000,
    queryFn: ({ signal }) =>
      api.getWorkerRuntime(
        GetWorkerRuntimeRequest.create({ workerId, agentId }),
        { signal }
      ),
  })
}
function invalidateWorkerReads(client: QueryClient) {
  return Promise.all(
    ["workers", "services", "frp", "agents"].map((key) =>
      client.invalidateQueries({ queryKey: [key] })
    )
  ).then(() => undefined)
}
export const workerCreateKey = ["workers", "create"] as const
export function workerCreateOptions(client: QueryClient) {
  return mutationOptions({
    mutationKey: workerCreateKey,
    retry: false,
    mutationFn: async (request: CreateWorkerRequest) => {
      const response = await api.createWorker(request)
      if (!response.workerId && !response.worker?.workerId)
        throw missingWorker()
      return response
    },
    onSettled: () => invalidateWorkerReads(client),
  })
}
export type WorkerMutation =
  | { action: "update"; request: UpdateWorkerRequest }
  | { action: "delete"; request: RemoveWorkerRequest }
  | { action: "redeploy"; request: RedeployWorkerRequest }
export const workerMutationKey = (workerId: string) =>
  ["workers", workerId, "mutate"] as const
// 安装 workerd 也是这个 Worker 的写操作，按 workerMutationKey 前缀一并计入进行中。
export function workerInstallOptions(workerId: string) {
  return mutationOptions({
    mutationKey: [...workerMutationKey(workerId), "install"],
    retry: false,
    mutationFn: (request: InstallAgentWorkerdRequest) =>
      installAgentWorkerd(request),
  })
}
export function workerMutationOptions(client: QueryClient, workerId: string) {
  return mutationOptions({
    mutationKey: workerMutationKey(workerId),
    retry: false,
    onMutate: () => client.cancelQueries({ queryKey: ["workers", workerId] }),
    mutationFn: async (mutation: WorkerMutation) => {
      if (mutation.action === "delete") {
        await api.deleteWorker(mutation.request)
        return undefined
      }
      if (mutation.action === "redeploy") {
        await api.redeployWorker(mutation.request)
        return undefined
      }
      const response = await api.updateWorker(mutation.request)
      if (!response.worker?.workerId) throw missingWorker()
      return response.worker
    },
    onSettled: () => invalidateWorkerReads(client),
  })
}
