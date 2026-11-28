export type AddressValue = {
  scheme: string
  host: string
  port: string
  path: string
}
export type AddressSuggestion = { value: string; description?: string }

export type AddressSegment = {
  field: keyof AddressValue
  start: number
  end: number
  value: string
}

// 用原始文本定位，不要求 URL 完整，也不把 IPv6 内的冒号当成端口分隔符。
export function readAddressSegment(
  text: string,
  caret: number,
  schemes: readonly string[]
): AddressSegment {
  const schemeEnd = text.indexOf("://")
  const segment = (field: keyof AddressValue, start: number, end: number) => ({
    field,
    start,
    end,
    value: text.slice(start, end),
  })
  if (
    schemeEnd < 0 &&
    (!text ||
      schemes.some((scheme) => scheme.startsWith(text.toLowerCase())) ||
      /^[a-z][a-z0-9+.-]*:\/?$/i.test(text))
  )
    return segment("scheme", 0, text.length)
  if (schemeEnd >= 0 && caret < schemeEnd + 3)
    return segment("scheme", 0, schemeEnd)
  const hostStart = schemeEnd < 0 ? 0 : schemeEnd + 3
  const slash = text.indexOf("/", hostStart)
  const authorityEnd = slash < 0 ? text.length : slash
  const bracketEnd = text.startsWith("[", hostStart)
    ? text.indexOf("]", hostStart)
    : -1
  const colon = text.startsWith("[", hostStart)
    ? bracketEnd >= 0 && text[bracketEnd + 1] === ":"
      ? bracketEnd + 1
      : -1
    : text.indexOf(":", hostStart)
  const portSeparator = colon >= 0 && colon < authorityEnd ? colon : -1
  if (slash >= 0 && caret >= slash) return segment("path", slash, text.length)
  if (portSeparator >= 0 && caret > portSeparator)
    return segment("port", portSeparator + 1, authorityEnd)
  return segment(
    "host",
    hostStart,
    portSeparator < 0 ? authorityEnd : portSeparator
  )
}

export function replaceAddressSegment(
  text: string,
  segment: AddressSegment,
  candidate: string
) {
  let replacement = candidate
  if (segment.field === "scheme" && !text.includes("://")) replacement += "://"
  if (
    segment.field === "host" &&
    candidate.includes(":") &&
    !candidate.startsWith("[")
  )
    replacement = `[${candidate}]`
  if (segment.field === "path" && candidate && !candidate.startsWith("/"))
    replacement = `/${candidate}`
  return {
    text: text.slice(0, segment.start) + replacement + text.slice(segment.end),
    caret: segment.start + replacement.length,
  }
}

export function readAddressConflict(
  value: AddressValue,
  next: AddressValue,
  controlledParts: readonly (keyof AddressValue)[],
  hostSuffix?: string
): keyof AddressValue | undefined {
  if (
    hostSuffix &&
    next.host &&
    !next.host.toLowerCase().endsWith(`.${hostSuffix.toLowerCase()}`)
  )
    return "host"
  const parsed = mergeAddressInput(next, next, [], hostSuffix)
  return controlledParts.find((field) => parsed[field] !== value[field])
}

// 完整粘贴和整体清除都保持业务层指定的只读段。
export function mergeAddressInput(
  value: AddressValue,
  next: AddressValue,
  readOnlyParts: readonly (keyof AddressValue)[],
  hostSuffix?: string
): AddressValue {
  const suffix = hostSuffix && `.${hostSuffix}`
  return {
    ...next,
    host:
      suffix && next.host.toLowerCase().endsWith(suffix.toLowerCase())
        ? next.host.slice(0, -suffix.length)
        : next.host,
    ...Object.fromEntries(readOnlyParts.map((key) => [key, value[key]])),
  }
}

// 保留半输入，不用 URL 的归一化丢掉显式标准端口或正在编辑的分段。
export function parseAddress(input: string): AddressValue {
  const match = input.trim().match(/^([a-z][a-z0-9+.-]*):\/\/(.*)$/i)
  if (!match) return { scheme: "", host: input, port: "", path: "" }
  const scheme = match[1].toLowerCase()
  const slash = match[2].indexOf("/")
  const authority = slash < 0 ? match[2] : match[2].slice(0, slash)
  const path = slash < 0 ? "" : match[2].slice(slash)
  const parts = authority.match(/^(\[[^\]]*\]|[^:]*)(?::(.*))?$/)
  return {
    scheme,
    host: (parts?.[1] ?? authority).replace(/^\[|\]$/g, ""),
    port:
      parts?.[2] ??
      (scheme === "http" ? "80" : scheme === "https" ? "443" : ""),
    path,
  }
}
export function formatAddress(value: AddressValue): string {
  const host =
    value.host.includes(":") && !value.host.startsWith("[")
      ? `[${value.host}]`
      : value.host
  const path =
    value.path && !value.path.startsWith("/") ? `/${value.path}` : value.path
  return `${value.scheme}://${host}${value.port ? `:${value.port}` : ""}${path}`
}
// 空行：没有输入，或只剩「添加」预填的协议前缀（用户还没动过的新行）。
export function isEmptyAddress(text: string) {
  return /^([a-z][a-z0-9+.-]*:\/\/)?$/i.test(text.trim())
}
// validateAddress 可能返回的文案 key。
export type AddressError =
  | "address.errors.invalid"
  | "address.errors.protocol"
  | "address.errors.port"
  | "address.errors.publicPath"
export function validateAddress(
  value: AddressValue,
  schemes: readonly string[],
  allowPath: boolean
): AddressError | undefined {
  if (!schemes.includes(value.scheme)) return "address.errors.protocol"
  if (!value.host || /[\s/?#@\\]/.test(value.host))
    return "address.errors.invalid"
  if (/[\s@?#\\]/.test(value.port)) return "address.errors.invalid"
  if (
    !/^\d+$/.test(value.port) ||
    Number(value.port) < 1 ||
    Number(value.port) > 65535
  )
    return "address.errors.port"
  if (!allowPath && value.path) return "address.errors.publicPath"
  try {
    const url = new URL(formatAddress(value))
    if (!url.hostname || url.username || url.password || url.search || url.hash)
      return "address.errors.invalid"
  } catch {
    return "address.errors.invalid"
  }
}
