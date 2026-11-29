import type { IMessageType } from "@protobuf-ts/runtime"
import type { TFunction } from "i18next"
import { CommonResponse, RespCode } from "../pb/common"
import type { Status } from "../pb/common"
import {
  clearSession,
  $session,
  isSessionCurrent,
  setSessionToken,
} from "./session"

export type RequestOptions = { signal?: AbortSignal }
export type ApiErrorKind =
  "network" | "http" | "decode" | "business" | "unauthorized"
export type LocalApiErrorKey =
  | "wg.incompleteList"
  | "common.errors.requestFailed"
  | "common.errors.unexpectedContentType"
  | "common.errors.invalidJson"
  | "common.errors.invalidProtobuf"
  | "common.errors.emptyResponse"
  | "common.errors.missingStatus"
  | "common.errors.missingToken"
  | "common.errors.missingUser"
  | "common.errors.unsuccessful"
type ApiErrorLocalMessage = {
  key: LocalApiErrorKey
  values?: Record<string, string | number>
}
export class ApiError extends Error {
  kind: ApiErrorKind
  httpStatus?: number
  code?: RespCode
  requestId?: string
  traceId?: string
  localMessage?: ApiErrorLocalMessage
  constructor(
    message: string,
    details: {
      kind: ApiErrorKind
      httpStatus?: number
      code?: RespCode
      requestId?: string
      traceId?: string
      localMessage?: ApiErrorLocalMessage
    },
    cause?: unknown
  ) {
    super(message, { cause })
    this.name = "ApiError"
    this.kind = details.kind
    Object.assign(this, details)
  }
}

type CodeTitleKey =
  | "common.errors.hasDependents"
  | "common.errors.conflict"
  | "common.errors.notFound"
const codeTitleKeys: Partial<Record<RespCode, CodeTitleKey>> = {
  [RespCode.HAS_DEPENDENTS]: "common.errors.hasDependents",
  [RespCode.CONFLICT]: "common.errors.conflict",
  [RespCode.NOT_FOUND]: "common.errors.notFound",
}

function getCodeTitleKey(error: unknown): CodeTitleKey | undefined {
  if (!(error instanceof ApiError) || error.localMessage || !error.code)
    return undefined
  return codeTitleKeys[error.code]
}

export function getRequestErrorMessage(error: unknown, t: TFunction): string {
  const codeTitleKey = getCodeTitleKey(error)
  if (codeTitleKey) return t(codeTitleKey)
  return error instanceof ApiError && error.localMessage
    ? t(error.localMessage.key, {
        ...error.localMessage.values,
        ...(error.localMessage.key === "common.errors.unexpectedContentType"
          ? {
              contentType:
                error.localMessage.values?.contentType ||
                t("common.errors.undeclaredContentType"),
            }
          : {}),
      })
    : error instanceof Error
      ? error.message
      : t("common.errors.requestFailed")
}

// 标题被错误码文案替换时，后端原文放在标题下方；否则标题本身就是原文
export function getRequestErrorDetail(error: unknown): string | undefined {
  return error instanceof ApiError && getCodeTitleKey(error)
    ? error.message
    : undefined
}

export function isNotFoundError(error: unknown): boolean {
  return error instanceof ApiError && error.code === RespCode.NOT_FOUND
}

export async function request<I extends object, O extends { status?: Status }>(
  path: string,
  method: "GET" | "POST" | "PUT",
  inputCodec: IMessageType<I> | undefined,
  outputCodec: IMessageType<O>,
  input: I | undefined,
  options?: RequestOptions
): Promise<O> {
  const headers = new Headers({
    "Content-Type": "application/x-protobuf",
    Accept: "application/x-protobuf",
  })
  const sessionOrigin = $session.get()
  const token = sessionOrigin.token
  if (token) headers.set("Authorization", `Bearer ${token}`)
  let response: Response
  let bytes: Uint8Array
  try {
    response = await fetch(path, {
      method,
      headers,
      credentials: "include",
      signal: options?.signal,
      body:
        method !== "GET" && inputCodec && input
          ? Uint8Array.from(inputCodec.toBinary(input)).buffer
          : undefined,
    })
    bytes = new Uint8Array(await response.arrayBuffer())
    options?.signal?.throwIfAborted()
  } catch (error) {
    if (error instanceof Error && error.name === "AbortError") throw error
    throw new ApiError(
      error instanceof Error ? error.message : "请求失败",
      {
        kind: "network",
        localMessage:
          error instanceof Error
            ? undefined
            : { key: "common.errors.requestFailed" },
      },
      error
    )
  }
  const details = {
    httpStatus: response.status,
    requestId: response.headers.get("x-request-id") || undefined,
    traceId:
      response.headers.get("TraceID") ||
      response.headers.get("x-trace-id") ||
      undefined,
  }
  function fail(
    message: string,
    kind: ApiErrorKind,
    code?: RespCode,
    cause?: unknown,
    localMessage?: ApiErrorLocalMessage
  ): never {
    if (kind === "unauthorized" && isSessionCurrent(sessionOrigin))
      clearSession()
    throw new ApiError(message, { ...details, kind, code, localMessage }, cause)
  }
  const contentType = response.headers.get("content-type") || ""
  if (!contentType.includes("application/x-protobuf")) {
    let message = `HTTP ${response.status}: 预期 protobuf，收到 ${contentType || "未声明类型的响应"}`
    let localMessage: ApiErrorLocalMessage | undefined = {
      key: "common.errors.unexpectedContentType",
      values: { status: response.status, contentType },
    }
    let unauthorized = response.status === 401
    if (contentType.includes("json")) {
      try {
        const json = JSON.parse(new TextDecoder().decode(bytes))
        if (json.msg || json.message) {
          message = json.msg || json.message
          localMessage = undefined
        }
        unauthorized ||=
          json.code === 401 || message === "invalid authorization"
      } catch (error) {
        fail(
          `HTTP ${response.status}: 错误响应 JSON 无法解析`,
          unauthorized ? "unauthorized" : response.ok ? "decode" : "http",
          undefined,
          error,
          {
            key: "common.errors.invalidJson",
            values: { status: response.status },
          }
        )
      }
    }
    fail(
      message,
      unauthorized ? "unauthorized" : response.ok ? "decode" : "http",
      undefined,
      undefined,
      localMessage
    )
  }
  if (!bytes.length)
    fail(
      "响应内容为空",
      response.ok ? "decode" : "http",
      undefined,
      undefined,
      { key: "common.errors.emptyResponse" }
    )
  if (!response.ok) {
    let status: Status | undefined
    try {
      status = CommonResponse.fromBinary(bytes).status
    } catch (error) {
      fail(
        `HTTP ${response.status}: 错误响应 protobuf 无法解码`,
        response.status === 401 ? "unauthorized" : "http",
        undefined,
        error,
        {
          key: "common.errors.invalidProtobuf",
          values: { status: response.status },
        }
      )
    }
    fail(
      status?.message || `HTTP ${response.status}`,
      response.status === 401 || status?.code === RespCode.UNAUTHORIZED
        ? "unauthorized"
        : "http",
      status?.code
    )
  }
  let result: O
  try {
    result = outputCodec.fromBinary(bytes)
  } catch (error) {
    throw new ApiError(
      "响应 protobuf 无法解码",
      {
        ...details,
        kind: "decode",
        localMessage: {
          key: "common.errors.invalidProtobuf",
          values: { status: response.status },
        },
      },
      error
    )
  }
  if (!result.status)
    fail("响应缺少业务状态", "decode", undefined, undefined, {
      key: "common.errors.missingStatus",
    })
  if (result.status.code !== RespCode.SUCCESS) {
    fail(
      result.status.message || "请求未成功",
      result.status.code === RespCode.UNAUTHORIZED
        ? "unauthorized"
        : "business",
      result.status.code,
      undefined,
      result.status.message ? undefined : { key: "common.errors.unsuccessful" }
    )
  }
  const renewedToken = response.headers.get("x-set-authorization")
  if (renewedToken && isSessionCurrent(sessionOrigin))
    setSessionToken(renewedToken)
  return result
}
