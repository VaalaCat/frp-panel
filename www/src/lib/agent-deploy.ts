export type AgentDeploySettings = {
  method: "run" | "docker" | "binary"
  system: "linux" | "darwin" | "windows"
  architecture: "amd64" | "arm64"
  apiUrl: string
  rpcUrl: string
  dockerImage: string
  binaryUrl: string
  binaryPath: string
  tlsRPC: boolean
  tlsSkipVerify: boolean
}
export type AgentDeployCommandInput = { settings: AgentDeploySettings } & (
  | {
      agentId: string
      secret: string
      joinToken?: never
      name?: never
      ephemeral?: never
    }
  | {
      joinToken: string
      agentId?: never
      secret?: never
      name?: string
      ephemeral?: boolean
    }
)
type AgentDeployIssues = Partial<
  Record<
    "apiUrl" | "rpcUrl" | "dockerImage" | "binaryUrl" | "binaryPath",
    "required" | "invalid" | "unsupportedPath"
  >
>
export type AgentDeployCommandResult =
  | { kind: "ready"; command: string; maskedCommand: string }
  | { kind: "invalid"; issues: AgentDeployIssues }

// URL 会吞掉部分控制字符，先拒绝它们，避免展示地址与执行地址不同。
const controlCharacters = /[\u0000-\u001f\u007f]/ // eslint-disable-line no-control-regex
function parseDeployURL(value: string): URL | undefined {
  if (controlCharacters.test(value)) return
  try {
    const url = new URL(value)
    if (!url.hostname || url.username || url.password) return
    if (url.port && (Number(url.port) < 1 || Number(url.port) > 65535)) return
    return url
  } catch {
    return
  }
}

export function getAgentWebSocketURL(apiUrl: string): string | undefined {
  const url = parseDeployURL(apiUrl)
  if (
    !url ||
    !["http:", "https:"].includes(url.protocol) ||
    url.search ||
    url.hash
  )
    return
  return (
    (url.protocol === "https:" ? "wss://" : "ws://") +
    url.host +
    url.pathname.replace(/\/+$/, "") +
    "/api/v2/wsgrpc"
  )
}

export function resolveAgentRPCURL(rawURL: string): string {
  const url = new URL(rawURL)
  const path =
    url.protocol === "grpc:"
      ? ""
      : url.pathname && url.pathname !== "/"
        ? url.pathname
        : "/api/v2/wsgrpc"
  return url.protocol + "//" + url.host + path
}

type AgentConnectionDefaultsOptions = {
  preferredRPCURL?: string
  transport?: "grpc" | "websocket"
  advertisedRPCURL?: string
  masterRPCHost?: string
  masterRPCPort?: number
  apiOverridden?: boolean
}

// getAgentConnectionDefaults 选择控制通道并推导默认 RPC 地址。
export function getAgentConnectionDefaults(
  apiUrl: string,
  {
    preferredRPCURL = "",
    transport: selectedTransport,
    advertisedRPCURL = "",
    masterRPCHost = "",
    masterRPCPort,
    apiOverridden = false,
  }: AgentConnectionDefaultsOptions = {}
) {
  const https = apiUrl.startsWith("https://")
  const grpcPreference = preferredRPCURL.startsWith("grpc://")
  const websocketPreference = /^wss?:\/\//.test(preferredRPCURL)
  const transport =
    selectedTransport ??
    (websocketPreference
      ? "websocket"
      : grpcPreference || !https
        ? "grpc"
        : "websocket")

  const nativeHost =
    masterRPCHost.includes(":") && !masterRPCHost.startsWith("[")
      ? `[${masterRPCHost}]`
      : masterRPCHost
  const grpcUrl = grpcPreference
    ? preferredRPCURL
    : advertisedRPCURL.startsWith("grpc://")
      ? advertisedRPCURL
      : nativeHost && masterRPCPort
        ? `grpc://${nativeHost}:${masterRPCPort}`
        : ""
  const websocketUrl = websocketPreference
    ? preferredRPCURL
    : !apiOverridden &&
        /^wss?:\/\//.test(advertisedRPCURL) &&
        (!https || advertisedRPCURL.startsWith("wss://"))
      ? advertisedRPCURL
      : (getAgentWebSocketURL(apiUrl) ?? "")

  return {
    transport,
    rpcUrl: transport === "websocket" ? websocketUrl : grpcUrl,
    rpcURLs: { grpc: grpcUrl, websocket: websocketUrl },
    tlsRPC: true,
    tlsSkipVerify: transport === "grpc" && apiUrl.startsWith("http://"),
  } as const
}

export function quoteAgentShellArg(value: string, powerShell: boolean) {
  if (powerShell) return "'" + value.replaceAll("'", "''") + "'"
  return (
    "'" +
    value.replace(/['\\]/g, (character) =>
      character === "'" ? "'\"'\"'" : "'\"\\\\\"'"
    ) +
    "'"
  )
}

// agentConnectionArgs 省略可由 Agent 推导的地址和默认 TLS 选项。
export function agentConnectionArgs(
  settings: AgentDeploySettings,
  quote: (value: string) => string
) {
  const apiUrl = new URL(settings.apiUrl).href.replace(/\/+$/, "")
  const rpcUrl = resolveAgentRPCURL(settings.rpcUrl)
  return [
    "--api-url",
    quote(apiUrl),
    ...(rpcUrl === getAgentWebSocketURL(apiUrl)
      ? []
      : ["--rpc-url", quote(rpcUrl)]),
    ...(rpcUrl.startsWith("grpc://")
      ? [settings.tlsRPC ? "--tls-rpc" : "--tls-rpc=false"]
      : []),
    ...(settings.tlsSkipVerify ? ["--tls-insecure-skip-verify"] : []),
  ]
}

// getAgentDeployIssues 校验地址及启动所需的镜像或二进制文件。
function getAgentDeployIssues(
  settings: AgentDeploySettings,
  method = settings.method
) {
  // 1. 校验 API 和 RPC 地址。
  const issues: AgentDeployIssues = {}
  const api = parseDeployURL(settings.apiUrl)
  const rpc = parseDeployURL(settings.rpcUrl)
  const httpSchemes = ["http:", "https:"]
  if (!settings.apiUrl.trim()) issues.apiUrl = "required"
  else if (
    !api ||
    !httpSchemes.includes(api.protocol) ||
    api.search ||
    api.hash
  )
    issues.apiUrl = "invalid"
  if (!settings.rpcUrl.trim()) issues.rpcUrl = "required"
  else if (
    !rpc ||
    !["grpc:", "ws:", "wss:"].includes(rpc.protocol) ||
    rpc.search ||
    rpc.hash ||
    (rpc.protocol === "grpc:" && !rpc.port)
  )
    issues.rpcUrl = "invalid"
  else if (rpc.protocol === "grpc:" && !["", "/"].includes(rpc.pathname))
    issues.rpcUrl = "unsupportedPath"
  // 2. 校验本次部署使用的制品。
  if (method === "docker") {
    if (!settings.dockerImage) issues.dockerImage = "required"
    else if (
      /^[-]|\s/.test(settings.dockerImage) ||
      controlCharacters.test(settings.dockerImage)
    )
      issues.dockerImage = "invalid"
  } else if (method === "binary") {
    const binary = parseDeployURL(settings.binaryUrl)
    if (!settings.binaryUrl.trim()) issues.binaryUrl = "required"
    else if (!binary || !httpSchemes.includes(binary.protocol) || binary.hash)
      issues.binaryUrl = "invalid"
  } else {
    if (!settings.binaryPath.trim()) issues.binaryPath = "required"
    else if (controlCharacters.test(settings.binaryPath))
      issues.binaryPath = "invalid"
  }
  return issues
}

// buildAgentDeployCommand 生成启动命令和遮罩版本。
export function buildAgentDeployCommand({
  agentId,
  secret,
  joinToken,
  name,
  ephemeral,
  settings,
}: AgentDeployCommandInput): AgentDeployCommandResult {
  // 1. 校验部署参数并选择 shell 引用方式。
  const issues = getAgentDeployIssues(settings)
  if (Object.keys(issues).length) return { kind: "invalid", issues }
  const powerShell =
    settings.method !== "docker" && settings.system === "windows"
  const quote = (value: string) => quoteAgentShellArg(value, powerShell)
  // 2. 拼接命令及运行参数。
  function commandWithSecret(credential: string) {
    const args = [
      "agent",
      ...(joinToken !== undefined
        ? [
            "--join-token",
            quote(credential),
            ...(name ? ["--name", quote(name)] : []),
            ...(ephemeral ? ["--ephemeral"] : []),
          ]
        : ["--id", quote(agentId!), "--secret", quote(credential)]),
      ...agentConnectionArgs(settings, quote),
    ].join(" ")
    if (settings.method === "docker") {
      const containerName =
        "frpp-agent-v02-" +
        (agentId ?? "joined").replace(/[^a-zA-Z0-9_.-]/g, "-")
      return `docker run --detach --name ${quote(containerName)} --restart unless-stopped --network host \\\n  ${quote(settings.dockerImage)} ${args}`
    }
    const filename = `frp-panel-${settings.system}-${settings.architecture}${powerShell ? ".exe" : ""}`
    const executable =
      settings.method === "run"
        ? settings.binaryPath
        : (powerShell ? ".\\" : "./") + filename
    const execution = `${powerShell ? "& " : ""}${quote(executable)} ${args}`
    if (settings.method === "run") return execution
    if (powerShell) {
      return `Invoke-WebRequest -Uri ${quote(settings.binaryUrl)} -OutFile ${quote(filename)} -ErrorAction Stop\n${execution}`
    }
    return `curl --fail --location --output ${quote(filename)} ${quote(settings.binaryUrl)} && \\\nchmod +x ${quote(filename)} && \\\n${execution}`
  }
  // 3. 分别填入明文和遮罩。
  return {
    kind: "ready",
    command: commandWithSecret(joinToken ?? secret!),
    maskedCommand: commandWithSecret("••••••••"),
  }
}

// buildAgentSidecar 生成 Kubernetes 容器片段及其遮罩版本。
export function buildAgentSidecar({
  settings,
  joinToken,
  name,
  ephemeral,
}: {
  settings: AgentDeploySettings
  joinToken: string
  name?: string
  ephemeral: boolean
}): AgentDeployCommandResult {
  // 1. 校验连接地址和镜像。
  const issues = getAgentDeployIssues(settings, "docker")
  if (Object.keys(issues).length) return { kind: "invalid", issues }

  // 2. 拼接容器配置并将环境变量写成字符串。
  const env = {
    AGENT_API_URL: new URL(settings.apiUrl).href.replace(/\/+$/, ""),
    AGENT_RPC_URL: resolveAgentRPCURL(settings.rpcUrl),
    ...(name ? { AGENT_NAME: name } : {}),
    ...(ephemeral ? { AGENT_EPHEMERAL: "true" } : {}),
    ...(settings.tlsRPC ? {} : { AGENT_TLS_RPC: "false" }),
    ...(settings.tlsSkipVerify
      ? { AGENT_TLS_INSECURE_SKIP_VERIFY: "true" }
      : {}),
  }
  const sidecarWithToken = (token: string) =>
    [
      "- name: frpp-agent",
      `  image: ${JSON.stringify(settings.dockerImage)}`,
      '  args: ["agent"]',
      "  env:",
      ...Object.entries({ FRPP_TOKEN: token, ...env }).map(
        ([key, value]) =>
          `    - { name: ${key}, value: ${JSON.stringify(value.replaceAll("$", () => "$$"))} }`
      ),
    ].join("\n")

  // 3. 分别填入明文和遮罩。
  return {
    kind: "ready",
    command: sidecarWithToken(joinToken),
    maskedCommand: sidecarWithToken("••••••••"),
  }
}
