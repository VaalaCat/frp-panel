import assert from "node:assert/strict"
import { test } from "node:test"
import type { TFunction } from "i18next"
import {
  WireGuardConfig,
  WireGuardLink,
  WireGuardLinkDialMode,
  WGDeviceRuntimeInfo,
} from "./pb/types_wg"
import {
  parseNetworkAcl,
  buildLinkPayload,
  interfaceRecreateChanges,
  interfaceRecreateRows,
  followUdpPort,
  redactRuntime,
  parseEndpoint,
} from "./wireguard-configuration"

test("ACL errors block submission instead of becoming empty ACL", () => {
  assert.throws(() => parseNetworkAcl("{bad"))
  assert.throws(() =>
    parseNetworkAcl('{"acls":[{"action":"oops","src":[],"dst":[]}]}')
  )
  assert.equal(parseNetworkAcl(""), undefined)
  assert.deepEqual(parseNetworkAcl('{"acls":[]}'), { acls: [] })
})
test("link payload clears hidden endpoints and validates active destination", () => {
  const from = WireGuardConfig.create({
    id: 1,
    uuid: "c004edac-82d7-40cf-8c7b-d5f56b75b88d",
    networkId: 2,
  })
  const to = WireGuardConfig.create({
    id: 3,
    uuid: "0c7b02c3-eac1-4c6b-9d90-e46d8cd3d504",
    networkId: 2,
  })
  const draft = WireGuardLink.create({
    fromWireguardId: 1,
    toWireguardId: 3,
    dialMode: WireGuardLinkDialMode.AUTO,
    toEndpoint: { id: 8, wireguardId: 3 },
  })
  const payload = buildLinkPayload(draft, from, to)
  assert.equal(payload.toEndpoint, undefined)
  assert.equal(payload.fromWireguardUuid, from.uuid)
  assert.equal(payload.toWireguardUuid, to.uuid)
  assert.throws(() =>
    buildLinkPayload(
      { ...draft, dialMode: WireGuardLinkDialMode.ACTIVE },
      from,
      to
    )
  )
  to.advertisedEndpoints = [draft.toEndpoint!]
  assert.equal(
    buildLinkPayload(
      { ...draft, dialMode: WireGuardLinkDialMode.ACTIVE },
      from,
      to
    ).toEndpoint?.id,
    8
  )
  assert.throws(() =>
    buildLinkPayload(
      { ...draft, dialMode: WireGuardLinkDialMode.ACTIVE },
      from,
      { ...to, id: 4 }
    )
  )
})
test("effective MTU matches Go recreate behavior and unedited fields survive", () => {
  const saved = WireGuardConfig.create({
    interfaceMtu: 0,
    privateKey: "secret",
    peers: [{ id: 5 }],
  })
  assert.deepEqual(
    interfaceRecreateChanges(saved, { ...saved, interfaceMtu: 1400 }),
    []
  )
  assert.deepEqual(
    interfaceRecreateChanges(saved, { ...saved, wsListenPort: 7000 }),
    ["wsListenPort"]
  )
  assert.deepEqual(
    interfaceRecreateChanges(saved, { ...saved, agentId: "other" }),
    ["agentId"]
  )
})
test("an interface following the UDP port keeps following when only the UDP port changes", () => {
  const saved = WireGuardConfig.create({
    listenPort: 51820,
    wsListenPort: 51820,
  })
  const draft = followUdpPort(saved)
  assert.equal(draft.wsListenPort, 0)
  assert.equal(saved.wsListenPort, 51820)
  assert.deepEqual(interfaceRecreateChanges(saved, draft), [])
  const moved = { ...draft, listenPort: 51821 }
  assert.equal(moved.wsListenPort, 0)
  assert.deepEqual(interfaceRecreateChanges(saved, moved), ["listenPort"])
  assert.equal(
    followUdpPort(WireGuardConfig.create({ listenPort: 51820 })).wsListenPort,
    0
  )
})
test("a separate WS port is not mistaken for following when UDP becomes the same number", () => {
  const saved = WireGuardConfig.create({
    listenPort: 51820,
    wsListenPort: 7000,
  })
  const draft = followUdpPort(saved)
  assert.equal(draft.wsListenPort, 7000)
  const moved = { ...draft, listenPort: 7000 }
  assert.equal(moved.wsListenPort, 7000)
  assert.deepEqual(interfaceRecreateChanges(saved, moved), ["listenPort"])
})
test("recreate rows use form labels, node names and readable values", () => {
  const t = ((key: string) => key) as TFunction
  const nodes: Record<string, string> = { a: "node-a", b: "node-b" }
  const nodeName = (agentId: string) => nodes[agentId] ?? agentId
  const saved = WireGuardConfig.create({
    agentId: "a",
    listenPort: 51820,
    wsListenPort: 51820,
    interfaceMtu: 1400,
  })
  const draft = followUdpPort(saved)
  assert.deepEqual(
    interfaceRecreateRows(saved, { ...draft, listenPort: 51821 }, t, nodeName),
    [{ label: "wg.listenPort", before: "51820", after: "51821" }]
  )
  assert.deepEqual(
    interfaceRecreateRows(saved, { ...draft, agentId: "b" }, t, nodeName),
    [{ label: "ingress.node", before: "node-a", after: "node-b" }]
  )
  assert.deepEqual(
    interfaceRecreateRows(
      saved,
      { ...draft, advertisedRoutes: ["10.1.0.0/16", "10.2.0.0/16"] },
      t,
      nodeName
    ),
    [
      {
        label: "wg.advertisedRoutes",
        before: "—",
        after: "10.1.0.0/16, 10.2.0.0/16",
      },
    ]
  )
  assert.deepEqual(
    interfaceRecreateRows(
      saved,
      { ...draft, privateKey: "rotated" },
      t,
      nodeName
    ),
    []
  )
  assert.deepEqual(
    interfaceRecreateRows(
      saved,
      {
        ...draft,
        useGvisorNet: true,
        backendType: "kernel",
        advertisedRoutesMasquerade: true,
      },
      t,
      nodeName
    ),
    [
      { label: "wg.networkStack", before: "wg.systemTun", after: "wg.gvisor" },
      { label: "wg.masquerade", before: "common.off", after: "common.on" },
      { label: "wg.backend", before: "wg.embedded", after: "wg.kernel" },
    ]
  )
})
test("recreate rows show the effective WS port instead of 0", () => {
  const t = ((key: string) => key) as TFunction
  const nodeName = (agentId: string) => agentId
  const following = WireGuardConfig.create({
    listenPort: 51820,
    wsListenPort: 51820,
  })
  assert.deepEqual(
    interfaceRecreateRows(
      following,
      { ...followUdpPort(following), wsListenPort: 7000 },
      t,
      nodeName
    ),
    [{ label: "wg.wsListenPort", before: "51820", after: "7000" }]
  )
  const separate = WireGuardConfig.create({
    listenPort: 51820,
    wsListenPort: 7000,
  })
  assert.deepEqual(
    interfaceRecreateRows(
      separate,
      { ...followUdpPort(separate), wsListenPort: 0 },
      t,
      nodeName
    ),
    [{ label: "wg.wsListenPort", before: "7000", after: "51820" }]
  )
})
test("runtime JSON redacts device, Peer and config-map secrets without mutating report", () => {
  const report = WGDeviceRuntimeInfo.create({
    privateKey: "private",
    peers: [{ presharedKey: "psk" }],
    peerConfigMap: { key: { presharedKey: "map-secret" } },
  })
  const copy = redactRuntime(report)
  assert.equal(copy.privateKey, "")
  assert.equal(copy.peers[0].presharedKey, "")
  assert.equal(copy.peerConfigMap.key.presharedKey, "")
  assert.equal(report.privateKey, "private")
  assert.equal(report.peers[0].presharedKey, "psk")
})
test("UDP IPv6 and WS default port are valid advertised endpoints", () => {
  assert.deepEqual(parseEndpoint("udp://[2001:db8::1]:51820", 4, "node"), {
    host: "2001:db8::1",
    port: 51820,
    type: "udp",
    uri: "",
    wireguardId: 4,
    agentId: "node",
  })
  assert.equal(
    parseEndpoint("wss://example.com/api/x-vaala-transport/ws", 4, "node").port,
    443
  )
  assert.throws(() => parseEndpoint("http://example.com", 4, "node"))
  assert.throws(() => parseEndpoint("udp://example.com:0", 4, "node"))
})
