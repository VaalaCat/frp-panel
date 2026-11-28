import { request } from "../request"
import type { RequestOptions } from "../request"
import {
  BuildFRPClientConfigRequest,
  BuildFRPClientConfigResponse,
  ConvertFRPClientConfigModeRequest,
  ConvertFRPClientConfigModeResponse,
  CreateFRPClientRequest,
  CreateFRPClientResponse,
  DeleteFRPClientRequest,
  DeleteFRPClientResponse,
  GetFRPClientRequest,
  GetFRPClientResponse,
  GetFRPClientRuntimeRequest,
  GetFRPClientRuntimeResponse,
  ListFRPClientsRequest,
  ListFRPClientsResponse,
  PreviewFRPClientConfigConversionRequest,
  PreviewFRPClientConfigConversionResponse,
  UpdateFRPClientCommonConfigRequest,
  UpdateFRPClientCommonConfigResponse,
  UpdateFRPClientRequest,
  UpdateFRPClientResponse,
  ValidateFRPClientRawConfigRequest,
  ValidateFRPClientRawConfigResponse,
} from "../../pb/api_frp"

export function createFRPClient(
  req: CreateFRPClientRequest,
  options?: RequestOptions
): Promise<CreateFRPClientResponse> {
  return request(
    "/api/v2/frp/client/create",
    "POST",
    CreateFRPClientRequest,
    CreateFRPClientResponse,
    req,
    options
  )
}

export function getFRPClient(
  req: GetFRPClientRequest,
  options?: RequestOptions
): Promise<GetFRPClientResponse> {
  return request(
    "/api/v2/frp/client/get",
    "POST",
    GetFRPClientRequest,
    GetFRPClientResponse,
    req,
    options
  )
}

export function validateFRPClientRawConfig(
  req: ValidateFRPClientRawConfigRequest,
  options?: RequestOptions
): Promise<ValidateFRPClientRawConfigResponse> {
  return request(
    "/api/v2/frp/client/validate_raw_config",
    "POST",
    ValidateFRPClientRawConfigRequest,
    ValidateFRPClientRawConfigResponse,
    req,
    options
  )
}

export function buildFRPClientConfig(
  req: BuildFRPClientConfigRequest,
  options?: RequestOptions
): Promise<BuildFRPClientConfigResponse> {
  return request(
    "/api/v2/frp/client/build_config",
    "POST",
    BuildFRPClientConfigRequest,
    BuildFRPClientConfigResponse,
    req,
    options
  )
}

export function previewFRPClientConfigConversion(
  req: PreviewFRPClientConfigConversionRequest,
  options?: RequestOptions
): Promise<PreviewFRPClientConfigConversionResponse> {
  return request(
    "/api/v2/frp/client/config_conversion/preview",
    "POST",
    PreviewFRPClientConfigConversionRequest,
    PreviewFRPClientConfigConversionResponse,
    req,
    options
  )
}

export function convertFRPClientConfigMode(
  req: ConvertFRPClientConfigModeRequest,
  options?: RequestOptions
): Promise<ConvertFRPClientConfigModeResponse> {
  return request(
    "/api/v2/frp/client/config_conversion/convert",
    "POST",
    ConvertFRPClientConfigModeRequest,
    ConvertFRPClientConfigModeResponse,
    req,
    options
  )
}

export function updateFRPClientCommonConfig(
  req: UpdateFRPClientCommonConfigRequest,
  options?: RequestOptions
): Promise<UpdateFRPClientCommonConfigResponse> {
  return request(
    "/api/v2/frp/client/common_config/update",
    "POST",
    UpdateFRPClientCommonConfigRequest,
    UpdateFRPClientCommonConfigResponse,
    req,
    options
  )
}

export function getFRPClientRuntime(
  req: GetFRPClientRuntimeRequest,
  options?: RequestOptions
): Promise<GetFRPClientRuntimeResponse> {
  return request(
    "/api/v2/frp/client/runtime",
    "POST",
    GetFRPClientRuntimeRequest,
    GetFRPClientRuntimeResponse,
    req,
    options
  )
}

export function listFRPClients(
  req: ListFRPClientsRequest,
  options?: RequestOptions
): Promise<ListFRPClientsResponse> {
  return request(
    "/api/v2/frp/client/list",
    "POST",
    ListFRPClientsRequest,
    ListFRPClientsResponse,
    req,
    options
  )
}

export function updateFRPClient(
  req: UpdateFRPClientRequest,
  options?: RequestOptions
): Promise<UpdateFRPClientResponse> {
  return request(
    "/api/v2/frp/client/update",
    "POST",
    UpdateFRPClientRequest,
    UpdateFRPClientResponse,
    req,
    options
  )
}

export function deleteFRPClient(
  req: DeleteFRPClientRequest,
  options?: RequestOptions
): Promise<DeleteFRPClientResponse> {
  return request(
    "/api/v2/frp/client/delete",
    "POST",
    DeleteFRPClientRequest,
    DeleteFRPClientResponse,
    req,
    options
  )
}
