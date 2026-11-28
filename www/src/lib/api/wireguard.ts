import { request } from "./request"
import type { RequestOptions } from "./request"
import {
  CreateEndpointRequest,
  CreateEndpointResponse,
  CreateNetworkRequest,
  CreateNetworkResponse,
  CreateWireGuardLinkRequest,
  CreateWireGuardLinkResponse,
  CreateWireGuardRequest,
  CreateWireGuardResponse,
  DeleteEndpointRequest,
  DeleteEndpointResponse,
  DeleteNetworkRequest,
  DeleteNetworkResponse,
  DeleteWireGuardLinkRequest,
  DeleteWireGuardLinkResponse,
  DeleteWireGuardRequest,
  DeleteWireGuardResponse,
  DiagnoseNetworkRequest,
  DiagnoseNetworkResponse,
  GetEndpointRequest,
  GetEndpointResponse,
  GetExternalDeviceConfRequest,
  GetExternalDeviceConfResponse,
  GetNetworkRequest,
  GetNetworkResponse,
  GetNetworkTopologyRequest,
  GetNetworkTopologyResponse,
  GetNextAddressRequest,
  GetNextAddressResponse,
  GetWireGuardLinkRequest,
  GetWireGuardLinkResponse,
  GetWireGuardRequest,
  GetWireGuardResponse,
  GetWireGuardRuntimeInfoRequest,
  GetWireGuardRuntimeInfoResponse,
  ListEndpointsRequest,
  ListEndpointsResponse,
  ListNetworksRequest,
  ListNetworksResponse,
  ListRouteEventsRequest,
  ListRouteEventsResponse,
  ListWireGuardLinksRequest,
  ListWireGuardLinksResponse,
  ListWireGuardsRequest,
  ListWireGuardsResponse,
  RestartWireGuardRequest,
  RestartWireGuardResponse,
  RotateWireGuardKeyRequest,
  RotateWireGuardKeyResponse,
  UpdateEndpointRequest,
  UpdateEndpointResponse,
  UpdateNetworkRequest,
  UpdateNetworkResponse,
  UpdateWireGuardLinkRequest,
  UpdateWireGuardLinkResponse,
  UpdateWireGuardRequest,
  UpdateWireGuardResponse,
} from "../pb/api_wg"

export function createNetwork(
  req: CreateNetworkRequest,
  options?: RequestOptions
): Promise<CreateNetworkResponse> {
  return request(
    "/api/v2/wg/network/create",
    "POST",
    CreateNetworkRequest,
    CreateNetworkResponse,
    req,
    options
  )
}

export function deleteNetwork(
  req: DeleteNetworkRequest,
  options?: RequestOptions
): Promise<DeleteNetworkResponse> {
  return request(
    "/api/v2/wg/network/delete",
    "POST",
    DeleteNetworkRequest,
    DeleteNetworkResponse,
    req,
    options
  )
}

export function updateNetwork(
  req: UpdateNetworkRequest,
  options?: RequestOptions
): Promise<UpdateNetworkResponse> {
  return request(
    "/api/v2/wg/network/update",
    "POST",
    UpdateNetworkRequest,
    UpdateNetworkResponse,
    req,
    options
  )
}

export function getNetwork(
  req: GetNetworkRequest,
  options?: RequestOptions
): Promise<GetNetworkResponse> {
  return request(
    "/api/v2/wg/network/get",
    "POST",
    GetNetworkRequest,
    GetNetworkResponse,
    req,
    options
  )
}

export function listNetworks(
  req: ListNetworksRequest,
  options?: RequestOptions
): Promise<ListNetworksResponse> {
  return request(
    "/api/v2/wg/network/list",
    "POST",
    ListNetworksRequest,
    ListNetworksResponse,
    req,
    options
  )
}

export function getNetworkTopology(
  req: GetNetworkTopologyRequest,
  options?: RequestOptions
): Promise<GetNetworkTopologyResponse> {
  return request(
    "/api/v2/wg/network/topology",
    "POST",
    GetNetworkTopologyRequest,
    GetNetworkTopologyResponse,
    req,
    options
  )
}

export function listRouteEvents(
  req: ListRouteEventsRequest,
  options?: RequestOptions
): Promise<ListRouteEventsResponse> {
  return request(
    "/api/v2/wg/route_events",
    "POST",
    ListRouteEventsRequest,
    ListRouteEventsResponse,
    req,
    options
  )
}

export function diagnoseNetwork(
  req: DiagnoseNetworkRequest,
  options?: RequestOptions
): Promise<DiagnoseNetworkResponse> {
  return request(
    "/api/v2/wg/diagnose",
    "POST",
    DiagnoseNetworkRequest,
    DiagnoseNetworkResponse,
    req,
    options
  )
}

export function createEndpoint(
  req: CreateEndpointRequest,
  options?: RequestOptions
): Promise<CreateEndpointResponse> {
  return request(
    "/api/v2/wg/endpoint/create",
    "POST",
    CreateEndpointRequest,
    CreateEndpointResponse,
    req,
    options
  )
}

export function deleteEndpoint(
  req: DeleteEndpointRequest,
  options?: RequestOptions
): Promise<DeleteEndpointResponse> {
  return request(
    "/api/v2/wg/endpoint/delete",
    "POST",
    DeleteEndpointRequest,
    DeleteEndpointResponse,
    req,
    options
  )
}

export function updateEndpoint(
  req: UpdateEndpointRequest,
  options?: RequestOptions
): Promise<UpdateEndpointResponse> {
  return request(
    "/api/v2/wg/endpoint/update",
    "POST",
    UpdateEndpointRequest,
    UpdateEndpointResponse,
    req,
    options
  )
}

export function getEndpoint(
  req: GetEndpointRequest,
  options?: RequestOptions
): Promise<GetEndpointResponse> {
  return request(
    "/api/v2/wg/endpoint/get",
    "POST",
    GetEndpointRequest,
    GetEndpointResponse,
    req,
    options
  )
}

export function listEndpoints(
  req: ListEndpointsRequest,
  options?: RequestOptions
): Promise<ListEndpointsResponse> {
  return request(
    "/api/v2/wg/endpoint/list",
    "POST",
    ListEndpointsRequest,
    ListEndpointsResponse,
    req,
    options
  )
}

export function createWireGuardLink(
  req: CreateWireGuardLinkRequest,
  options?: RequestOptions
): Promise<CreateWireGuardLinkResponse> {
  return request(
    "/api/v2/wg/link/create",
    "POST",
    CreateWireGuardLinkRequest,
    CreateWireGuardLinkResponse,
    req,
    options
  )
}

export function deleteWireGuardLink(
  req: DeleteWireGuardLinkRequest,
  options?: RequestOptions
): Promise<DeleteWireGuardLinkResponse> {
  return request(
    "/api/v2/wg/link/delete",
    "POST",
    DeleteWireGuardLinkRequest,
    DeleteWireGuardLinkResponse,
    req,
    options
  )
}

export function updateWireGuardLink(
  req: UpdateWireGuardLinkRequest,
  options?: RequestOptions
): Promise<UpdateWireGuardLinkResponse> {
  return request(
    "/api/v2/wg/link/update",
    "POST",
    UpdateWireGuardLinkRequest,
    UpdateWireGuardLinkResponse,
    req,
    options
  )
}

export function getWireGuardLink(
  req: GetWireGuardLinkRequest,
  options?: RequestOptions
): Promise<GetWireGuardLinkResponse> {
  return request(
    "/api/v2/wg/link/get",
    "POST",
    GetWireGuardLinkRequest,
    GetWireGuardLinkResponse,
    req,
    options
  )
}

export function listWireGuardLinks(
  req: ListWireGuardLinksRequest,
  options?: RequestOptions
): Promise<ListWireGuardLinksResponse> {
  return request(
    "/api/v2/wg/link/list",
    "POST",
    ListWireGuardLinksRequest,
    ListWireGuardLinksResponse,
    req,
    options
  )
}

export function createWireGuard(
  req: CreateWireGuardRequest,
  options?: RequestOptions
): Promise<CreateWireGuardResponse> {
  return request(
    "/api/v2/wg/create",
    "POST",
    CreateWireGuardRequest,
    CreateWireGuardResponse,
    req,
    options
  )
}

export function deleteWireGuard(
  req: DeleteWireGuardRequest,
  options?: RequestOptions
): Promise<DeleteWireGuardResponse> {
  return request(
    "/api/v2/wg/delete",
    "POST",
    DeleteWireGuardRequest,
    DeleteWireGuardResponse,
    req,
    options
  )
}

export function updateWireGuard(
  req: UpdateWireGuardRequest,
  options?: RequestOptions
): Promise<UpdateWireGuardResponse> {
  return request(
    "/api/v2/wg/update",
    "POST",
    UpdateWireGuardRequest,
    UpdateWireGuardResponse,
    req,
    options
  )
}

export function restartWireGuard(
  req: RestartWireGuardRequest,
  options?: RequestOptions
): Promise<RestartWireGuardResponse> {
  return request(
    "/api/v2/wg/restart",
    "POST",
    RestartWireGuardRequest,
    RestartWireGuardResponse,
    req,
    options
  )
}

export function getWireGuard(
  req: GetWireGuardRequest,
  options?: RequestOptions
): Promise<GetWireGuardResponse> {
  return request(
    "/api/v2/wg/get",
    "POST",
    GetWireGuardRequest,
    GetWireGuardResponse,
    req,
    options
  )
}

export function listWireGuards(
  req: ListWireGuardsRequest,
  options?: RequestOptions
): Promise<ListWireGuardsResponse> {
  return request(
    "/api/v2/wg/list",
    "POST",
    ListWireGuardsRequest,
    ListWireGuardsResponse,
    req,
    options
  )
}

export function getWireGuardRuntimeInfo(
  req: GetWireGuardRuntimeInfoRequest,
  options?: RequestOptions
): Promise<GetWireGuardRuntimeInfoResponse> {
  return request(
    "/api/v2/wg/runtime/get",
    "POST",
    GetWireGuardRuntimeInfoRequest,
    GetWireGuardRuntimeInfoResponse,
    req,
    options
  )
}

export function getNextAddress(
  req: GetNextAddressRequest,
  options?: RequestOptions
): Promise<GetNextAddressResponse> {
  return request(
    "/api/v2/wg/next_address",
    "POST",
    GetNextAddressRequest,
    GetNextAddressResponse,
    req,
    options
  )
}

export function getExternalDeviceConf(
  req: GetExternalDeviceConfRequest,
  options?: RequestOptions
): Promise<GetExternalDeviceConfResponse> {
  return request(
    "/api/v2/wg/external_device_conf",
    "POST",
    GetExternalDeviceConfRequest,
    GetExternalDeviceConfResponse,
    req,
    options
  )
}

export function rotateWireGuardKey(
  req: RotateWireGuardKeyRequest,
  options?: RequestOptions
): Promise<RotateWireGuardKeyResponse> {
  return request(
    "/api/v2/wg/rotate_key",
    "POST",
    RotateWireGuardKeyRequest,
    RotateWireGuardKeyResponse,
    req,
    options
  )
}
