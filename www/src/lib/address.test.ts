import assert from "node:assert/strict"
import { test } from "node:test"
import {
  parseAddress,
  formatAddress,
  validateAddress,
  isEmptyAddress,
  mergeAddressInput,
  readAddressSegment,
  replaceAddressSegment,
  readAddressConflict,
} from "./address"

test("分段地址保留 IPv6、显式端口和未完成输入", () => {
  assert.deepEqual(parseAddress("https://public.test/api"), {
    scheme: "https",
    host: "public.test",
    port: "443",
    path: "/api",
  })
  assert.equal(
    formatAddress(parseAddress("tcp://[2001:db8::8]:5432")),
    "tcp://[2001:db8::8]:5432"
  )
  assert.equal(parseAddress("tcp://host:").port, "")
  assert.equal(
    validateAddress(parseAddress("tcp://host:"), ["tcp"], false),
    "address.errors.port"
  )
  assert.equal(
    validateAddress(parseAddress("tcp://host:6000/api"), ["tcp"], false),
    "address.errors.publicPath"
  )
  assert.equal(
    validateAddress(
      parseAddress("https://user:secret@host/api"),
      ["http", "https"],
      true
    ),
    "address.errors.invalid"
  )
  assert.equal(
    validateAddress(parseAddress("http://host/api"), ["http"], true),
    undefined
  )
})

test("光标候选只替换当前 URL 片段，保留其他文本和未完成输入", () => {
  const text = "https://[2001:db8::8]:8443/photos"
  const schemes = ["http", "https", "tcp"]
  const replace = (position: number, candidate: string) =>
    replaceAddressSegment(
      text,
      readAddressSegment(text, position, schemes),
      candidate
    )
  assert.equal(readAddressSegment(text, 3, schemes).field, "scheme")
  assert.equal(readAddressSegment(text, 16, schemes).field, "host")
  assert.equal(readAddressSegment(text, 23, schemes).field, "port")
  assert.equal(readAddressSegment(text, 29, schemes).field, "path")
  assert.deepEqual(replace(3, "http"), {
    text: "http://[2001:db8::8]:8443/photos",
    caret: 4,
  })
  assert.deepEqual(replace(16, "192.0.2.1"), {
    text: "https://192.0.2.1:8443/photos",
    caret: 17,
  })
  assert.equal(replace(23, "443").text, "https://[2001:db8::8]:443/photos")
  assert.equal(replace(29, "/api").text, "https://[2001:db8::8]:8443/api")
  for (const partial of ["", "htt", "http:", "http:/"])
    assert.deepEqual(
      replaceAddressSegment(
        partial,
        readAddressSegment(partial, partial.length, schemes),
        "https"
      ),
      { text: "https://", caret: 8 }
    )
  const partial = "tcp://[2001:db8::8]:"
  assert.equal(
    readAddressSegment(partial, partial.length, schemes).field,
    "port"
  )
  assert.equal(
    replaceAddressSegment(
      partial,
      readAddressSegment(partial, partial.length, schemes),
      "7000"
    ).text,
    `${partial}7000`
  )
  assert.equal(
    readAddressSegment("tcp://[2001:db8::", 16, schemes).field,
    "host"
  )
  assert.equal(readAddressSegment("tcp://host", 10, schemes).field, "host")
})

test("完整地址与入口受控片段冲突时阻止应用，匹配的子域名根转换为前缀", () => {
  const expected = {
    scheme: "http",
    host: "album",
    port: "8080",
    path: "/photos",
  }
  assert.equal(
    readAddressConflict(expected, parseAddress("http://album:9000/photos"), [
      "port",
    ]),
    "port"
  )
  assert.equal(
    readAddressConflict(expected, parseAddress("http://album:8080/photos"), [
      "port",
    ]),
    undefined
  )
  assert.equal(
    readAddressConflict(
      expected,
      parseAddress("http://album.other.test:8080/photos"),
      ["port"],
      "apps.test"
    ),
    "host"
  )
  assert.equal(
    readAddressConflict(
      expected,
      parseAddress("http://album.apps.test:8080/photos"),
      ["port"],
      "apps.test"
    ),
    undefined
  )
})

test("完整粘贴与清除保留只读段", () => {
  const value = { scheme: "http", host: "album", port: "8080", path: "/photos" }
  assert.deepEqual(
    mergeAddressInput(value, parseAddress("https://[2001:db8::8]:8443/new"), [
      "scheme",
      "port",
    ]),
    { scheme: "http", host: "2001:db8::8", port: "8080", path: "/new" }
  )
  assert.deepEqual(
    mergeAddressInput(value, { scheme: "", host: "", port: "", path: "" }, [
      "scheme",
      "host",
    ]),
    { scheme: "http", host: "album", port: "", path: "" }
  )
  assert.deepEqual(
    mergeAddressInput(
      value,
      parseAddress("https://other.apps.example.com:8443/new"),
      ["scheme", "port"],
      "apps.example.com"
    ),
    { scheme: "http", host: "other", port: "8080", path: "/new" }
  )
})

test("a row with nothing or only the prefilled protocol prefix is empty", () => {
  for (const text of ["", "  ", "tcp://", " websocket:// ", "QUIC://"])
    assert.equal(isEmptyAddress(text), true, JSON.stringify(text))
  for (const text of ["h", "tcp:/", "tcp://h", "tcp://:7000", "://", "host"])
    assert.equal(isEmptyAddress(text), false, JSON.stringify(text))
})
