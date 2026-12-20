import { request } from "./request"
import type { RequestOptions } from "./request"
import {
  CreateAPITokenRequest,
  CreateAPITokenResponse,
  ListAPITokensRequest,
  ListAPITokensResponse,
  RevokeAPITokenRequest,
  RevokeAPITokenResponse,
  SignTokenRequest,
  SignTokenResponse,
} from "../pb/api_auth"
import {
  GetUserInfoRequest,
  GetUserInfoResponse,
  UpdateUserInfoRequest,
  UpdateUserInfoResponse,
} from "../pb/api_user"

export function getUserInfo(
  options?: RequestOptions
): Promise<GetUserInfoResponse> {
  return request(
    "/api/v2/user/get",
    "POST",
    GetUserInfoRequest,
    GetUserInfoResponse,
    GetUserInfoRequest.create(),
    options
  )
}

export function updateUserInfo(
  req: UpdateUserInfoRequest,
  options?: RequestOptions
): Promise<UpdateUserInfoResponse> {
  return request(
    "/api/v2/user/update",
    "POST",
    UpdateUserInfoRequest,
    UpdateUserInfoResponse,
    req,
    options
  )
}

export function signToken(
  req: SignTokenRequest,
  options?: RequestOptions
): Promise<SignTokenResponse> {
  return request(
    "/api/v2/user/sign-token",
    "POST",
    SignTokenRequest,
    SignTokenResponse,
    req,
    options
  )
}

// createAPIToken 创建一枚长期加入令牌。
export function createAPIToken(
  req: CreateAPITokenRequest,
  options?: RequestOptions
): Promise<CreateAPITokenResponse> {
  // 1. 提交用途并读取令牌明文。
  return request(
    "/api/v2/user/api-token/create",
    "POST",
    CreateAPITokenRequest,
    CreateAPITokenResponse,
    req,
    options
  )
}

// ListAPITokens 读取当前账户的令牌列表。
export function listAPITokens(
  options?: RequestOptions
): Promise<ListAPITokensResponse> {
  // 1. 发送空请求并读取列表。
  return request(
    "/api/v2/user/api-token/list",
    "POST",
    ListAPITokensRequest,
    ListAPITokensResponse,
    ListAPITokensRequest.create(),
    options
  )
}

// RevokeAPIToken 撤销当前账户的一枚令牌。
export function revokeAPIToken(
  req: RevokeAPITokenRequest,
  options?: RequestOptions
): Promise<RevokeAPITokenResponse> {
  // 1. 提交要撤销的令牌 ID。
  return request(
    "/api/v2/user/api-token/revoke",
    "POST",
    RevokeAPITokenRequest,
    RevokeAPITokenResponse,
    req,
    options
  )
}
