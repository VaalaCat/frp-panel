import assert from "node:assert/strict"
import { test } from "node:test"
import { WireGuardConfig as Config, WireGuardLink as Link } from "./pb/types_wg"
import { GetNetworkTopologyResponse as Topology } from "./pb/api_wg"
import { traceRoute, cidrContains } from "./wireguard-routes"
const members = [
  Config.create({ id: 1, localAddress: "10.0.0.1/24" }),
  Config.create({ id: 2, localAddress: "10.0.0.2/24" }),
  Config.create({
    id: 3,
    localAddress: "10.0.0.3/24",
    advertisedRoutes: ["192.0.2.0/24"],
  }),
]
const link = (from: number, to: number, routes: string[]) =>
  Link.create({ fromWireguardId: from, toWireguardId: to, routes, inUse: true })
test("IPv4 and IPv6 CIDRs compare network bits and reject invalid input", () => {
  assert.equal(cidrContains("192.0.2.0/24", "192.0.2.11/32"), true)
  assert.equal(cidrContains("192.0.2.0/24", "192.0.3.1/32"), false)
  assert.equal(cidrContains("2001:db8::/32", "2001:db8::2/128"), true)
  assert.equal(
    cidrContains("::ffff:192.0.2.0/120", "::ffff:c000:20b/128"),
    true
  )
  assert.equal(cidrContains("bad", "::/0"), false)
})
test("follows actual planned routes with longest prefix, not a candidate shortcut", () => {
  const planned = Topology.create({
    adjs: {
      1: { links: [link(1, 2, ["192.0.2.0/24"])] },
      2: { links: [link(2, 3, ["192.0.2.0/24"])] },
    },
  })
  assert.deepEqual(traceRoute(1, "192.0.2.5/32", members, planned), {
    interfaceIds: [1, 2, 3],
    status: "reached",
    targetId: 3,
  })
})
test("local interface uses host address, not the whole assigned subnet", () => {
  assert.equal(
    traceRoute(1, "10.0.0.1/32", members, Topology.create()).status,
    "reached"
  )
  assert.equal(
    traceRoute(1, "10.0.0.2/32", members, Topology.create()).status,
    "missing"
  )
})
test("loops and equally specific next hops keep the successful prefix", () => {
  const planned = Topology.create({
    adjs: {
      1: { links: [link(1, 2, ["10.0.0.3/32"])] },
      2: { links: [link(2, 1, ["10.0.0.3/32"])] },
    },
  })
  assert.deepEqual(
    traceRoute(1, "10.0.0.3/32", members, planned).interfaceIds,
    [1, 2]
  )
  assert.equal(traceRoute(1, "10.0.0.3/32", members, planned).status, "loop")
  planned.adjs[1].links.push(link(1, 3, ["10.0.0.3/32"]))
  assert.equal(
    traceRoute(1, "10.0.0.3/32", members, planned).status,
    "ambiguous"
  )
})
test("unknown and duplicate target owners are explicit", () => {
  assert.equal(
    traceRoute(1, "203.0.113.1/32", members, Topology.create()).status,
    "unknown-target"
  )
  assert.equal(
    traceRoute(
      1,
      "192.0.2.0/24",
      [
        ...members,
        Config.create({ id: 4, advertisedRoutes: ["192.0.2.0/24"] }),
      ],
      Topology.create()
    ).status,
    "ambiguous"
  )
})
