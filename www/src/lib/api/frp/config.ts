import { FRPConfigFormat } from "../../pb/types_frp"
import type { ConfigTextFormat } from "../../configuration-format"

const encoder = new TextEncoder()
// 保留 RAW 文件的 UTF-8 BOM，使未改动的配置可以原样保存。
const decoder = new TextDecoder("utf-8", { fatal: true, ignoreBOM: true })
export function encodeConfigText(text: string): Uint8Array {
  return encoder.encode(text)
}
export function decodeConfigText(bytes: Uint8Array): string {
  return decoder.decode(bytes)
}
export function encodeConfigJson(value: unknown): Uint8Array {
  const json = JSON.stringify(value)
  if (json === undefined) throw new TypeError("配置必须是 JSON 值")
  return encodeConfigText(json)
}
export function decodeConfigJson(bytes: Uint8Array): unknown {
  return JSON.parse(decodeConfigText(bytes).replace(/^\uFEFF/, ""))
}
// 与连接器配置下载的扩展名规则相同：未指定按 JSON。
export function frpConfigTextFormat(format: FRPConfigFormat): ConfigTextFormat {
  switch (format) {
    case FRPConfigFormat.FRP_CONFIG_FORMAT_TOML:
      return "toml"
    case FRPConfigFormat.FRP_CONFIG_FORMAT_YAML:
      return "yaml"
    default:
      return "json"
  }
}
