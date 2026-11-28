import test from "node:test"
import assert from "node:assert/strict"
import { readServiceListQuery, writeServiceListQuery } from "./service-query"
import { getListPageCount } from "./list-query"
import { getReturnPath } from "./return-path"
test("service filters survive URL navigation and new filters reset the page", () => {
  const params = new URLSearchParams(
    "protocol=udp&agentId=a&serverId=e&page=3&returnTo=%2Fagents"
  )
  const query = readServiceListQuery(params)
  assert.equal(query.protocol, "udp")
  assert.equal(query.page, 3)
  const written = writeServiceListQuery(params, { ...query, protocol: "http" })
  assert.equal(readServiceListQuery(written).page, 1)
  assert.equal(written.get("returnTo"), "/agents")
  assert.equal(
    readServiceListQuery(new URLSearchParams("protocol=stcp&page=-3")).protocol,
    "stcp"
  )
  assert.equal(
    readServiceListQuery(new URLSearchParams("protocol=ftp")).protocol,
    ""
  )
  assert.equal(
    readServiceListQuery(new URLSearchParams("protocol=stcp&page=-3")).page,
    1
  )
  assert.equal(getListPageCount(9007199254740993n, 20), 450359962737050n)
  assert.equal(getReturnPath("https://untrusted.example"), "/")
})

test("multiple node and ingress selections survive reload and reset pagination", () => {
  const params = new URLSearchParams(
    "agentId=a&agentId=b&serverId=one&serverId=two&page=4"
  )
  const query = readServiceListQuery(params)
  assert.deepEqual(query.agentIds, ["a", "b"])
  assert.deepEqual(query.serverIds, ["one", "two"])
  const next = writeServiceListQuery(params, { ...query, serverIds: ["two"] })
  assert.equal(readServiceListQuery(next).page, 1)
  assert.deepEqual(next.getAll("agentId"), ["a", "b"])
  assert.deepEqual(next.getAll("serverId"), ["two"])
})

test("HTTPS客户端精确筛选和详情前缀相互隔离",()=>{
 const params=new URLSearchParams("id=entry&tab=overview&client.keyword=client&server.keyword=entry&services.clientId=client-a&services.protocol=https&services.page=3")
 const query=readServiceListQuery(params,"services.")
 assert.equal(query.clientId,"client-a")
 assert.equal(query.protocol,"https")
 const next=writeServiceListQuery(params,{...query,clientId:"client-b"},"services.")
 assert.equal(readServiceListQuery(next,"services.").page,1)
 assert.equal(next.get("client.keyword"),"client")
 assert.equal(next.get("id"),"entry")
})

test("service list keeps sort when the connector filter is removed", () => {
  const params = new URLSearchParams(
    "clientId=c&sort=gateway&order=desc&page=3"
  )
  const query = readServiceListQuery(params)
  assert.deepEqual(query.sort, { field: "gateway", desc: true })
  const next = writeServiceListQuery(params, { ...query, clientId: "" })
  assert.equal(next.has("clientId"), false)
  assert.equal(next.has("page"), false)
  assert.equal(next.get("sort"), "gateway")
  assert.equal(next.get("order"), "desc")
})
