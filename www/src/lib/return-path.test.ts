import assert from "node:assert/strict"
import { test } from "node:test"
import {
  getPathAfterConnectorReclaimed,
  getPathAfterReclaim,
  getReturnPath,
  getReturnTarget,
} from "./return-path"

test("login returns to a local page with its query and fragment", () => {
  assert.equal(
    getReturnPath("/settings/appearance?tab=font#preview"),
    "/settings/appearance?tab=font#preview"
  )
})

test("login rejects external redirects and authentication loops", () => {
  for (const path of [
    null,
    "https://example.com",
    "//example.com",
    "/\\example.com",
    "/login?returnTo=/",
    "/register",
    "/other/../login",
    "/%6cogin",
    "/login/",
    "/register#next",
    "/\n/example.com",
  ]) {
    assert.equal(getReturnPath(path), "/", String(path))
  }
})

test("return targets follow the source page", () => {
  assert.deepEqual(
    getReturnTarget("/agents/detail?id=a&tab=settings", "/frp/servers"),
    {
      to: "/agents/detail?id=a&tab=settings",
      crumbKey: "agent.title",
      backKey: "navigation.back.agent",
    }
  )
  assert.deepEqual(getReturnTarget("/frp/servers?page=2", "/agents"), {
    to: "/frp/servers?page=2",
    crumbKey: "ingress.title",
    backKey: "navigation.back.gateways",
  })
  assert.equal(
    getReturnTarget("/wireguard/interfaces/detail?id=x", "/wireguard").backKey,
    "navigation.back.interface"
  )
  assert.equal(
    getReturnTarget("/wireguard/interfaces/detail?id=x", "/wireguard").crumbKey,
    "entities.interface.name"
  )
  assert.deepEqual(getReturnTarget("/", "/frp/servers"), {
    to: "/",
    crumbKey: "navigation.overview",
    backKey: "navigation.back.overview",
  })
})

test("list and detail sources of every entity map to their own labels", () => {
  const cases: [string, string, string][] = [
    ["/agents?dialog=create", "agent.title", "navigation.back.agents"],
    ["/frp/servers/detail?id=a", "ingress.title", "navigation.back.gateway"],
    ["/frp/clients", "connector.title", "navigation.back.connectors"],
    [
      "/frp/clients/detail?id=a",
      "connector.title",
      "navigation.back.connector",
    ],
    ["/services?sort=name", "service.title", "navigation.back.services"],
    ["/services/detail?id=a", "service.title", "navigation.back.service"],
    ["/workers", "worker.title", "navigation.back.workers"],
    ["/workers/detail?id=a", "worker.title", "navigation.back.worker"],
    ["/wireguard?tab=interfaces", "wg.title", "navigation.back.wireguard"],
    [
      "/wireguard/networks/detail?id=a",
      "wg.network",
      "navigation.back.network",
    ],
  ]
  for (const [path, crumbKey, backKey] of cases) {
    assert.deepEqual(
      getReturnTarget(path, "/"),
      { to: path, crumbKey, backKey },
      path
    )
  }
})

test("create pages named as the source go back to the half-filled form", () => {
  assert.deepEqual(
    getReturnTarget("/services/create?serverId=x", "/frp/servers"),
    {
      to: "/services/create?serverId=x",
      crumbKey: "service.new",
      backKey: "navigation.back.previous",
    }
  )
  assert.deepEqual(getReturnTarget("/workers/publish?id=w", "/workers"), {
    to: "/workers/publish?id=w",
    crumbKey: "worker.publishTitle",
    backKey: "navigation.back.previous",
  })
  const cases: [string, string][] = [
    ["/frp/clients/create", "connector.new"],
    ["/frp/servers/create", "ingress.new"],
    ["/workers/create", "worker.createTitle"],
    ["/wireguard/networks/create", "wg.createNetwork"],
    ["/wireguard/interfaces/create?networkId=n", "wg.createInterface"],
  ]
  for (const [path, crumbKey] of cases) {
    assert.deepEqual(
      getReturnTarget(path, "/"),
      { to: path, crumbKey, backKey: "navigation.back.previous" },
      path
    )
  }
})

test("unsafe or unknown return paths use the fallback or the previous page", () => {
  for (const path of [
    "//evil",
    "https://example.com",
    "/login",
    "/\n/x",
    null,
  ]) {
    assert.deepEqual(
      getReturnTarget(path, "/frp/servers"),
      {
        to: "/frp/servers",
        crumbKey: "ingress.title",
        backKey: "navigation.back.gateways",
      },
      String(path)
    )
  }
  assert.deepEqual(getReturnTarget("/agentsx", "/frp/servers"), {
    to: "/agentsx",
    crumbKey: "navigation.previous",
    backKey: "navigation.back.previous",
  })
  assert.equal(
    getReturnTarget("/debug?agentId=a", "/agents").backKey,
    "navigation.back.previous"
  )
})

test("a fallback path keeps its query and is looked up like a return path", () => {
  assert.deepEqual(getReturnTarget(null, "/wireguard/networks/detail?id=n1"), {
    to: "/wireguard/networks/detail?id=n1",
    crumbKey: "wg.network",
    backKey: "navigation.back.network",
  })
})

test("deleting a service leaves the connector page only when that connector was reclaimed", () => {
  const source = "/frp/clients/detail?id=c1&tab=children"
  assert.equal(getPathAfterReclaim(source, "c1", "/services"), "/services")
  // 没有回收连接器，或回收的是别的连接器：回到来源页
  assert.equal(getPathAfterReclaim(source, undefined, "/services"), source)
  assert.equal(getPathAfterReclaim(source, "c2", "/services"), source)
  // 来源不是连接器详情
  assert.equal(
    getPathAfterReclaim("/frp/servers/detail?id=c1", "c1", "/services"),
    "/frp/servers/detail?id=c1"
  )
  assert.equal(
    getPathAfterReclaim("/services?page=2", "c1", "/services"),
    "/services?page=2"
  )
})

test("leaving a reclaimed connector never returns to the service that was just deleted", () => {
  // 服务详情 -> 图里的连接器 -> 删除这个服务：来源已经不存在
  assert.equal(
    getPathAfterConnectorReclaimed(
      "/services/detail?id=s1&returnTo=%2Fservices",
      "/services"
    ),
    "/services"
  )
  for (const source of [
    "/services?page=2",
    "/agents/detail?id=a1&tab=overview",
    "/frp/servers/detail?id=g1",
    "/frp/clients",
  ])
    assert.equal(getPathAfterConnectorReclaimed(source, "/services"), source)
})
