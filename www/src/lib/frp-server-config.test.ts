import assert from "node:assert/strict"
import { test } from "node:test"
import { CreateFRPServerRequest, UpdateFRPServerRequest } from "./pb/api_frp"
import { FRPServerInfo, FRPConfigMode, FRPDesiredState } from "./pb/types_frp"
import {
  encodeConfigJson,
  encodeConfigText,
  decodeConfigJson,
  decodeConfigText,
} from "./api/frp/config"
import {
  validateFRPServerForm,
  validateFRPServerAddresses,
  validateFRPServerAddressRows,
  validateFRPServerAccessHostRows,
  readFRPServerForm,
  buildFRPServerCreateRequest,
  buildFRPServerUpdateRequest,
} from "./frp-server-config"

test("表单应用保留高级字段和版本", () => {
  const server = FRPServerInfo.create({
    name: "edge",
    frpServerId: "edge-id",
    agentId: "node-id",
    version: 9007199254740993n,
    platformAuth: true,
    configMode: FRPConfigMode.FRP_CONFIG_MODE_STRUCTURED,
    connectUrls: ["tcp://edge.example.com:7000"],
    serverConfigJson: encodeConfigJson({
      bindPort: 7000,
      transport: { maxPoolCount: 17 },
      auth: { method: "token", oidc: { audience: "preserved" }, token: "old" },
    }),
  })
  const values = readFRPServerForm(server)
  values.vhostHTTPPort = 8080
  values.platformAuth = false
  values.authToken = "new"
  const request = UpdateFRPServerRequest.fromBinary(
    UpdateFRPServerRequest.toBinary(buildFRPServerUpdateRequest(server, values))
  )
  const config = decodeConfigJson(request.serverConfigJson!) as {
    transport: { maxPoolCount: number }
    auth: { oidc: { audience: string }; token: string }
    vhostHTTPPort: number
  }
  assert.equal(request.expectedVersion, 9007199254740993n)
  assert.equal(config.transport.maxPoolCount, 17)
  assert.equal(config.auth.oidc.audience, "preserved")
  assert.equal(config.auth.token, "new")
  assert.equal(config.vhostHTTPPort, 8080)
  assert.equal(request.platformAuth, false)
  assert.equal(
    (decodeConfigJson(server.serverConfigJson) as { auth: { token: string } })
      .auth.token,
    "old"
  )
})
test("原文请求逐字保留配置", () => {
  const originalRaw = "# 注释\r\nbindPort = 7000\r\nfutureOption = true\r\n"
  const server = FRPServerInfo.create({
    name: "edge",
    frpServerId: "raw-id",
    configMode: FRPConfigMode.FRP_CONFIG_MODE_RAW,
    rawConfig: encodeConfigText(originalRaw),
    version: 3n,
    connectUrls: ["tcp://edge.example.com:7000"],
  })
  const request = UpdateFRPServerRequest.fromBinary(
    UpdateFRPServerRequest.toBinary(
      buildFRPServerUpdateRequest(server, readFRPServerForm(server))
    )
  )
  assert.equal(decodeConfigText(request.rawConfig!), originalRaw)
  assert.equal(request.serverConfigJson, undefined)
})
test("创建按运行方式提交目标", () => {
  const values = readFRPServerForm()
  assert.equal(values.executionMode, "node")
  assert.equal(values.platformAuth, true)
  values.name = "公网入口"
  values.connectUrls = ["tcp://edge.example.com:7000"]
  assert.throws(() => buildFRPServerCreateRequest(values))
  values.agentId = "node-id"
  const node = CreateFRPServerRequest.fromBinary(
    CreateFRPServerRequest.toBinary(buildFRPServerCreateRequest(values))
  )
  assert.equal(node.agentId, "node-id")
  assert.equal(node.desiredState, FRPDesiredState.FRP_DESIRED_STATE_RUNNING)
  values.executionMode = "external"
  const external = CreateFRPServerRequest.fromBinary(
    CreateFRPServerRequest.toBinary(buildFRPServerCreateRequest(values))
  )
  assert.equal(external.agentId, undefined)
  assert.equal(external.platformAuth, false)
  assert.equal(external.desiredState, FRPDesiredState.FRP_DESIRED_STATE_STOPPED)
})

test("显式 WSS 标准端口可用，连接地址不可带路径", () => {
  const values = {
    ...readFRPServerForm(),
    name: "edge",
    agentId: "node-id",
    connectUrls: ["wss://edge.example.com:443"],
  }
  assert.doesNotThrow(() => buildFRPServerCreateRequest(values))
  assert.throws(() =>
    buildFRPServerCreateRequest({
      ...values,
      connectUrls: ["websocket://edge.example.com:7000/ws"],
    })
  )
})

test("表单拒绝缺失数值和倒置端口范围，不将 NaN 编码为 null", () => {
  const values = {
    ...readFRPServerForm(),
    name: "edge",
    agentId: "node",
    connectUrls: ["tcp://edge.example.com:7000"],
  }
  assert.throws(() => buildFRPServerCreateRequest({ ...values, bindPort: NaN }))
  assert.throws(() =>
    buildFRPServerCreateRequest({
      ...values,
      allowPorts: [{ start: 20000, end: 10000 }],
    })
  )
})

test("入口列表往返并区分未修改与明确清空", () => {
  const server = FRPServerInfo.create({
    name: "edge",
    frpServerId: "entry",
    agentId: "node",
    version: 1n,
    configMode: FRPConfigMode.FRP_CONFIG_MODE_STRUCTURED,
    connectUrls: ["tcp://entry.test:7000", "quic://[2001:db8::1]:7001"],
    accessHosts: ["public.test", "203.0.113.10"],
  })
  const values = readFRPServerForm(server)
  const same = buildFRPServerUpdateRequest(server, {
    ...values,
    name: "renamed",
  })
  assert.equal(same.connectUrls, undefined)
  assert.equal(same.accessHosts, undefined)
  const cleared = UpdateFRPServerRequest.fromBinary(
    UpdateFRPServerRequest.toBinary(
      buildFRPServerUpdateRequest(server, { ...values, accessHosts: [] })
    )
  )
  assert.deepEqual(cleared.accessHosts?.values, [])
  const created = buildFRPServerCreateRequest(values)
  assert.deepEqual(created.connectUrls, server.connectUrls)
  assert.deepEqual(created.accessHosts, server.accessHosts)
})

test("外部入口登记已知 HTTP 和子域名，不添加节点监听", () => {
  const values = {
    ...readFRPServerForm(),
    executionMode: "external" as const,
    name: "external",
    connectUrls: ["tcp://entry.test:7000"],
    vhostHTTPPort: 8080,
    subDomainHost: "apps.test",
  }
  const config = decodeConfigJson(
    buildFRPServerCreateRequest(values).serverConfigJson!
  ) as Record<string, unknown>
  assert.equal(config.vhostHTTPPort, 8080)
  assert.equal(config.subDomainHost, "apps.test")
  assert.equal(config.bindAddr, undefined)
})

test("原文应用保持平台认证并原子切模式", () => {
  const server = FRPServerInfo.create({
    name: "香港入口",
    frpServerId: "entry",
    agentId: "node",
    version: 7n,
    platformAuth: true,
    configMode: FRPConfigMode.FRP_CONFIG_MODE_STRUCTURED,
    connectUrls: ["tcp://entry.test:7000"],
    serverConfigJson: encodeConfigJson({ bindPort: 7000 }),
  })
  const values = {
    ...readFRPServerForm(server),
    configMode: FRPConfigMode.FRP_CONFIG_MODE_RAW,
    configFormat: 2,
    rawText: '# keep\nbindPort = 7000\n[auth]\ntoken = "native"\n',
  }
  const request = buildFRPServerUpdateRequest(server, values)
  assert.equal(request.expectedVersion, 7n)
  assert.equal(request.configMode, FRPConfigMode.FRP_CONFIG_MODE_RAW)
  assert.equal(request.platformAuth, true)
  assert.equal(decodeConfigText(request.rawConfig!), values.rawText)
  assert.equal(request.serverConfigJson, undefined)
})

test("HTTPS监听和表单修改保留OIDC及高级配置", () => {
  const server = FRPServerInfo.create({
    name: "TLS entry",
    frpServerId: "entry",
    agentId: "node",
    version: 1n,
    configMode: FRPConfigMode.FRP_CONFIG_MODE_STRUCTURED,
    connectUrls: ["tcp://entry.test:7000"],
    serverConfigJson: encodeConfigJson({
      vhostHTTPSPort: 8443,
      log: { level: "debug" },
      auth: {
        method: "oidc",
        oidc: { issuer: "https://issuer.test", audience: "frp" },
      },
    }),
  })
  const values = readFRPServerForm(server)
  assert.equal(values.vhostHTTPSPort, 8443)
  values.vhostHTTPPort = 8081
  values.platformAuth = true
  const config = decodeConfigJson(
    buildFRPServerUpdateRequest(server, values).serverConfigJson!
  ) as {
    vhostHTTPSPort: number
    auth: { method: string; oidc: { audience: string } }
    log: { level: string }
  }
  assert.equal(config.vhostHTTPSPort, 8443)
  assert.equal(config.auth.method, "oidc")
  assert.equal(config.auth.oidc.audience, "frp")
  assert.equal(config.log.level, "debug")
})

test("外部登记阻止无效服务端口，TCP监听必须为正端口", () => {
  const values = {
    ...readFRPServerForm(),
    name: "entry",
    agentId: "node",
    connectUrls: ["tcp://entry.test:7000"],
  }
  assert.equal(validateFRPServerForm({ ...values, bindPort: 0 }), "ports")
  for (const port of [NaN, 70000, -1]) {
    const external = {
      ...values,
      executionMode: "external" as const,
      vhostHTTPSPort: port,
    }
    assert.equal(validateFRPServerForm(external), "ports")
    assert.throws(() => buildFRPServerCreateRequest(external))
  }
})

test("tunnel address errors stay on the row that is wrong", () => {
  assert.deepEqual(
    validateFRPServerAddressRows(["tcp://127.0.0.1:7000", ""]),
    [undefined, "empty"]
  )
  assert.deepEqual(
    validateFRPServerAddressRows([
      "tcp://a.test:7000",
      "tcp://a.test:7000",
      "http://a.test:80",
      "tcp://b.test:7001",
    ]),
    [undefined, "duplicate", "invalid", undefined]
  )
  assert.equal(
    validateFRPServerAddresses({
      ...readFRPServerForm(),
      connectUrls: ["tcp://127.0.0.1:7000", ""],
    }),
    "connect"
  )
  // 同一行既重复又不合法时标「重复」，先删掉多余的行
  assert.deepEqual(
    validateFRPServerAddressRows(["http://a.test:80", "http://a.test:80"]),
    ["invalid", "duplicate"]
  )
})

test("a lone empty tunnel address reads like an empty list, since it cannot be removed", () => {
  assert.deepEqual(validateFRPServerAddressRows([""]), ["invalid"])
  assert.deepEqual(validateFRPServerAddressRows(["  "]), ["invalid"])
  assert.deepEqual(validateFRPServerAddressRows(["", ""]), ["empty", "empty"])
  assert.equal(
    validateFRPServerAddresses({ ...readFRPServerForm(), connectUrls: [""] }),
    "connect"
  )
})

test("a row that only has the prefilled protocol is the untouched new row, so it reads as empty", () => {
  // 「添加」给带协议的列表预填 `tcp://`；没填内容就提交，提示和空行一样。
  assert.deepEqual(
    validateFRPServerAddressRows(["tcp://127.0.0.1:7000", "tcp://"]),
    [undefined, "empty"]
  )
  assert.deepEqual(
    validateFRPServerAddressRows(["tcp://", " kcp:// ", "tcp://"]),
    ["empty", "empty", "empty"]
  )
  // 填了一半的仍然是 invalid，不当成空行
  assert.deepEqual(
    validateFRPServerAddressRows(["tcp://127.0.0.1:7000", "tcp://host"]),
    [undefined, "invalid"]
  )
  // 唯一的一行只有协议：和空表单、清空唯一一行同一个提示
  assert.deepEqual(validateFRPServerAddressRows(["tcp://"]), ["invalid"])
  assert.equal(
    validateFRPServerAddresses({
      ...readFRPServerForm(),
      connectUrls: ["tcp://"],
    }),
    "connect"
  )
})

test("access host errors stay on the row that is wrong", () => {
  assert.deepEqual(
    validateFRPServerAccessHostRows(["edge.test", "", "0.0.0.0", "edge.test"]),
    [undefined, "empty", "invalid", "duplicate"]
  )
  // 访问主机可以为空，空行删得掉，所以单独一行为空仍是 empty
  assert.deepEqual(validateFRPServerAccessHostRows([""]), ["empty"])
})

test("the gateway address check names the list that blocks submit", () => {
  const values = {
    ...readFRPServerForm(),
    connectUrls: ["tcp://edge.test:7000"],
  }
  assert.equal(validateFRPServerAddresses(values), undefined)
  assert.equal(
    validateFRPServerAddresses({
      ...values,
      accessHosts: ["edge.test", "edge.test"],
    }),
    "access"
  )
  assert.equal(
    validateFRPServerAddresses({ ...values, accessHosts: ["0.0.0.0"] }),
    "access"
  )
})
