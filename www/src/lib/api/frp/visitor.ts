import { request } from "../request"
import type { RequestOptions } from "../request"
import {
  CreateFRPClientVisitorRequest,
  CreateFRPClientVisitorResponse,
  DeleteFRPClientVisitorRequest,
  DeleteFRPClientVisitorResponse,
  GetFRPClientVisitorRequest,
  GetFRPClientVisitorResponse,
  ListFRPClientVisitorsRequest,
  ListFRPClientVisitorsResponse,
  UpdateFRPClientVisitorRequest,
  UpdateFRPClientVisitorResponse,
} from "../../pb/api_frp"

export function createFRPClientVisitor(
  req: CreateFRPClientVisitorRequest,
  options?: RequestOptions
): Promise<CreateFRPClientVisitorResponse> {
  return request(
    "/api/v2/frp/client/visitor/create",
    "POST",
    CreateFRPClientVisitorRequest,
    CreateFRPClientVisitorResponse,
    req,
    options
  )
}

export function getFRPClientVisitor(
  req: GetFRPClientVisitorRequest,
  options?: RequestOptions
): Promise<GetFRPClientVisitorResponse> {
  return request(
    "/api/v2/frp/client/visitor/get",
    "POST",
    GetFRPClientVisitorRequest,
    GetFRPClientVisitorResponse,
    req,
    options
  )
}

export function listFRPClientVisitors(
  req: ListFRPClientVisitorsRequest,
  options?: RequestOptions
): Promise<ListFRPClientVisitorsResponse> {
  return request(
    "/api/v2/frp/client/visitor/list",
    "POST",
    ListFRPClientVisitorsRequest,
    ListFRPClientVisitorsResponse,
    req,
    options
  )
}

export function updateFRPClientVisitor(
  req: UpdateFRPClientVisitorRequest,
  options?: RequestOptions
): Promise<UpdateFRPClientVisitorResponse> {
  return request(
    "/api/v2/frp/client/visitor/update",
    "POST",
    UpdateFRPClientVisitorRequest,
    UpdateFRPClientVisitorResponse,
    req,
    options
  )
}

export function deleteFRPClientVisitor(
  req: DeleteFRPClientVisitorRequest,
  options?: RequestOptions
): Promise<DeleteFRPClientVisitorResponse> {
  return request(
    "/api/v2/frp/client/visitor/delete",
    "POST",
    DeleteFRPClientVisitorRequest,
    DeleteFRPClientVisitorResponse,
    req,
    options
  )
}
