import assert from "node:assert/strict"
import { test } from "node:test"
import { listAPITokens, revokeAPIToken } from "./user"
import {
  ListAPITokensRequest,
  ListAPITokensResponse,
  RevokeAPITokenRequest,
  RevokeAPITokenResponse,
} from "../pb/api_auth"
import { RespCode } from "../pb/common"

test("list and revoke submit protobuf requests and read protobuf responses", async (t) => {
  const status = { code: RespCode.SUCCESS }
  const token = {
    id: "token-id",
    name: "prod sidecar",
    createdAtMs: 42n,
    permissions: [{ method: "POST", path: "^/api/v2/agent/create$" }],
  }
  const listed = ListAPITokensResponse.create({ status, tokens: [token] })
  const revoked = RevokeAPITokenResponse.create({ status })
  const requests: string[] = []
  t.mock.method(
    globalThis,
    "fetch",
    async (path: string, options: RequestInit) => {
      requests.push(path)
      assert.equal(options.method, "POST")
      assert.equal(
        new Headers(options.headers).get("content-type"),
        "application/x-protobuf"
      )
      const body = new Uint8Array(options.body as ArrayBuffer)
      const bytes = path.endsWith("/list")
        ? (assert.deepEqual(ListAPITokensRequest.fromBinary(body), {}),
          ListAPITokensResponse.toBinary(listed))
        : (assert.deepEqual(RevokeAPITokenRequest.fromBinary(body), {
            id: token.id,
          }),
          RevokeAPITokenResponse.toBinary(revoked))
      return new Response(Uint8Array.from(bytes).buffer, {
        headers: { "content-type": "application/x-protobuf" },
      })
    }
  )
  assert.deepEqual(await listAPITokens(), listed)
  assert.deepEqual(await revokeAPIToken({ id: token.id }), revoked)
  assert.deepEqual(requests, [
    "/api/v2/user/api-token/list",
    "/api/v2/user/api-token/revoke",
  ])
})
