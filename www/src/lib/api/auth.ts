import {
  LoginRequest,
  LoginResponse,
  RegisterRequest,
  RegisterResponse,
} from "../pb/api_auth"
import { CommonResponse } from "../pb/common"
import { ApiError, request } from "./request"
import type { RequestOptions } from "./request"
import {
  clearSession,
  $session,
  isSessionCurrent,
  setSessionToken,
  setSessionUser,
} from "./session"
import { getUserInfo } from "./user"

export async function login(
  req: LoginRequest,
  options?: RequestOptions
): Promise<LoginResponse> {
  const response = await request(
    "/api/v2/auth/login",
    "POST",
    LoginRequest,
    LoginResponse,
    req,
    options
  )
  if (!response.token)
    throw new ApiError("登录响应缺少 token", {
      kind: "decode",
      localMessage: { key: "common.errors.missingToken" },
    })
  options?.signal?.throwIfAborted()
  setSessionToken(response.token)
  const loginSession = $session.get()
  try {
    const identity = await getUserInfo(options)
    options?.signal?.throwIfAborted()
    if (!identity.userInfo)
      throw new ApiError("响应缺少用户信息", {
        kind: "decode",
        localMessage: { key: "common.errors.missingUser" },
      })
    setSessionUser(identity.userInfo)
  } catch (error) {
    if ($session.get() === loginSession) clearSession()
    throw error
  }
  return response
}

export function register(
  req: RegisterRequest,
  options?: RequestOptions
): Promise<RegisterResponse> {
  return request(
    "/api/v2/auth/register",
    "POST",
    RegisterRequest,
    RegisterResponse,
    req,
    options
  )
}

export async function logout(
  options?: RequestOptions
): Promise<CommonResponse> {
  const sessionOrigin = $session.get()
  try {
    return await request(
      "/api/v2/auth/logout",
      "GET",
      undefined,
      CommonResponse,
      undefined,
      options
    )
  } finally {
    if (isSessionCurrent(sessionOrigin)) clearSession()
  }
}

export async function restoreSession(options?: RequestOptions): Promise<void> {
  const response = await getUserInfo(options)
  options?.signal?.throwIfAborted()
  if (!response.userInfo)
    throw new ApiError("响应缺少用户信息", {
      kind: "decode",
      localMessage: { key: "common.errors.missingUser" },
    })
  setSessionUser(response.userInfo)
}
