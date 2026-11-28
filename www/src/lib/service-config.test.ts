import test from "node:test"
import assert from "node:assert/strict"
import {
  readServiceDraft,
  serviceUpdateRequest,
  serviceFormPatch,
  defaultServiceDraft,
  validateServiceConnection,
  serviceCreateRequest,
  servicePlacementMissing,
} from "./service-config"
import { GetFRPClientProxyResponse } from "./pb/api_frp"
import { FRPClientInfo, FRPConfigFormat, FRPServerInfo } from "./pb/types_frp"
import { encodeConfigText } from "./api/frp/config"

test("service editing preserves complete source and the read parent/version", () => {
  const raw =
    "# original\n[[proxies]]\nname='web'\ntype='tcp'\nremotePort=6000\n"
  const response = GetFRPClientProxyResponse.create({
    version: 9007199254740993n,
    client: { frpClientId: "old-parent", agentId: "one", frpServerId: "entry" },
    proxy: {
      frpClientProxyId: "service",
      frpClientId: "old-parent",
      rawConfig: encodeConfigText(raw),
      configFormat: FRPConfigFormat.FRP_CONFIG_FORMAT_TOML,
    },
  })
  const draft = readServiceDraft(response)
  const request = serviceUpdateRequest(response, { ...draft, agentId: "two" })
  assert.equal(request.frpClientId, "old-parent")
  assert.equal(request.expectedVersion, 9007199254740993n)
  assert.equal(request.agentId, "two")
  assert.equal(request.frpServerId, "entry")
  assert.equal(request.rawConfig, undefined)
  const edited = serviceUpdateRequest(response, {
    ...draft,
    rawConfig: raw + "localPort=8080\n",
  })
  assert.equal(
    new TextDecoder().decode(edited.rawConfig),
    raw + "localPort=8080\n"
  )
  assert.equal(edited.typedConfigJson.length, 0)
  assert.equal(
    defaultServiceDraft().configFormat,
    FRPConfigFormat.FRP_CONFIG_FORMAT_TOML
  )
})

test("service form patch contains only changed fields without reconstructing advanced config", () => {
  const source =
    '{"name":"web","type":"tcp","localIP":"127.0.0.1","localPort":8080,"transport":{"useCompression":true},"future":{"enabled":true}}'
  assert.deepEqual(serviceFormPatch(source, { localPort: 9090 }), {
    localPort: 9090,
  })
  assert.deepEqual(serviceFormPatch(source, { localPort: 8080 }), {})
  assert.deepEqual(
    serviceFormPatch('{"localIP":"127.0.0.1","plugin":{"type":"http_proxy"}}', {
      plugin: null,
      localIP: "localhost",
    }),
    { plugin: null, localIP: "localhost" }
  )
})

test("删除本来不存在的字段不算服务配置改动", () => {
  const source =
    '{"name":"tls","type":"https","localIP":"127.0.0.1","localPort":443,"customDomains":["app.test"]}'
  assert.deepEqual(serviceFormPatch(source, { locations: null }), {})
  assert.deepEqual(
    serviceFormPatch('{"locations":["/api"]}', { locations: null }),
    { locations: null }
  )
})

test("给原配置没有的字段写空值不算服务配置改动，清空已有的值才算", () => {
  const source = '{"name":"vault","type":"stcp","localPort":22}'
  assert.deepEqual(serviceFormPatch(source, { secretKey: "" }), {})
  assert.deepEqual(serviceFormPatch(source, { allowUsers: [] }), {})
  assert.deepEqual(serviceFormPatch(source, { secretKey: "k" }), {
    secretKey: "k",
  })
  const keyed =
    '{"name":"vault","type":"stcp","secretKey":"k","allowUsers":["a"]}'
  assert.deepEqual(serviceFormPatch(keyed, { secretKey: "" }), {
    secretKey: "",
  })
  assert.deepEqual(serviceFormPatch(keyed, { allowUsers: [] }), {
    allowUsers: [],
  })
})

test("服务创建和换绑需要入口当前隧道地址，原连接快照仍可编辑配置", () => {
  const placement = {
    agentId: "node",
    serverId: "entry",
    connectUrl: "",
  }
  const empty = FRPServerInfo.create({ frpServerId: "entry" })
  assert.equal(validateServiceConnection(placement, empty), "missing")
  const configured = FRPServerInfo.create({
    ...empty,
    connectUrls: ["tcp://entry.test:7000", "quic://entry.test:7001"],
  })
  assert.equal(validateServiceConnection(placement, configured), undefined)
  assert.equal(
    validateServiceConnection(
      { ...placement, connectUrl: "quic://entry.test:7001" },
      configured
    ),
    undefined
  )
  const original = { ...placement, connectUrl: "tcp://old.test:7000" }
  assert.equal(validateServiceConnection(original, configured), "unavailable")
  assert.equal(validateServiceConnection(original, empty, original), undefined)
  assert.equal(
    validateServiceConnection(
      { ...original, agentId: "other-node" },
      configured,
      original
    ),
    "unavailable"
  )
})

test("explicit protocol changes remove known incompatible fields and retain advanced fields", async () => {
  const { serviceProtocolPatch } = await import("./service-config")
  assert.deepEqual(serviceProtocolPatch("tcp", "http"), {
    type: "http",
    remotePort: null,
  })
  assert.deepEqual(serviceProtocolPatch("http", "tcp"), {
    type: "tcp",
    customDomains: null,
    subdomain: null,
    locations: null,
  })
  assert.deepEqual(serviceProtocolPatch("tcp", "udp"), { type: "udp" })
})

test("protocol changes clear fields owned only by the previous protocol", async () => {
  const { serviceProtocolPatch } = await import("./service-config")
  assert.deepEqual(serviceProtocolPatch("tcp", "stcp"), {
    type: "stcp",
    remotePort: null,
  })
  assert.deepEqual(serviceProtocolPatch("stcp", "tcp"), {
    type: "tcp",
    secretKey: null,
    allowUsers: null,
  })
  assert.deepEqual(serviceProtocolPatch("http", "tcpmux"), {
    type: "tcpmux",
    multiplexer: "httpconnect",
    locations: null,
  })
  assert.deepEqual(serviceProtocolPatch("tcpmux", "http"), {
    type: "http",
    multiplexer: null,
  })
  assert.deepEqual(serviceProtocolPatch("tcpmux", "tcp"), {
    type: "tcp",
    customDomains: null,
    subdomain: null,
    multiplexer: null,
  })
  assert.deepEqual(serviceProtocolPatch("stcp", "sudp"), { type: "sudp" })
  assert.deepEqual(serviceProtocolPatch("https", "xtcp"), {
    type: "xtcp",
    customDomains: null,
    subdomain: null,
  })
})

test("只改连接发送换绑请求且保留原父身份和版本", () => {
  const response = GetFRPClientProxyResponse.create({
    proxy: {
      frpClientProxyId: "service",
      frpClientId: "client",
      name: "db",
      typedConfigJson: encodeConfigText(' {"name":"db","type":"tcp"} '),
    },
    client: {
      frpClientId: "client",
      agentId: "node",
      frpServerId: "entry",
      commonConfigJson: encodeConfigText(
        JSON.stringify({
          serverAddr: "entry.test",
          serverPort: 7000,
          transport: { protocol: "tcp" },
        })
      ),
    },
    version: 9n,
  })
  const original = readServiceDraft(response)
  assert.equal(original.connectUrl, "tcp://entry.test:7000")
  assert.equal(
    serviceUpdateRequest(response, original).serverConnectUrl,
    undefined
  )
  const request = serviceUpdateRequest(response, {
    ...original,
    connectUrl: "quic://private.test:7001",
  })
  assert.equal(request.serverConnectUrl, "quic://private.test:7001")
  assert.equal(request.frpClientId, "client")
  assert.equal(request.expectedVersion, 9n)
  assert.equal(request.agentId, "node")
  assert.equal(request.frpServerId, "entry")
})

test("公网地址单独提交，代理原文和连接保持不变", () => {
  const response = GetFRPClientProxyResponse.create({
    version: 3n,
    client: { frpClientId: "client", agentId: "node", frpServerId: "entry" },
    proxy: {
      frpClientProxyId: "service",
      frpClientId: "client",
      publicUrl: "tcp://public.test:15432",
      rawConfig: encodeConfigText(
        "[[proxies]]\nname='db'\ntype='tcp'\nremotePort=6000\n"
      ),
      configFormat: FRPConfigFormat.FRP_CONFIG_FORMAT_TOML,
    },
  })
  const draft = readServiceDraft(response)
  assert.equal(draft.publicUrl, "tcp://public.test:15432")
  assert.equal(serviceUpdateRequest(response, draft).publicUrl, undefined)
  const changed = serviceUpdateRequest(response, {
    ...draft,
    publicUrl: "tcp://other.test:25432",
  })
  assert.equal(changed.publicUrl, "tcp://other.test:25432")
  assert.equal(changed.rawConfig, undefined)
  assert.equal(changed.agentId, undefined)
  assert.equal(changed.serverConnectUrl, undefined)
  assert.equal(
    serviceUpdateRequest(response, { ...draft, publicUrl: "" }).publicUrl,
    ""
  )
})

test("Worker service changes retain node templates through the ordinary raw request", () => {
  const response = GetFRPClientProxyResponse.create({
    version: 3n,
    client: {
      frpClientId: "worker-client",
      agentId: "node",
      frpServerId: "gateway",
    },
    proxy: {
      frpClientProxyId: "worker-http",
      frpClientId: "worker-client",
      workerId: "worker",
      typedConfigJson: encodeConfigText('{"name":"web","type":"http"}'),
    },
  })
  const raw =
    '[[proxies]]\nname="web"\ntype="tcp"\nremotePort={{ .Envs.WORKER_PORT }}\n'
  const request = serviceUpdateRequest(response, {
    ...readServiceDraft(response),
    rawConfig: raw,
    configFormat: FRPConfigFormat.FRP_CONFIG_FORMAT_TOML,
  })
  assert.equal(request.typedConfigJson.length, 0)
  assert.deepEqual(request.rawConfig, encodeConfigText(raw))
  assert.equal(request.configFormat, FRPConfigFormat.FRP_CONFIG_FORMAT_TOML)
  assert.equal(request.frpClientId, "worker-client")
  assert.equal(request.agentId, undefined)
  assert.equal(request.frpServerId, undefined)
  assert.equal(request.serverConnectUrl, undefined)
  assert.equal(request.expectedVersion, 3n)
})

test("creating under a fixed connector sends only the connector and its version", () => {
  const draft = {
    agentId: "a",
    serverId: "g",
    connectUrl: "tcp://g.test:7000",
    publicUrl: "",
    rawConfig: "x",
    configFormat: FRPConfigFormat.FRP_CONFIG_FORMAT_TOML,
  }
  const fixed = serviceCreateRequest(draft, {
    connector: FRPClientInfo.create({ frpClientId: "c1", version: 7n }),
    workerId: "w",
  })
  assert.equal(fixed.frpClientId, "c1")
  assert.equal(fixed.expectedVersion, 7n)
  assert.equal(fixed.agentId, "")
  assert.equal(fixed.frpServerId, "")
  assert.equal(fixed.serverConnectUrl, undefined)
  assert.equal(fixed.workerId, undefined)
  assert.deepEqual(fixed.rawConfig, encodeConfigText("x"))
  assert.equal(fixed.configFormat, FRPConfigFormat.FRP_CONFIG_FORMAT_TOML)

  const placed = serviceCreateRequest(draft, { workerId: "w" })
  assert.equal(placed.frpClientId, "")
  assert.equal(placed.agentId, "a")
  assert.equal(placed.frpServerId, "g")
  assert.equal(placed.serverConnectUrl, "tcp://g.test:7000")
  assert.equal(placed.workerId, "w")

  assert.equal(
    serviceCreateRequest({ ...draft, connectUrl: "" }, {}).serverConnectUrl,
    undefined
  )
})

test("services on connectors without a node or gateway stay editable unless moved", () => {
  const external = {
    agentId: "",
    serverId: "",
    connectUrl: "tcp://frps.example.test:7000",
  }
  assert.equal(servicePlacementMissing(external, external), false)
  assert.equal(servicePlacementMissing(external), true)
  // 换绑时只给了节点，没有网关。
  assert.equal(
    servicePlacementMissing({ ...external, agentId: "a" }, external),
    true
  )
  assert.equal(
    servicePlacementMissing(
      { agentId: "a", serverId: "g", connectUrl: "" },
      external
    ),
    false
  )
})
