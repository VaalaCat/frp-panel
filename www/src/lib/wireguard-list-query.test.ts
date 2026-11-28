import test from "node:test"
import assert from "node:assert/strict"
import {
  readConnectionListQuery,
  readInterfaceListQuery,
  writeConnectionListQuery,
  writeInterfaceListQuery,
} from "./wireguard-list-query"

test("connection filters default to all sources and round-trip", () => {
  const empty = readConnectionListQuery(new URLSearchParams(), "connection.")
  assert.equal(empty.source, "all")
  assert.equal(empty.kind, "all")
  assert.equal(empty.node, 0)
  assert.equal(empty.page, 1)

  // 筛选变化会让页码回到 1，所以先写筛选，再在已有筛选上翻页
  const filtered = writeConnectionListQuery(
    new URLSearchParams("id=n1&tab=connections&connection.page=5"),
    { ...empty, source: "manual", node: 7, page: 5 },
    "connection."
  )
  assert.equal(filtered.has("connection.page"), false)
  const written = writeConnectionListQuery(
    filtered,
    { ...readConnectionListQuery(filtered, "connection."), page: 2 },
    "connection."
  )
  assert.equal(written.get("connection.source"), "manual")
  assert.equal(written.get("connection.node"), "7")
  assert.equal(written.get("connection.page"), "2")
  assert.equal(written.get("connection.kind"), null)
  assert.equal(written.get("id"), "n1")
  assert.deepEqual(readConnectionListQuery(written, "connection."), {
    ...empty,
    source: "manual",
    node: 7,
    page: 2,
  })
})

test("invalid connection filter values fall back to defaults", () => {
  const bogus = readConnectionListQuery(
    new URLSearchParams(
      "connection.source=bogus&connection.kind=x&connection.node=-1"
    ),
    "connection."
  )
  assert.equal(bogus.source, "all")
  assert.equal(bogus.kind, "all")
  assert.equal(bogus.node, 0)
  assert.equal(
    readConnectionListQuery(
      new URLSearchParams("connection.node=abc"),
      "connection."
    ).node,
    0
  )
})

test("changing a filter resets the page and keeps sort", () => {
  const params = new URLSearchParams(
    "connection.page=3&connection.sort=local&connection.order=desc&connection.keyword=a"
  )
  const query = readConnectionListQuery(params, "connection.")
  assert.equal(query.page, 3)
  assert.deepEqual(query.sort, { field: "local", desc: true })

  const filtered = writeConnectionListQuery(
    params,
    { ...query, source: "manual" },
    "connection."
  )
  assert.equal(filtered.get("connection.page"), null)
  assert.equal(filtered.get("connection.sort"), "local")
  assert.equal(filtered.get("connection.order"), "desc")
  assert.equal(filtered.get("connection.source"), "manual")

  // 筛选没变时页码保留
  const paged = writeConnectionListQuery(
    params,
    { ...query, page: 4 },
    "connection."
  )
  assert.equal(paged.get("connection.page"), "4")
  // 节点、类型、关键字变化同样回到第 1 页
  for (const change of [
    { node: 9 },
    { kind: "external" as const },
    { keyword: "b" },
  ])
    assert.equal(
      writeConnectionListQuery(
        params,
        { ...query, ...change },
        "connection."
      ).get("connection.page"),
      null
    )
})

test("interface kind filter round-trips under its prefix", () => {
  const params = new URLSearchParams("tab=interfaces&connection.kind=managed")
  const query = readInterfaceListQuery(params, "interface.")
  assert.equal(query.kind, "all")
  const written = writeInterfaceListQuery(
    params,
    { ...query, kind: "external" },
    "interface."
  )
  assert.equal(written.get("interface.kind"), "external")
  assert.equal(written.get("connection.kind"), "managed")
  assert.equal(readInterfaceListQuery(written, "interface.").kind, "external")
  assert.equal(
    readInterfaceListQuery(
      new URLSearchParams("interface.kind=bogus"),
      "interface."
    ).kind,
    "all"
  )
  const cleared = writeInterfaceListQuery(
    written,
    { ...readInterfaceListQuery(written, "interface."), kind: "all" },
    "interface."
  )
  assert.equal(cleared.has("interface.kind"), false)
})

test("interface sort only accepts the name column", () => {
  const query = readInterfaceListQuery(
    new URLSearchParams(
      "interface.sort=name&interface.order=desc&interface.page=2"
    ),
    "interface."
  )
  assert.deepEqual(query.sort, { field: "name", desc: true })
  assert.equal(
    readInterfaceListQuery(
      new URLSearchParams("interface.sort=local"),
      "interface."
    ).sort,
    undefined
  )
  // 排序保留，筛选变化回到第 1 页
  const written = writeInterfaceListQuery(
    new URLSearchParams(
      "interface.sort=name&interface.order=desc&interface.page=2"
    ),
    { ...query, kind: "managed" },
    "interface."
  )
  assert.equal(written.get("interface.page"), null)
  assert.equal(written.get("interface.sort"), "name")
  assert.equal(written.get("interface.order"), "desc")
})

test("sort=local ascending is the default order of the connection list", () => {
  const read = (query: string) =>
    readConnectionListQuery(new URLSearchParams(query), "connection.").sort
  assert.equal(read("connection.sort=local"), undefined)
  assert.deepEqual(read("connection.sort=local&connection.order=desc"), {
    field: "local",
    desc: true,
  })
  assert.deepEqual(read("connection.sort=peer"), { field: "peer", desc: false })
  // name 不是连接列表的排序列
  assert.equal(read("connection.sort=name&connection.order=desc"), undefined)
})
