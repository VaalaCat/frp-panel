import test from "node:test"
import assert from "node:assert/strict"
import {
  readServiceFormDraft,
  changeServiceFormDraft,
  changeServiceFormProtocol,
  evaluateServiceFormDraft,
  publicUrlSchemes,
  publicUrlIssue,
  submittedPublicUrl,
  serviceSchemes,
} from "./service-form-draft"
import { FRPConfigFormat, FRPServerInfo } from "./pb/types_frp"
import { GetFRPClientProxyResponse } from "./pb/api_frp"
import { encodeConfigJson, encodeConfigText } from "./api/frp/config"
import { changeServicePluginField } from "./service-plugin"
import {
  readServiceDraft,
  serviceAccessMode,
  serviceProtocols,
  serviceTargetScheme,
  serviceUpdateRequest,
} from "./service-config"
import type { ServiceProtocol } from "./service-config"
import { workerServiceName } from "./worker-config"
const server = FRPServerInfo.create({
  frpServerId: "entry",
  agentId: "node",
  connectUrls: ["tcp://entry.test:7000"],
  accessHosts: ["edge.test"],
  serverConfigJson: encodeConfigJson({
    bindAddr: "0.0.0.0",
    bindPort: 7000,
    vhostHTTPPort: 8080,
    vhostHTTPSPort: 8443,
    subDomainHost: "apps.test",
  }),
})
const source = JSON.stringify({
  name: "web",
  type: "tcp",
  localIP: "127.0.0.1",
  localPort: 3000,
  remotePort: 6000,
  metadatas: { keep: "yes" },
})
const privateSource = JSON.stringify({
  name: "ssh",
  type: "stcp",
  secretKey: "k",
  localIP: "127.0.0.1",
  localPort: 22,
})
const httpSource = JSON.stringify({
  name: "web",
  type: "http",
  customDomains: ["a.test"],
  locations: ["/"],
  localIP: "127.0.0.1",
  localPort: 8080,
})
test("Worker 接入允许 TCP 端口和 HTTP 路由，拒绝不兼容协议并保留输入", () => {
  const initial = readServiceFormDraft(
    JSON.stringify({
      name: "worker",
      type: "http",
      customDomains: ["worker.test"],
      plugin: { type: "unix_domain_socket", unixPath: "@worker" },
    })
  )
  const protocols = ["tcp", "http"]
  const tcp = changeServiceFormDraft(
    initial,
    "listener",
    "tcp://0.0.0.0:4090",
    server
  )
  assert.equal(evaluateServiceFormDraft(tcp, server, protocols).valid, true)
  for (const text of ["udp://0.0.0.0:4090", "https://worker.test:8443"]) {
    const draft = changeServiceFormDraft(initial, "listener", text, server)
    const view = evaluateServiceFormDraft(draft, server, protocols)
    assert.equal(view.valid, false)
    assert.equal(view.patch, undefined)
    assert.equal(view.listenerText, text)
    assert.equal(view.listenerError?.code, "address.errors.unsupportedProtocol")
  }
  assert.equal(evaluateServiceFormDraft(initial, server, protocols).valid, true)
})
test("清空和半输入监听不改变内网目标，重新输入可恢复", () => {
  let draft = readServiceFormDraft(source)
  for (const text of ["", "ht", "http:/"]) {
    draft = changeServiceFormDraft(draft, "listener", text, server)
    const view = evaluateServiceFormDraft(draft, server)
    assert.equal(view.listenerText, text)
    assert.equal(view.targetText, "tcp://127.0.0.1:3000")
    assert.equal(view.targetError, undefined)
    assert.equal(view.valid, false)
    assert.equal(view.dirty, true)
    assert.equal(view.patch, undefined)
  }
  draft = changeServiceFormDraft(
    draft,
    "listener",
    "tcp://0.0.0.0:6000",
    server
  )
  const restored = evaluateServiceFormDraft(draft, server)
  assert.equal(restored.valid, true)
  assert.equal(restored.dirty, false)
  assert.deepEqual(restored.patch, {})
})
test("错误绑定地址不阻断原文更新，修正错误无需重建输入", () => {
  let draft = readServiceFormDraft(source)
  draft = changeServiceFormDraft(draft, "listener", "", server)
  draft = changeServiceFormDraft(
    draft,
    "listener",
    "tcp://10.0.0.1:8888",
    server
  )
  const invalid = evaluateServiceFormDraft(draft, server)
  assert.equal(invalid.listenerText, "tcp://10.0.0.1:8888")
  assert.deepEqual(invalid.listenerError, {
    code: "address.controlledPart",
    field: "host",
    value: "0.0.0.0",
  })
  assert.equal(invalid.patch, undefined)
  draft = changeServiceFormDraft(
    draft,
    "listener",
    "tcp://0.0.0.0:8888",
    server
  )
  const repaired = evaluateServiceFormDraft(draft, server)
  assert.equal(repaired.listenerError, undefined)
  assert.equal(repaired.valid, true)
  assert.equal(repaired.patch?.remotePort, 8888)
  assert.equal(repaired.targetText, "tcp://127.0.0.1:3000")
  assert.equal(repaired.generated?.port, "8888")
})
test("粘贴 HTTP 路由按新协议解析域名和路径，协议候选同步受管端口", () => {
  let draft = changeServiceFormDraft(
    readServiceFormDraft(source),
    "listener",
    "http://app.test:8080/api",
    server
  )
  let view = evaluateServiceFormDraft(draft, server)
  assert.equal(view.valid, true)
  assert.equal(view.targetText, "http://127.0.0.1:3000")
  assert.deepEqual(view.patch?.customDomains, ["app.test"])
  assert.deepEqual(view.patch?.locations, ["/api"])
  assert.equal(view.patch?.remotePort, null)
  draft = changeServiceFormDraft(
    draft,
    "listener",
    "https://app.test:8080/api",
    server,
    "scheme"
  )
  view = evaluateServiceFormDraft(draft, server)
  assert.equal(view.listenerText, "https://app.test:8443")
  assert.equal(view.valid, true)
  assert.equal(view.targetText, "https://127.0.0.1:3000")
})
test("无效目标保留原文并阻止提交，恢复原值不会残留错误或 dirty", () => {
  let draft = changeServiceFormDraft(
    readServiceFormDraft(source),
    "target",
    "tcp://",
    server
  )
  assert.equal(evaluateServiceFormDraft(draft, server).patch, undefined)
  draft = changeServiceFormDraft(
    draft,
    "target",
    "tcp://127.0.0.1:3000",
    server
  )
  const view = evaluateServiceFormDraft(draft, server)
  assert.equal(view.valid, true)
  assert.equal(view.dirty, false)
})
test("入口异步加载派生监听约束，不产生用户编辑", () => {
  const http = JSON.stringify({
    type: "http",
    localPort: 3000,
    customDomains: ["app.test"],
  })
  const draft = readServiceFormDraft(http)
  assert.equal(
    evaluateServiceFormDraft(draft, server).listenerText,
    "http://app.test:8080"
  )
  assert.equal(evaluateServiceFormDraft(draft, server).dirty, false)
  const disabled = FRPServerInfo.create({
    ...server,
    serverConfigJson: encodeConfigJson({ vhostHTTPPort: 0 }),
  })
  assert.equal(
    evaluateServiceFormDraft(draft, disabled).listenerError?.code,
    "address.errors.httpDisabled"
  )
})
test("子域名切换和地址修改保留高级字段及其他路由", () => {
  const http = JSON.stringify({
    type: "http",
    localPort: 3000,
    customDomains: ["web.apps.test", "alias.test"],
    locations: ["/api", "/extra"],
    metadatas: { keep: "yes" },
  })
  let draft = changeServiceFormDraft(
    readServiceFormDraft(http),
    "domainMode",
    "subdomain",
    server
  )
  let view = evaluateServiceFormDraft(draft, server)
  assert.equal(view.listenerText, "http://web.apps.test:8080/api")
  assert.equal(view.patch?.subdomain, "web")
  assert.deepEqual(view.patch?.customDomains, ["alias.test"])
  draft = changeServiceFormDraft(
    draft,
    "listener",
    "http://other.apps.test:8080/new",
    server
  )
  view = evaluateServiceFormDraft(draft, server)
  assert.equal(view.generated?.host, "other.apps.test")
  assert.deepEqual(view.patch?.locations, ["/new", "/extra"])
  assert.deepEqual(view.fields.metadatas, { keep: "yes" })
})

test("切换子域名时空前缀保留为待输入，不生成裸域名根或抛异常", () => {
  const http = JSON.stringify({
    type: "http",
    localPort: 3000,
    customDomains: ["other.test"],
    locations: ["/app"],
  })
  const draft = changeServiceFormDraft(
    readServiceFormDraft(http),
    "domainMode",
    "subdomain",
    server
  )
  const view = evaluateServiceFormDraft(draft, server)
  assert.equal(view.listenerText, "http://:8080/app")
  assert.equal(view.valid, false)
  assert.equal(view.generated, undefined)
  assert.equal(view.patch, undefined)
  const repaired = changeServiceFormDraft(
    draft,
    "listener",
    "http://web.apps.test:8080/app",
    server
  )
  assert.equal(
    evaluateServiceFormDraft(repaired, server).patch?.subdomain,
    "web"
  )
})

test("插件目标无需内网端口，编辑监听不生成 localIP 或 localPort", () => {
  const config = JSON.stringify({
    type: "tcp",
    remotePort: 6000,
    plugin: { type: "unix_domain_socket", unixPath: "/run/app.sock" },
  })
  const draft = changeServiceFormDraft(
    readServiceFormDraft(config),
    "listener",
    "tcp://0.0.0.0:6001",
    server
  )
  const view = evaluateServiceFormDraft(draft, server)
  assert.equal(view.valid, true)
  assert.equal(view.patch?.remotePort, 6001)
  assert.equal(view.patch?.localIP, undefined)
  assert.equal(view.patch?.localPort, undefined)
  assert.deepEqual(view.fields.plugin, {
    type: "unix_domain_socket",
    unixPath: "/run/app.sock",
  })
})
test("裸子域名根不能生成空前缀补丁或导致渲染异常", () => {
  const http = JSON.stringify({
    type: "http",
    subdomain: "web",
    localPort: 3000,
  })
  const draft = changeServiceFormDraft(
    readServiceFormDraft(http),
    "listener",
    "http://.apps.test:8080",
    server
  )
  const view = evaluateServiceFormDraft(draft, server)
  assert.equal(view.valid, false)
  assert.equal(view.patch, undefined)
  assert.equal(view.generated, undefined)
})

test("HTTP 粘贴的受管端口修正后联动协议，不保留被拒绝输入的旧目标协议", () => {
  let draft = changeServiceFormDraft(
    readServiceFormDraft(source),
    "listener",
    "http://app.test:9999/api",
    server
  )
  assert.equal(
    evaluateServiceFormDraft(draft, server).targetText,
    "tcp://127.0.0.1:3000"
  )
  draft = changeServiceFormDraft(
    draft,
    "listener",
    "http://app.test:8080/api",
    server
  )
  const repaired = evaluateServiceFormDraft(draft, server)
  assert.equal(repaired.targetText, "http://127.0.0.1:3000")
  assert.equal(repaired.valid, true)
})

test("清空或半输入后选择 HTTP 协议候选，显式补齐入口端口", () => {
  for (const partial of ["", "ht", "http:/"]) {
    let draft = changeServiceFormDraft(
      readServiceFormDraft(source),
      "listener",
      partial,
      server
    )
    draft = changeServiceFormDraft(
      draft,
      "listener",
      "http://",
      server,
      "scheme"
    )
    const view = evaluateServiceFormDraft(draft, server)
    assert.equal(view.listenerText, "http://:8080")
    assert.equal(view.targetText, "http://127.0.0.1:3000")
    assert.equal(view.listenerError?.code, "address.errors.invalid")
    assert.equal(view.patch, undefined)
  }
})

test("外部入口的协议候选保留用户指定端口，选同一协议不产生编辑", () => {
  const external = FRPServerInfo.create({
    frpServerId: "external",
    connectUrls: ["tcp://entry.test:7000"],
  })
  const http = JSON.stringify({
    type: "http",
    localPort: 3000,
    customDomains: ["app.test"],
    metadatas: { "frp-panel.http-listen-port": "9000" },
  })
  const draft = readServiceFormDraft(http)
  const same = changeServiceFormDraft(
    draft,
    "listener",
    "http://app.test:9000",
    external,
    "scheme"
  )
  assert.equal(
    evaluateServiceFormDraft(same, external).listenerText,
    "http://app.test:9000"
  )
  assert.equal(evaluateServiceFormDraft(same, external).dirty, false)
  const https = changeServiceFormDraft(
    draft,
    "listener",
    "https://app.test:9000",
    external,
    "scheme"
  )
  assert.equal(
    evaluateServiceFormDraft(https, external).listenerText,
    "https://app.test:9000"
  )
  assert.equal(evaluateServiceFormDraft(https, external).valid, true)
})

test("现有插件打开不改原文，字段编辑和再次读入保留未知插件选项", () => {
  const plugin = {
    type: "https2http",
    localAddr: "127.0.0.1:8080",
    requestHeaders: { set: { "X-Source": "panel" } },
    enableHTTP2: false,
    future: { nested: [1, "keep"] },
  }
  const proxyJSON = JSON.stringify({
    name: "web",
    type: "tcp",
    remotePort: 6000,
    plugin,
    metadatas: { keep: "yes" },
  })
  const initial = readServiceFormDraft(proxyJSON)
  const opened = evaluateServiceFormDraft(initial, server)
  assert.equal(opened.valid, true)
  assert.equal(opened.dirty, false)
  assert.deepEqual(opened.patch, {})
  const editedPlugin = changeServicePluginField(
    plugin,
    "hostHeaderRewrite",
    "app.test"
  )
  const changed = changeServiceFormDraft(
    initial,
    "other",
    { plugin: editedPlugin },
    server
  )
  const view = evaluateServiceFormDraft(changed, server)
  assert.equal(view.valid, true)
  assert.deepEqual(view.patch, {
    plugin: { ...plugin, hostHeaderRewrite: "app.test" },
  })
  const savedJSON = JSON.stringify({ ...JSON.parse(proxyJSON), ...view.patch })
  const saved = evaluateServiceFormDraft(
    readServiceFormDraft(savedJSON),
    server
  )
  assert.deepEqual(saved.fields.plugin, {
    ...plugin,
    hostHeaderRewrite: "app.test",
  })
  assert.equal(saved.dirty, false)
  assert.deepEqual(saved.patch, {})
  const reverted = changeServiceFormDraft(
    changed,
    "other",
    {
      plugin: changeServicePluginField(editedPlugin, "hostHeaderRewrite", ""),
    },
    server
  )
  assert.equal(evaluateServiceFormDraft(reverted, server).dirty, false)
})

test("插件附属于代理，启停与监听修改保留内网地址和草稿", () => {
  let draft = changeServiceFormDraft(
    readServiceFormDraft(source),
    "target",
    "tcp://192.168.1.8:9090",
    server
  )
  draft = changeServiceFormDraft(draft, "pluginType", "http_proxy", server)
  let view = evaluateServiceFormDraft(draft, server)
  assert.equal(view.valid, true)
  assert.deepEqual(view.patch, {
    plugin: { type: "http_proxy" },
  })
  assert.equal(view.fields.localIP, "127.0.0.1")
  assert.equal(view.fields.localPort, 3000)
  draft = changeServiceFormDraft(
    draft,
    "listener",
    "tcp://0.0.0.0:6100",
    server
  )
  view = evaluateServiceFormDraft(draft, server)
  assert.equal(view.patch?.localIP, undefined)
  assert.equal(view.patch?.localPort, undefined)
  assert.equal(view.patch?.remotePort, 6100)
  draft = changeServiceFormDraft(draft, "pluginType", "", server)
  view = evaluateServiceFormDraft(draft, server)
  assert.equal(view.valid, true)
  assert.equal(view.targetText, "tcp://192.168.1.8:9090")
  assert.equal(view.patch?.localIP, "192.168.1.8")
  assert.equal(view.patch?.localPort, 9090)
  assert.equal(view.fields.plugin, null)
  assert.equal(view.patch?.plugin, undefined)
})

test("更换插件重置旧字段，必填校验阻止预览，停用插件恢复普通转发", () => {
  const initial = readServiceFormDraft(
    JSON.stringify({
      name: "files",
      type: "tcp",
      remotePort: 6000,
      plugin: {
        type: "socks5",
        username: "alice",
        password: "secret",
        future: "old",
      },
    })
  )
  let draft = changeServiceFormDraft(
    initial,
    "pluginType",
    "static_file",
    server
  )
  let view = evaluateServiceFormDraft(draft, server)
  assert.deepEqual(view.fields.plugin, { type: "static_file" })
  assert.equal(view.valid, false)
  assert.equal(view.patch, undefined)
  assert.equal(view.pluginErrors.localPath, "servicePlugin.errors.required")
  draft = changeServiceFormDraft(
    draft,
    "other",
    { plugin: { type: "static_file", localPath: "/srv/site" } },
    server
  )
  view = evaluateServiceFormDraft(draft, server)
  assert.equal(view.valid, true)
  assert.deepEqual(view.patch?.plugin, {
    type: "static_file",
    localPath: "/srv/site",
  })
  draft = changeServiceFormDraft(draft, "pluginType", "", server)
  assert.equal(evaluateServiceFormDraft(draft, server).valid, false)
  draft = changeServiceFormDraft(
    draft,
    "target",
    "tcp://127.0.0.1:8080",
    server
  )
  view = evaluateServiceFormDraft(draft, server)
  assert.equal(view.valid, true)
  assert.deepEqual(view.patch, {
    plugin: null,
    localIP: "127.0.0.1",
    localPort: 8080,
  })
})

test("插件地址与证书成对校验参与提交，IPv6 和默认端口仍受支持", () => {
  const initial = readServiceFormDraft(source)
  for (const type of ["http2https", "https2http", "https2https"]) {
    let draft = changeServiceFormDraft(initial, "pluginType", type, server)
    assert.equal(
      evaluateServiceFormDraft(draft, server).pluginErrors.localAddr,
      "servicePlugin.errors.required"
    )
    for (const localAddr of ["[::1]:8080", "localhost"]) {
      draft = changeServiceFormDraft(
        draft,
        "other",
        { plugin: { type, localAddr } },
        server
      )
      assert.equal(evaluateServiceFormDraft(draft, server).valid, true)
    }
    for (const localAddr of [
      "https://localhost:8080",
      "localhost:70000",
      "localhost/path",
    ]) {
      draft = changeServiceFormDraft(
        draft,
        "other",
        { plugin: { type, localAddr } },
        server
      )
      const view = evaluateServiceFormDraft(draft, server)
      assert.equal(view.valid, false)
      assert.equal(view.patch, undefined)
      assert.equal(view.pluginErrors.localAddr, "servicePlugin.errors.address")
    }
    if (type !== "http2https") {
      draft = changeServiceFormDraft(
        draft,
        "other",
        {
          plugin: {
            type,
            localAddr: "localhost:8080",
            crtPath: "/srv/cert.pem",
          },
        },
        server
      )
      assert.equal(
        evaluateServiceFormDraft(draft, server).pluginErrors.keyPath,
        "servicePlugin.errors.certificatePair"
      )
      draft = changeServiceFormDraft(
        draft,
        "other",
        {
          plugin: {
            type,
            localAddr: "localhost:8080",
            crtPath: "/srv/cert.pem",
            keyPath: "/srv/key.pem",
          },
        },
        server
      )
      assert.equal(evaluateServiceFormDraft(draft, server).valid, true)
    }
  }
})

test("UDP 插件不参与可提交补丁，Worker 固定目标保留可信插件", () => {
  let draft = changeServiceFormDraft(
    readServiceFormDraft(source),
    "pluginType",
    "unix_domain_socket",
    server
  )
  assert.equal(
    evaluateServiceFormDraft(draft, server).pluginErrors.unixPath,
    "servicePlugin.errors.required"
  )
  draft = changeServiceFormDraft(
    draft,
    "other",
    { plugin: { type: "unix_domain_socket", unixPath: "@worker" } },
    server
  )
  draft = changeServiceFormDraft(
    draft,
    "listener",
    "udp://0.0.0.0:6000",
    server
  )
  const invalid = evaluateServiceFormDraft(draft, server)
  assert.equal(invalid.valid, false)
  assert.equal(invalid.pluginErrors.type, "servicePlugin.errors.udp")
  assert.equal(invalid.patch, undefined)
  const trusted = readServiceFormDraft(
    JSON.stringify({
      name: "worker",
      type: "tcp",
      remotePort: 6000,
      plugin: {
        type: "unix_domain_socket",
        unixPath: "@worker",
        trusted: true,
      },
    })
  )
  const moved = changeServiceFormDraft(
    trusted,
    "listener",
    "tcp://0.0.0.0:6100",
    server
  )
  const worker = evaluateServiceFormDraft(moved, server, ["tcp", "http"], true)
  assert.equal(worker.valid, true)
  assert.deepEqual(worker.pluginErrors, {})
  assert.deepEqual(worker.patch, { remotePort: 6100 })
  assert.deepEqual(worker.fields.plugin, {
    type: "unix_domain_socket",
    unixPath: "@worker",
    trusted: true,
  })
})

test("HTTP 访问认证保存在代理根级，与插件认证和内网目标独立", () => {
  const plugin = {
    type: "http_proxy",
    httpUser: "proxy-user",
    httpPassword: "proxy-password",
  }
  const initial = readServiceFormDraft(
    JSON.stringify({
      name: "protected-site",
      type: "http",
      customDomains: ["site.test"],
      localIP: "127.0.0.1",
      localPort: 8080,
      plugin,
    })
  )
  const draft = changeServiceFormDraft(
    initial,
    "other",
    {
      httpUser: "site-user",
      httpPassword: "site-password",
    },
    server
  )
  const view = evaluateServiceFormDraft(draft, server)
  assert.equal(view.valid, true)
  assert.deepEqual(view.patch, {
    httpUser: "site-user",
    httpPassword: "site-password",
  })
  assert.deepEqual(view.fields.plugin, plugin)
  const saved = readServiceFormDraft(
    JSON.stringify({ ...view.fields, ...view.patch })
  )
  const disabled = changeServiceFormDraft(
    saved,
    "other",
    { httpUser: null, httpPassword: null },
    server
  )
  assert.deepEqual(evaluateServiceFormDraft(disabled, server).patch, {
    httpUser: null,
    httpPassword: null,
  })
  assert.deepEqual(
    evaluateServiceFormDraft(disabled, server).fields.plugin,
    plugin
  )
})

test("public URL schemes follow the service protocol", () => {
  assert.deepEqual(publicUrlSchemes("tcp"), ["tcp"])
  assert.deepEqual(publicUrlSchemes("https"), ["http", "https"])
  assert.deepEqual(publicUrlSchemes("udp"), ["udp"])
  assert.deepEqual(publicUrlSchemes("http"), ["http", "https"])
  assert.deepEqual(publicUrlSchemes(""), serviceSchemes)
})

test("public URL must match the service protocol", () => {
  assert.equal(
    publicUrlIssue("tcp", "http://a:80"),
    "address.errors.publicProtocol"
  )
  assert.equal(publicUrlIssue("", "ftp://a:21"), "address.errors.protocol")
  assert.equal(publicUrlIssue("http", "https://a:443"), undefined)
  assert.equal(publicUrlIssue("udp", "udp://a:53"), undefined)
})

test("提交的公网地址按最终协议决定，私有和 TCPMUX 不带地址", () => {
  assert.equal(submittedPublicUrl("tcp", "tcp://a:6000"), "tcp://a:6000")
  assert.equal(submittedPublicUrl("http", "http://a"), "http://a")
  assert.equal(submittedPublicUrl("", "http://a"), "http://a")
  for (const type of ["tcpmux", "stcp", "xtcp", "sudp"])
    assert.equal(submittedPublicUrl(type, "tcp://a:6000"), "")
})

test("输入密钥后又清空，没有密钥的私有服务回到未修改", () => {
  let draft = readServiceFormDraft(
    JSON.stringify({
      name: "vault",
      type: "stcp",
      localIP: "127.0.0.1",
      localPort: 22,
    })
  )
  draft = changeServiceFormDraft(draft, "other", { secretKey: "k" }, server)
  assert.equal(
    evaluateServiceFormDraft(draft, server, serviceProtocols).dirty,
    true
  )
  draft = changeServiceFormDraft(draft, "other", { secretKey: "" }, server)
  const cleared = evaluateServiceFormDraft(draft, server, serviceProtocols)
  assert.equal(cleared.dirty, false)
  assert.deepEqual(cleared.patch, {})
})

test("private protocols skip the gateway listener and keep the secret key", () => {
  const opened = evaluateServiceFormDraft(
    readServiceFormDraft(privateSource),
    server,
    serviceProtocols
  )
  assert.equal(opened.protocol, "stcp")
  assert.equal(opened.accessMode, "private")
  assert.equal(opened.listenerError, undefined)
  assert.equal(opened.generated, undefined)
  assert.equal(opened.valid, true)
  assert.equal(opened.dirty, false)
  assert.equal(opened.fields.secretKey, "k")
  assert.equal(opened.targetText, "tcp://127.0.0.1:22")
  let draft = changeServiceFormDraft(
    readServiceFormDraft(source),
    "protocol",
    "stcp",
    server
  )
  draft = changeServiceFormDraft(draft, "other", { secretKey: "k2" }, server)
  const view = evaluateServiceFormDraft(draft, server, serviceProtocols)
  assert.equal(view.protocol, "stcp")
  assert.equal(view.valid, true)
  assert.deepEqual(view.patch, {
    type: "stcp",
    remotePort: null,
    secretKey: "k2",
  })
})

test("switching from a private protocol back to TCP needs a listener port and drops the secret key", () => {
  let draft = changeServiceFormDraft(
    readServiceFormDraft(privateSource),
    "protocol",
    "tcp",
    server
  )
  let view = evaluateServiceFormDraft(draft, server, serviceProtocols)
  assert.equal(view.protocol, "tcp")
  assert.equal(view.accessMode, "address")
  assert.ok(view.listenerError)
  assert.equal(view.valid, false)
  draft = changeServiceFormDraft(
    draft,
    "listener",
    "tcp://0.0.0.0:6000",
    server
  )
  view = evaluateServiceFormDraft(draft, server, serviceProtocols)
  assert.equal(view.valid, true)
  assert.deepEqual(view.patch, {
    type: "tcp",
    secretKey: null,
    remotePort: 6000,
  })
})

test("TCPMUX keeps domains, sets the HTTP CONNECT multiplexer and has no listener", () => {
  const draft = changeServiceFormDraft(
    readServiceFormDraft(httpSource),
    "protocol",
    "tcpmux",
    server
  )
  const view = evaluateServiceFormDraft(draft, server, serviceProtocols)
  assert.equal(view.accessMode, "tcpmux")
  assert.equal(view.listenerError, undefined)
  assert.equal(view.valid, true)
  assert.deepEqual(view.patch, {
    type: "tcpmux",
    multiplexer: "httpconnect",
    locations: null,
  })
  assert.deepEqual(view.fields.customDomains, ["a.test"])
  assert.equal(view.targetText, "tcp://127.0.0.1:8080")
})

test("private and TCPMUX services have no public address", () => {
  assert.deepEqual(publicUrlSchemes("stcp"), [])
  assert.deepEqual(publicUrlSchemes("tcpmux"), [])
  assert.deepEqual(publicUrlSchemes(""), serviceSchemes)
  assert.equal(publicUrlIssue("stcp", ""), undefined)
  assert.equal(
    publicUrlIssue("sudp", "udp://a:53"),
    "address.errors.publicProtocol"
  )
  assert.deepEqual(["tcp", "xtcp", "tcpmux"].map(serviceAccessMode), [
    "address",
    "private",
    "tcpmux",
  ])
  assert.deepEqual(["sudp", "xtcp", "https"].map(serviceTargetScheme), [
    "udp",
    "tcp",
    "https",
  ])
})

test("switching away and back restores the saved fields of the original protocol", () => {
  const through = (sourceJSON: string, ...protocols: ServiceProtocol[]) => {
    const draft = protocols.reduce(
      (current, next) =>
        changeServiceFormDraft(current, "protocol", next, server),
      readServiceFormDraft(sourceJSON)
    )
    return evaluateServiceFormDraft(draft, server, serviceProtocols)
  }
  const web = through(httpSource, "stcp", "http")
  assert.equal(web.listenerError, undefined)
  assert.equal(web.listenerText, "http://a.test:8080/")
  assert.deepEqual(web.fields.customDomains, ["a.test"])
  assert.deepEqual(web.fields.locations, ["/"])
  assert.equal(web.valid, true)
  assert.equal(web.dirty, false)
  assert.deepEqual(web.patch, {})
  const multiplexed = through(httpSource, "tcpmux", "http")
  assert.equal(multiplexed.dirty, false)
  assert.deepEqual(multiplexed.patch, {})
  const port = through(source, "stcp", "tcp")
  assert.equal(port.listenerError, undefined)
  assert.equal(port.fields.remotePort, 6000)
  assert.equal(port.dirty, false)
  assert.deepEqual(port.patch, {})
  const secret = through(privateSource, "tcpmux", "stcp")
  assert.equal(secret.fields.secretKey, "k")
  assert.equal(secret.dirty, false)
  assert.deepEqual(secret.patch, {})
})

test("leaving for a private protocol clears what the saved type owned, not what the listener draft showed", () => {
  let draft = changeServiceFormDraft(
    readServiceFormDraft(source),
    "listener",
    "http://z.test:8080/p",
    server
  )
  draft = changeServiceFormDraft(draft, "protocol", "stcp", server)
  const view = evaluateServiceFormDraft(draft, server, serviceProtocols)
  assert.equal(view.accessMode, "private")
  assert.deepEqual(view.patch, { type: "stcp", remotePort: null })
})

test("an edited target follows the new protocol's transport", () => {
  const sudp = JSON.stringify({
    name: "dns",
    type: "sudp",
    secretKey: "k",
    localIP: "127.0.0.1",
    localPort: 53,
  })
  let draft = changeServiceFormDraft(
    readServiceFormDraft(sudp),
    "target",
    "udp://10.0.0.1:99",
    server
  )
  draft = changeServiceFormDraft(draft, "protocol", "tcp", server)
  const view = evaluateServiceFormDraft(draft, server, serviceProtocols)
  assert.equal(view.targetText, "tcp://10.0.0.1:99")
  assert.equal(view.targetError, undefined)
})

test("switching to a private protocol and back keeps the saved public address override", () => {
  const response = GetFRPClientProxyResponse.create({
    version: 2n,
    client: { frpClientId: "client", agentId: "node", frpServerId: "entry" },
    proxy: {
      frpClientProxyId: "service",
      frpClientId: "client",
      publicUrl: "tcp://pub.example.test:6000",
      rawConfig: encodeConfigText(
        "[[proxies]]\nname='web'\ntype='tcp'\nlocalIP='127.0.0.1'\nlocalPort=3000\nremotePort=6000\n"
      ),
      configFormat: FRPConfigFormat.FRP_CONFIG_FORMAT_TOML,
    },
  })
  const saved = readServiceDraft(response)
  const through = (...protocols: ServiceProtocol[]) => {
    const draft = protocols.reduce(
      (current, next) =>
        changeServiceFormDraft(current, "protocol", next, server),
      readServiceFormDraft(source)
    )
    const view = evaluateServiceFormDraft(draft, server, serviceProtocols)
    // 编辑器提交时按最终协议决定公网地址；切换过程不改草稿里的地址。
    const request = serviceUpdateRequest(response, {
      ...saved,
      publicUrl: submittedPublicUrl(view.protocol, saved.publicUrl),
    })
    return { view, request }
  }
  const back = through("stcp", "tcp")
  assert.equal(back.view.dirty, false)
  assert.equal(back.request.publicUrl, undefined)
  // 最终停在私有协议时，保存的地址才随协议一起去掉。
  assert.equal(through("stcp").request.publicUrl, "")
  assert.equal(through("tcpmux", "tcp").request.publicUrl, undefined)
})

test("a worker service's default name follows the selected protocol until the name is edited", () => {
  const defaultName = (protocol: ServiceProtocol) =>
    workerServiceName("api", protocol)
  const published = JSON.stringify({
    name: defaultName("http"),
    type: "http",
    locations: ["/"],
    plugin: { type: "unix_domain_socket", unixPath: "@worker" },
  })
  const name = (draft: ReturnType<typeof readServiceFormDraft>) =>
    evaluateServiceFormDraft(draft, server, ["tcp", "http"], true).fields.name
  const tcp = changeServiceFormProtocol(
    readServiceFormDraft(published),
    "tcp",
    server,
    defaultName
  )
  assert.equal(name(tcp), "api-tcp")
  // 换回来名称也回来，草稿和保存的一样，不算修改
  const http = changeServiceFormProtocol(tcp, "http", server, defaultName)
  assert.equal(name(http), "api-http")
  assert.equal(
    evaluateServiceFormDraft(http, server, ["tcp", "http"], true).dirty,
    false
  )
  // 名称改过就不再跟随
  const renamed = changeServiceFormProtocol(
    changeServiceFormDraft(
      readServiceFormDraft(published),
      "other",
      { name: "mine" },
      server
    ),
    "tcp",
    server,
    defaultName
  )
  assert.equal(name(renamed), "mine")
  // 普通服务没有默认名
  assert.equal(
    name(
      changeServiceFormProtocol(readServiceFormDraft(source), "udp", server)
    ),
    "web"
  )
})
