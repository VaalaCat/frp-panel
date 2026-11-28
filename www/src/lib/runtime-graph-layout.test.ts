import test from "node:test"
import assert from "node:assert/strict"
import {
  layoutRuntimeGraph,
  runtimeGraphHostId,
  runtimeGraphHorizontalBypass,
  runtimeGraphRailKey,
  runtimeGraphRailLanes,
  runtimeGraphSelection,
  runtimeGraphHorizontalPorts,
  runtimeGraphBypassPath,
  runtimeGraphDeploymentBranchPath,
  type RuntimeLayoutNode,
} from "./runtime-graph-layout"

const gateway: RuntimeLayoutNode = {
  id: "gateway",
  kind: "entity",
  column: 1,
  parentId: "agent:home",
}
const connector: RuntimeLayoutNode = {
  id: "connector",
  kind: "connector",
  column: 2,
  parentId: "agent:home",
}
const service: RuntimeLayoutNode = {
  id: "service",
  kind: "entity",
  column: 2,
  parentId: "connector",
}
const sameNode: RuntimeLayoutNode[] = [
  { id: "agent:home", kind: "host", column: 1 },
  gateway,
  { id: "agent:home", kind: "host", column: 2 },
  connector,
  service,
]
const path: RuntimeLayoutNode[] = [
  { id: "access", kind: "endpoint", column: 0 },
  ...sameNode,
  { id: "target", kind: "endpoint", column: 3 },
]

function assertContained(
  nodes: ReturnType<typeof layoutRuntimeGraph>["nodes"],
  width: number
) {
  for (const node of nodes) {
    assert.ok(node.absolute.x >= 0 && node.absolute.x + node.width <= width)
    if (!node.parentId) continue
    const parent = nodes.find((n) => n.id === node.parentId)!
    assert.ok(node.absolute.x >= parent.absolute.x)
    assert.ok(node.absolute.x + node.width <= parent.absolute.x + parent.width)
    assert.ok(node.absolute.y >= parent.absolute.y + parent.headerHeight)
    assert.ok(
      node.absolute.y + node.height <= parent.absolute.y + parent.height
    )
    assert.ok(
      nodes.indexOf(parent) < nodes.indexOf(node),
      "XYFlow receives parents before children"
    )
  }
}

test("同一运行节点只显示一次，网关和连接器并列，服务保留连接器归属", () => {
  const { nodes } = layoutRuntimeGraph(sameNode, 900, "relations", false)
  assert.equal(nodes.filter((n) => n.kind === "host").length, 1)
  assert.equal(nodes.find((n) => n.id === "service")?.parentId, "connector")
  assert.equal(
    nodes.find((node) => node.id === "gateway")?.width,
    nodes.find((node) => node.id === "connector")?.width,
    "节点内的网关与连接器外框等宽"
  )
  const client = nodes.find((node) => node.id === "connector")!
  const proxy = nodes.find((node) => node.id === "service")!
  assert.equal(proxy.absolute.x - client.absolute.x, 8, "服务左侧缩进8px")
  assert.equal(client.width - proxy.width, 16, "服务左右缩进各8px")
  assert.equal(
    client.absolute.y + client.height - proxy.absolute.y - proxy.height,
    8,
    "连接器底部留白8px"
  )
  assert.equal(
    nodes.find((n) => n.id === "gateway")?.absolute.y,
    nodes.find((n) => n.id === "connector")?.absolute.y
  )
  for (const id of ["gateway", "service"]) {
    const entity = nodes.find((node) => node.id === id)!
    assert.equal(
      entity.height,
      entity.headerHeight + 2,
      "外框包住行内容和上下边框"
    )
  }
  assertContained(nodes, 900)
})

test("手机上两视图共用容器轴，端点与运行节点对齐，根容器间距16px", () => {
  for (const width of [270, 334, 390]) {
    const relation = layoutRuntimeGraph(sameNode, width, "relations", true)
    const flow = layoutRuntimeGraph(path, width, "flow", true)
    const host = relation.nodes.find((n) => n.kind === "host")!
    const gateway = relation.nodes.find((node) => node.id === "gateway")!
    const connector = relation.nodes.find((node) => node.id === "connector")!
    assert.equal(gateway.width, connector.width)
    assert.equal(gateway.absolute.x, connector.absolute.x)
    assert.equal(gateway.absolute.x - host.absolute.x, 12)
    assert.equal(host.width - gateway.width, 24)
    const stages = flow.nodes.filter((n) => !n.parentId)
    for (const stage of stages) {
      assert.equal(stage.width, host.width)
      assert.equal(stage.absolute.x, host.absolute.x)
    }
    for (let i = 1; i < stages.length; i++)
      assert.equal(
        stages[i].absolute.y - stages[i - 1].absolute.y - stages[i - 1].height,
        16
      )
    assertContained(flow.nodes, width)
  }
})

test("桌面访问路径顶部对齐，增加阶段间距仍保持内容在可用宽度内", () => {
  for (const width of [1182, 1342, 1662]) {
    const layout = layoutRuntimeGraph(path, width, "flow", false)
    assert.equal(layout.mode, "horizontal")
    assert.equal(
      new Set(layout.nodes.filter((n) => !n.parentId).map((n) => n.absolute.y))
        .size,
      1
    )
    const stages = layout.nodes.filter((n) => !n.parentId)
    assert.ok(
      stages[1].absolute.x - stages[0].absolute.x - stages[0].width >= 24
    )
    assertContained(layout.nodes, width)
  }
})

test("外部实例没有节点身份时不能被合并成同一运行节点", () => {
  assert.equal(
    runtimeGraphHostId("home", "gateway"),
    runtimeGraphHostId("home", "connector")
  )
  assert.notEqual(
    runtimeGraphHostId(undefined, "gateway"),
    runtimeGraphHostId(undefined, "connector")
  )
  const layout = layoutRuntimeGraph(
    [
      { id: runtimeGraphHostId(undefined, "gateway"), kind: "host", column: 0 },
      {
        id: runtimeGraphHostId(undefined, "connector"),
        kind: "host",
        column: 1,
      },
    ],
    900,
    "relations",
    false
  )
  assert.equal(layout.nodes.filter((n) => n.kind === "host").length, 2)
  assertContained(layout.nodes, 900)
})

test("网关同时关联本地和远端连接器时，远端连线绕过本地连接器", () => {
  const nodes = layoutRuntimeGraph(
    [
      ...sameNode,
      { id: "agent:remote", kind: "host", column: 2 },
      { id: "remote", kind: "connector", column: 2, parentId: "agent:remote" },
    ],
    1300,
    "relations",
    false
  ).nodes
  assert.equal(
    runtimeGraphHorizontalBypass("gateway", "connector", nodes),
    undefined
  )
  const bypass = runtimeGraphHorizontalBypass("gateway", "remote", nodes)!
  assert.ok(
    bypass > Math.max(...nodes.map((node) => node.absolute.y + node.height))
  )
})

test("未登记隧道端点也参与中等宽度访问路径布局，内容缩短后高度收回", () => {
  const resources: RuntimeLayoutNode[] = [
    { id: "access", kind: "endpoint", column: 0, contentHeight: 116 },
    { id: "tunnel", kind: "endpoint", column: 1 },
    { id: "agent:home", kind: "host", column: 2 },
    connector,
    service,
    { id: "target", kind: "endpoint", column: 3 },
  ]
  const layout = layoutRuntimeGraph(resources, 900, "flow", false)
  assert.equal(layout.mode, "staged")
  assert.equal(layout.nodes.length, resources.length)
  assertContained(layout.nodes, 900)
  const shorter = layoutRuntimeGraph(
    resources.map((node) => ({ ...node, contentHeight: undefined })),
    900,
    "flow",
    false
  )
  assert.ok(shorter.height < layout.height)
})

test("多个网关与配置地址的重叠关联分开轨道，同一网关保留分叉", () => {
  const resources: RuntimeLayoutNode[] = [
    { id: "agent:home", kind: "host", column: 0 },
    { ...gateway, column: 0 },
    { ...gateway, id: "debug", column: 0 },
    { ...connector, id: "raw", column: 1 },
    { ...connector, column: 1 },
    { ...connector, id: "debug-client", column: 1 },
    { id: "configured-address", kind: "endpoint", column: 0 },
  ]
  const relationships = [
    { source: "gateway", target: "connector" },
    { source: "gateway", target: "debug-client" },
    { source: "debug", target: "debug-client" },
    { source: "configured-address", target: "raw" },
  ]
  const initial = layoutRuntimeGraph(resources, 270, "relations", true)
  const rails = runtimeGraphRailLanes(relationships, initial.nodes)
  assert.equal(rails.count, 3)
  assert.equal(new Set(rails.lanes.values()).size, 3)
  const reserved = layoutRuntimeGraph(
    resources,
    270,
    "relations",
    true,
    rails.count
  )
  assertContained(reserved.nodes, 270)
  const right = Math.max(
    ...reserved.nodes.map((node) => node.absolute.x + node.width)
  )
  assert.ok(right + 16 + (rails.count - 1) * 12 <= 270 - 6)
})

test("不重叠的关联可以复用轨道，避免为窄屏增加不必要留白", () => {
  const resources: RuntimeLayoutNode[] = [
    { id: "gateway-a", kind: "entity", column: 0 },
    { id: "client-a", kind: "connector", column: 1 },
    { id: "gateway-b", kind: "entity", column: 2 },
    { id: "client-b", kind: "connector", column: 3 },
  ]
  const layout = layoutRuntimeGraph(resources, 270, "relations", true)
  const rails = runtimeGraphRailLanes(
    [
      { source: "gateway-a", target: "client-a" },
      { source: "gateway-b", target: "client-b" },
    ],
    layout.nodes
  )
  assert.equal(rails.count, 1)
  assert.equal(
    rails.lanes.get("gateway-a:after"),
    rails.lanes.get("gateway-b:after")
  )
})

test("一个来源往上、往下的关联各占一条轨道，同方向的共用一条", () => {
  const resources: RuntimeLayoutNode[] = [
    { id: "client-up", kind: "connector", column: 0 },
    { id: "gateway", kind: "entity", column: 1 },
    { id: "client-down", kind: "connector", column: 2 },
    { id: "client-down-2", kind: "connector", column: 3 },
  ]
  const layout = layoutRuntimeGraph(resources, 270, "relations", true)
  const byId = new Map(layout.nodes.map((node) => [node.id, node]))
  const y = (id: string) => byId.get(id)!.absolute.y
  assert.ok(y("client-up") < y("gateway"))
  assert.ok(y("gateway") < y("client-down"))
  assert.ok(y("client-down") < y("client-down-2"))

  const up = { source: "gateway", target: "client-up" }
  const down = { source: "gateway", target: "client-down" }
  const split = runtimeGraphRailLanes([up, down], layout.nodes)
  assert.equal(split.count, 2)
  assert.equal(runtimeGraphRailKey(up, byId), "gateway:before")
  assert.equal(runtimeGraphRailKey(down, byId), "gateway:after")
  assert.notEqual(
    split.lanes.get(runtimeGraphRailKey(up, byId)),
    split.lanes.get(runtimeGraphRailKey(down, byId))
  )

  const further = { source: "gateway", target: "client-down-2" }
  const shared = runtimeGraphRailLanes([down, further], layout.nodes)
  assert.equal(shared.count, 1)
  assert.equal(
    runtimeGraphRailKey(down, byId),
    runtimeGraphRailKey(further, byId)
  )
})

test("绕行横轨按左右方向分组，目标在来源左侧的关联与右侧的分开", () => {
  const layout = layoutRuntimeGraph(
    [
      { id: "client-left", kind: "connector", column: 0 },
      { id: "gateway", kind: "entity", column: 1 },
      { id: "client-right", kind: "connector", column: 2 },
    ],
    1200,
    "relations",
    false
  )
  const byId = new Map(layout.nodes.map((node) => [node.id, node]))
  const x = (id: string) => byId.get(id)!.absolute.x
  assert.ok(x("client-left") < x("gateway"))
  assert.ok(x("gateway") < x("client-right"))
  const left = { source: "gateway", target: "client-left" }
  const right = { source: "gateway", target: "client-right" }
  assert.equal(runtimeGraphRailKey(left, byId, "x"), "gateway:before")
  assert.equal(runtimeGraphRailKey(right, byId, "x"), "gateway:after")
  const rails = runtimeGraphRailLanes([left, right], layout.nodes, "x")
  assert.equal(rails.count, 2)
})

test("选择服务突出所属连接器的隧道关联，选择节点包含其子资源", () => {
  const resources = [
    ...sameNode,
    { ...gateway, id: "debug" },
    { ...connector, id: "other" },
  ]
  const edges = [
    { source: "gateway", target: "connector" },
    { source: "debug", target: "other" },
  ]
  const selected = runtimeGraphSelection("service", resources, edges)
  assert.deepEqual([...selected.edges], [0])
  for (const id of ["service", "connector", "gateway", "agent:home"])
    assert.ok(selected.nodes.has(id))
  assert.equal(selected.nodes.has("other"), false)
  assert.equal(selected.nodes.has("debug"), false)
  const host = runtimeGraphSelection("agent:home", resources, edges)
  assert.deepEqual([...host.edges], [0, 1])
})

test("访问路径的入出端口分开后复用同一轨道，不改变窄屏实体宽度", () => {
  const layout = layoutRuntimeGraph(path, 270, "flow", true)
  const rails = runtimeGraphRailLanes(
    [
      { source: "access", target: "gateway", kind: "request" },
      { source: "gateway", target: "service", kind: "request" },
      { source: "service", target: "target", kind: "request" },
    ],
    layout.nodes
  )
  assert.equal(rails.count, 1)
  const relations = layoutRuntimeGraph(sameNode, 270, "relations", true)
  assert.equal(
    layout.nodes.find((node) => node.kind === "host")?.width,
    relations.nodes.find((node) => node.kind === "host")?.width
  )
})

test("分页范围内12个重叠来源的最外轨道仍在窄屏内，实体保留可读宽度", () => {
  const width = 270,
    count = 12
  const layout = layoutRuntimeGraph(sameNode, width, "relations", true, count)
  assertContained(layout.nodes, width)
  assert.ok(layout.nodes.find((node) => node.id === "gateway")!.width >= 80)
  const right = Math.max(
    ...layout.nodes.map((node) => node.absolute.x + node.width)
  )
  assert.ok(right + 16 + (count - 1) * (layout.railGap ?? 12) <= width - 6)
})

test("未登记网关的配置地址在访问路径中分开入出端口，仍复用一条轨道", () => {
  const layout = layoutRuntimeGraph(
    [
      { id: "access", kind: "endpoint", column: 0 },
      { id: "tunnel", kind: "endpoint", column: 1 },
      { id: "agent:home", kind: "host", column: 2 },
      connector,
      service,
      { id: "target", kind: "endpoint", column: 3 },
    ],
    270,
    "flow",
    true
  )
  const rails = runtimeGraphRailLanes(
    [
      { source: "access", target: "tunnel", kind: "request" },
      { source: "tunnel", target: "service", kind: "request" },
      { source: "service", target: "target", kind: "request" },
    ],
    layout.nodes
  )
  assert.equal(rails.count, 1)
})

test("右侧配置地址从左侧连接连接器右侧，无障碍时不绕过整个节点", () => {
  const layout = layoutRuntimeGraph(
    [...sameNode, { id: "address", kind: "endpoint", column: 1 }],
    1200,
    "relations",
    false
  )
  const address = layout.nodes.find((node) => node.id === "address")!
  const client = layout.nodes.find((node) => node.id === "connector")!
  assert.equal(
    runtimeGraphHorizontalBypass("address", "connector", layout.nodes),
    undefined
  )
  const ports = runtimeGraphHorizontalPorts(address, client)
  assert.equal(ports.sourceSide, "left")
  assert.equal(ports.targetSide, "right")
  assert.equal(ports.sourceX, address.absolute.x)
  assert.equal(ports.targetX, client.absolute.x + client.width)
  assert.ok(
    runtimeGraphHorizontalBypass("address", "gateway", layout.nodes) !==
      undefined,
    "前往左列网关时，仍需避开中间的连接器"
  )
})

test("反向绕行的弯角沿着线条方向转向，不在底部产生回折", () => {
  assert.equal(
    runtimeGraphBypassPath({ x: 500, y: 40 }, { x: 200, y: 80 }, 200, 0),
    "M500,40 H494 Q488,40 488,46 V194 Q488,200 482,200 H218 Q212,200 212,194 V86 Q212,80 206,80 H200"
  )
})

test("Worker access ends at a contained function at medium width", () => {
  const workerPath: RuntimeLayoutNode[] = [
    { id: "url", kind: "endpoint", column: 0 },
    { id: "host", kind: "host", column: 1 },
    { id: "gateway", kind: "entity", parentId: "host", column: 1 },
    { id: "client", kind: "connector", parentId: "host", column: 2 },
    { id: "http", kind: "entity", parentId: "client", column: 2 },
    { id: "function", kind: "entity", parentId: "host", column: 3 },
  ]
  for (const width of [320, 760, 1024, 1440]) {
    const layout = layoutRuntimeGraph(workerPath, width, "flow", width < 640)
    assertContained(layout.nodes, width)
    assert.equal(
      layout.nodes.find((n) => n.id === "function")?.parentId,
      "host"
    )
  }
})

test("deployment columns contain each function once and keep their hosts apart", () => {
  const resources: RuntimeLayoutNode[] = [
    { id: "worker", kind: "entity", column: 0 },
    { id: "home", kind: "host", column: 1 },
    { id: "function-home", kind: "entity", parentId: "home", column: 3 },
    { id: "remote", kind: "host", column: 1 },
    { id: "function-remote", kind: "entity", parentId: "remote", column: 3 },
  ]
  for (const width of [320, 760, 1024]) {
    const layout = layoutRuntimeGraph(
      resources,
      width,
      "relations",
      width < 640,
      1,
      "deployment"
    )
    assertContained(layout.nodes, width)
    assert.equal(layout.mode, width < 640 ? "vertical" : "grid")
    const hosts = layout.nodes.filter((n) => n.kind === "host")
    assert.ok(
      hosts[0].absolute.x + hosts[0].width <= hosts[1].absolute.x ||
        hosts[0].absolute.y + hosts[0].height <= hosts[1].absolute.y
    )
  }
})

test("deployment branches cross above host cards before entering a later column", () => {
  assert.equal(
    runtimeGraphDeploymentBranchPath(
      { x: 256, y: 74 },
      { x: 676, y: 95 },
      296,
      640,
      8
    ),
    "M256,74 H290 Q296,74 296,68 V14 Q296,8 302,8 H634 Q640,8 640,14 V89 Q640,95 646,95 H676"
  )
})
