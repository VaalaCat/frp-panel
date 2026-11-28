import assert from "node:assert/strict"
import { test } from "node:test"
import { QueryClient } from "@tanstack/react-query"
import { refreshResourceQueries } from "./resource-refresh"

test("detail refresh invalidates every resource family including services", async () => {
  const client = new QueryClient()
  const resources = [
    ["agents", "a"],
    ["frp", "client", "c", "detail"],
    ["frpServers", "s"],
    ["services", "list", {}],
    ["workers", "w", "detail"],
    ["wireguard", "x"],
  ]
  const others = [
    ["platform", "overview"],
    ["session", "restore"],
  ]
  for (const key of [...resources, ...others]) client.setQueryData(key, { key })
  await refreshResourceQueries(client)
  for (const key of resources)
    assert.equal(client.getQueryState(key)!.isInvalidated, true, String(key))
  for (const key of others)
    assert.equal(client.getQueryState(key)!.isInvalidated, false, String(key))
})
