import test from "node:test"
import assert from "node:assert/strict"
import type { TFunction } from "i18next"
import {
  findWorkerPlacement,
  mergeRuntimeGraphGateways,
  runtimeGraphGatewayIdsToLoad,
  runtimeGraphPrimaryServices,
  runtimeGraphScopeCoverage,
  runtimeGraphScopeShown,
  runtimeGraphServiceScopes,
  runtimeGraphWorkerPlacements,
} from "./frp-resource-graph"
import { Worker } from "./pb/common"
import { AgentInfo } from "./pb/types_agent"
import {
  FRPClientInfo,
  FRPClientProxyInfo,
  FRPConfigMode,
  FRPServerInfo,
} from "./pb/types_frp"

const w1 = Worker.create({ workerId: "w1", agentIds: ["a", "b"] })
const w2 = Worker.create({ workerId: "w2", agentIds: ["a"] })

test("a worker is drawn once inside each of its deployment nodes", () => {
  const detail = runtimeGraphWorkerPlacements({ kind: "worker", id: "w1" }, [
    w1,
  ])
  assert.deepEqual(
    detail.map((placement) => placement.id),
    ["worker:w1@a", "worker:w1@b"]
  )
  assert.deepEqual(
    detail.map((placement) => placement.known),
    [undefined, undefined]
  )

  const node = runtimeGraphWorkerPlacements(
    { kind: "agent", id: "a" },
    [w1, w2],
    AgentInfo.create({ agentId: "a" })
  )
  assert.deepEqual(
    node.map((placement) => placement.id),
    ["worker:w1@a", "worker:w2@a"]
  )
  assert.deepEqual(
    node.map((placement) => placement.known?.agentId),
    ["a", "a"]
  )

  assert.deepEqual(
    runtimeGraphWorkerPlacements({ kind: "agent", id: "a" }, [w1, w2]),
    []
  )
  assert.deepEqual(
    runtimeGraphWorkerPlacements({ kind: "service", id: "s1" }, [w1]),
    []
  )
})

test("a worker without deployment nodes is still drawn, outside any node", () => {
  const undeployed = Worker.create({ workerId: "w3", agentIds: [] })
  const placements = runtimeGraphWorkerPlacements(
    { kind: "worker", id: "w3" },
    [undeployed]
  )
  assert.deepEqual(
    placements.map((placement) => [placement.id, placement.agentId]),
    [["worker:w3", undefined]]
  )
  // 没有节点就没有服务能连到它的位置。
  assert.equal(findWorkerPlacement(placements, "w3", "a"), undefined)
  assert.deepEqual(
    runtimeGraphWorkerPlacements({ kind: "worker", id: "missing" }, [
      undeployed,
    ]),
    []
  )
})

test("a worker service forwards to the worker on its connector's node", () => {
  const placements = runtimeGraphWorkerPlacements(
    { kind: "worker", id: "w1" },
    [w1]
  )
  assert.equal(findWorkerPlacement(placements, "w1", "b")?.id, "worker:w1@b")
  assert.equal(findWorkerPlacement(placements, "w1", "c"), undefined)
  assert.equal(findWorkerPlacement(placements, undefined, "a"), undefined)
})

const t = ((key: string, options?: { type?: string }) =>
  key === "runtimeGraph.entityLabel"
    ? `${options?.type}：`
    : key) as unknown as TFunction

test("service scopes link to all services of the connector or gateway", () => {
  const c1 = FRPClientInfo.create({
    frpClientId: "c1",
    name: "edge@1",
    configMode: FRPConfigMode.FRP_CONFIG_MODE_STRUCTURED,
  })
  const c2Raw = FRPClientInfo.create({
    frpClientId: "c2",
    name: "raw",
    configMode: FRPConfigMode.FRP_CONFIG_MODE_RAW,
  })

  const scopes = runtimeGraphServiceScopes([c1, c2Raw], ["g1"], false)
  assert.deepEqual(
    scopes.map((scope) => `${scope.kind} ${scope.id}`),
    ["connector c1", "gateway g1"]
  )
  assert.equal(scopes[0].request.frpClientId, "c1")
  assert.equal(scopes[0].request.pageSize, 10)
  assert.deepEqual(scopes[1].request.frpServerIds, ["g1"])
  assert.equal(scopes[1].request.pageSize, 10)

  assert.deepEqual(
    runtimeGraphServiceScopes([c1, c2Raw], ["g1"], true).map(
      (scope) => `${scope.kind} ${scope.id}`
    ),
    ["gateway g1"]
  )

  const returnTo = "/agents/detail?id=a"
  assert.deepEqual(runtimeGraphScopeCoverage(scopes[0], [], returnTo, t), {
    label: "connector.singular：edge@1",
    to: "/frp/clients/detail?id=c1&tab=proxies&returnTo=%2Fagents%2Fdetail%3Fid%3Da",
  })
  // 已在这个连接器的详情页：只换 tab，保留原来的 returnTo
  assert.equal(
    runtimeGraphScopeCoverage(
      scopes[0],
      [],
      "/frp/clients/detail?id=c1&tab=overview&returnTo=%2Fagents",
      t
    ).to,
    "/frp/clients/detail?id=c1&tab=proxies&returnTo=%2Fagents"
  )
  assert.deepEqual(
    runtimeGraphScopeCoverage(
      scopes[1],
      [FRPServerInfo.create({ frpServerId: "g1", name: "gw-a" })],
      returnTo,
      t
    ),
    {
      label: "service.ingress：gw-a",
      to: "/services?serverId=g1&returnTo=%2Fagents%2Fdetail%3Fid%3Da",
    }
  )
})

test("a gateway that has not loaded is named by the first eight characters of its ID", () => {
  const [scope] = runtimeGraphServiceScopes([], ["0123456789abcdef"], false)
  assert.equal(
    runtimeGraphScopeCoverage(scope, [], "/", t).label,
    "service.ingress：01234567"
  )
})

const proxy = (id: string, clientId: string) =>
  FRPClientProxyInfo.create({ frpClientProxyId: id, frpClientId: clientId })
const connectorScope = (id: string) =>
  runtimeGraphServiceScopes(
    [
      FRPClientInfo.create({
        frpClientId: id,
        name: id,
        configMode: FRPConfigMode.FRP_CONFIG_MODE_STRUCTURED,
      }),
    ],
    [],
    false
  )[0]
const gatewayScope = (id: string) =>
  runtimeGraphServiceScopes([], [id], false)[0]

test("the coverage count is the services of that scope actually drawn", () => {
  const listed = ["s1", "s2", "s3", "s4", "s5", "s6", "s7", "s8"].map((id) =>
    proxy(id, "c1")
  )
  // 图只画前 6 个，再加一个因为访问者指向而补画的私有服务。
  const pinned = proxy("private", "c1")
  const drawn = [...listed.slice(0, 6), pinned]
  const clients = [
    FRPClientInfo.create({ frpClientId: "c1", frpServerId: "g1" }),
  ]
  assert.equal(
    runtimeGraphScopeShown(connectorScope("c1"), listed, drawn, clients),
    7
  )
  assert.equal(
    runtimeGraphScopeShown(gatewayScope("g1"), listed, drawn, clients),
    7
  )
  // 补画的服务属于别的连接器：只算进它所在的范围。
  const other = proxy("other", "c2")
  const otherClients = [
    ...clients,
    FRPClientInfo.create({ frpClientId: "c2", frpServerId: "g2" }),
  ]
  const mixed = [...drawn, other]
  assert.equal(
    runtimeGraphScopeShown(connectorScope("c1"), listed, mixed, otherClients),
    7
  )
  assert.equal(
    runtimeGraphScopeShown(gatewayScope("g1"), listed, mixed, otherClients),
    7
  )
  assert.equal(
    runtimeGraphScopeShown(gatewayScope("g2"), [], mixed, otherClients),
    1
  )
  // 连接器还没返回时，网关范围自己列出的服务仍算在内。
  assert.equal(runtimeGraphScopeShown(gatewayScope("g1"), listed, drawn, []), 6)
  // 没画出来的列表项不算。
  assert.equal(
    runtimeGraphScopeShown(gatewayScope("g1"), listed, [], clients),
    0
  )
})

test("a connector detail draws only its own services; the gateway lists only feed the coverage hints", () => {
  const own = [proxy("a", "c1"), proxy("b", "c1")]
  const gatewayList = [proxy("a", "c1"), proxy("x", "c2")]
  const listed = [
    { scope: connectorScope("c1"), proxies: own },
    { scope: gatewayScope("g1"), proxies: gatewayList },
  ]
  const ids = (services: readonly FRPClientProxyInfo[]) =>
    services.map((service) => service.frpClientProxyId)
  assert.deepEqual(
    ids(
      runtimeGraphPrimaryServices(
        { kind: "connector", id: "c1" },
        undefined,
        listed
      )
    ),
    ["a", "b"]
  )
  // 节点详情画每个范围的前 6 个。
  assert.deepEqual(
    ids(
      runtimeGraphPrimaryServices(
        { kind: "agent", id: "n1" },
        undefined,
        listed
      )
    ),
    ["a", "b", "x"]
  )
  // 详情页给出了服务（服务、Worker）就只用给出的。
  assert.deepEqual(
    ids(
      runtimeGraphPrimaryServices(
        { kind: "worker", id: "w1" },
        [proxy("w", "c1")],
        listed
      )
    ),
    ["w"]
  )
  assert.deepEqual(
    ids(
      runtimeGraphPrimaryServices({ kind: "gateway", id: "g1" }, undefined, [
        listed[1],
      ])
    ),
    ["a", "x"]
  )
})

test("the graph reads gateways the way the service list does, without fetching a structured gateway twice", () => {
  const structured = FRPServerInfo.create({
    frpServerId: "g1",
    configMode: FRPConfigMode.FRP_CONFIG_MODE_STRUCTURED,
  })
  const raw = FRPServerInfo.create({
    frpServerId: "g2",
    configMode: FRPConfigMode.FRP_CONFIG_MODE_RAW,
  })
  // 没给的网关要查；给了原文模式的要查（补出结构化投影）；给了结构化的不再查；重复的 ID 只查一次
  assert.deepEqual(
    runtimeGraphGatewayIdsToLoad(["g1", "g2", "g3", "g3"], [structured, raw]),
    ["g2", "g3"]
  )
  assert.deepEqual(runtimeGraphGatewayIdsToLoad([], [raw]), [])

  // 查到的数据替换给定的同一个网关，没给的补在后面；没查到时仍用给定的
  const projected = FRPServerInfo.create({
    frpServerId: "g2",
    configMode: FRPConfigMode.FRP_CONFIG_MODE_RAW,
    serverConfigJson: new TextEncoder().encode('{"vhostHTTPPort":8080}'),
  })
  const extra = FRPServerInfo.create({ frpServerId: "g3" })
  const merged = mergeRuntimeGraphGateways(
    [structured, raw],
    [projected, extra]
  )
  assert.deepEqual(
    merged.map((server) => server.frpServerId),
    ["g1", "g2", "g3"]
  )
  assert.equal(merged[1], projected)
  assert.equal(merged[0], structured)
  assert.equal(mergeRuntimeGraphGateways([structured, raw], [])[1], raw)
})
