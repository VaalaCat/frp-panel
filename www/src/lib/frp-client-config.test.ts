import assert from "node:assert/strict"
import { test } from "node:test"
import {
  buildFRPClientCreateRequest,
  buildFRPClientCommonConfig,
  readFRPClientDraft,
  patchFRPClientCommon,
  validateFRPClientDraft,
} from "./frp-client-config"
import { FRPConfigMode, FRPConfigFormat } from "./pb/types_frp"
import { decodeConfigText, decodeConfigJson } from "./api/frp/config"

test("a node connector can connect directly to external FRPS with untouched raw TOML", () => {
  const rawText =
    '# external server\nuser = "external-user"\nserverAddr = "frps.example.com"\nserverPort = 7000\n[auth]\ntoken = "secret"\n'
  const draft = {
    ...readFRPClientDraft(),
    name: "边缘连接器",
    agentId: "node1",
    serverId: "old-gateway",
    configMode: FRPConfigMode.FRP_CONFIG_MODE_RAW,
    configFormat: FRPConfigFormat.FRP_CONFIG_FORMAT_TOML,
    rawText,
  }
  assert.equal(validateFRPClientDraft(draft), undefined)
  const request = buildFRPClientCreateRequest(draft, "alice")
  assert.equal(request.agentId, "node1")
  assert.equal(request.frpServerId, undefined)
  assert.equal(request.serverConnectUrl, undefined)
  assert.equal(request.commonConfigJson.length, 0)
  assert.equal(decodeConfigText(request.rawConfig), rawText)
  assert.equal(request.configFormat, FRPConfigFormat.FRP_CONFIG_FORMAT_TOML)
})

test("an imported RAW connector file retains its UTF-8 BOM when submitted", () => {
  const original = new Uint8Array([
    0xef,
    0xbb,
    0xbf,
    ...new TextEncoder().encode(
      '# 外部网关\nserverAddr = "frps.example.com"\nserverPort = 7000\n'
    ),
  ])
  const request = buildFRPClientCreateRequest(
    {
      ...readFRPClientDraft(),
      name: "边缘连接器",
      agentId: "node1",
      configMode: FRPConfigMode.FRP_CONFIG_MODE_RAW,
      configFormat: FRPConfigFormat.FRP_CONFIG_FORMAT_TOML,
      rawText: decodeConfigText(original),
    },
    "alice"
  )
  assert.deepEqual(request.rawConfig, original)
})

test("structured connector form preserves TLS and metadata while changing common fields", () => {
  const commonText = JSON.stringify({
    user: "old",
    log: { level: "warn", maxDays: 5 },
    transport: {
      protocol: "wss",
      tls: { enable: true, serverName: "frps.example.com" },
    },
    metadatas: { purpose: "edge" },
  })
  const updated = patchFRPClientCommon(commonText, {
    log: { level: "info" },
  })
  const draft = {
    ...readFRPClientDraft(),
    name: "edge",
    agentId: "node1",
    serverId: "external-gateway",
    connectUrl: "wss://frps.example.com:7443",
    commonText: updated,
  }
  const request = buildFRPClientCreateRequest(draft, "alice")
  assert.equal(request.frpServerId, "external-gateway")
  assert.equal(request.serverConnectUrl, "wss://frps.example.com:7443")
  assert.equal(request.rawConfig.length, 0)
  assert.deepEqual(decodeConfigJson(request.commonConfigJson), {
    user: "alice",
    log: { level: "info", maxDays: 5 },
    transport: {
      protocol: "wss",
      tls: { enable: true, serverName: "frps.example.com" },
    },
    metadatas: { purpose: "edge" },
  })
})

test("saving common parameters uses the current user instead of a supplied prefix", () => {
  const config = buildFRPClientCommonConfig(
    '{"user":"custom-prefix","log":{"level":"warn"},"metadatas":{"purpose":"edge"}}',
    "alice"
  )
  assert.deepEqual(decodeConfigJson(config), {
    user: "alice",
    log: { level: "warn" },
    metadatas: { purpose: "edge" },
  })
})

test("connector creation requires a node and common config cannot hide child configs", () => {
  const draft = { ...readFRPClientDraft(), name: "edge", serverId: "gateway" }
  assert.equal(validateFRPClientDraft(draft), "node")
  assert.equal(
    validateFRPClientDraft({
      ...draft,
      agentId: "node1",
      commonText: '{"proxies":[]}',
    }),
    "common"
  )
  assert.equal(
    validateFRPClientDraft({ ...draft, agentId: "node1", commonText: "[]" }),
    "common"
  )
  assert.equal(
    validateFRPClientDraft({ ...draft, agentId: "node1", serverId: "" }),
    "gateway"
  )
})
