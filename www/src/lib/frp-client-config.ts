import { CreateFRPClientRequest } from "./pb/api_frp"
import { FRPConfigMode, FRPConfigFormat, FRPDesiredState } from "./pb/types_frp"
import {
  decodeConfigJson,
  encodeConfigJson,
  encodeConfigText,
} from "./api/frp/config"
import type { FRPClientInfo } from "./pb/types_frp"

export function readFRPClientTunnelTarget(client: FRPClientInfo) {
  try {
    const config = decodeConfigJson(client.commonConfigJson) as {
      serverAddr?: string
      serverPort?: number
      transport?: { protocol?: string }
    }
    return config.serverAddr && config.serverPort
      ? `${config.transport?.protocol ?? "tcp"}://${config.serverAddr.includes(":") ? `[${config.serverAddr}]` : config.serverAddr}:${config.serverPort}`
      : undefined
  } catch {
    return undefined
  }
}

export type FRPClientDraft = {
  name: string
  agentId: string
  serverId: string
  connectUrl: string
  configMode: FRPConfigMode
  configFormat: FRPConfigFormat
  rawText: string
  commonText: string
}
export function readFRPClientDraft(): FRPClientDraft {
  return {
    name: "",
    agentId: "",
    serverId: "",
    connectUrl: "",
    configMode: FRPConfigMode.FRP_CONFIG_MODE_STRUCTURED,
    configFormat: FRPConfigFormat.FRP_CONFIG_FORMAT_JSON,
    rawText: "",
    commonText: "{}",
  }
}
export function readFRPClientCommon(text: string): Record<string, unknown> {
  const config: unknown = JSON.parse(text)
  if (
    !config ||
    typeof config !== "object" ||
    Array.isArray(config) ||
    "proxies" in config ||
    "visitors" in config
  )
    throw Error(
      "Common config must be a JSON object without proxies or visitors"
    )
  return config as Record<string, unknown>
}
export function validateFRPClientDraft(
  draft: FRPClientDraft
): string | undefined {
  if (!draft.name.trim() || Array.from(draft.name.trim()).length > 255)
    return "name"
  if (!draft.agentId) return "node"
  if (draft.configMode === FRPConfigMode.FRP_CONFIG_MODE_RAW)
    return draft.rawText.trim() ? undefined : "raw"
  if (!draft.serverId) return "gateway"
  try {
    readFRPClientCommon(draft.commonText)
  } catch {
    return "common"
  }
  return undefined
}
export function buildFRPClientCreateRequest(
  draft: FRPClientDraft,
  userName: string
): CreateFRPClientRequest {
  const raw = draft.configMode === FRPConfigMode.FRP_CONFIG_MODE_RAW
  return CreateFRPClientRequest.create({
    name: draft.name.trim(),
    agentId: draft.agentId,
    configMode: draft.configMode,
    desiredState: FRPDesiredState.FRP_DESIRED_STATE_RUNNING,
    configFormat: raw
      ? draft.configFormat
      : FRPConfigFormat.FRP_CONFIG_FORMAT_JSON,
    ...(raw
      ? { rawConfig: encodeConfigText(draft.rawText) }
      : {
          frpServerId: draft.serverId,
          serverConnectUrl: draft.connectUrl || undefined,
          commonConfigJson: buildFRPClientCommonConfig(
            draft.commonText,
            userName
          ),
        }),
  })
}
export function buildFRPClientCommonConfig(
  text: string,
  userName: string
): Uint8Array {
  return encodeConfigJson({ ...readFRPClientCommon(text), user: userName })
}
// 表单只修改用户正在编辑的公共字段，保留同组其他参数。
export function patchFRPClientCommon(
  text: string,
  patch: Record<string, unknown>
): string {
  const config = readFRPClientCommon(text)
  for (const [key, value] of Object.entries(patch)) {
    config[key] =
      value && typeof value === "object" && !Array.isArray(value)
        ? { ...(config[key] as Record<string, unknown>), ...value }
        : value
  }
  return JSON.stringify(config, null, 2)
}
