import { request } from "./request"
import type { RequestOptions } from "./request"
import {
  ListWorkerIngressesRequest,
  ListWorkerIngressesResponse,
} from "../pb/api_frp"
import {
  CreateWorkerRequest,
  CreateWorkerResponse,
  GetWorkerRequest,
  GetWorkerResponse,
  GetWorkerRuntimeRequest,
  GetWorkerRuntimeResponse,
  ListWorkersRequest,
  ListWorkersResponse,
  RedeployWorkerRequest,
  RemoveWorkerRequest,
  RemoveWorkerResponse,
  UpdateWorkerRequest,
  UpdateWorkerResponse,
} from "../pb/api_worker"
import { CommonResponse } from "../pb/common"

export function listWorkerIngresses(
  req: ListWorkerIngressesRequest,
  options?: RequestOptions
): Promise<ListWorkerIngressesResponse> {
  return request(
    "/api/v2/worker/ingress/list",
    "POST",
    ListWorkerIngressesRequest,
    ListWorkerIngressesResponse,
    req,
    options
  )
}

export function createWorker(
  req: CreateWorkerRequest,
  options?: RequestOptions
): Promise<CreateWorkerResponse> {
  return request(
    "/api/v2/worker/create",
    "POST",
    CreateWorkerRequest,
    CreateWorkerResponse,
    req,
    options
  )
}

export function getWorker(
  req: GetWorkerRequest,
  options?: RequestOptions
): Promise<GetWorkerResponse> {
  return request(
    "/api/v2/worker/get",
    "POST",
    GetWorkerRequest,
    GetWorkerResponse,
    req,
    options
  )
}

export function getWorkerRuntime(
  req: GetWorkerRuntimeRequest,
  options?: RequestOptions
): Promise<GetWorkerRuntimeResponse> {
  return request(
    "/api/v2/worker/runtime/get",
    "POST",
    GetWorkerRuntimeRequest,
    GetWorkerRuntimeResponse,
    req,
    options
  )
}

export function listWorkers(
  req: ListWorkersRequest,
  options?: RequestOptions
): Promise<ListWorkersResponse> {
  return request(
    "/api/v2/worker/list",
    "POST",
    ListWorkersRequest,
    ListWorkersResponse,
    req,
    options
  )
}

export function updateWorker(
  req: UpdateWorkerRequest,
  options?: RequestOptions
): Promise<UpdateWorkerResponse> {
  return request(
    "/api/v2/worker/update",
    "POST",
    UpdateWorkerRequest,
    UpdateWorkerResponse,
    req,
    options
  )
}

export function redeployWorker(
  req: RedeployWorkerRequest,
  options?: RequestOptions
): Promise<CommonResponse> {
  return request(
    "/api/v2/worker/redeploy",
    "POST",
    RedeployWorkerRequest,
    CommonResponse,
    req,
    options
  )
}

export function deleteWorker(
  req: RemoveWorkerRequest,
  options?: RequestOptions
): Promise<RemoveWorkerResponse> {
  return request(
    "/api/v2/worker/delete",
    "POST",
    RemoveWorkerRequest,
    RemoveWorkerResponse,
    req,
    options
  )
}
