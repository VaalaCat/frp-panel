import assert from "node:assert/strict"
import { afterEach, test } from "node:test"
import { login, logout, restoreSession } from "./auth"
import {
  clearSession,
  $session,
  setSessionToken,
  setSessionUser,
} from "./session"
import { LoginResponse } from "../pb/api_auth"
import { GetUserInfoResponse } from "../pb/api_user"
import { CommonResponse, RespCode, User } from "../pb/common"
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
function response(bytes: Uint8Array) {
  return new Response(Uint8Array.from(bytes).buffer, {
    headers: { "content-type": "application/x-protobuf" },
  })
}

test("failed login publishes no identity", async () => {
  globalThis.fetch = async () =>
    response(
      LoginResponse.toBinary(
        LoginResponse.create({
          status: {
            code: RespCode.INVALID,
            message: "invalid username or password",
          },
        })
      )
    )
  await assert.rejects(login({ username: "alice", password: "wrong" }), {
    kind: "business",
  })
  assert.deepEqual($session.get(), {})
})

test("login obtains safe user identity and logout clears it", async () => {
  const status = { code: RespCode.SUCCESS, message: "ok" }
  const user = User.create({ userID: 42n, userName: "alice" })
  globalThis.fetch = async (path, options) => {
    if (String(path).endsWith("/login"))
      return response(
        LoginResponse.toBinary(
          LoginResponse.create({ status, token: "signed-token" })
        )
      )
    assert.equal(
      new Headers(options?.headers).get("authorization"),
      "Bearer signed-token"
    )
    if (String(path).endsWith("/user/get"))
      return response(
        GetUserInfoResponse.toBinary(
          GetUserInfoResponse.create({ status, userInfo: user })
        )
      )
    return response(CommonResponse.toBinary(CommonResponse.create({ status })))
  }
  await login({ username: "alice", password: "correct" })
  assert.equal($session.get().user?.userName, "alice")
  await logout()
  assert.deepEqual($session.get(), {})
})

test("identity fetch failure clears partial login state", async () => {
  globalThis.fetch = async (path) => {
    if (String(path).endsWith("/login"))
      return response(
        LoginResponse.toBinary(
          LoginResponse.create({
            status: { code: RespCode.SUCCESS },
            token: "token",
          })
        )
      )
    throw new Error("connection closed")
  }
  await assert.rejects(login({ username: "alice", password: "correct" }), {
    kind: "network",
  })
  assert.deepEqual($session.get(), {})
})

test("a delayed logout cannot clear the next signed-in user", async () => {
  setSessionToken("alice-token")
  setSessionUser({ userID: 1n, userName: "alice" })
  const pending = deferred<Response>()
  globalThis.fetch = () => pending.promise
  const signingOut = logout()
  clearSession()
  setSessionToken("bob-token")
  setSessionUser({ userID: 2n, userName: "bob" })
  pending.resolve(
    response(
      CommonResponse.toBinary(
        CommonResponse.create({ status: { code: RespCode.SUCCESS } })
      )
    )
  )
  await signingOut
  assert.equal($session.get().user?.userName, "bob")
  assert.equal($session.get().token, "bob-token")
})

test("cancelled restore cannot publish a late user", async () => {
  const pending = deferred<Response>()
  globalThis.fetch = () => pending.promise
  const controller = new AbortController()
  const restore = restoreSession({ signal: controller.signal })
  controller.abort()
  pending.resolve(
    response(
      GetUserInfoResponse.toBinary(
        GetUserInfoResponse.create({
          status: { code: RespCode.SUCCESS },
          userInfo: User.create({ userName: "old-user" }),
        })
      )
    )
  )
  await assert.rejects(restore, { name: "AbortError" })
  assert.deepEqual($session.get(), {})
})

test("cancelled login identity cannot replace or clear a newer session", async () => {
  const pending = deferred<Response>()
  const identityStarted = deferred<void>()
  globalThis.fetch = async (path) => {
    if (String(path).endsWith("/login"))
      return response(
        LoginResponse.toBinary(
          LoginResponse.create({
            status: { code: RespCode.SUCCESS },
            token: "same-token",
          })
        )
      )
    identityStarted.resolve()
    return pending.promise
  }
  const controller = new AbortController()
  const signingIn = login(
    { username: "old-user", password: "correct" },
    { signal: controller.signal }
  )
  await identityStarted.promise
  controller.abort()
  // 同一账户的 JWT 可能相同，新身份仍属于另一轮登录。
  setSessionToken("same-token")
  setSessionUser(User.create({ userName: "new-user" }))
  pending.resolve(
    response(
      GetUserInfoResponse.toBinary(
        GetUserInfoResponse.create({
          status: { code: RespCode.SUCCESS },
          userInfo: User.create({ userName: "old-user" }),
        })
      )
    )
  )
  await assert.rejects(signingIn, { name: "AbortError" })
  assert.equal($session.get().user?.userName, "new-user")
  assert.equal($session.get().token, "same-token")
})
