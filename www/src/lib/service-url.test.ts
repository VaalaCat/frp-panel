import test from "node:test"
import assert from "node:assert/strict"
import {
  readServiceAddressDraft,
  changeServiceAddressDraft,
  serviceAddressPatch,
  readServiceURLs,
  serviceAddressSuggestions,
  readServiceHTTPPort,
} from "./service-url"
import { parseAddress, formatAddress } from "./address"
import { FRPServerInfo } from "./pb/types_frp"
import { encodeConfigJson } from "./api/frp/config"
const entry = FRPServerInfo.create({
  agentId: "node",
  connectUrls: ["tcp://entry.example:7000"],
  serverConfigJson: encodeConfigJson({ vhostHTTPPort: 8080 }),
})
test("入口监听单向生成外部地址，监听端口变化不改内网端口", () => {
  const config = { type: "tcp", localPort: 3000, remotePort: 6000 }
  let draft = readServiceAddressDraft(config, entry)
  draft = changeServiceAddressDraft(draft, "listenerPort", "9000", entry)
  assert.equal(formatAddress(draft.access), "tcp://entry.example:9000")
  assert.equal(draft.target.port, "3000")
  draft = changeServiceAddressDraft(draft, "listenerProtocol", "udp", entry)
  assert.equal(formatAddress(draft.access), "udp://entry.example:9000")
  draft = changeServiceAddressDraft(draft, "listenerPort", "", entry)
  assert.equal(draft.listenerPort, "")
  assert.throws(() => serviceAddressPatch(config, draft, entry), /port/)
})

test("HTTP 监听、域名和路径共同生成外部访问，覆盖地址保持独立", () => {
  const config = { type: "tcp", localPort: 3000, remotePort: 6000 }
  let draft = readServiceAddressDraft(config, entry)
  draft = changeServiceAddressDraft(draft, "listenerProtocol", "http", entry)
  draft = changeServiceAddressDraft(draft, "domain", "app.test", entry)
  draft = changeServiceAddressDraft(draft, "routePath", "/api", entry)
  assert.equal(formatAddress(draft.access), "http://app.test:8080/api")
  const patch = serviceAddressPatch(config, draft, entry)
  const override = "https://external.test:443/public"
  assert.equal(
    readServiceURLs({ ...config, ...patch }, entry).publicURL,
    formatAddress(draft.access)
  )
  assert.equal(
    readServiceURLs({ ...config, ...patch }, entry, override).publicURL,
    override
  )
  assert.equal(patch.type, "http")
  assert.deepEqual(patch.locations, ["/api"])
})

test("自动访问地址忽略通配监听地址，使用可访问的入口地址", () => {
  const config = { type: "tcp", localPort: 3000, remotePort: 6000 }
  const server = FRPServerInfo.create({
    accessHosts: ["0.0.0.0", "::", "public.test"],
    serverConfigJson: encodeConfigJson({ bindAddr: "0.0.0.0", bindPort: 7000 }),
  })
  assert.equal(
    readServiceURLs(config, server).publicURL,
    "tcp://public.test:6000"
  )
  const unknown = FRPServerInfo.create({
    ...server,
    accessHosts: [],
    connectUrls: ["tcp://0.0.0.0:7000"],
  })
  assert.equal(readServiceURLs(config, unknown).publicURL, undefined)
  assert.equal(
    serviceAddressPatch(
      config,
      readServiceAddressDraft(config, unknown),
      unknown
    ).remotePort,
    6000
  )
})

test("HTTP 外部 TLS、入口路由和目标保留各自端口与额外配置", () => {
  const server = FRPServerInfo.create({
    connectUrls: ["tcp://entry.test:7000"],
    accessHosts: ["public.test"],
    agentId: "node",
    serverConfigJson: encodeConfigJson({
      vhostHTTPPort: 8080,
      subDomainHost: "apps.test",
    }),
  })
  const config = {
    type: "http",
    subdomain: "blog",
    locations: ["/api", "/extra"],
    localPort: 3000,
    metadatas: { keep: "value" },
  }
  const draft = readServiceAddressDraft(config, server)
  const patch = serviceAddressPatch(config, draft, server)
  assert.equal(draft.listenerPort, "8080")
  assert.equal(patch.type, "http")
  assert.equal(patch.subdomain, "blog")
  assert.equal(patch.localPort, 3000)
  assert.deepEqual(patch.locations, ["/api", "/extra"])
  assert.equal({ ...config, ...patch }.metadatas?.keep, "value")
  assert.equal(
    readServiceURLs(config, server, "https://blog.apps.test:443/api").publicURL,
    "https://blog.apps.test:443/api"
  )
  assert.equal(patch.metadatas, undefined)
})

test("额外域名、路径和 metadata 保留，公网地址建议标注来源", () => {
  const server = FRPServerInfo.create({
    ...entry,
    accessHosts: ["public.test", "0.0.0.0"],
  })
  const config = {
    type: "http",
    localPort: 3000,
    customDomains: ["old.test", "alias.test"],
    locations: ["/old", "/health"],
    metadatas: { keep: "value" },
  }
  let draft = readServiceAddressDraft(config, server)
  draft = changeServiceAddressDraft(draft, "domain", "new.test", server)
  draft = changeServiceAddressDraft(draft, "routePath", "/new", server)
  const patch = serviceAddressPatch(config, draft, server)
  assert.deepEqual(patch.customDomains, ["new.test", "alias.test"])
  assert.deepEqual(patch.locations, ["/new", "/health"])
  assert.equal({ ...config, ...patch }.metadatas?.keep, "value")
  assert.equal(
    readServiceURLs({ ...config, ...patch }, server).publicURL,
    "http://new.test:8080/new"
  )
  const hosts = serviceAddressSuggestions(server, config, "")
  assert.equal(
    hosts.some((option) => option.value === "0.0.0.0"),
    false
  )
  assert.equal(
    hosts.find((option) => option.value === "public.test")?.description,
    "service.suggestions.entry"
  )
})

test("域名方式切换保留额外别名，不把不匹配的域名猜成子域名前缀", () => {
  const server = FRPServerInfo.create({
    agentId: "node",
    serverConfigJson: encodeConfigJson({
      vhostHTTPPort: 8080,
      subDomainHost: "apps.test",
    }),
  })
  const config = {
    type: "http",
    localIP: "127.0.0.1",
    localPort: 3000,
    customDomains: ["web.apps.test", "alias.test", "other.test"],
    locations: ["/app", "/extra"],
  }
  const draft = readServiceAddressDraft(config, server)
  const subdomain = changeServiceAddressDraft(
    draft,
    "domainMode",
    "subdomain",
    server
  )
  assert.equal(subdomain.domain, "web")
  const patch = serviceAddressPatch(config, subdomain, server)
  assert.deepEqual(patch.customDomains, ["alias.test", "other.test"])
  assert.deepEqual(patch.locations, ["/app", "/extra"])
  const subConfig = {
    ...config,
    customDomains: ["alias.test", "other.test"],
    subdomain: "web",
  }
  const custom = changeServiceAddressDraft(
    readServiceAddressDraft(subConfig, server),
    "domainMode",
    "custom",
    server
  )
  assert.deepEqual(
    serviceAddressPatch(subConfig, custom, server).customDomains,
    ["web.apps.test", "alias.test", "other.test"]
  )
})

test("不匹配根域名时要求填写子域名前缀", () => {
  const server = FRPServerInfo.create({
    agentId: "node",
    serverConfigJson: encodeConfigJson({
      vhostHTTPPort: 8080,
      subDomainHost: "apps.test",
    }),
  })
  const config = {
    type: "http",
    localIP: "127.0.0.1",
    localPort: 3000,
    customDomains: ["external.test"],
  }
  const draft = readServiceAddressDraft(config, server)
  const unrelated = changeServiceAddressDraft(
    { ...draft, domain: "external.test" },
    "domainMode",
    "subdomain",
    server
  )
  assert.equal(unrelated.domain, "")
  assert.throws(() => serviceAddressPatch(config, unrelated, server), /host/)
})

test("独立公网地址用于草稿、展示和建议，不混入原生代理配置", () => {
  const config = { type: "tcp", localPort: 5432, remotePort: 6000 }
  const publicURL = "tcp://public.test:15432"
  const draft = readServiceAddressDraft(config, entry)
  assert.equal(draft.access.host, "entry.example")
  assert.equal(draft.access.port, "6000")
  assert.equal(draft.listenerPort, "6000")
  assert.equal(readServiceURLs(config, entry, publicURL).publicURL, publicURL)
  assert.equal(serviceAddressPatch(config, draft, entry).metadatas, undefined)
  assert.equal(
    serviceAddressSuggestions(entry, config, "public", publicURL)[0]?.value,
    "public.test"
  )
})

test("外部HTTPS不改入口HTTP，原生HTTPS只匹配域名，域名切换保留草稿", () => {
  const server = FRPServerInfo.create({
    ...entry,
    serverConfigJson: encodeConfigJson({
      vhostHTTPPort: 8080,
      vhostHTTPSPort: 8443,
      subDomainHost: "apps.test",
    }),
  })
  const config = {
    type: "http",
    localIP: "127.0.0.1",
    localPort: 3000,
    customDomains: ["app.test", "alias.test"],
    locations: ["/photos", "/extra"],
  }
  let draft = readServiceAddressDraft(config, server)
  assert.equal(
    readServiceURLs(config, server, "https://public.test:443/photos").publicURL,
    "https://public.test:443/photos"
  )
  assert.equal(draft.listenerProtocol, "http")
  assert.equal(serviceAddressPatch(config, draft, server).type, "http")
  assert.equal(
    serviceAddressPatch(config, draft, server).locations?.[0],
    "/photos"
  )
  draft = changeServiceAddressDraft(draft, "listenerProtocol", "https", server)
  const tls = serviceAddressPatch(config, draft, server)
  assert.equal(tls.type, "https")
  assert.ok(!tls.locations?.length)
  assert.equal(draft.listenerPort, "8443")
  draft = changeServiceAddressDraft(draft, "domain", "custom.test", server)
  draft = changeServiceAddressDraft(draft, "domainMode", "subdomain", server)
  draft = changeServiceAddressDraft(draft, "domain", "blog", server)
  draft = changeServiceAddressDraft(draft, "domainMode", "custom", server)
  assert.equal(draft.domain, "custom.test")
  draft = changeServiceAddressDraft(draft, "domainMode", "subdomain", server)
  assert.equal(draft.domain, "blog")
})

test("选择 HTTP 监听后在入口填写路由，不从外部地址隐式带入", () => {
  let draft = readServiceAddressDraft(
    { type: "tcp", localPort: 3000, remotePort: 6000 },
    entry
  )
  draft = changeServiceAddressDraft(draft, "listenerProtocol", "http", entry)
  assert.equal(draft.access.scheme, "http")
  assert.equal(draft.domain, "")
  assert.equal(draft.routePath, "")
  assert.throws(
    () => serviceAddressPatch({ type: "tcp" }, draft, entry),
    /host/
  )
  draft = changeServiceAddressDraft(draft, "domain", "public.test", entry)
  draft = changeServiceAddressDraft(draft, "routePath", "/photos", entry)
  assert.equal(formatAddress(draft.access), "http://public.test:8080/photos")
})

test("未完成协议和关闭的HTTP监听不能生成服务配置", () => {
  const config = { type: "tcp", localPort: 3000, remotePort: 6000 }
  const draft = readServiceAddressDraft(config, entry)
  assert.throws(
    () =>
      serviceAddressPatch(
        config,
        { ...draft, listenerProtocol: "h" as never },
        entry
      ),
    /protocol/
  )
  const disabled = FRPServerInfo.create({
    agentId: "node",
    serverConfigJson: encodeConfigJson({ vhostHTTPPort: 0 }),
  })
  const http = readServiceAddressDraft(
    { type: "http", localPort: 3000, customDomains: ["app.test"] },
    disabled
  )
  assert.equal(http.listenerPort, "")
  assert.throws(
    () => serviceAddressPatch(config, http, disabled),
    /httpDisabled/
  )
  // 未填完外部地址不能遮住已确定不可用的监听。
  assert.throws(
    () =>
      serviceAddressPatch(
        config,
        { ...http, access: parseAddress("") },
        disabled
      ),
    /httpDisabled/
  )
})

test("节点关闭的 HTTP 和 HTTPS 监听不回退到服务声明的端口", () => {
  const server = FRPServerInfo.create({
    agentId: "node",
    serverConfigJson: encodeConfigJson({}),
  })
  for (const type of ["http", "https"] as const) {
    const config = {
      type,
      localPort: 3000,
      customDomains: ["app.test"],
      metadatas: { "frp-panel.http-listen-port": "8443" },
    }
    assert.equal(readServiceHTTPPort(config, server), undefined)
    const draft = readServiceAddressDraft(config, server)
    assert.equal(draft.listenerPort, "")
    assert.throws(
      () =>
        serviceAddressPatch(config, { ...draft, listenerPort: "8443" }, server),
      new RegExp(`${type}Disabled`)
    )
    const external = FRPServerInfo.create({ ...server, agentId: undefined })
    assert.equal(readServiceHTTPPort(config, external), 8443)
    assert.equal(
      serviceAddressPatch(
        config,
        readServiceAddressDraft(config, external),
        external
      ).localPort,
      3000
    )
  }
})

test("切换入口监听不改写明确填写的外部协议", () => {
  const server = FRPServerInfo.create({
    ...entry,
    serverConfigJson: encodeConfigJson({ vhostHTTPSPort: 8443 }),
  })
  const config = { type: "http", localPort: 3000, customDomains: ["app.test"] }
  const draft = readServiceAddressDraft(config, server)
  const changed = changeServiceAddressDraft(
    draft,
    "listenerProtocol",
    "https",
    server
  )
  assert.equal(changed.access.scheme, "https")
  assert.equal(changed.access.port, "8443")
  assert.equal(
    readServiceURLs(
      { ...config, ...serviceAddressPatch(config, changed, server) },
      server,
      "http://public.test:80"
    ).publicURL,
    "http://public.test:80"
  )
  assert.equal(
    changeServiceAddressDraft(draft, "listenerProtocol", "h", server).access
      .scheme,
    "h"
  )
})
test("private service targets use their native transport instead of a tunnel protocol URL", () => {
  for (const [type, scheme] of [
    ["stcp", "tcp"],
    ["xtcp", "tcp"],
    ["sudp", "udp"],
  ]) {
    const urls = readServiceURLs({ type, localIP: "::1", localPort: 5432 })
    assert.equal(urls.targetURL, `${scheme}://[::1]:5432`)
    assert.equal(urls.publicURL, undefined)
  }
})
