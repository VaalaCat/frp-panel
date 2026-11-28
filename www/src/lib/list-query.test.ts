import assert from "node:assert/strict"
import { test } from "node:test"
import {
  clampListPage,
  defaultListSort,
  getListPageCount,
  listSortFields,
  nextListSort,
  readListQuery,
  sortListRows,
  writeListQuery,
} from "./list-query"

test("list URLs recover valid queries and normalize unsupported pagination", () => {
  assert.deepEqual(readListQuery(new URLSearchParams("page=1.5&pageSize=30")), {
    page: 1,
    pageSize: 20,
    keyword: "",
  })
  assert.equal(readListQuery(new URLSearchParams("page=2147483648")).page, 1)
  assert.equal(readListQuery(new URLSearchParams("page=-2")).page, 1)
  const params = new URLSearchParams(
    "tab=all&page=7&pageSize=50&keyword=edge+node"
  )
  const query = readListQuery(params)
  assert.deepEqual(query, { page: 7, pageSize: 50, keyword: "edge node" })
  const updated = writeListQuery(params, { ...query, page: 1, keyword: "" })
  assert.equal(updated.get("tab"), "all")
  assert.equal(updated.has("keyword"), false)
  assert.equal(updated.has("page"), false)
  assert.equal(params.get("page"), "7")
  assert.deepEqual(readListQuery(writeListQuery(params, query)), query)
})

test("page counts remain exact above safe integers and empty lists have a usable first page", () => {
  assert.equal(getListPageCount(0n, 20), 1n)
  assert.equal(getListPageCount(21n, 20), 2n)
  assert.equal(getListPageCount(9007199254740993n, 20), 450359962737050n)
})

test("两个FRP页签独立查询且保留详情身份", () => {
  const params = new URLSearchParams(
    "id=node&tab=instances&client.keyword=home&server.page=2"
  )
  const next = writeListQuery(
    params,
    { page: 3, pageSize: 50, keyword: "edge" },
    "server."
  )
  assert.equal(readListQuery(next, "client.").keyword, "home")
  assert.equal(readListQuery(next, "server.").page, 3)
  assert.equal(next.get("id"), "node")
})

test("sort params round-trip and the default sort is not written", () => {
  const params = new URLSearchParams("sort=name&order=desc")
  const query = readListQuery(params, "", ["name"])
  assert.deepEqual(query.sort, { field: "name", desc: true })
  assert.deepEqual(
    readListQuery(new URLSearchParams("sort=last_seen"), "", [
      "name",
      "last_seen",
    ]).sort,
    { field: "last_seen", desc: false }
  )
  const cleared = writeListQuery(params, { ...query, sort: undefined })
  assert.equal(cleared.has("sort"), false)
  assert.equal(cleared.has("order"), false)
  const ascending = writeListQuery(new URLSearchParams(), {
    ...query,
    sort: { field: "last_seen", desc: false },
  })
  assert.equal(ascending.get("sort"), "last_seen")
  assert.equal(ascending.has("order"), false)
  assert.equal(
    writeListQuery(new URLSearchParams(), query).get("order"),
    "desc"
  )
})

test("unsupported sort params fall back to the default order", () => {
  assert.equal(
    readListQuery(new URLSearchParams("sort=secret&order=desc"), "", ["name"])
      .sort,
    undefined
  )
  assert.deepEqual(
    readListQuery(new URLSearchParams("sort=node&order=up"), "", [
      "name",
      "node",
    ]).sort,
    { field: "node", desc: false }
  )
  // 名称升序就是默认排序，不当作单独的排序
  assert.equal(
    readListQuery(new URLSearchParams("sort=name&order=up"), "", ["name"]).sort,
    undefined
  )
  assert.equal(
    readListQuery(new URLSearchParams("sort=name"), "", ["name"]).sort,
    undefined
  )
  assert.equal(readListQuery(new URLSearchParams("sort=name")).sort, undefined)
  assert.equal("sort" in readListQuery(new URLSearchParams("sort=name")), false)
})

test("sort survives page changes and stays inside its prefix", () => {
  const params = new URLSearchParams(
    "client.sort=name&client.order=desc&server.sort=node"
  )
  const next = writeListQuery(
    params,
    { ...readListQuery(params, "client.", ["name"]), page: 2 },
    "client."
  )
  assert.equal(next.get("client.sort"), "name")
  assert.equal(next.get("client.order"), "desc")
  assert.equal(next.get("server.sort"), "node")
  assert.equal(next.get("client.page"), "2")
})

test("header clicks cycle through the default name order", () => {
  const fields = listSortFields.gateways // ["name", "node"]
  // 默认是名称升序：名称列第一次点击直接降序，再点回到默认
  const nameDescending = nextListSort(undefined, "name", fields)
  assert.deepEqual(nameDescending, { field: "name", desc: true })
  assert.equal(nextListSort(nameDescending, "name", fields), undefined)
  assert.deepEqual(
    nextListSort({ field: "name", desc: false }, "name", fields),
    { field: "name", desc: true }
  )
  // 别的列：升序 → 降序 → 默认
  const nodeAscending = nextListSort(undefined, "node", fields)
  assert.deepEqual(nodeAscending, { field: "node", desc: false })
  const nodeDescending = nextListSort(nodeAscending, "node", fields)
  assert.deepEqual(nodeDescending, { field: "node", desc: true })
  assert.equal(nextListSort(nodeDescending, "node", fields), undefined)
  // 换列：别的列从升序开始，回到名称列就是默认的名称升序
  assert.deepEqual(nextListSort(nameDescending, "node", fields), {
    field: "node",
    desc: false,
  })
  assert.equal(nextListSort(nodeDescending, "name", fields), undefined)
})

test("the default sort is the first sort field of each list", () => {
  for (const [list, fields] of Object.entries(listSortFields))
    assert.deepEqual(defaultListSort(fields), {
      field: list === "connections" ? "local" : "name",
      desc: false,
    })
})

test("connection headers treat the local column as the default order", () => {
  const fields = listSortFields.connections // ["local", "peer"]
  // 本端升序是默认排序：第一次点击降序，再点回到默认
  const localDescending = nextListSort(undefined, "local", fields)
  assert.deepEqual(localDescending, { field: "local", desc: true })
  assert.equal(nextListSort(localDescending, "local", fields), undefined)
  // 对端：升序 → 降序 → 默认；从对端点回本端直接回到默认
  const peerAscending = nextListSort(undefined, "peer", fields)
  assert.deepEqual(peerAscending, { field: "peer", desc: false })
  const peerDescending = nextListSort(peerAscending, "peer", fields)
  assert.deepEqual(peerDescending, { field: "peer", desc: true })
  assert.equal(nextListSort(peerDescending, "peer", fields), undefined)
  assert.equal(nextListSort(peerAscending, "local", fields), undefined)
  // URL：本端升序是默认，不当作单独的排序；其他取值照常读出
  const read = (query: string) =>
    readListQuery(new URLSearchParams(query), "", fields).sort
  assert.equal(read("sort=local"), undefined)
  assert.equal(read("sort=local&order=asc"), undefined)
  assert.deepEqual(read("sort=local&order=desc"), {
    field: "local",
    desc: true,
  })
  assert.deepEqual(read("sort=peer"), { field: "peer", desc: false })
  // name 不在连接列表的白名单里
  assert.equal(read("sort=name&order=desc"), undefined)
})

test("a stale page is clamped to the last page for display", () => {
  assert.equal(clampListPage(1, 0, 20), 1)
  assert.equal(clampListPage(5, 0, 20), 1)
  assert.equal(clampListPage(3, 41, 20), 3)
  assert.equal(clampListPage(4, 41, 20), 3)
  assert.equal(clampListPage(2, 40, 20), 2)
  assert.equal(clampListPage(3, 40, 20), 2)
  assert.equal(clampListPage(2, 15, 10), 2)
})

test("client-side sort follows the server rules", () => {
  const rows = [
    { id: "c", name: "beta", v: undefined as number | undefined },
    { id: "a", name: "Alpha", v: 2 as number | undefined },
    { id: "b", name: "beta", v: 1 as number | undefined },
  ]
  const keys = {
    name: (row: (typeof rows)[number]) => row.name,
    id: (row: (typeof rows)[number]) => row.id,
    fields: {
      name: (row: (typeof rows)[number]) => row.name,
      v: (row: (typeof rows)[number]) => row.v,
    },
  }
  const ids = (sort?: { field: string; desc: boolean }) =>
    sortListRows(rows, sort, keys)
      .map((row) => row.id)
      .join("")
  assert.equal(ids(), "abc")
  assert.equal(ids({ field: "unknown", desc: true }), "abc")
  assert.equal(ids({ field: "name", desc: true }), "bca")
  assert.equal(ids({ field: "v", desc: false }), "bac")
  assert.equal(ids({ field: "v", desc: true }), "abc")
})

test("client-side sort ignores case, compares numbers numerically and puts empty values last", () => {
  type Row = { id: string; name: string; text: string; version: bigint }
  const keys = {
    name: (row: Row) => row.name,
    id: (row: Row) => row.id,
    fields: {
      text: (row: Row) => row.text,
      version: (row: Row) => row.version,
    },
  }
  const ids = (rows: Row[], sort?: { field: string; desc: boolean }) =>
    sortListRows(rows, sort, keys)
      .map((row) => row.id)
      .join("")
  // 代码点顺序是 Beta、alpha、beta；忽略大小写后 Beta 与 beta 并列，由 id 决定
  const names: Row[] = [
    { id: "b", name: "beta", text: "", version: 0n },
    { id: "a", name: "Beta", text: "", version: 0n },
    { id: "c", name: "alpha", text: "", version: 0n },
  ]
  assert.equal(ids(names), "cab")
  assert.equal(ids(names, { field: "name", desc: false }), "cab")
  const texts: Row[] = [
    { id: "a", name: "one", text: "", version: 0n },
    { id: "b", name: "two", text: "Zeta", version: 0n },
    { id: "c", name: "three", text: "alpha", version: 0n },
  ]
  assert.equal(ids(texts, { field: "text", desc: false }), "cba")
  assert.equal(ids(texts, { field: "text", desc: true }), "bca")
  const versions: Row[] = [
    { id: "a", name: "one", text: "", version: 10n },
    { id: "b", name: "two", text: "", version: 9n },
  ]
  assert.equal(ids(versions, { field: "version", desc: false }), "ba")
  assert.equal(ids(versions, { field: "version", desc: true }), "ab")
})
