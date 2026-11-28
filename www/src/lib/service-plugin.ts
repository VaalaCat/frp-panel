import { parseAddress, validateAddress } from "./address"

export const servicePluginTypes = [
  "http_proxy",
  "socks5",
  "static_file",
  "unix_domain_socket",
  "http2https",
  "https2http",
  "https2https",
] as const

export function readServicePlugin(value: unknown) {
  return value && typeof value === "object" && !Array.isArray(value)
    ? (value as Record<string, unknown>)
    : undefined
}

export function servicePluginFields(type: string) {
  switch (type) {
    case "http_proxy":
      return ["httpUser", "httpPassword"] as const
    case "socks5":
      return ["username", "password"] as const
    case "static_file":
      return ["localPath", "stripPrefix", "httpUser", "httpPassword"] as const
    case "unix_domain_socket":
      return ["unixPath"] as const
    case "http2https":
      return ["localAddr", "hostHeaderRewrite"] as const
    case "https2http":
    case "https2https":
      return ["localAddr", "hostHeaderRewrite", "crtPath", "keyPath"] as const
    default:
      return [] as const
  }
}

export function changeServicePluginField(
  plugin: Record<string, unknown>,
  field: string,
  value: string
) {
  const next = { ...plugin }
  if (value) next[field] = value
  else delete next[field]
  return next
}

export function servicePluginErrors(
  plugin: Record<string, unknown>,
  protocol: string
): Record<string, ServicePluginError> {
  const errors: Record<string, ServicePluginError> = {}
  if (protocol === "udp") errors.type = "servicePlugin.errors.udp"
  const type = String(plugin.type ?? "")
  const required =
    type === "static_file"
      ? "localPath"
      : type === "unix_domain_socket"
        ? "unixPath"
        : ["http2https", "https2http", "https2https"].includes(type)
          ? "localAddr"
          : undefined
  if (required && !String(plugin[required] ?? "").trim())
    errors[required] = "servicePlugin.errors.required"
  else if (required === "localAddr") {
    const authority = String(plugin.localAddr)
    const scheme = type === "https2http" ? "http" : "https"
    if (
      authority.includes("://") ||
      validateAddress(parseAddress(`${scheme}://${authority}`), [scheme], false)
    )
      errors.localAddr = "servicePlugin.errors.address"
  }
  if (["https2http", "https2https"].includes(type)) {
    const certificate = !!String(plugin.crtPath ?? "").trim()
    const key = !!String(plugin.keyPath ?? "").trim()
    if (certificate !== key)
      errors[certificate ? "keyPath" : "crtPath"] =
        "servicePlugin.errors.certificatePair"
  }
  return errors
}

type ServicePluginError =
  | "servicePlugin.errors.udp"
  | "servicePlugin.errors.required"
  | "servicePlugin.errors.address"
  | "servicePlugin.errors.certificatePair"
