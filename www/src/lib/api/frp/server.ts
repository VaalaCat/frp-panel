import { request } from "../request"
import type { RequestOptions } from "../request"
import {
  BuildFRPServerConfigRequest,
  BuildFRPServerConfigResponse,
  ConvertFRPServerConfigModeRequest,
  ConvertFRPServerConfigModeResponse,
  CreateFRPServerRequest,
  CreateFRPServerResponse,
  DeleteFRPServerRequest,
  DeleteFRPServerResponse,
  GetFRPServerRequest,
  GetFRPServerResponse,
  GetFRPServerRuntimeRequest,
  GetFRPServerRuntimeResponse,
  ListFRPServersRequest,
  ListFRPServersResponse,
  PreviewFRPServerConfigConversionRequest,
  PreviewFRPServerConfigConversionResponse,
  UpdateFRPServerRequest,
  UpdateFRPServerResponse,
  UpdateFRPServerStructuredConfigRequest,
  UpdateFRPServerStructuredConfigResponse,
  ValidateFRPServerRawConfigRequest,
  ValidateFRPServerRawConfigResponse,
} from "../../pb/api_frp"

export function createFRPServer(
  req: CreateFRPServerRequest,
  options?: RequestOptions
): Promise<CreateFRPServerResponse> {
  return request(
    "/api/v2/frp/server/create",
    "POST",
    CreateFRPServerRequest,
    CreateFRPServerResponse,
    req,
    options
  )
}

export function getFRPServer(
  req: GetFRPServerRequest,
  options?: RequestOptions
): Promise<GetFRPServerResponse> {
  return request(
    "/api/v2/frp/server/get",
    "POST",
    GetFRPServerRequest,
    GetFRPServerResponse,
    req,
    options
  )
}

export function validateFRPServerRawConfig(
  req: ValidateFRPServerRawConfigRequest,
  options?: RequestOptions
): Promise<ValidateFRPServerRawConfigResponse> {
  return request(
    "/api/v2/frp/server/validate_raw_config",
    "POST",
    ValidateFRPServerRawConfigRequest,
    ValidateFRPServerRawConfigResponse,
    req,
    options
  )
}

export function buildFRPServerConfig(
  req: BuildFRPServerConfigRequest,
  options?: RequestOptions
): Promise<BuildFRPServerConfigResponse> {
  return request(
    "/api/v2/frp/server/build_config",
    "POST",
    BuildFRPServerConfigRequest,
    BuildFRPServerConfigResponse,
    req,
    options
  )
}

export function previewFRPServerConfigConversion(
  req: PreviewFRPServerConfigConversionRequest,
  options?: RequestOptions
): Promise<PreviewFRPServerConfigConversionResponse> {
  return request(
    "/api/v2/frp/server/config_conversion/preview",
    "POST",
    PreviewFRPServerConfigConversionRequest,
    PreviewFRPServerConfigConversionResponse,
    req,
    options
  )
}

export function convertFRPServerConfigMode(
  req: ConvertFRPServerConfigModeRequest,
  options?: RequestOptions
): Promise<ConvertFRPServerConfigModeResponse> {
  return request(
    "/api/v2/frp/server/config_conversion/convert",
    "POST",
    ConvertFRPServerConfigModeRequest,
    ConvertFRPServerConfigModeResponse,
    req,
    options
  )
}

export function updateFRPServerStructuredConfig(
  req: UpdateFRPServerStructuredConfigRequest,
  options?: RequestOptions
): Promise<UpdateFRPServerStructuredConfigResponse> {
  return request(
    "/api/v2/frp/server/structured_config/update",
    "POST",
    UpdateFRPServerStructuredConfigRequest,
    UpdateFRPServerStructuredConfigResponse,
    req,
    options
  )
}

export function getFRPServerRuntime(
  req: GetFRPServerRuntimeRequest,
  options?: RequestOptions
): Promise<GetFRPServerRuntimeResponse> {
  return request(
    "/api/v2/frp/server/runtime",
    "POST",
    GetFRPServerRuntimeRequest,
    GetFRPServerRuntimeResponse,
    req,
    options
  )
}

export function listFRPServers(
  req: ListFRPServersRequest,
  options?: RequestOptions
): Promise<ListFRPServersResponse> {
  return request(
    "/api/v2/frp/server/list",
    "POST",
    ListFRPServersRequest,
    ListFRPServersResponse,
    req,
    options
  )
}

export function updateFRPServer(
  req: UpdateFRPServerRequest,
  options?: RequestOptions
): Promise<UpdateFRPServerResponse> {
  return request(
    "/api/v2/frp/server/update",
    "POST",
    UpdateFRPServerRequest,
    UpdateFRPServerResponse,
    req,
    options
  )
}

export function deleteFRPServer(
  req: DeleteFRPServerRequest,
  options?: RequestOptions
): Promise<DeleteFRPServerResponse> {
  return request(
    "/api/v2/frp/server/delete",
    "POST",
    DeleteFRPServerRequest,
    DeleteFRPServerResponse,
    req,
    options
  )
}
