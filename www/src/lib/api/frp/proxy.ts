import { request } from "../request"
import type { RequestOptions } from "../request"
import {
  CreateFRPClientProxyRequest,
  CreateFRPClientProxyResponse,
  DeleteFRPClientProxyRequest,
  DeleteFRPClientProxyResponse,
  GetFRPClientProxyRequest,
  GetFRPClientProxyResponse,
  ListFRPClientProxiesRequest,
  ListFRPClientProxiesResponse,
  UpdateFRPClientProxyRequest,
  UpdateFRPClientProxyResponse,
  ValidateFRPClientProxyRawConfigRequest,
  ValidateFRPClientProxyRawConfigResponse,
  PreviewFRPClientProxyConfigRequest,
  PreviewFRPClientProxyConfigResponse,
} from "../../pb/api_frp"

export function createFRPClientProxy(
  req: CreateFRPClientProxyRequest,
  options?: RequestOptions
): Promise<CreateFRPClientProxyResponse> {
  return request(
    "/api/v2/frp/client/proxy/create",
    "POST",
    CreateFRPClientProxyRequest,
    CreateFRPClientProxyResponse,
    req,
    options
  )
}

export function getFRPClientProxy(
  req: GetFRPClientProxyRequest,
  options?: RequestOptions
): Promise<GetFRPClientProxyResponse> {
  return request(
    "/api/v2/frp/client/proxy/get",
    "POST",
    GetFRPClientProxyRequest,
    GetFRPClientProxyResponse,
    req,
    options
  )
}

export function listFRPClientProxies(
  req: ListFRPClientProxiesRequest,
  options?: RequestOptions
): Promise<ListFRPClientProxiesResponse> {
  return request(
    "/api/v2/frp/client/proxy/list",
    "POST",
    ListFRPClientProxiesRequest,
    ListFRPClientProxiesResponse,
    req,
    options
  )
}

export function updateFRPClientProxy(
  req: UpdateFRPClientProxyRequest,
  options?: RequestOptions
): Promise<UpdateFRPClientProxyResponse> {
  return request(
    "/api/v2/frp/client/proxy/update",
    "POST",
    UpdateFRPClientProxyRequest,
    UpdateFRPClientProxyResponse,
    req,
    options
  )
}

export function deleteFRPClientProxy(
  req: DeleteFRPClientProxyRequest,
  options?: RequestOptions
): Promise<DeleteFRPClientProxyResponse> {
  return request(
    "/api/v2/frp/client/proxy/delete",
    "POST",
    DeleteFRPClientProxyRequest,
    DeleteFRPClientProxyResponse,
    req,
    options
  )
}

export function validateFRPClientProxyRawConfig(
  req: ValidateFRPClientProxyRawConfigRequest,
  options?: RequestOptions
): Promise<ValidateFRPClientProxyRawConfigResponse> {
  return request(
    "/api/v2/frp/client/proxy/validate_raw_config",
    "POST",
    ValidateFRPClientProxyRawConfigRequest,
    ValidateFRPClientProxyRawConfigResponse,
    req,
    options
  )
}

export function previewFRPClientProxyConfig(
  req: PreviewFRPClientProxyConfigRequest,
  options?: RequestOptions
): Promise<PreviewFRPClientProxyConfigResponse> {
  return request(
    "/api/v2/frp/client/proxy/config_conversion/preview",
    "POST",
    PreviewFRPClientProxyConfigRequest,
    PreviewFRPClientProxyConfigResponse,
    req,
    options
  )
}
