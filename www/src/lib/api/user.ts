import { request } from "./request"
import type { RequestOptions } from "./request"
import { SignTokenRequest, SignTokenResponse } from "../pb/api_auth"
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
