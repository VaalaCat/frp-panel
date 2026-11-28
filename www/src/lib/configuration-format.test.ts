import assert from "node:assert/strict"
import { test } from "node:test"
import { formatConfigurationText } from "./configuration-format"

test("JSON formatting preserves nested settings, Unicode and large integer literals", async () => {
  const source =
    '{"transport":{"tls":{"enable":true}},"name":"内网节点","revision":9007199254740993}'
  const formatted = await formatConfigurationText(source, "json")
  assert.match(formatted, /\n {2}"transport": \{/)
  assert.match(formatted, /"revision": 9007199254740993/)
  assert.deepEqual(JSON.parse(formatted), JSON.parse(source))
  assert.equal(await formatConfigurationText(formatted, "json"), formatted)
})

test("TOML formatting retains comments, array tables and literal values", async () => {
  const source =
    '# 外部网关\nserverAddr="entry.example.com" # 接入地址\nserverPort=7000\nrevision=9007199254740993\n[transport.tls]\nenable=true\n[[proxies]]\nname="内网数据库"\nlocalPort=5432\n'
  const formatted = await formatConfigurationText(source, "toml")
  assert.match(formatted, /serverAddr = "entry.example.com" # 接入地址/)
  assert.match(formatted, /# 外部网关/)
  assert.match(formatted, /\[transport.tls\]/)
  assert.match(formatted, /\[\[proxies\]\]/)
  assert.match(formatted, /revision = 9007199254740993/)
  assert.match(formatted, /localPort = 5432/)
  assert.equal(await formatConfigurationText(formatted, "toml"), formatted)
})

test("YAML formatting retains comments, anchors, aliases and multiline strings", async () => {
  const source =
    '# TLS 配置\ntls: &tls {enable: true, serverName: "entry.example.com"} # 网关\ntransport:\n    tls: *tls\nmetadata:\n    code: "00123"\n    note: |\n      第一行\n      第二行\n'
  const formatted = await formatConfigurationText(source, "yaml")
  assert.match(formatted, /# TLS 配置/)
  assert.match(formatted, /# 网关/)
  assert.match(formatted, /&tls/)
  assert.match(formatted, /\n {2}tls: \*tls/)
  assert.match(formatted, /code: "00123"/)
  assert.match(formatted, /第一行\n\s+第二行/)
  assert.equal(await formatConfigurationText(formatted, "yaml"), formatted)
})

test("formatting preserves a UTF-8 BOM and rejects syntax errors rather than replacing drafts", async () => {
  for (const [format, valid, invalid] of [
    ["json", '{"serverPort":7000}', '{"serverPort":'],
    ["toml", "serverPort=7000", "serverPort="],
    ["yaml", "serverPort: 7000", "serverPort: ["],
  ] as const) {
    assert.ok(
      (await formatConfigurationText(`\uFEFF${valid}`, format)).startsWith(
        "\uFEFF"
      )
    )
    await assert.rejects(formatConfigurationText(invalid, format))
  }
  await assert.rejects(formatConfigurationText('{"port":7000,}', "json"))
})
