import assert from "node:assert/strict"
import test from "node:test"
import { encodeConfigJson } from "./api/frp/config"
import {
  FRPClientInfo,
  FRPClientProxyInfo,
  FRPClientVisitorInfo,
  FRPConfigMode,
} from "./pb/types_frp"
import {
  connectorProxiesPath,
  filterFRPVisitorRows,
  newVisitorConfig,
  readFRPVisitorAddress,
  resolveFRPVisitorTarget,
  visitorEditorPath,
} from "./frp-visitor"

test("private access resolves the service by gateway, namespace and protocol, retaining ambiguous targets", () => {
  const client = (id: string, gateway: string, user: string) =>
    FRPClientInfo.create({
      frpClientId: id,
      frpServerId: gateway,
      configMode: FRPConfigMode.FRP_CONFIG_MODE_STRUCTURED,
      commonConfigJson: encodeConfigJson({ user }),
    })
  const clients = [
    client("access", "entry", "alice"),
    client("provider", "entry", "bob"),
    client("other-entry", "elsewhere", "bob"),
    client("other-user", "entry", "carol"),
  ]
  const service = (id: string, owner: string, protocol = "stcp") =>
    FRPClientProxyInfo.create({
      frpClientProxyId: id,
      frpClientId: owner,
      name: "database",
      proxyType: protocol,
    })
  const target = service("database", "provider")
  const services = [
    target,
    service("other-entry", "other-entry"),
    service("other-user", "other-user"),
    service("other-protocol", "provider", "xtcp"),
  ]
  const visitor = FRPClientVisitorInfo.create({
    visitorType: "stcp",
    typedConfigJson: encodeConfigJson({
      serverName: "database",
      serverUser: "bob",
      bindAddr: "::1",
      bindPort: 9000,
    }),
  })
  assert.equal(
    resolveFRPVisitorTarget(visitor, clients[0], services, clients),
    target
  )
  assert.equal(readFRPVisitorAddress(visitor), "tcp://[::1]:9000")
  assert.equal(
    resolveFRPVisitorTarget(
      visitor,
      clients[0],
      [...services, service("duplicate", "provider")],
      clients
    ),
    undefined
  )
  assert.equal(
    resolveFRPVisitorTarget(
      visitor,
      FRPClientInfo.create({ ...clients[0], frpServerId: undefined }),
      services,
      clients
    ),
    undefined
  )
  const sameUser = FRPClientVisitorInfo.create({
    ...visitor,
    typedConfigJson: encodeConfigJson({ serverName: "database", bindPort: -1 }),
  })
  assert.equal(
    resolveFRPVisitorTarget(sameUser, clients[0], services, clients),
    undefined
  )
  assert.equal(readFRPVisitorAddress(sameUser), undefined)
  assert.equal(
    resolveFRPVisitorTarget(visitor, clients[0], services, [
      clients[0],
      FRPClientInfo.create({
        ...clients[1],
        configMode: FRPConfigMode.FRP_CONFIG_MODE_RAW,
      }),
    ]),
    undefined
  )
  assert.equal(
    resolveFRPVisitorTarget(
      visitor,
      clients[0],
      [...services, service("unknown-owner", "missing")],
      clients
    ),
    undefined
  )
})

test("visitor editor paths open the owning connector and keep the current page as the way back", () => {
  const nodePage = { pathname: "/agents/detail", search: "?id=a&type=visitors" }
  const returnTo = "%2Fagents%2Fdetail%3Fid%3Da%26type%3Dvisitors"
  assert.equal(
    visitorEditorPath(nodePage, "c1", "v1"),
    `/frp/clients/detail?id=c1&tab=proxies&visitorId=v1&returnTo=${returnTo}`
  )
  assert.equal(
    visitorEditorPath(nodePage, "c1"),
    `/frp/clients/detail?id=c1&tab=proxies&createVisitor=true&returnTo=${returnTo}`
  )

  // 已在这个连接器的详情页：只改参数，不叠第二个 returnTo
  const own = new URL(
    visitorEditorPath(
      {
        pathname: "/frp/clients/detail",
        search: "?id=c1&tab=overview&returnTo=%2Fagents&visitor.page=2",
      },
      "c1",
      "v1"
    ),
    "https://local.invalid"
  )
  assert.equal(own.pathname, "/frp/clients/detail")
  assert.deepEqual(
    [...own.searchParams].sort(([a], [b]) => a.localeCompare(b)),
    [
      ["id", "c1"],
      ["returnTo", "/agents"],
      ["tab", "proxies"],
      ["visitor.page", "2"],
      ["visitorId", "v1"],
    ]
  )

  // 编辑和新增互相替换，不会同时带两个参数
  const create = new URL(
    visitorEditorPath(
      { pathname: "/frp/clients/detail", search: "?id=c1&visitorId=v1" },
      "c1"
    ),
    "https://local.invalid"
  )
  assert.equal(create.searchParams.get("createVisitor"), "true")
  assert.equal(create.searchParams.has("visitorId"), false)

  // 在另一个连接器的详情页：回到那个连接器
  assert.equal(
    visitorEditorPath(
      { pathname: "/frp/clients/detail", search: "?id=c2&tab=settings" },
      "c1",
      "v1"
    ),
    `/frp/clients/detail?id=c1&tab=proxies&visitorId=v1&returnTo=${encodeURIComponent("/frp/clients/detail?id=c2&tab=settings")}`
  )
})

test("the connector services tab keeps the current page's way back and never stacks a second one", () => {
  // 在别的页面：进入连接器的服务页签，当前页面是返回地址
  assert.equal(
    connectorProxiesPath({ pathname: "/agents/detail", search: "?id=a" }, "c1"),
    "/frp/clients/detail?id=c1&tab=proxies&returnTo=%2Fagents%2Fdetail%3Fid%3Da"
  )
  // 已在这个连接器的详情页：只把 tab 换成 proxies，其余参数原样保留
  assert.equal(
    connectorProxiesPath(
      {
        pathname: "/frp/clients/detail",
        search: "?id=c1&tab=overview&returnTo=%2Fagents&visitor.page=2",
      },
      "c1"
    ),
    "/frp/clients/detail?id=c1&tab=proxies&returnTo=%2Fagents&visitor.page=2"
  )
  // 在另一个连接器的详情页：回到那个连接器
  assert.equal(
    connectorProxiesPath(
      { pathname: "/frp/clients/detail", search: "?id=c2&tab=settings" },
      "c1"
    ),
    `/frp/clients/detail?id=c1&tab=proxies&returnTo=${encodeURIComponent("/frp/clients/detail?id=c2&tab=settings")}`
  )
})

test("visitor rows filter by name, protocol and connector", () => {
  const row = (clientId: string, name: string, visitorType: string) => ({
    client: FRPClientInfo.create({ frpClientId: clientId }),
    visitor: FRPClientVisitorInfo.create({ name, visitorType }),
  })
  const rows = [
    row("c1", "DB-Access", "stcp"),
    row("c1", "web", "xtcp"),
    row("c2", "db-backup", "stcp"),
  ]
  const names = (filters: Parameters<typeof filterFRPVisitorRows>[1]) =>
    filterFRPVisitorRows(rows, filters).map(({ visitor }) => visitor.name)
  assert.deepEqual(names({ keyword: "db", protocol: "", clientId: "" }), [
    "DB-Access",
    "db-backup",
  ])
  assert.deepEqual(names({ keyword: "", protocol: "stcp", clientId: "c1" }), [
    "DB-Access",
  ])
  assert.deepEqual(names({ keyword: "", protocol: "", clientId: "" }), [
    "DB-Access",
    "web",
    "db-backup",
  ])
})

test("adding a visitor from a service starts from the service's protocol and name", () => {
  const servicePage = {
    pathname: "/services/detail",
    search: "?id=s1",
  }
  const returnTo = "%2Fservices%2Fdetail%3Fid%3Ds1"
  assert.equal(
    visitorEditorPath(servicePage, "c1", undefined, {
      visitorType: "sudp",
      serverName: "dns",
    }),
    `/frp/clients/detail?id=c1&tab=proxies&createVisitor=true&visitorType=sudp&serverName=dns&returnTo=${returnTo}`
  )
  // 没有初值时和以前一样
  assert.equal(
    visitorEditorPath(servicePage, "c1"),
    `/frp/clients/detail?id=c1&tab=proxies&createVisitor=true&returnTo=${returnTo}`
  )
  // 编辑已有访问者不带初值；已在这个连接器页时旧的初值也被去掉
  const edit = new URL(
    visitorEditorPath(
      {
        pathname: "/frp/clients/detail",
        search: "?id=c1&createVisitor=true&visitorType=sudp&serverName=dns",
      },
      "c1",
      "v1",
      { visitorType: "sudp", serverName: "dns" }
    ),
    "https://local.invalid"
  )
  assert.equal(edit.searchParams.get("visitorId"), "v1")
  for (const key of ["createVisitor", "visitorType", "serverName"])
    assert.equal(edit.searchParams.has(key), false)

  assert.deepEqual(
    newVisitorConfig({ visitorType: "sudp", serverName: "dns" }),
    {
      name: "",
      type: "sudp",
      serverName: "dns",
      secretKey: "",
      bindAddr: "127.0.0.1",
      bindPort: 9000,
    }
  )
  // 不是访问者协议（链接被改过）或没有初值：回到默认
  assert.equal(newVisitorConfig({ visitorType: "tcp" }).type, "stcp")
  assert.equal(
    newVisitorConfig({ visitorType: null, serverName: null }).type,
    "stcp"
  )
  assert.equal(newVisitorConfig().serverName, "")
})
