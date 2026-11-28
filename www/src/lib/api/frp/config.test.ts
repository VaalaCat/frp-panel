import assert from "node:assert/strict"
import { test } from "node:test"
import {
  encodeConfigText,
  decodeConfigText,
  encodeConfigJson,
  decodeConfigJson,
  frpConfigTextFormat,
} from "./config"
import { FRPConfigFormat } from "../../pb/types_frp"

test("raw FRP text preserves format and Unicode without JSON conversion", () => {
  const raw = '# 中文注释\nserverAddr = "例子.test"\n'
  assert.equal(decodeConfigText(encodeConfigText(raw)), raw)
})
test("structured FRP configuration roundtrips and rejects invalid JSON", () => {
  const config = { name: "网站", remotePort: 8080 }
  assert.deepEqual(decodeConfigJson(encodeConfigJson(config)), config)
  assert.deepEqual(
    decodeConfigJson(
      new TextEncoder().encode('\uFEFF{"name":"网站","remotePort":8080}')
    ),
    config
  )
  assert.throws(() => decodeConfigJson(new TextEncoder().encode("{broken")))
})
test("FRP config formats map to text formats, unspecified falls back to JSON", () => {
  assert.equal(
    frpConfigTextFormat(FRPConfigFormat.FRP_CONFIG_FORMAT_TOML),
    "toml"
  )
  assert.equal(
    frpConfigTextFormat(FRPConfigFormat.FRP_CONFIG_FORMAT_YAML),
    "yaml"
  )
  assert.equal(
    frpConfigTextFormat(FRPConfigFormat.FRP_CONFIG_FORMAT_JSON),
    "json"
  )
  assert.equal(
    frpConfigTextFormat(FRPConfigFormat.FRP_CONFIG_FORMAT_UNSPECIFIED),
    "json"
  )
})
