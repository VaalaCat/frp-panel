import assert from "node:assert/strict"
import { test } from "node:test"
import { WireGuardConfig as Config, WireGuardLink as Link } from "./pb/types_wg"
import { GetNetworkTopologyResponse as Topology } from "./pb/api_wg"
import { pairConnections } from "./wireguard-connections"
test("pairs keep saved identity and independent direction observations", () => {
  const members = [1, 2].map((id) =>
    Config.create({ id, agentId: "same", interfaceName: "wg0" })
  )
  const saved = [Link.create({ id: 12, fromWireguardId: 1, toWireguardId: 2 })]
  const planned = Topology.create({
    adjs: {
      1: {
        links: [
          Link.create({
            fromWireguardId: 1,
            toWireguardId: 2,
            inUse: true,
            routes: ["10.0.0.2/32"],
          }),
        ],
      },
    },
  })
  const candidates = Topology.create({
    adjs: {
      1: {
        links: [
          Link.create({
            fromWireguardId: 1,
            toWireguardId: 2,
            runtimeEndpoint: "a",
            activeTransport: "udp",
          }),
        ],
      },
      2: {
        links: [
          Link.create({
            fromWireguardId: 2,
            toWireguardId: 1,
            runtimeEndpoint: "b",
            activeTransport: "ws",
          }),
        ],
      },
    },
  })
  const [pair] = pairConnections(members, planned, candidates, saved)
  assert.equal(pair.source, "manual")
  assert.equal(pair.used, true)
  assert.equal(pair.directions[0].saved?.id, 12)
  assert.equal(pair.directions[0].observed?.runtimeEndpoint, "a")
  assert.equal(pair.directions[1].observed?.runtimeEndpoint, "b")
  assert.equal(pair.directions[1].saved, undefined)
  assert.deepEqual(pair.directions[0].planned?.routes, ["10.0.0.2/32"])
})
test("missing reverse observation is not copied and source is not inferred from adoption", () => {
  const [pair] = pairConnections(
    [1, 2].map((id) => Config.create({ id })),
    Topology.create(),
    Topology.create({
      adjs: {
        1: {
          links: [
            Link.create({ fromWireguardId: 1, toWireguardId: 2, inUse: true }),
          ],
        },
      },
    }),
    []
  )
  assert.equal(pair.source, "automatic")
  assert.equal(pair.used, false)
  assert.equal(pair.directions[1].observed, undefined)
})
