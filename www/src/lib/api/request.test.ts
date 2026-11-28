import assert from "node:assert/strict"
import { afterEach, test } from "node:test"
import type { TFunction } from "i18next"
import {
  ApiError,
  getRequestErrorDetail,
  getRequestErrorMessage,
  isNotFoundError,
  request,
} from "./request"
import { CommonRequest, CommonResponse, RespCode } from "../pb/common"
import { FRPClientInfo } from "../pb/types_frp"
import { LoginRequest, LoginResponse } from "../pb/api_auth"
import { clearSession, $session, setSessionToken } from "./session"
function deferred<T>() {
  let resolve!: (value: T) => void
  const promise = new Promise<T>((done) => {
    resolve = done
  })
  return { promise, resolve }
}
const originalFetch = globalThis.fetch
afterEach(() => {
  globalThis.fetch = originalFetch
  clearSession()
})
const success = { code: RespCode.SUCCESS, message: "ok" }
const t = ((key: string) => key) as unknown as TFunction
const call = () =>
  request("/api/v2/test", "GET", undefined, CommonResponse, undefined)

test("cancelled responses cannot renew or clear a newer token", async () => {
  for (const unauthorized of [false, true]) {
    const pending = deferred<Response>()
    globalThis.fetch = () => pending.promise
    const controller = new AbortController()
    const sending = request(
      "/api/v2/test",
      "GET",
      undefined,
      CommonResponse,
      undefined,
      { signal: controller.signal }
    )
    controller.abort()
    setSessionToken("new-token")
    pending.resolve(
      new Response(
        Uint8Array.from(
          CommonResponse.toBinary(
            CommonResponse.create({
              status: {
                code: unauthorized ? RespCode.UNAUTHORIZED : RespCode.SUCCESS,
              },
            })
          )
        ).buffer,
        {
          headers: {
            "content-type": "application/x-protobuf",
            "x-set-authorization": "old-token",
          },
        }
      )
    )
    await assert.rejects(sending, { name: "AbortError" })
    assert.equal($session.get().token, "new-token")
  }
})

test("protobuf requests encode the body and consume renewed authorization", async () => {
  setSessionToken("previous")
  globalThis.fetch = async (_path, options) => {
    assert.equal(options?.credentials, "include")
    const headers = new Headers(options?.headers)
    assert.equal(headers.get("Content-Type"), "application/x-protobuf")
    assert.equal(headers.get("Authorization"), "Bearer previous")
    assert.equal(
      LoginRequest.fromBinary(new Uint8Array(options?.body as ArrayBuffer))
        .username,
      "alice"
    )
    return new Response(
      Uint8Array.from(
        LoginResponse.toBinary(
          LoginResponse.create({ status: success, token: "renewed" })
        )
      ).buffer,
      {
        headers: {
          "content-type": "application/x-protobuf",
          "x-set-authorization": "renewed",
        },
      }
    )
  }
  const result = await request(
    "/api/v2/auth/login",
    "POST",
    LoginRequest,
    LoginResponse,
    { username: "alice", password: "password" }
  )
  assert.equal(result.token, "renewed")
  assert.equal($session.get().token, "renewed")
})

test("late uncancelled write responses cannot renew or clear a replacement session", async () => {
  for (const unauthorized of [false, true]) {
    setSessionToken("alice-token")
    const pending = deferred<Response>()
    globalThis.fetch = () => pending.promise
    const writing = request(
      "/api/v2/test",
      "POST",
      CommonRequest,
      CommonResponse,
      {}
    )
    clearSession()
    setSessionToken("bob-token")
    pending.resolve(
      new Response(
        Uint8Array.from(
          CommonResponse.toBinary(
            CommonResponse.create({
              status: {
                code: unauthorized ? RespCode.UNAUTHORIZED : RespCode.SUCCESS,
              },
            })
          )
        ).buffer,
        {
          headers: {
            "content-type": "application/x-protobuf",
            "x-set-authorization": "alice-renewed",
          },
        }
      )
    )
    if (unauthorized) await assert.rejects(writing, { kind: "unauthorized" })
    else await writing
    assert.equal($session.get().token, "bob-token")
  }
})

test("GET declares protobuf without sending a body", async () => {
  globalThis.fetch = async (_path, options) => {
    assert.equal(options?.method, "GET")
    assert.equal(options?.body, undefined)
    assert.equal(
      new Headers(options?.headers).get("content-type"),
      "application/x-protobuf"
    )
    return new Response(
      Uint8Array.from(
        CommonResponse.toBinary(CommonResponse.create({ status: success }))
      ).buffer,
      { headers: { "content-type": "application/x-protobuf" } }
    )
  }
  assert.equal((await call()).status?.code, RespCode.SUCCESS)
})

test("HTTP 200 JSON authorization failure preserves message and trace", async () => {
  setSessionToken("expired")
  globalThis.fetch = async () =>
    new Response(JSON.stringify({ code: 401, msg: "invalid authorization" }), {
      headers: {
        "content-type": "application/json",
        TraceID: "trace-42",
        "x-request-id": "request-42",
      },
    })
  await assert.rejects(call(), {
    kind: "unauthorized",
    message: "invalid authorization",
    traceId: "trace-42",
    requestId: "request-42",
  })
  assert.deepEqual($session.get(), {})
})

test("HTTP errors preserve the protobuf business message", async () => {
  globalThis.fetch = async () =>
    new Response(
      Uint8Array.from(
        CommonResponse.toBinary(
          CommonResponse.create({
            status: {
              code: RespCode.INVALID,
              message: "expected_version conflict",
            },
          })
        )
      ).buffer,
      { status: 500, headers: { "content-type": "application/x-protobuf" } }
    )
  await assert.rejects(call(), {
    kind: "http",
    httpStatus: 500,
    message: "expected_version conflict",
  })
})

test("dependency errors use the translated title and keep the backend text", () => {
  const error = new ApiError("frp server still has client bindings", {
    kind: "http",
    code: RespCode.HAS_DEPENDENTS,
  })
  assert.equal(getRequestErrorMessage(error, t), "common.errors.hasDependents")
  assert.equal(
    getRequestErrorDetail(error),
    "frp server still has client bindings"
  )
})

test("conflict and not-found codes have their own titles", () => {
  const conflict = new ApiError("version changed", {
    kind: "http",
    code: RespCode.CONFLICT,
  })
  assert.equal(getRequestErrorMessage(conflict, t), "common.errors.conflict")
  assert.equal(getRequestErrorDetail(conflict), "version changed")
  assert.equal(isNotFoundError(conflict), false)
  const missing = new ApiError("record not found", {
    kind: "http",
    code: RespCode.NOT_FOUND,
  })
  assert.equal(getRequestErrorMessage(missing, t), "common.errors.notFound")
  assert.equal(getRequestErrorDetail(missing), "record not found")
  assert.equal(isNotFoundError(missing), true)
})

test("other codes keep the backend text without a detail", () => {
  const invalid = new ApiError("x", { kind: "http", code: RespCode.INVALID })
  assert.equal(getRequestErrorMessage(invalid, t), "x")
  assert.equal(getRequestErrorDetail(invalid), undefined)
  assert.equal(isNotFoundError(invalid), false)
  const plain = new Error("plain")
  assert.equal(getRequestErrorMessage(plain, t), "plain")
  assert.equal(getRequestErrorDetail(plain), undefined)
  assert.equal(isNotFoundError(plain), false)
})

test("local messages win over codes", () => {
  const error = new ApiError("backend", {
    kind: "http",
    code: RespCode.CONFLICT,
    localMessage: { key: "common.errors.requestFailed" },
  })
  assert.equal(getRequestErrorMessage(error, t), "common.errors.requestFailed")
  assert.equal(getRequestErrorDetail(error), undefined)
})

test("error responses carry the code and trace id", async () => {
  globalThis.fetch = async () =>
    new Response(
      Uint8Array.from(
        CommonResponse.toBinary(
          CommonResponse.create({
            status: { code: RespCode.HAS_DEPENDENTS, message: "m" },
          })
        )
      ).buffer,
      {
        status: 500,
        headers: { "content-type": "application/x-protobuf", TraceID: "t-1" },
      }
    )
  await assert.rejects(call(), (error: unknown) => {
    assert.ok(error instanceof ApiError)
    assert.equal(error.code, 7)
    assert.equal(error.traceId, "t-1")
    return true
  })
})

test("HTTP 200 HTML explains the unexpected response format and preserves trace", async () => {
  globalThis.fetch = async () =>
    new Response("<html>Gateway login</html>", {
      status: 200,
      statusText: "OK",
      headers: { "content-type": "text/html", TraceID: "gateway-42" },
    })
  await assert.rejects(call(), {
    kind: "decode",
    httpStatus: 200,
    message: "HTTP 200: 预期 protobuf，收到 text/html",
    traceId: "gateway-42",
    localMessage: {
      key: "common.errors.unexpectedContentType",
      values: { status: 200, contentType: "text/html" },
    },
  })
})

test("malformed error responses expose their format, cause and request context", async () => {
  for (const [format, status, kind] of [
    ["JSON", 200, "decode"],
    ["JSON", 401, "unauthorized"],
    ["protobuf", 500, "http"],
    ["protobuf", 401, "unauthorized"],
  ] as const) {
    setSessionToken("existing-session")
    globalThis.fetch = async () =>
      new Response(
        format === "JSON" ? "{broken" : new Uint8Array([255]).buffer,
        {
          status,
          headers: {
            "content-type":
              format === "JSON" ? "application/json" : "application/x-protobuf",
            TraceID: "trace-decode",
            "x-request-id": "request-decode",
          },
        }
      )
    await assert.rejects(call(), (error: unknown) => {
      assert.ok(error instanceof ApiError)
      assert.equal(error.kind, kind)
      assert.equal(error.httpStatus, status)
      assert.equal(
        error.message,
        `HTTP ${status}: 错误响应 ${format} 无法${format === "JSON" ? "解析" : "解码"}`
      )
      assert.equal(error.traceId, "trace-decode")
      assert.equal(error.requestId, "request-decode")
      assert.ok(error.cause instanceof Error)
      assert.ok(error.cause.message)
      return true
    })
    assert.deepEqual(
      $session.get(),
      kind === "unauthorized" ? {} : { token: "existing-session" }
    )
  }
})

test("gateway HTML, damaged protobuf, empty body and missing Status are rejected", async () => {
  for (const [body, contentType, status, kind] of [
    ["<html>Bad gateway</html>", "text/html", 502, "http"],
    [new Uint8Array([255]), "application/x-protobuf", 200, "decode"],
    [new Uint8Array(), "application/x-protobuf", 200, "decode"],
    [
      CommonResponse.toBinary(CommonResponse.create({ data: "no status" })),
      "application/x-protobuf",
      200,
      "decode",
    ],
    [
      CommonResponse.toBinary(
        CommonResponse.create({
          status: { code: RespCode.UNSPECIFIED, message: "" },
        })
      ),
      "application/x-protobuf",
      200,
      "business",
    ],
  ] as const) {
    globalThis.fetch = async () =>
      new Response(
        typeof body === "string" ? body : Uint8Array.from(body).buffer,
        { status, headers: { "content-type": contentType } }
      )
    await assert.rejects(call(), { kind })
  }
})

test("cancellation is propagated without retrying", async () => {
  let attempts = 0
  globalThis.fetch = async (_path, options) => {
    attempts++
    options?.signal?.throwIfAborted()
    throw new Error("unexpected")
  }
  const controller = new AbortController()
  controller.abort()
  await assert.rejects(
    request(
      "/api/v2/test",
      "POST",
      CommonRequest,
      CommonResponse,
      {},
      { signal: controller.signal }
    ),
    { name: "AbortError" }
  )
  assert.equal(attempts, 1)
})

test("generated codecs retain bigint, bytes and optional field presence", () => {
  const client = FRPClientInfo.create({
    version: 9007199254740993n,
    rawConfig: new TextEncoder().encode('serverAddr = "中文"'),
  })
  const decoded = FRPClientInfo.fromBinary(FRPClientInfo.toBinary(client))
  assert.equal(decoded.version, client.version)
  assert.deepEqual(decoded.rawConfig, client.rawConfig)
  assert.equal(
    LoginRequest.fromBinary(LoginRequest.toBinary({})).username,
    undefined
  )
  assert.equal(
    LoginRequest.fromBinary(LoginRequest.toBinary({ username: "" })).username,
    ""
  )
})
